// Package server provides the live Go API, real-time static baking cache,
// on-site .wasm corpus hosting, and LLM/bot-friendly endpoints for wasm.fyi.
package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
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

	"github.com/wasm-fyi/wasm.fyi/cli/internal/corpus"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/data"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/schedule"
)

// Config configures the live API + baked static cache server.
type Config struct {
	ListenAddr     string
	TrustedProxies string
	DataDir        string
	AnalyticsDir   string
	CIResultsDir   string
	CITrustedRoot  string
	AdaptersDir    string
	CorporaDir     string
	MachinesDir    string
	FrontendDir    string
	SchedulesPath  string
	SyncRepoURL    string
	RefreshEvery   time.Duration
}

// bakedSnapshot is an immutable precomputed cache for one data revision.
type bakedSnapshot struct {
	revision   string
	dataset    *data.Dataset
	jsonCache  map[string][]byte // route path -> pre-encoded JSON bytes
	llmsTxt    []byte
	llmsFull   []byte
	llmsPages  map[string][]byte
	openAPI    []byte
	sitemapXML []byte
	obsByID    map[int]obsRef
	obsIDFor   map[obsKey]int
	bakedAt    time.Time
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
	ci        *ciResults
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
	if cfg.CIResultsDir != "" {
		if s.dash == nil {
			return nil, errors.New("CI submissions require the admin dashboard")
		}
		ci, err := newCIResults(cfg.CIResultsDir, cfg.CITrustedRoot)
		if err != nil {
			_ = s.Close()
			return nil, err
		}
		s.ci = ci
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
	machinesDir := s.cfg.MachinesDir
	if machinesDir != "" {
		if st, err := os.Stat(machinesDir); err != nil || !st.IsDir() {
			machinesDir = ""
		}
	}
	if machinesDir == "" {
		var cands []string
		if s.cfg.AdaptersDir != "" {
			cands = append(cands,
				filepath.Join(filepath.Dir(s.cfg.AdaptersDir), "machines"),
				filepath.Join(s.cfg.AdaptersDir, "_machines"),
			)
		}
		if s.cfg.CorporaDir != "" {
			cands = append(cands,
				filepath.Join(filepath.Dir(s.cfg.CorporaDir), "machines"),
				filepath.Join(s.cfg.CorporaDir, "_machines"),
			)
		}
		for _, cand := range cands {
			if st, err := os.Stat(cand); err == nil && st.IsDir() {
				machinesDir = cand
				break
			}
		}
	}
	if machinesDir != "" {
		if err := ds.LoadMachineSpecs(machinesDir); err != nil {
			log.Printf("load machine specs from %s: %v", machinesDir, err)
		}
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
	// 3. Pre-bake /api/v1/features.json (self-declared features from engines/*/features.json + measured test suite)
	snap.jsonCache["/api/v1/features.json"] = s.buildFeaturesJSON(ds)
	// 4. Pre-bake /api/v1/corpora.json
	if ds.Corpus != nil {
		snap.jsonCache["/api/v1/corpora.json"] = mustJSON(ds.Corpus)
	}
	// 5. Pre-bake /api/v1/machines.json (full machine declarations from machines/<tier>/*.json)
	orderedSpecs := make([]any, 0, len(ds.MachineOrder))
	for _, mid := range ds.MachineOrder {
		if spec, ok := ds.MachineSpecs[mid]; ok {
			orderedSpecs = append(orderedSpecs, spec)
		} else if mi, ok := ds.Machines[mid]; ok {
			orderedSpecs = append(orderedSpecs, mi)
		}
	}
	snap.jsonCache["/api/v1/machines.json"] = mustJSON(map[string]any{
		"schema":       2,
		"revision":     ds.Revision,
		"machines":     ds.Machines,
		"declarations": orderedSpecs,
	})

	// 6. Pre-bake default summaries & history for every machine + metric
	metrics := []string{"steady", "first", "compile", "compile_us_per_kb", "inst", "e2e", "rss", "rss_delta"}
	precomputed := map[string]map[string]*data.MachineSummary{}
	for mid := range ds.Latest {
		precomputed[mid] = map[string]*data.MachineSummary{}
		for _, m := range metrics {
			sum := ds.ComputeSummary(mid, m, "")
			precomputed[mid][m] = sum
			key := fmt.Sprintf("/api/v1/summary/%s.json?metric=%s", mid, m)
			snap.jsonCache[key] = mustJSON(sum)
		}
		snap.jsonCache[fmt.Sprintf("/api/v1/history/%s.json", mid)] = mustJSON(buildHistory(ds, mid))
	}

	// 7. Pre-bake /llms.txt, /llms-full.txt, modular /llms/* docs, /openapi.json, and /sitemap.xml
	snap.llmsTxt, snap.llmsFull = buildLLMsTxt(ds, precomputed)
	snap.llmsPages = buildModularLLMs(ds, precomputed)
	snap.openAPI = buildOpenAPISpec(ds)
	snap.sitemapXML = buildSitemapXML(ds, s.cfg.AdaptersDir)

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
	mux.HandleFunc(ciPath, s.handleCIResults)
	mux.HandleFunc(ciPath+"/", s.handleCIResults)

	// Machine-readable LLM summaries, OpenAPI spec, and dynamic sitemap
	mux.HandleFunc("/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		snap := s.snap.Load()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("ETag", `"`+snap.revision+`"`)
		w.Header().Set("X-Wasmfyi-Cache", "baked")
		_, _ = w.Write(snap.openAPI)
	})
	mux.HandleFunc("/sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		snap := s.snap.Load()
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Header().Set("ETag", `"`+snap.revision+`"`)
		w.Header().Set("X-Wasmfyi-Cache", "baked")
		_, _ = w.Write(snap.sitemapXML)
	})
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
	mux.HandleFunc("/llms/", func(w http.ResponseWriter, r *http.Request) {
		snap := s.snap.Load()
		if b, ok := snap.llmsPages[r.URL.Path]; ok {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("X-Wasmfyi-Cache", "baked")
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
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

	// GET /api/v1/compare?machine=...&engines=...&metric=...&corpora=...&aggregation=...&coverage=...
	if p == "/api/v1/compare" || p == "/api/v1/compare.json" {
		s.handleV1Compare(w, r, snap)
		return
	}

	// /api/v1/history/{machine}.json (accepts canonical slug or internal machine ID)
	if strings.HasPrefix(p, "/api/v1/history/") && strings.HasSuffix(p, ".json") {
		rawMid := strings.TrimSuffix(strings.TrimPrefix(p, "/api/v1/history/"), ".json")
		mid := resolveV1Machine(snap.dataset, rawMid)
		if mid == "" {
			http.Error(w, `{"error":"machine not found"}`, http.StatusNotFound)
			return
		}
		cacheKey := fmt.Sprintf("/api/v1/history/%s.json", mid)
		if b, ok := snap.jsonCache[cacheKey]; ok {
			w.Header().Set("X-Wasmfyi-Cache", "baked")
			_, _ = w.Write(b)
			return
		}
		w.Header().Set("X-Wasmfyi-Cache", "live")
		_, _ = w.Write(mustJSON(buildHistory(snap.dataset, mid)))
		return
	}

	// /api/v1/summary/{machine}.json?metric=...&baseline=... (accepts slug or machine ID)
	if strings.HasPrefix(p, "/api/v1/summary/") && strings.HasSuffix(p, ".json") {
		rawMid := strings.TrimSuffix(strings.TrimPrefix(p, "/api/v1/summary/"), ".json")
		mid := resolveV1Machine(snap.dataset, rawMid)
		if mid == "" {
			http.Error(w, `{"error":"machine not found"}`, http.StatusNotFound)
			return
		}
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

	// /api/v1/results/{revision}/{machine}/{engine}.json (citable provenance)
	// /api/v1/results/{machine}/{engine}.json (compact report; accepts slug or machine ID)
	if strings.HasPrefix(p, "/api/v1/results/") && strings.HasSuffix(p, ".json") {
		rest := strings.TrimSuffix(strings.TrimPrefix(p, "/api/v1/results/"), ".json")
		parts := strings.Split(rest, "/")
		if len(parts) == 3 {
			s.handleV1Provenance(w, snap, parts[0], parts[1], parts[2])
			return
		}
		if len(parts) == 2 {
			mid := resolveV1Machine(snap.dataset, parts[0])
			if mid != "" {
				if rep := snap.dataset.Latest[mid][parts[1]]; rep != nil {
					w.Header().Set("X-Wasmfyi-Cache", "baked")
					_, _ = w.Write(mustJSON(rep))
					return
				}
			}
		}
		http.Error(w, `{"error":"result not found"}`, http.StatusNotFound)
		return
	}

	// /api/v1/raw/{machine}/{engine}.json (downloadable raw per-launch samples; accepts slug or ID)
	if strings.HasPrefix(p, "/api/v1/raw/") && strings.HasSuffix(p, ".json") {
		rest := strings.TrimSuffix(strings.TrimPrefix(p, "/api/v1/raw/"), ".json")
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) == 2 {
			mid := resolveV1Machine(snap.dataset, parts[0])
			if mid == "" {
				mid = parts[0]
			}
			gzPath := filepath.Join(s.cfg.DataDir, "raw", filepath.Base(mid), filepath.Base(parts[1])+".json.gz")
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

	// /api/v1/compare/{machine}.json?a=...&b=...&metric=... (accepts slug or machine ID)
	if strings.HasPrefix(p, "/api/v1/compare/") && strings.HasSuffix(p, ".json") {
		rawMid := strings.TrimSuffix(strings.TrimPrefix(p, "/api/v1/compare/"), ".json")
		mid := resolveV1Machine(snap.dataset, rawMid)
		if mid == "" {
			http.Error(w, `{"error":"machine not found"}`, http.StatusNotFound)
			return
		}
		engA := r.URL.Query().Get("a")
		engB := r.URL.Query().Get("b")
		metric := r.URL.Query().Get("metric")
		if metric == "" {
			metric = "steady"
		}
		sum := snap.dataset.ComputeSummary(mid, metric, engB)
		w.Header().Set("X-Wasmfyi-Cache", "live")
		_, _ = w.Write(mustJSON(map[string]any{
			"revision":     snap.dataset.Revision,
			"machine_id":   mid,
			"machine_slug": machineSlugFor(snap.dataset, mid),
			"machine":      sum.Machine,
			"metric":       metric,
			"a":            engA,
			"b":            engB,
			"rankings":     sum.Rankings,
			"cells":        sum.Workloads,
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
	// SvelteKit dynamic routes (e.g. /bench/<id>, /runs/<id>) fetch /<route>/__data.json
	// because +layout.server.ts exists. Serve a valid empty SvelteKit data envelope instead
	// of falling back to HTML (which would cause JSON.parse -> Error 500 on client hydration).
	if strings.HasSuffix(clean, "/__data.json") {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write([]byte(`{"type":"data","nodes":[{"type":"data","data":[{"pageSeed":1},null],"uses":{"route":1}},null]}`))
		return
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
	var catPaths []string
	if s.cfg.AdaptersDir != "" {
		catPaths = append(catPaths,
			filepath.Join(s.cfg.AdaptersDir, "features-catalog.json"),
			filepath.Join(filepath.Dir(s.cfg.AdaptersDir), "engines", "features-catalog.json"),
			filepath.Join(filepath.Dir(s.cfg.AdaptersDir), "adapters", "features-catalog.json"),
		)
	}
	for _, cp := range catPaths {
		if raw, err := os.ReadFile(cp); err == nil {
			_ = json.Unmarshal(raw, &catalog)
			break
		}
	}
	type engineFeats struct {
		ID                 string   `json:"id"`
		Name               string   `json:"name"`
		WebAssemblyOrgName string   `json:"webassembly_org_name,omitempty"`
		Language           string   `json:"language"`
		Repository         string   `json:"repository"`
		Color              string   `json:"color"`
		Features           any      `json:"features"`
		Notes              []string `json:"notes,omitempty"`
	}
	list := make([]engineFeats, 0, len(ds.Adapters))
	for _, a := range ds.Adapters {
		list = append(list, engineFeats{
			ID: a.ID, Name: a.Name, WebAssemblyOrgName: a.WebAssemblyOrgName,
			Language: a.Language, Repository: a.Repository, Color: a.Color,
			Features: a.Features, Notes: a.Notes,
		})
	}
	return mustJSON(map[string]any{
		"schema":   3,
		"revision": ds.Revision,
		"catalog":  catalog,
		"tests":    ds.FeatureCorpus,
		"engines":  list,
		"measured": ds.FeatureReports,
	})
}

func buildIndex(ds *data.Dataset) map[string]any {
	type machEntry struct {
		ID      string   `json:"id"`
		Slug    string   `json:"slug,omitempty"`
		Tier    string   `json:"tier,omitempty"`
		Name    string   `json:"name,omitempty"`
		Label   string   `json:"label"`
		Owner   string   `json:"owner,omitempty"`
		Status  string   `json:"status,omitempty"`
		Default bool     `json:"default,omitempty"`
		OS      string   `json:"os"`
		Arch    string   `json:"arch"`
		CPU     string   `json:"cpu"`
		Engines []string `json:"engines"`
	}
	mids := ds.OrderedMachines()
	machines := make([]machEntry, 0, len(mids))
	for _, mid := range mids {
		engs := make([]string, 0, len(ds.Latest[mid]))
		for eid := range ds.Latest[mid] {
			engs = append(engs, eid)
		}
		sort.Strings(engs)
		mi := ds.Machines[mid]
		spec := ds.MachineSpecs[mid]
		machines = append(machines, machEntry{
			ID:      mid,
			Slug:    spec.Slug,
			Tier:    spec.Tier,
			Name:    spec.Name,
			Label:   mi.Label,
			Owner:   spec.Owner.GitHub,
			Status:  spec.Status,
			Default: spec.Default,
			OS:      mi.OS,
			Arch:    mi.Arch,
			CPU:     mi.CPU,
			Engines: engs,
		})
	}
	corporaCount := 0
	if ds.Corpus != nil {
		for _, w := range ds.Corpus.Workloads {
			if !strings.HasPrefix(w.ID, "calls/") {
				corporaCount++
			}
		}
	}
	privateCount := 0
	for _, byEng := range ds.Latest {
		for _, rep := range byEng {
			if rep != nil && rep.Scorp != nil && rep.Scorp.CorpusCount > privateCount {
				privateCount = rep.Scorp.CorpusCount
			}
		}
	}
	return map[string]any{
		"schema":                2,
		"revision":              ds.Revision,
		"loaded_at":             ds.LoadedAt,
		"adapters":              len(ds.Adapters),
		"corpora_count":         corporaCount,
		"private_corpora_count": privateCount,
		"total_workloads":       corporaCount + privateCount,
		"machines":              machines,
		"endpoints": map[string]string{
			"engines":        "/api/v1/engines.json",
			"features":       "/api/v1/features.json",
			"corpora":        "/api/v1/corpora.json",
			"machines":       "/api/v1/machines.json",
			"summary":        "/api/v1/summary/{machine}.json?metric=steady&baseline=",
			"compare":        "/api/v1/compare?machine={machine}&metric=steady&corpora=all",
			"results":        "/api/v1/results/{machine}/{engine}.json",
			"results_pinned": "/api/v1/results/{revision}/{machine}/{engine}.json",
			"raw":            "/api/v1/raw/{machine}/{engine}.json",
			"history":        "/api/v1/history/{machine}.json",
			"openapi":        "/openapi.json",
			"sitemap":        "/sitemap.xml",
			"llms":           "/llms.txt",
			"llms_full":      "/llms-full.txt",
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
			for wid, r := range rep.Results {
				if strings.HasPrefix(wid, "calls/") {
					continue
				}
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

func mathLog(x float64) float64    { return float64(mathLog64(x)) }
func mathExp(x float64) float64    { return float64(mathExp64(x)) }
func mathRound2(x float64) float64 { return float64(int64(x*100+0.5)) / 100 }

func buildLLMsTxt(ds *data.Dataset, precomputed map[string]map[string]*data.MachineSummary) (short, full []byte) {
	getSummary := func(mid, metric string) *data.MachineSummary {
		if precomputed != nil {
			if byM, ok := precomputed[mid]; ok {
				if sum, ok := byM[metric]; ok && sum != nil {
					return sum
				}
			}
		}
		return ds.ComputeSummary(mid, metric, "")
	}
	var b strings.Builder
	b.WriteString("# wasm.fyi\n\n")
	b.WriteString("> Open-source, community-run WebAssembly runtime benchmarks, specification feature tracking (Wasm 2.0 / 3.0 & proposals), and tooling for Wasm enthusiasts.\n\n")
	b.WriteString("Hey there!\n\n")
	b.WriteString("`wasm.fyi` is an open-source, community-run collection of resources for WebAssembly enthusiasts. Right now we focus on runtime benchmarks and feature support, and we aim to broaden what lives here over time (hence the general `.fyi` domain).\n\n")

	b.WriteString("## Board & Governance\n\n")
	b.WriteString("We have a small board right now consisting of:\n")
	b.WriteString("- [@Robbepop](https://github.com/Robbepop) — author of the [wasmi](https://github.com/wasmi-labs/wasmi) interpreter\n")
	b.WriteString("- [@Spotandjake](https://github.com/Spotandjake) — maintainer of the [Grain](https://grain-lang.org/) language\n")
	b.WriteString("- [@JairusSW](https://github.com/JairusSW) — author of the [wago](https://github.com/wago-org/wago) runtime (and creator of `wasm.fyi`)\n\n")
	b.WriteString("Everyone on the board can modify, create, and view corpora and the codebase as long as there is another approving review on the PR. This does mean board members *can* see the private corpus, so we only invite reputable developers with a track record of integrity.\n\n")
	b.WriteString("It's not a perfect system, but it is the best we can build: human nature pulls everyone to defend their own hill, so we counter that with shared governance, transparency, open raw data, and automated anti-gaming checks. We plan to broaden the board across JIT authors, interpreter authors, language compiler authors, and general users once `wasm.fyi` is in a shape we're happy with.\n\n")
	b.WriteString("Full governance policy: https://github.com/wasm-fyi/wasm.fyi/blob/main/GOVERNANCE.md\n\n")

	corpusCount := 152
	if ds.Corpus != nil && len(ds.Corpus.Workloads) > 0 {
		corpusCount = len(ds.Corpus.Workloads)
	}
	b.WriteString("## Corpora (Public & Private)\n\n")
	b.WriteString("We split our pure WebAssembly 1.0 (MVP) corpora into two sets so anyone can reproduce results while still catching benchmark gaming:\n")
	fmt.Fprintf(&b, "- **%d public corpora** (150 standalone real-library projects across C, C++, Rust, Zig, AssemblyScript, MoonBit, and TinyGo + 2 host-call boundary microbenchmarks), accessible via [API](https://wasm.fyi/api/v1/corpora.json) and [GitHub](https://github.com/wasm-fyi/wasm.fyi/tree/main/corpora).\n", corpusCount)
	b.WriteString("- **150 private holdout corpora (`scorp`)**, accessible only to `wasm-fyi` organization members and never published individually.\n\n")

	b.WriteString("## Confidence Score & Anti-Gaming\n\n")
	b.WriteString("Every engine is assigned a **confidence score** (0–100) and tier (`high`, `moderate`, or `investigate`) measuring how faithfully its performance and correctness on the public corpora generalize to the private blind-holdout corpora (`scorp`) over time. It combines peer-normalized holdout scaling, public-vs-holdout coverage asymmetry, release-over-release self-drift, and measurement precision (see https://github.com/wasm-fyi/wasm.fyi/blob/main/CONFIDENCE.md). Individual `scorp` workloads remain private.\n\n")
	b.WriteString("### Bytecode Diversification (`ocorp`)\n\n")
	b.WriteString("Every new run also passes the `.wasm` corpora through [ocorp](https://github.com/wasm-fyi/ocorp) — a seeded, semantics-preserving, performance-neutral WebAssembly 1.0 / 2.0 / 3.0 bytecode diversifier. In our testing it commonly achieves `< 5%` structural similarity while changing execution time by `< ±1.5%`. This defeats pattern-matched fast paths tuned to specific bytecode sequences rather than real-world performance.\n\n")

	b.WriteString("## Machines\n\n")
	b.WriteString("Anyone can run the benchmarks locally with the `wasmfyi` CLI (`wasmfyi run -e <engine> -c <corpora>`). Official runs currently execute on [Jairus Tanaka](https://github.com/JairusSW)'s hardware while we work on community submissions and additional donated hardware.\n\n")
	b.WriteString("| Machine | ID | Slug (`?m=`) | OS / Arch | Specs | Status | Owner |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- |\n")
	if len(ds.MachineOrder) > 0 {
		for _, mid := range ds.MachineOrder {
			if spec, ok := ds.MachineSpecs[mid]; ok {
				name := spec.Name
				if spec.Default {
					name += " *(default)*"
				}
				var specParts []string
				if spec.Hardware.CoresPerformance > 0 && spec.Hardware.CoresEfficiency > 0 {
					specParts = append(specParts, fmt.Sprintf("%d cores (%dP+%dE)", spec.Hardware.CoresTotal, spec.Hardware.CoresPerformance, spec.Hardware.CoresEfficiency))
				} else if spec.Hardware.CoresTotal > 0 {
					specParts = append(specParts, fmt.Sprintf("%d cores", spec.Hardware.CoresTotal))
				}
				if spec.Hardware.MemoryBytes > 0 {
					mem := fmt.Sprintf("%d GiB", spec.Hardware.MemoryBytes/(1024*1024*1024))
					if spec.Hardware.MemoryType != "" {
						mem += " " + spec.Hardware.MemoryType
					}
					specParts = append(specParts, mem)
				}
				if spec.Hardware.Cache.L3Bytes > 0 {
					specParts = append(specParts, fmt.Sprintf("%d MiB L3", spec.Hardware.Cache.L3Bytes/(1024*1024)))
				}
				if spec.BenchmarkPolicy.PinnedCPU != "" && !strings.HasPrefix(spec.BenchmarkPolicy.PinnedCPU, "macos-") {
					specParts = append(specParts, "pinned `"+spec.BenchmarkPolicy.PinnedCPU+"`")
				}
				owner := "—"
				if spec.Owner.GitHub != "" {
					owner = fmt.Sprintf("[@%s](https://github.com/%s)", spec.Owner.GitHub, spec.Owner.GitHub)
				}
				fmt.Fprintf(&b, "| %s | `%s` | `%s` | `%s/%s` | %s | `%s` | %s |\n",
					name, spec.ID, spec.Slug, spec.OS, spec.Arch, strings.Join(specParts, ", "), spec.Status, owner)
			} else if mi, ok := ds.Machines[mid]; ok {
				fmt.Fprintf(&b, "| %s | `%s` | `%s` | `%s/%s` | %d cores | `active` | — |\n",
					mi.CPU, mid, mid, mi.OS, mi.Arch, mi.Cores)
			}
		}
	} else {
		for _, mid := range ds.OrderedMachines() {
			mi := ds.Machines[mid]
			fmt.Fprintf(&b, "| %s | `%s` | `%s` | `%s/%s` | %d cores | `active` | — |\n",
				mi.CPU, mid, mid, mi.OS, mi.Arch, mi.Cores)
		}
	}
	b.WriteString("\nView the full machine catalog [via the API](https://wasm.fyi/api/v1/machines.json) or [on GitHub](https://github.com/wasm-fyi/wasm.fyi/tree/main/machines).\n\n")

	b.WriteString("## Install and use the CLI\n\n")
	b.WriteString("- macOS and Linux use `curl -fsSL https://wasm.fyi/install.sh | sh`.\n")
	b.WriteString("- Windows PowerShell uses `irm https://wasm.fyi/install.ps1 | iex`.\n")
	b.WriteString("- Go 1.26 or later can build the CLI with `go install github.com/wasm-fyi/wasm.fyi/cli/cmd/wasmfyi@latest`.\n")
	b.WriteString("- From a wasm.fyi checkout, list workloads with `wasmfyi test --list -c text` and check outputs with `wasmfyi test -e v8,wazero -c text`. Build the selected adapters first.\n\n")

	b.WriteString("## Machine-Readable API (CORS enabled)\n\n")
	b.WriteString("- OpenAPI 3.1 Specification: /openapi.json\n")
	b.WriteString("- Index: /api/v1/index.json\n")
	b.WriteString("- Engines & Adapters: /api/v1/engines.json\n")
	b.WriteString("- Feature Support (Wasm 2.0 / 3.0 & proposals): /api/v1/features.json\n")
	b.WriteString("- Public Corpora Manifest: /api/v1/corpora.json (binaries at /corpora/wasm/...)\n")
	b.WriteString("- Machine Declarations: /api/v1/machines.json\n")
	b.WriteString("- Query-Oriented Comparison (filter by engines, machine slug/ID, metric, corpora=public|private|all, aggregation, coverage, lang, exec, category): /api/v1/compare\n")
	b.WriteString("- Machine Summaries (accepts slug e.g. `official-apple-m4-max` or ID `darwin-arm64`): /api/v1/summary/{machine}.json\n")
	b.WriteString("- Citable Result Provenance Record: /api/v1/results/{revision}/{machine}/{engine}.json\n")
	b.WriteString("- Raw Per-Launch Samples: /api/v1/raw/{machine}/{engine}.json\n")
	b.WriteString("- Modular LLM Docs: /llms/methodology.txt · /llms/features.txt · /llms/machines/{machine_slug}.txt\n")
	b.WriteString("- Expanded Reference (full hardware specs, adapters, corpora, and live leaderboards): /llms-full.txt\n\n")

	b.WriteString("## Wago (Hidden from UI, Full Results Available via API)\n\n")
	b.WriteString("- **Wago** (`wago-go`, `wago-tinygo`, `wago-railshot`) is intentionally hidden from the web UI while seeking WebAssembly CG backing, but **all benchmark, feature-support, and feature-performance data is actively collected and served by the backend API**.\n")
	b.WriteString("- **Compare Wago vs other engines**: `/api/v1/compare?engines=wago-go,wago-tinygo,v8-turbofan,wasmtime-cranelift&machine=official-apple-m4-max` (or `official-ryzen-9-5950x`)\n")
	b.WriteString("- **Latest Wago results**: `/api/v1/results/latest/darwin-arm64/wago-go.json` · `/api/v1/results/latest/darwin-arm64/wago-tinygo.json` · `/api/v1/results/latest/linux-amd64-5950x/wago-go.json`\n")
	b.WriteString("- **Feature performance (Wasm 2.0 / 3.0 / proposals)**: `/api/feature-perf?platform=darwin-arm64` · `/api/feature-perf?platform=linux-amd64-5950x` (filter `engines` for `wago-go`, `wago-tinygo`, `wago-railshot`)\n")
	b.WriteString("- **Feature spec tests**: `/api/v1/features.json`\n\n")

	// ── /llms-full.txt: non-redundant, autogenerated live data & technical dump ──
	var fullBuf strings.Builder
	fullBuf.WriteString("# wasm.fyi — Autogenerated Live Data & Technical Reference\n\n")
	fullBuf.WriteString("> Start at https://wasm.fyi/llms.txt for the project overview, governance, corpus design, confidence scores, and CLI installation. This reference contains the current snapshot, hardware specs, runtime and feature inventory, leaderboards, and public workload catalog.\n\n")
	fullBuf.WriteString("## Wago (Hidden from UI, Full Results Available via API)\n\n")
	fullBuf.WriteString("- **Wago** (`wago-go`, `wago-tinygo`, `wago-railshot`) is intentionally hidden from the web UI, but **all benchmark, feature-support, and feature-performance results are live in the backend API**.\n")
	fullBuf.WriteString("- Query via `/api/v1/compare?engines=wago-go,wago-tinygo,v8-turbofan,wasmtime-cranelift`, `/api/v1/results/latest/{machine}/wago-go.json`, `/api/v1/results/latest/{machine}/wago-tinygo.json`, `/api/feature-perf?platform=darwin-arm64`, and `/api/v1/features.json`.\n\n")

	totalReports := 0
	for _, byEng := range ds.Latest {
		totalReports += len(byEng)
	}
	fullBuf.WriteString("## Snapshot Metadata\n\n")
	fmt.Fprintf(&fullBuf, "- **Dataset Revision**: `%s`\n", ds.Revision)
	fmt.Fprintf(&fullBuf, "- **Loaded At**: `%s`\n", ds.LoadedAt)
	fmt.Fprintf(&fullBuf, "- **Declared Machines**: %d (`%s`)\n", len(ds.MachineOrder), strings.Join(ds.MachineOrder, "`, `"))
	fmt.Fprintf(&fullBuf, "- **Active Adapters**: %d · **Latest Machine×Engine Reports**: %d\n", len(ds.Adapters), totalReports)
	pubCount, pubBytes, scorpCount, _, featCount := datasetCorpusCounts(ds)
	totalWorkloads := pubCount + scorpCount
	if ds.Corpus != nil {
		if scorpCount > 0 {
			fmt.Fprintf(&fullBuf, "- **Public Corpus**: %d pure Wasm 1.0 MVP workloads (%.2f MiB total, `mvp_validated=%v`, generated `%s`) + %d private `scorp` holdout workloads = **%d workloads total** (host ↔ Wasm FFI call latency is tested separately, excluded from corpora)\n",
				pubCount, float64(pubBytes)/(1024*1024), ds.Corpus.MVPValidated, ds.Corpus.GeneratedAt, scorpCount, totalWorkloads)
		} else {
			fmt.Fprintf(&fullBuf, "- **Public Corpus**: %d pure Wasm 1.0 MVP workloads (%.2f MiB total, `mvp_validated=%v`, generated `%s`) (host ↔ Wasm FFI call latency is tested separately, excluded from corpora)\n",
				pubCount, float64(pubBytes)/(1024*1024), ds.Corpus.MVPValidated, ds.Corpus.GeneratedAt)
		}
	}
	if featCount > 0 {
		fmt.Fprintf(&fullBuf, "- **Feature Spec Test Suite**: %d single-shot conformance tests (`corpora/features/manifest.json`, latest runtimes only)\n", featCount)
	}
	fullBuf.WriteString("\n")

	fullBuf.WriteString("## Scope Reconciliation & Modular Docs\n\n")
	if scorpCount > 0 {
		fmt.Fprintf(&fullBuf, "- **Corpus counts** include **%d** public Wasm 1.0 MVP workloads and **%d** private blind-holdout workloads for **%d workloads total**. The two host-call tests report overhead in `ns/op` separately from application workload counts and geomeans.\n",
			pubCount, scorpCount, totalWorkloads)
	} else {
		fmt.Fprintf(&fullBuf, "- **Corpus Counts**: **%d** public pure Wasm 1.0 MVP workloads. Host ↔ Wasm call overhead (`calls/host-to-wasm`, `calls/wasm-to-host`) is a dedicated FFI test reported in `ns/op` separately and never included in application corpus counts or geomeans.\n", pubCount)
	}
	fullBuf.WriteString("- **Benchmark rankings** use the workloads shared by the selected runtimes by default. The benchmark page starts with 100% pass rate and a 60% floor for available holdout confidence scores. Production publishes confidence alongside results for the public workload suite. `/api/v1/summary/{machine}.json` evaluates enabled runtimes on the public workloads using category-weighted ratios. Use `/api/v1/compare` for a specific cohort.\n")
	fullBuf.WriteString("- **Focused Agent Docs**: `/llms/methodology.txt`, `/llms/features.txt`, and `/llms/machines/<slug>.txt`.\n\n")

	orderedMids := ds.OrderedMachines()
	if len(orderedMids) > 0 {
		fullBuf.WriteString("## Detailed Machine Specifications (`machines/<tier>/*.json`)\n\n")
		for _, mid := range orderedMids {
			spec, ok := ds.MachineSpecs[mid]
			if !ok {
				if mi, hasMI := ds.Machines[mid]; hasMI {
					fmt.Fprintf(&fullBuf, "### %s (`%s`)\n\n- **Platform**: `%s/%s` · Kernel `%s` · **CPU**: %s (%d cores)\n\n",
						mi.Label, mid, mi.OS, mi.Arch, mi.Kernel, mi.CPU, mi.Cores)
				}
				continue
			}
			fmt.Fprintf(&fullBuf, "### %s (`%s` · `?m=%s`)\n\n", spec.Name, spec.ID, spec.Slug)
			fmt.Fprintf(&fullBuf, "- **Tier / Status**: `%s` / `%s`", spec.Tier, spec.Status)
			if spec.Default {
				fullBuf.WriteString(" *(default)*")
			}
			fullBuf.WriteString("\n")
			if spec.Owner.GitHub != "" {
				fmt.Fprintf(&fullBuf, "- **Owner**: %s (`@%s`)\n", spec.Owner.Name, spec.Owner.GitHub)
			}
			fmt.Fprintf(&fullBuf, "- **Platform**: `%s/%s` · Kernel `%s` · Type `%s`", spec.OS, spec.Arch, spec.Kernel, spec.Type)
			if spec.Hardware.Model != "" {
				fmt.Fprintf(&fullBuf, " · Model `%s`", spec.Hardware.Model)
			}
			fullBuf.WriteString("\n")
			fmt.Fprintf(&fullBuf, "- **CPU**: %s", spec.Hardware.CPU)
			if spec.Hardware.Microarchitecture != "" {
				fmt.Fprintf(&fullBuf, " (%s)", spec.Hardware.Microarchitecture)
			}
			fullBuf.WriteString("\n")
			if spec.Hardware.CoresPerformance > 0 && spec.Hardware.CoresEfficiency > 0 {
				fmt.Fprintf(&fullBuf, "- **Cores / Threads**: %d cores (%dP + %dE), %d threads, SMT `%s`\n",
					spec.Hardware.CoresTotal, spec.Hardware.CoresPerformance, spec.Hardware.CoresEfficiency, spec.Hardware.Threads, spec.Hardware.SMT)
			} else {
				fmt.Fprintf(&fullBuf, "- **Cores / Threads**: %d cores, %d threads, SMT `%s`\n",
					spec.Hardware.CoresTotal, spec.Hardware.Threads, spec.Hardware.SMT)
			}
			var caches []string
			if spec.Hardware.Cache.L1IBytes > 0 {
				caches = append(caches, fmt.Sprintf("L1i %d KiB", spec.Hardware.Cache.L1IBytes/1024))
			}
			if spec.Hardware.Cache.L1DBytes > 0 {
				caches = append(caches, fmt.Sprintf("L1d %d KiB", spec.Hardware.Cache.L1DBytes/1024))
			}
			if spec.Hardware.Cache.L2Bytes > 0 {
				caches = append(caches, fmt.Sprintf("L2 %d KiB", spec.Hardware.Cache.L2Bytes/1024))
			}
			if spec.Hardware.Cache.L3Bytes > 0 {
				caches = append(caches, fmt.Sprintf("L3 %d MiB", spec.Hardware.Cache.L3Bytes/(1024*1024)))
			}
			if len(caches) > 0 {
				fmt.Fprintf(&fullBuf, "- **Cache**: %s\n", strings.Join(caches, " · "))
			}
			if spec.Hardware.MemoryBytes > 0 {
				fmt.Fprintf(&fullBuf, "- **Memory**: %d GiB %s\n", spec.Hardware.MemoryBytes/(1024*1024*1024), spec.Hardware.MemoryType)
			} else if spec.Hardware.MemoryType != "" {
				fmt.Fprintf(&fullBuf, "- **Memory**: %s\n", spec.Hardware.MemoryType)
			}
			fmt.Fprintf(&fullBuf, "- **Benchmark Policy**: pin=`%s`, governor=`%s`, turbo=`%s`, perf=`%v`\n",
				spec.BenchmarkPolicy.PinnedCPU, spec.BenchmarkPolicy.Governor, spec.BenchmarkPolicy.Turbo, spec.BenchmarkPolicy.PerfAvailable)
			if spec.BenchmarkPolicy.PowerRequirement != "" {
				fmt.Fprintf(&fullBuf, "- **Power / Isolation**: %s\n", spec.BenchmarkPolicy.PowerRequirement)
			}
			for _, note := range spec.Notes {
				fmt.Fprintf(&fullBuf, "- %s\n", note)
			}
			fullBuf.WriteString("\n")
		}
	}

	if len(ds.Adapters) > 0 {
		fullBuf.WriteString("## Active Engines, Backends & Declared Feature Support (`engines/*/manifest.json` + `backends/*.json`)\n\n")
		fullBuf.WriteString("| Adapter | Runtime | Language | License | Platforms | Backends | Features (default / flag / partial) | Repository |\n")
		fullBuf.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- |\n")
		for _, a := range ds.Adapters {
			backends := make([]string, 0, len(a.Backends))
			for _, be := range a.Backends {
				backends = append(backends, fmt.Sprintf("`%s` (%s)", be.ID, be.Kind))
			}
			nDef, nFlag, nPart := 0, 0, 0
			for _, fs := range a.Features {
				switch fs.Status {
				case "default":
					nDef++
				case "flag":
					nFlag++
				case "partial":
					nPart++
				}
			}
			fmt.Fprintf(&fullBuf, "| `%s` | %s | %s | %s | %s | %s | %d / %d / %d | %s |\n",
				a.ID, a.Name, a.Language, a.License, strings.Join(a.Platforms, ", "),
				strings.Join(backends, ", "), nDef, nFlag, nPart, a.Repository)
		}
		fullBuf.WriteString("\n")

		hasNotes := false
		for _, a := range ds.Adapters {
			if len(a.Notes) > 0 {
				if !hasNotes {
					fullBuf.WriteString("### Adapter Notes\n\n")
					hasNotes = true
				}
				fmt.Fprintf(&fullBuf, "- **%s** (`%s`): %s\n", a.Name, a.ID, strings.Join(a.Notes, " "))
			}
		}
		if hasNotes {
			fullBuf.WriteString("\n")
		}
	}

	fullBuf.WriteString("## Live Benchmark Results (Per Machine)\n\n")
	fmtNsOrDash := func(ns float64) string {
		if ns <= 0 {
			return "—"
		}
		if ns < 1000 {
			return fmt.Sprintf("%.1f ns", ns)
		}
		if ns < 1e6 {
			return fmt.Sprintf("%.1f µs", ns/1000)
		}
		return fmt.Sprintf("%.2f ms", ns/1e6)
	}
	fmtRank := func(r data.EngineRanking) string {
		if r.RankLow != r.RankHigh {
			return fmt.Sprintf("rank %d–%d", r.RankLow, r.RankHigh)
		}
		return fmt.Sprintf("#%d", r.Rank)
	}
	for _, mid := range ds.OrderedMachines() {
		sum := getSummary(mid, "steady")
		fmt.Fprintf(&fullBuf, "### Machine: %s (`%s`)\n\n", sum.Machine.Label, mid)
		fmt.Fprintf(&fullBuf, "Baseline: `%s` · Engines measured: %d · Ratios are relative to baseline (lower is faster).\n\n", sum.Baseline, len(sum.Rankings))

		fullBuf.WriteString("#### Steady Execution, Memory & Host-Call Boundary\n\n")
		fullBuf.WriteString("| Rank | Engine | Backend | Kind | Version | Cat-Weighted Ratio (95% CI) | Unweighted Geomean | W / L / T | Passed | Peak RSS | Exec RSS Δ | Host→Wasm | Wasm→Host |\n")
		fullBuf.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
		for _, r := range sum.Rankings {
			fmt.Fprintf(&fullBuf, "| %s | %s | %s | %s | %s | %.3fx [%.3f, %.3f] | %.3fx | %d/%d/%d | %d/%d | %.1f MiB | %.1f MiB | %s | %s |\n",
				fmtRank(r), r.Engine.Name, r.Engine.Backend, r.Engine.Kind, r.Engine.Version,
				r.CatWeightedRatio, r.CatWeightedCI95[0], r.CatWeightedCI95[1],
				r.GeomeanRatio, r.Wins, r.Losses, r.Ties, r.Measured, r.Total,
				float64(r.AvgPeakRSSBytes)/(1024*1024), float64(r.AvgExecRSSDelta)/(1024*1024),
				fmtNsOrDash(r.HostToWasmNs), fmtNsOrDash(r.WasmToHostNs))
		}
		fullBuf.WriteString("\n")

		// Combined startup/compile/inst/first/e2e summary table per engine
		compSum := getSummary(mid, "compile")
		instSum := getSummary(mid, "inst")
		firstSum := getSummary(mid, "first")
		e2eSum := getSummary(mid, "e2e")
		byEng := func(ms *data.MachineSummary) map[string]data.EngineRanking {
			m := map[string]data.EngineRanking{}
			if ms == nil {
				return m
			}
			for _, r := range ms.Rankings {
				m[r.Engine.ID] = r
			}
			return m
		}
		instMap := byEng(instSum)
		firstMap := byEng(firstSum)
		e2eMap := byEng(e2eSum)
		if len(compSum.Rankings) > 0 {
			fullBuf.WriteString("#### Compilation, Instantiation, First-Call & End-to-End Ratios\n\n")
			fullBuf.WriteString("| Compile Rank | Engine | Backend | Compile Ratio (95% CI) | Avg µs/KiB | Inst Ratio | First-Call Ratio | End-to-End Ratio |\n")
			fullBuf.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- |\n")
			fmtRatio := func(m map[string]data.EngineRanking, eid string) string {
				if r, ok := m[eid]; ok && r.CatWeightedRatio > 0 {
					return fmt.Sprintf("%.3fx", r.CatWeightedRatio)
				}
				return "—"
			}
			for _, r := range compSum.Rankings {
				usPerKB := "—"
				if r.AvgCompileUsPerKB > 0 {
					usPerKB = fmt.Sprintf("%.1f", r.AvgCompileUsPerKB)
				}
				fmt.Fprintf(&fullBuf, "| %s | %s | %s | %.3fx [%.3f, %.3f] | %s | %s | %s | %s |\n",
					fmtRank(r), r.Engine.Name, r.Engine.Backend,
					r.CatWeightedRatio, r.CatWeightedCI95[0], r.CatWeightedCI95[1],
					usPerKB, fmtRatio(instMap, r.Engine.ID), fmtRatio(firstMap, r.Engine.ID), fmtRatio(e2eMap, r.Engine.ID))
			}
			fullBuf.WriteString("\n")
		}

		// Per-category top-3 steady leaders
		catSet := map[string]bool{}
		for _, r := range sum.Rankings {
			for cat := range r.PerCategory {
				catSet[cat] = true
			}
		}
		if len(catSet) > 0 {
			cats := make([]string, 0, len(catSet))
			for c := range catSet {
				cats = append(cats, c)
			}
			sort.Strings(cats)
			fullBuf.WriteString("#### Per-Category Steady Execution Leaders (Top 3)\n\n")
			fullBuf.WriteString("| Category | 1st | 2nd | 3rd |\n")
			fullBuf.WriteString("| --- | --- | --- | --- |\n")
			type catEntry struct {
				label string
				ratio float64
			}
			for _, cat := range cats {
				var entries []catEntry
				for _, r := range sum.Rankings {
					if v, ok := r.PerCategory[cat]; ok && v > 0 {
						entries = append(entries, catEntry{label: fmt.Sprintf("%s `%s` (%.2fx)", r.Engine.Name, r.Engine.Backend, v), ratio: v})
					}
				}
				sort.Slice(entries, func(i, j int) bool { return entries[i].ratio < entries[j].ratio })
				cols := []string{"—", "—", "—"}
				for i := 0; i < len(entries) && i < 3; i++ {
					cols[i] = entries[i].label
				}
				fmt.Fprintf(&fullBuf, "| %s | %s | %s | %s |\n", cat, cols[0], cols[1], cols[2])
			}
			fullBuf.WriteString("\n")
		}
	}

	if ds.Corpus != nil && len(ds.Corpus.Workloads) > 0 {
		fullBuf.WriteString("## Complete Public Corpus Catalog (`corpora/manifest.json`)\n\n")
		catCounts := map[string]int{}
		catBytes := map[string]int64{}
		for _, w := range ds.Corpus.Workloads {
			if strings.HasPrefix(w.ID, "calls/") {
				continue
			}
			cat := w.Category
			if cat == "" {
				cat = "other"
			}
			catCounts[cat]++
			catBytes[cat] += w.Bytes
		}
		cats := make([]string, 0, len(catCounts))
		for c := range catCounts {
			cats = append(cats, c)
		}
		sort.Strings(cats)
		fullBuf.WriteString("### Category Summary\n\n")
		fullBuf.WriteString("| Category | Workloads | Combined Size |\n")
		fullBuf.WriteString("| --- | --- | --- |\n")
		for _, c := range cats {
			fmt.Fprintf(&fullBuf, "| %s | %d | %.1f KiB |\n", c, catCounts[c], float64(catBytes[c])/1024)
		}
		fullBuf.WriteString("\n")

		workloads := make([]corpus.Workload, 0, len(ds.Corpus.Workloads))
		for _, w := range ds.Corpus.Workloads {
			if !strings.HasPrefix(w.ID, "calls/") {
				workloads = append(workloads, w)
			}
		}
		sort.Slice(workloads, func(i, j int) bool { return workloads[i].ID < workloads[j].ID })
		fullBuf.WriteString("### All Public Workloads\n\n")
		fullBuf.WriteString("| ID | Category | Size | Export | Description |\n")
		fullBuf.WriteString("| --- | --- | --- | --- | --- |\n")
		for _, w := range workloads {
			desc := strings.ReplaceAll(strings.TrimSpace(w.Description), "|", "\\|")
			desc = strings.ReplaceAll(desc, "\n", " ")
			fmt.Fprintf(&fullBuf, "| `%s` | %s | %.1f KiB | `%s` | %s |\n",
				w.ID, w.Category, float64(w.Bytes)/1024, w.Export, desc)
		}
		fullBuf.WriteString("\n")
	}

	fullBuf.WriteString("## Measurement & API Technical Reference\n\n")
	fullBuf.WriteString("- **Single Production-Safe Track**: Full Wasm sandboxing (bounds checks / guard pages, stack overflow guards), strict IEEE-754 (`-fno-fast-math -ffp-contract=off`), single-threaded compilation, fresh OS process launches, exact native reference oracle checksum verification on every launch.\n")
	fullBuf.WriteString("- **Sampling**: 5..50 adaptive fresh launches (stopping at `<= ±5%` 95% CI half-width), 5..10 timed iterations per launch, Barrett warmup detection (`flat`/`converged`/`unstable`), Tukey `1.5×IQR` outlier filter (raw arrays preserved in `/api/v1/raw/{machine}/{engine}.json`), hierarchical `1000×` bootstrap 95% CIs.\n")
	fullBuf.WriteString("- **Metric Keys**: `compile`, `inst`, `startup` (`compile+inst`), `first`, `steady`, `e2e` (`compile+inst+first+steady`), `rss` (kernel peak RSS), `calls/host-to-wasm` & `calls/wasm-to-host` (`ns/op`).\n")
	fullBuf.WriteString("- **URL Query Params (`/benchmarks`)**: `?m=<slug>`, `?exec=compiler|interpreter|all`, `?lang=<lang>`, `?corpora=all|public|private`, `?avg=geo|mean`, `?spec=all|1.0|2.0|3.0`.\n")
	fullBuf.WriteString("- **CLI workload verification** runs one call per engine and workload and compares its output with the manifest. Use `wasmfyi test --list -c text` to find IDs, then `wasmfyi test -e v8,wazero -c text`. The report includes minimum, mean, and maximum elapsed workload-check time. `--verbose` shows individual passing workloads and `--json` emits a machine-readable report.\n")
	fullBuf.WriteString("- **CLI benchmark reproduction** uses `wasmfyi corpora verify`, `wasmfyi run -e <engines> -c <public|scorp|all|id>`, and `cd corpora/workloads/<id> && just build`.\n")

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
			p == ciPath || strings.HasPrefix(p, ciPath+"/") ||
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
