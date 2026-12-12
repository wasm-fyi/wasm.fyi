// Package server provides the live Go API, real-time static baking cache,
// on-site .wasm corpus hosting, and LLM/bot-friendly endpoints for wasm.fyi.
package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wasm-fyi/wasm.fyi/cli/internal/data"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/schedule"
)

// Config configures the live API + baked static cache server.
type Config struct {
	ListenAddr     string
	TrustedProxies string
	DataDir        string
	AnalyticsDir   string
	AdaptersDir    string
	CorporaDir     string
	FrontendDir    string
	SchedulesPath  string
	SyncRepoURL    string
	RefreshEvery   time.Duration
}

// bakedSnapshot is an immutable precomputed cache for one data revision.
type bakedSnapshot struct {
	revision  string
	dataset   *data.Dataset
	jsonCache map[string][]byte // route path -> pre-encoded JSON bytes
	llmsTxt   []byte
	llmsFull  []byte
	obsByID   map[int]obsRef
	obsIDFor  map[obsKey]int
	bakedAt   time.Time
}

// Server serves live API calculations immediately while baking and caching static
// payloads in the background whenever the underlying data repo changes.
type Server struct {
	cfg       Config
	store     *data.Store
	snap      atomic.Pointer[bakedSnapshot]
	bakeMu    sync.Mutex
	features  []byte
	startedAt time.Time
	dash      *dashboard
}

// New constructs a Server and loads the initial dataset immediately.
func New(cfg Config) (*Server, error) {
	s := &Server{
		cfg:       cfg,
		store:     data.Open(cfg.DataDir),
		startedAt: time.Now(),
	}
	if err := s.ReloadAndBake(false); err != nil {
		return nil, err
	}
	if err := s.enableDashboard(); err != nil {
		log.Printf("dashboard analytics disabled: %v", err)
	}
	return s, nil
}

// Close flushes and closes background resources (such as the analytics database).
func (s *Server) Close() error {
	if s.dash != nil && s.dash.analytics != nil {
		return s.dash.analytics.Close()
	}
	return nil
}

// ReloadAndBake loads the latest JSON data immediately (live), swaps the snapshot
// atomically, and bakes precomputed summaries + llms.txt into the cache.
func (s *Server) ReloadAndBake(syncGit bool) error {
	s.bakeMu.Lock()
	defer s.bakeMu.Unlock()

	if syncGit && s.cfg.SyncRepoURL != "" {
		_ = s.store.SyncGit(s.cfg.SyncRepoURL, io.Discard, io.Discard)
	}
	ds, err := s.store.LoadAll(s.cfg.AdaptersDir, s.cfg.CorporaDir)
	if err != nil {
		return err
	}
	if cur := s.snap.Load(); cur != nil && cur.revision == ds.Revision && len(cur.jsonCache) > 0 {
		return nil
	}

	snap := &bakedSnapshot{
		revision:  ds.Revision,
		dataset:   ds,
		jsonCache: map[string][]byte{},
		bakedAt:   time.Now().UTC(),
	}

	// 1. Pre-bake /api/v1/index.json
	snap.jsonCache["/api/v1/index.json"] = mustJSON(buildIndex(ds))
	// 2. Pre-bake /api/v1/engines.json
	snap.jsonCache["/api/v1/engines.json"] = mustJSON(map[string]any{
		"schema":   2,
		"revision": ds.Revision,
		"count":    len(ds.Adapters),
		"adapters": ds.Adapters,
	})
	// 3. Pre-bake /api/v1/features.json (self-declared features from adapters/*/adapter.json + catalog)
	snap.jsonCache["/api/v1/features.json"] = s.buildFeaturesJSON(ds)
	// 4. Pre-bake /api/v1/corpora.json
	if ds.Corpus != nil {
		snap.jsonCache["/api/v1/corpora.json"] = mustJSON(ds.Corpus)
	}
	// 5. Pre-bake /api/v1/machines.json
	snap.jsonCache["/api/v1/machines.json"] = mustJSON(map[string]any{
		"schema":   2,
		"revision": ds.Revision,
		"machines": ds.Machines,
	})

	// 6. Pre-bake default summaries & history for every machine + metric
	metrics := []string{"steady", "first", "compile", "compile_us_per_kb", "inst", "e2e", "rss", "rss_delta"}
	for mid := range ds.Latest {
		for _, m := range metrics {
			key := fmt.Sprintf("/api/v1/summary/%s.json?metric=%s", mid, m)
			snap.jsonCache[key] = mustJSON(ds.ComputeSummary(mid, m, ""))
		}
		snap.jsonCache[fmt.Sprintf("/api/v1/history/%s.json", mid)] = mustJSON(buildHistory(ds, mid))
	}

	// 7. Pre-bake /llms.txt and /llms-full.txt
	snap.llmsTxt, snap.llmsFull = buildLLMsTxt(ds)

	// 8. Build deterministic observation ID index for /api/table <-> /api/observation?id=...
	s.buildObsIndex(snap)

	s.snap.Store(snap)
	return nil
}

// StartBackgroundRefresh periodically checks for new JSON data and re-bakes in background.
func (s *Server) StartBackgroundRefresh(stop <-chan struct{}) {
	interval := s.cfg.RefreshEvery
	if interval <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				_ = s.ReloadAndBake(s.cfg.SyncRepoURL != "")
			}
		}
	}()
}

// Handler returns the complete HTTP handler for the API, corpora, LLM docs, and static site.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		snap := s.snap.Load()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":       true,
			"ready":    true,
			"revision": snap.revision,
			"baked_at": snap.bakedAt.Format(time.RFC3339),
			"machines": len(snap.dataset.Latest),
		})
	})

	// Admin dashboard, GitHub OAuth, live analytics, and /api/event beacon
	s.registerDashboardRoutes(mux)

	// Original wasm.fyi SvelteKit UI compact API endpoints (/api/summary, /api/table, /api/aggregates, ...)
	s.registerCompatAPI(mux)

	// Live + baked v1 JSON API endpoints for LLMs, bots, CLI, and 3rd parties
	mux.HandleFunc("/api/v1/", s.handleAPI)

	// Machine-readable LLM summaries
	mux.HandleFunc("/llms.txt", func(w http.ResponseWriter, r *http.Request) {
		snap := s.snap.Load()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Wasmfyi-Cache", "baked")
		_, _ = w.Write(snap.llmsTxt)
	})
	mux.HandleFunc("/llms-full.txt", func(w http.ResponseWriter, r *http.Request) {
		snap := s.snap.Load()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Wasmfyi-Cache", "baked")
		_, _ = w.Write(snap.llmsFull)
	})

	// On-site pure Wasm 1.0 corpora (.wasm binaries, manifest, & sources)
	if s.cfg.CorporaDir != "" {
		fsHandler := http.StripPrefix("/corpora/", http.FileServer(http.Dir(s.cfg.CorporaDir)))
		mux.HandleFunc("/corpora/", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			if strings.HasSuffix(r.URL.Path, ".wasm") {
				w.Header().Set("Content-Type", "application/wasm")
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fsHandler.ServeHTTP(w, r)
		})
	}

	// Frontend static SPA / pre-rendered pages with fallback to 404.html / index.html
	mux.HandleFunc("/", s.handleFrontend)

	return s.withMiddleware(mux)
}

func (s *Server) handleAPI(w http.ResponseWriter, r *http.Request) {
	snap := s.snap.Load()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("ETag", `"`+snap.revision+`"`)

	p := r.URL.Path
	if p == "/api/v1/schedules.json" {
		sp := s.cfg.SchedulesPath
		if sp == "" {
			sp = filepath.Join(filepath.Dir(s.cfg.DataDir), "schedules.json")
		}
		cfg, err := schedule.Load(sp)
		if err != nil {
			http.Error(w, `{"error":"failed to load schedules"}`, http.StatusInternalServerError)
			return
		}
		now := time.Now()
		type schedItem struct {
			schedule.Schedule
			NextRun string `json:"next_run,omitempty"`
		}
		items := make([]schedItem, 0, len(cfg.Schedules))
		for _, sc := range cfg.Schedules {
			it := schedItem{Schedule: sc}
			if nxt := sc.NextRun(now); !nxt.IsZero() {
				it.NextRun = nxt.Format(time.RFC3339)
			}
			items = append(items, it)
		}
		w.Header().Set("X-Wasmfyi-Cache", "live")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"schema":     cfg.Schema,
			"updated_at": cfg.UpdatedAt,
			"schedules":  items,
		})
		return
	}
	if p == "/api/v1/refresh" && r.Method == http.MethodPost {
		go func() { _ = s.ReloadAndBake(s.cfg.SyncRepoURL != "") }()
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"ok":true,"status":"refresh_started"}`))
		return
	}

	// Fast-path: baked static JSON cache hit!
	if b, ok := snap.jsonCache[p]; ok {
		w.Header().Set("X-Wasmfyi-Cache", "baked")
		_, _ = w.Write(b)
		return
	}

	// /api/v1/summary/{machine}.json?metric=...&baseline=...
	if strings.HasPrefix(p, "/api/v1/summary/") && strings.HasSuffix(p, ".json") {
		mid := strings.TrimSuffix(strings.TrimPrefix(p, "/api/v1/summary/"), ".json")
		metric := r.URL.Query().Get("metric")
		if metric == "" {
			metric = "steady"
		}
		baseline := r.URL.Query().Get("baseline")
		if baseline == "" {
			cacheKey := fmt.Sprintf("/api/v1/summary/%s.json?metric=%s", mid, metric)
			if b, ok := snap.jsonCache[cacheKey]; ok {
				w.Header().Set("X-Wasmfyi-Cache", "baked")
				_, _ = w.Write(b)
				return
			}
		}
		w.Header().Set("X-Wasmfyi-Cache", "live")
		_, _ = w.Write(mustJSON(snap.dataset.ComputeSummary(mid, metric, baseline)))
		return
	}

	// /api/v1/results/{machine}/{engine}.json
	if strings.HasPrefix(p, "/api/v1/results/") && strings.HasSuffix(p, ".json") {
		rest := strings.TrimSuffix(strings.TrimPrefix(p, "/api/v1/results/"), ".json")
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) == 2 {
			if rep := snap.dataset.Latest[parts[0]][parts[1]]; rep != nil {
				w.Header().Set("X-Wasmfyi-Cache", "baked")
				_, _ = w.Write(mustJSON(rep))
				return
			}
		}
		http.Error(w, `{"error":"result not found"}`, http.StatusNotFound)
		return
	}

	// /api/v1/raw/{machine}/{engine}.json (downloadable raw per-launch samples!)
	if strings.HasPrefix(p, "/api/v1/raw/") && strings.HasSuffix(p, ".json") {
		rest := strings.TrimSuffix(strings.TrimPrefix(p, "/api/v1/raw/"), ".json")
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) == 2 {
			gzPath := filepath.Join(s.cfg.DataDir, "raw", filepath.Base(parts[0]), filepath.Base(parts[1])+".json.gz")
			if f, err := os.Open(gzPath); err == nil {
				defer f.Close()
				gz, err := gzip.NewReader(f)
				if err == nil {
					defer gz.Close()
					w.Header().Set("X-Wasmfyi-Cache", "raw")
					_, _ = io.Copy(w, gz)
					return
				}
			}
		}
		http.Error(w, `{"error":"raw samples not found"}`, http.StatusNotFound)
		return
	}

	// /api/v1/compare/{machine}.json?a=...&b=...&metric=...
	if strings.HasPrefix(p, "/api/v1/compare/") && strings.HasSuffix(p, ".json") {
		mid := strings.TrimSuffix(strings.TrimPrefix(p, "/api/v1/compare/"), ".json")
		engA := r.URL.Query().Get("a")
		engB := r.URL.Query().Get("b")
		metric := r.URL.Query().Get("metric")
		if metric == "" {
			metric = "steady"
		}
		sum := snap.dataset.ComputeSummary(mid, metric, engB)
		w.Header().Set("X-Wasmfyi-Cache", "live")
		_, _ = w.Write(mustJSON(map[string]any{
			"machine":  sum.Machine,
			"metric":   metric,
			"a":        engA,
			"b":        engB,
			"rankings": sum.Rankings,
			"cells":    sum.Workloads,
		}))
		return
	}

	http.Error(w, `{"error":"endpoint not found"}`, http.StatusNotFound)
}

func (s *Server) handleFrontend(w http.ResponseWriter, r *http.Request) {
	if s.cfg.FrontendDir == "" {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(s.snap.Load().jsonCache["/api/v1/index.json"])
		return
	}
	clean := filepath.Clean("/" + r.URL.Path)
	rel := strings.TrimPrefix(clean, "/")
	candidates := []string{
		filepath.Join(s.cfg.FrontendDir, rel),
		filepath.Join(s.cfg.FrontendDir, rel, "index.html"),
		filepath.Join(s.cfg.FrontendDir, rel+".html"),
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			http.ServeFile(w, r, c)
			return
		}
	}
	// SPA fallback for dynamic routes (/bench/..., /compare, etc.)
	for _, fb := range []string{"200.html", "404.html", "index.html"} {
		p := filepath.Join(s.cfg.FrontendDir, fb)
		if _, err := os.Stat(p); err == nil {
			http.ServeFile(w, r, p)
			return
		}
	}
	http.NotFound(w, r)
}

func (s *Server) buildFeaturesJSON(ds *data.Dataset) []byte {
	var catalog any
	if s.cfg.AdaptersDir != "" {
		if raw, err := os.ReadFile(filepath.Join(s.cfg.AdaptersDir, "features-catalog.json")); err == nil {
			_ = json.Unmarshal(raw, &catalog)
		}
	}
	type engineFeats struct {
		ID         string         `json:"id"`
		Name       string         `json:"name"`
		Language   string         `json:"language"`
		Repository string         `json:"repository"`
		Color      string         `json:"color"`
		Features   any            `json:"features"`
		Notes      []string       `json:"notes,omitempty"`
	}
	list := make([]engineFeats, 0, len(ds.Adapters))
	for _, a := range ds.Adapters {
		list = append(list, engineFeats{
			ID: a.ID, Name: a.Name, Language: a.Language,
			Repository: a.Repository, Color: a.Color,
			Features: a.Features, Notes: a.Notes,
		})
	}
	return mustJSON(map[string]any{
		"schema":   2,
		"revision": ds.Revision,
		"catalog":  catalog,
		"engines":  list,
	})
}

func buildIndex(ds *data.Dataset) map[string]any {
	type machEntry struct {
		ID      string   `json:"id"`
		Label   string   `json:"label"`
		OS      string   `json:"os"`
		Arch    string   `json:"arch"`
		CPU     string   `json:"cpu"`
		Engines []string `json:"engines"`
	}
	mids := make([]string, 0, len(ds.Latest))
	for id := range ds.Latest {
		mids = append(mids, id)
	}
	sort.Strings(mids)
	machines := make([]machEntry, 0, len(mids))
	for _, mid := range mids {
		engs := make([]string, 0, len(ds.Latest[mid]))
		for eid := range ds.Latest[mid] {
			engs = append(engs, eid)
		}
		sort.Strings(engs)
		mi := ds.Machines[mid]
		machines = append(machines, machEntry{
			ID: mid, Label: mi.Label, OS: mi.OS, Arch: mi.Arch, CPU: mi.CPU, Engines: engs,
		})
	}
	corporaCount := 0
	if ds.Corpus != nil {
		corporaCount = ds.Corpus.Count
	}
	return map[string]any{
		"schema":        2,
		"revision":      ds.Revision,
		"loaded_at":     ds.LoadedAt,
		"adapters":      len(ds.Adapters),
		"corpora_count": corporaCount,
		"machines":      machines,
		"endpoints": map[string]string{
			"engines":  "/api/v1/engines.json",
			"features": "/api/v1/features.json",
			"corpora":  "/api/v1/corpora.json",
			"machines": "/api/v1/machines.json",
			"summary":  "/api/v1/summary/{machine}.json?metric=steady&baseline=",
			"results":  "/api/v1/results/{machine}/{engine}.json",
			"raw":      "/api/v1/raw/{machine}/{engine}.json",
			"history":  "/api/v1/history/{machine}.json",
			"llms":     "/llms.txt",
		},
	}
}

func buildHistory(ds *data.Dataset, machineID string) map[string]any {
	byDate := ds.History[machineID]
	dates := make([]string, 0, len(byDate))
	for d := range byDate {
		dates = append(dates, d)
	}
	sort.Strings(dates)

	type point struct {
		Date    string             `json:"date"`
		Engines map[string]float64 `json:"engines"`
		Compile map[string]float64 `json:"compile"`
		RSS     map[string]int64   `json:"rss"`
	}
	points := make([]point, 0, len(dates))
	for _, d := range dates {
		p := point{Date: d, Engines: map[string]float64{}, Compile: map[string]float64{}, RSS: map[string]int64{}}
		for eid, rep := range byDate[d] {
			var steadyVals, compVals []float64
			var rssSum int64
			var rssN int64
			for _, r := range rep.Results {
				if r.Status != "ok" || !r.ChecksumOK {
					continue
				}
				if r.Steady != nil && r.Steady.Median > 0 {
					steadyVals = append(steadyVals, r.Steady.Median)
				}
				if r.Compile != nil && r.Compile.Median > 0 {
					compVals = append(compVals, r.Compile.Median)
				}
				if r.PeakRSS > 0 {
					rssSum += r.PeakRSS
					rssN++
				}
			}
			if len(steadyVals) > 0 {
				gm, _ := geomeanRaw(steadyVals)
				p.Engines[eid] = gm
			}
			if len(compVals) > 0 {
				gm, _ := geomeanRaw(compVals)
				p.Compile[eid] = gm
			}
			if rssN > 0 {
				p.RSS[eid] = rssSum / rssN
			}
		}
		points = append(points, p)
	}
	return map[string]any{
		"machine": ds.Machines[machineID],
		"points":  points,
	}
}

func geomeanRaw(xs []float64) (float64, bool) {
	if len(xs) == 0 {
		return 0, false
	}
	sum := 0.0
	for _, x := range xs {
		if x <= 0 {
			return 0, false
		}
		sum += mathLog(x)
	}
	return mathRound2(mathExp(sum / float64(len(xs)))), true
}

func mathLog(x float64) float64   { return float64(mathLog64(x)) }
func mathExp(x float64) float64   { return float64(mathExp64(x)) }
func mathRound2(x float64) float64 { return float64(int64(x*100+0.5)) / 100 }

func buildLLMsTxt(ds *data.Dataset) (short, full []byte) {
	var b strings.Builder
	b.WriteString("# wasm.fyi — WebAssembly Runtime Benchmarks & Feature Support\n\n")
	b.WriteString("Open, source-built, reproducible WebAssembly runtime benchmarks, 1-year historical tracking, and specification feature support (Wasm 1.0 / 2.0 / 3.0) across bare-metal ARM64 and x86-64 hosts.\n\n")

	b.WriteString("## Authorship & Conflict-of-Interest Disclosure\n\n")
	b.WriteString("- `wasm.fyi` is created and maintained by Jairus Tanaka (`JairusSW`), who is also the author of Wago (`https://wago.sh`, `https://github.com/wago-org/wago`).\n")
	b.WriteString("- `wasm.fyi` is NOT presented as an anonymous third-party benchmark. Trust is established through open-source adapters, public raw per-launch data, deterministic oracle verification, and active anti-overfitting checks.\n\n")

	b.WriteString("## How Benchmark Bias Is Mitigated\n\n")
	b.WriteString("- **Bytecode Diversification (`ocorp`)**: All runtimes are cross-checked with `ocorp` (`https://github.com/wasm-fyi/ocorp`), a seeded, semantics-preserving, performance-neutral WebAssembly bytecode diversifier that shuffles module layout, local indices, control-flow shapes, instruction schedules, data segments, and LEB128 encodings to defeat corpus-specific peephole/template pattern matching.\n")
	b.WriteString("- **Blind Holdout Corpus (`scorp`)**: Results are validated against `scorp` (secret-corpus), a private blind-holdout set of unseen WebAssembly workloads to ensure performance improvements generalize beyond the public corpus.\n")
	b.WriteString("- **Single Production-Safe Track**: Every runtime runs with full WebAssembly sandboxing (memory bounds checks / guard pages, stack overflow guards), strict IEEE-754 floating-point (`-fno-fast-math -ffp-contract=off`), single-threaded compilation, and fresh-process launches. Unsafe flags and fast-math are disallowed.\n")
	b.WriteString("- **Source-Built MVP Corpora & Exact Oracles**: Every public `.wasm` passes `wasm-tools validate --features=mvp` and bit-for-bit native C reference oracle checks on every launch. Failures and unsupported workloads are recorded explicitly.\n")
	b.WriteString("- **Open Adapters & Public Raw Data**: All adapters live under `https://github.com/wasm-fyi/wasm.fyi/tree/main/adapters` (maintainers of any runtime are welcome to submit PRs), and all raw per-launch timing samples are published at `https://github.com/wasm-fyi/data`.\n")
	b.WriteString("- **Full Governance & Methodology**: `https://github.com/wasm-fyi/wasm.fyi/blob/main/GOVERNANCE.md`\n\n")

	b.WriteString("## Hardware Profiles & Methodology\n\n")
	b.WriteString("- Hosts: `darwin-arm64` (Apple M4 Max), `linux-amd64` (AMD Ryzen 7 7800X3D), `linux-amd64-5950x` (AMD Ryzen 9 5950X).\n")
	b.WriteString("- Corpus: 163 pure Wasm 1.0 (MVP) workloads across 33 categories (`kernels/`, `polybench/`, `classic/`, `realworld/`, `micro/`, `calls/`).\n")
	b.WriteString("- Aggregation: Geometric mean default (with arithmetic mean toggle), 100%-passing shared workload cohort by default, Barrett warmup detection, Tukey IQR outlier filtering, and hierarchical bootstrap 95% confidence intervals.\n\n")

	b.WriteString("## Machine-Readable JSON API (CORS enabled)\n\n")
	b.WriteString("- Index: /api/v1/index.json\n")
	b.WriteString("- Engines & Adapters: /api/v1/engines.json\n")
	b.WriteString("- Feature Support Matrix (Wasm 1.0/2.0/3.0 + exact flags): /api/v1/features.json\n")
	b.WriteString("- Wasm 1.0 Corpora Manifest: /api/v1/corpora.json (binaries at /corpora/wasm/...)\n")
	b.WriteString("- Machine Summaries (geomean ratios, 95% CIs, rank intervals, win/loss/tie): /api/v1/summary/{machine}.json\n")
	b.WriteString("- Historical Snapshots: /api/v1/history/{machine}.json\n")
	b.WriteString("- Raw Per-Launch Samples: /api/v1/raw/{machine}/{engine}.json\n")
	b.WriteString("- Full Snapshot Table (Markdown): /llms-full.txt\n\n")

	var fullBuf strings.Builder
	fullBuf.WriteString(b.String())

	mids := make([]string, 0, len(ds.Latest))
	for id := range ds.Latest {
		mids = append(mids, id)
	}
	sort.Strings(mids)
	for _, mid := range mids {
		sum := ds.ComputeSummary(mid, "steady", "")
		fmt.Fprintf(&fullBuf, "## Machine: %s (%s)\n\n", sum.Machine.Label, mid)
		fmt.Fprintf(&fullBuf, "Baseline: `%s` · Metric: steady execution (category-weighted geometric mean of ratios, lower is faster)\n\n", sum.Baseline)
		fullBuf.WriteString("| Rank | Engine | Backend | Version | Cat-Weighted Ratio (95% CI) | W / L / T | Peak RSS |\n")
		fullBuf.WriteString("| --- | --- | --- | --- | --- | --- | --- |\n")
		for _, r := range sum.Rankings {
			rankStr := fmt.Sprintf("#%d", r.Rank)
			if r.RankLow != r.RankHigh {
				rankStr = fmt.Sprintf("rank %d–%d", r.RankLow, r.RankHigh)
			}
			fmt.Fprintf(&fullBuf, "| %s | %s | %s | %s | %.3fx [%.3f, %.3f] | %d/%d/%d | %.1f MiB |\n",
				rankStr, r.Engine.Name, r.Engine.Backend, r.Engine.Version,
				r.CatWeightedRatio, r.CatWeightedCI95[0], r.CatWeightedCI95[1],
				r.Wins, r.Losses, r.Ties, float64(r.AvgPeakRSSBytes)/(1024*1024))
		}
		fullBuf.WriteString("\n")
	}
	return []byte(b.String()), []byte(fullBuf.String())
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return append(b, '\n')
}

type gzipResponseWriter struct {
	io.Writer
	http.ResponseWriter
}

func (g gzipResponseWriter) Write(b []byte) (int, error) { return g.Writer.Write(b) }

func (s *Server) withMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		start := time.Now()
		var bodyCounter *countingReadCloser
		if r.Body != nil && r.Body != http.NoBody {
			bodyCounter = &countingReadCloser{rc: r.Body}
			r.Body = bodyCounter
		}
		obs := &observedResponseWriter{ResponseWriter: w, code: http.StatusOK}
		defer func() {
			var up int64
			if bodyCounter != nil {
				up = bodyCounter.read
			}
			s.recordRequestTelemetry(r, obs.code, obs.written, up, time.Since(start))
		}()

		p := r.URL.Path
		skipGzip := strings.HasPrefix(p, "/api/admin/") ||
			strings.HasPrefix(p, "/auth/") ||
			strings.HasSuffix(p, ".png") ||
			strings.HasSuffix(p, ".wasm") ||
			strings.Contains(r.Header.Get("Accept"), "text/event-stream")

		if !skipGzip && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			var buf bytes.Buffer
			gz := gzip.NewWriter(&buf)
			rec := &bufferedWriter{header: obs.Header(), code: http.StatusOK}
			next.ServeHTTP(rec, r)
			if rec.buf.Len() > 512 {
				_, _ = gz.Write(rec.buf.Bytes())
				_ = gz.Close()
				obs.Header().Set("Content-Encoding", "gzip")
				obs.Header().Del("Content-Length")
				obs.WriteHeader(rec.code)
				_, _ = obs.Write(buf.Bytes())
				return
			}
			obs.WriteHeader(rec.code)
			_, _ = obs.Write(rec.buf.Bytes())
			return
		}
		next.ServeHTTP(obs, r)
	})
}

type bufferedWriter struct {
	header http.Header
	code   int
	buf    bytes.Buffer
}

func (b *bufferedWriter) Header() http.Header         { return b.header }
func (b *bufferedWriter) WriteHeader(code int)        { b.code = code }
func (b *bufferedWriter) Write(p []byte) (int, error) { return b.buf.Write(p) }
