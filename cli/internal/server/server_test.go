package server

import (
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wasm-fyi/wasm.fyi/cli/internal/machine"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/runner"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/stats"
)

func seedFixtureFrontend(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"index.html":      "<!doctype html><title>wasm.fyi</title>",
		"benchmarks.html": "<!doctype html><title>Benchmarks</title>",
		"404.html":        "<!doctype html><title>Not Found</title>",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

func TestServerEmptyDataDir(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	srv, err := New(Config{
		DataDir:       t.TempDir(),
		AdaptersDir:   filepath.Join(root, "engines"),
		CorporaDir:    filepath.Join(root, "corpora"),
		FrontendDir:   seedFixtureFrontend(t),
		SchedulesPath: filepath.Join(root, "schedules.json"),
	})
	if err != nil {
		t.Fatalf("server.New on empty data dir: %v", err)
	}
	h := srv.Handler()
	for _, path := range []string{"/healthz", "/api/summary", "/api/v1/index.json", "/api/v1/engines.json", "/api/v1/features.json", "/api/v1/corpora.json", "/api/v1/schedules.json", "/corpora/manifest.json", "/"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Errorf("GET %s on empty data dir: status %d", path, rec.Code)
		}
	}
}

func seedFixtureData(t *testing.T, dir string) {
	t.Helper()
	mach := machine.Info{ID: "darwin-arm64", Label: "Apple M4 Max · darwin/arm64", OS: "darwin", Arch: "arm64", Kernel: "Darwin", CPU: "Apple M4 Max", Cores: 16}
	mkRep := func(eid, adapter, name, backend string, steady1, steady2 float64, gen string) runner.EngineReport {
		return runner.EngineReport{
			Schema:      2,
			GeneratedAt: gen,
			Machine:     mach,
			Engine: runner.EngineMetadata{
				ID: eid, Adapter: adapter, Name: name, Backend: backend, Kind: "jit",
				Version: "1.0.0", Language: "Go", Repository: "https://example.com/" + adapter, Invocation: "embedded",
			},
			CorpusSHA256: "fixture",
			Policy:       runner.RunPolicy{Launches: 10, Iterations: 10, WarmupMode: "detected-barrett", Bootstrap: "hierarchical-1000-ci95"},
			Results: map[string]runner.WorkloadResult{
				"kernels/image-blur": {
					Status: "ok", WasmSHA256: "aaa", WasmBytes: 1024, ChecksumOK: true, PeakRSS: 9_000_000,
					Compile:     &stats.CellSummary{Median: 200_000, Min: 190_000, P95: 210_000, CI95: [2]float64{195_000, 205_000}, Launches: 10, SteadyN: 10, Warmup: stats.WarmupFlat},
					Instantiate: &stats.CellSummary{Median: 50_000, Min: 48_000, P95: 52_000, CI95: [2]float64{49_000, 51_000}, Launches: 10, SteadyN: 10, Warmup: stats.WarmupFlat},
					FirstCall:   &stats.CellSummary{Median: steady1 * 1.1, Min: steady1, P95: steady1 * 1.2, CI95: [2]float64{steady1 * 1.05, steady1 * 1.15}, Launches: 10, SteadyN: 10, Warmup: stats.WarmupWarmsUp},
					Steady:      &stats.CellSummary{Median: steady1, Min: steady1 * 0.98, P95: steady1 * 1.02, CI95: [2]float64{steady1 * 0.99, steady1 * 1.01}, Launches: 10, SteadyN: 10, Warmup: stats.WarmupFlat},
				},
				"polybench/polybench-gemm": {
					Status: "ok", WasmSHA256: "bbb", WasmBytes: 2048, ChecksumOK: true, PeakRSS: 10_000_000,
					Compile:     &stats.CellSummary{Median: 300_000, Min: 290_000, P95: 310_000, CI95: [2]float64{295_000, 305_000}, Launches: 10, SteadyN: 10, Warmup: stats.WarmupFlat},
					Instantiate: &stats.CellSummary{Median: 60_000, Min: 58_000, P95: 62_000, CI95: [2]float64{59_000, 61_000}, Launches: 10, SteadyN: 10, Warmup: stats.WarmupFlat},
					FirstCall:   &stats.CellSummary{Median: steady2 * 1.1, Min: steady2, P95: steady2 * 1.2, CI95: [2]float64{steady2 * 1.05, steady2 * 1.15}, Launches: 10, SteadyN: 10, Warmup: stats.WarmupWarmsUp},
					Steady:      &stats.CellSummary{Median: steady2, Min: steady2 * 0.98, P95: steady2 * 1.02, CI95: [2]float64{steady2 * 0.99, steady2 * 1.01}, Launches: 10, SteadyN: 10, Warmup: stats.WarmupFlat},
				},
			},
		}
	}
	writeJSON := func(rel string, v any) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(v)
		if strings.HasSuffix(p, ".gz") {
			f, err := os.Create(p)
			if err != nil {
				t.Fatal(err)
			}
			gz := gzip.NewWriter(f)
			_, _ = gz.Write(b)
			_ = gz.Close()
			_ = f.Close()
			return
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	wagoOld := mkRep("wago-railshot", "wago", "Wago", "railshot", 120_000, 50_000, "2026-07-05T00:00:00Z")
	wagoNew := mkRep("wago-railshot", "wago", "Wago", "railshot", 95_000, 40_000, "2026-11-29T00:00:00Z")
	v8New := mkRep("v8-turbofan", "v8", "V8", "turbofan", 110_000, 45_000, "2026-11-29T00:00:00Z")

	writeJSON("results/darwin-arm64/latest/wago-railshot.json", wagoNew)
	writeJSON("results/darwin-arm64/latest/v8-turbofan.json", v8New)
	writeJSON("results/darwin-arm64/history/2026-07-05/wago-railshot.json.gz", wagoOld)
	writeJSON("results/darwin-arm64/history/2026-11-29/wago-railshot.json.gz", wagoNew)
	writeJSON("results/darwin-arm64/history/2026-11-29/v8-turbofan.json.gz", v8New)
	writeJSON("raw/darwin-arm64/wago-railshot.json.gz", runner.RawReport{
		Schema: 2, EngineID: "wago-railshot", MachineID: "darwin-arm64",
		Samples: map[string]runner.RawWorkloadSamples{
			"kernels/image-blur": {SteadyRuns: [][]int64{{95000, 94000, 96000}}},
		},
	})
}

func TestServerEndpointsAndBakedCache(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	dataDir := t.TempDir()
	seedFixtureData(t, dataDir)

	srv, err := New(Config{
		DataDir:       dataDir,
		AdaptersDir:   filepath.Join(root, "engines"),
		CorporaDir:    filepath.Join(root, "corpora"),
		FrontendDir:   seedFixtureFrontend(t),
		SchedulesPath: filepath.Join(root, "schedules.json"),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()

	checks := []struct {
		path        string
		wantStatus  int
		wantContain string
		wantHeader  string
	}{
		{"/api/summary", 200, `"platforms"`, "baked"},
		{"/api/table?phase=*", 200, `"wago-go"`, "baked"},
		{"/api/observation?id=1", 200, `"samplesNs"`, "baked"},
		{"/api/table?corpus=features", 200, `"features/mutable-globals/export-i32-i64"`, "baked"},
		{"/api/aggregates?metric=steady", 200, `"cards"`, "baked"},
		{"/api/aggregates?metrics=compile,steady&average=both", 200, `"items"`, "baked"},
		{"/api/history/summary?metric=exec", 200, `"lanes"`, "baked"},
		{"/api/history/summary?metric=e2e", 200, `"lanes"`, "baked"},
		{"/api/history/summary?metric=startup", 200, `"lanes"`, "baked"},
		{"/api/history/summary?metric=first", 200, `"lanes"`, "baked"},
		{"/api/history/comparison?metric=exec&fromDate=2026-07-05&toDate=2026-11-29", 200, `"ratio"`, "baked"},
		{"/api/history/report?metric=exec&engine=wago&fromDate=2026-07-05&toDate=2026-11-29", 200, `"workload"`, "baked"},
		{"/api/history/report?metric=exec&engine=wago-go&fromDate=2026-07-05&toDate=2026-11-29", 200, `"workload"`, "baked"},
		{"/healthz", 200, `"ok":true`, ""},
		{"/api/v1/index.json", 200, `"corpora_count":150`, "baked"},
		{"/api/v1/engines.json", 200, `"wasmtime"`, "baked"},
		{"/api/v1/features.json", 200, `"-W exceptions=y"`, "baked"},
		{"/api/v1/corpora.json", 200, `"wasm_version":"1.0"`, "baked"},
		{"/api/v1/schedules.json", 200, `"wago-main-mac"`, "live"},
		{"/api/v1/summary/darwin-arm64.json", 200, `"cat_weighted_ratio"`, "baked"},
		{"/api/v1/summary/darwin-arm64.json?metric=compile", 200, `"metric":"compile"`, "baked"},
		{"/api/v1/raw/darwin-arm64/wago-railshot.json", 200, `"steady_runs"`, "raw"},
		{"/api/v1/history/darwin-arm64.json", 200, `"points"`, "baked"},
		{"/corpora/manifest.json", 200, `"serialization/yyjson-twitter-parse"`, ""},
		{"/corpora/workloads/serialization/yyjson-twitter-parse/out.wasm", 200, "\x00asm", ""},
		{"/corpora/workloads/polybench/gemm/out.wasm", 200, "\x00asm", ""},
		{"/corpora/workloads/edge/httparse-request-batch/out.wasm", 200, "\x00asm", ""},
		{"/llms.txt", 200, "/api/v1/index.json", "baked"},
		{"/llms-full.txt", 200, "Cat-Weighted Ratio", "baked"},
		{"/llms/methodology.txt", 200, "Corpus Scope Reconciliation", "baked"},
		{"/llms/features.txt", 200, "Feature Support Matrix", "baked"},
		{"/llms/machines/darwin-arm64.txt", 200, "Steady Execution Leaderboard", "baked"},
		{"/openapi.json", 200, `"openapi":"3.1.0"`, "baked"},
		{"/sitemap.xml", 200, "/bench/serialization/yyjson-twitter-parse/", "baked"},
		{"/api/v1/compare?machine=darwin-arm64&metric=steady&corpora=public", 200, `"citation_url"`, "live"},
		{"/api/v1/results/latest/darwin-arm64/wago-railshot.json", 200, `"public_aggregates"`, "live"},
		{"/api/v1/results/nonexistent-rev/darwin-arm64/wago-railshot.json", 404, `"revision_not_found"`, ""},
		{"/bench/compression/as-lz77-codec/__data.json", 200, `"type":"data"`, ""},
		{"/", 200, "<!doctype html>", ""},
		{"/benchmarks", 200, "<!doctype html>", ""},
	}

	for _, tc := range checks {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.wantStatus {
			t.Errorf("GET %s: status %d, want %d (body=%s)", tc.path, rec.Code, tc.wantStatus, rec.Body.String())
			continue
		}
		if tc.wantContain != "" && !strings.Contains(rec.Body.String(), tc.wantContain) {
			t.Errorf("GET %s: body missing %q (got %.200q)", tc.path, tc.wantContain, rec.Body.String())
		}
		if tc.wantHeader != "" && rec.Header().Get("X-Wasmfyi-Cache") != tc.wantHeader {
			t.Errorf("GET %s: X-Wasmfyi-Cache=%q, want %q", tc.path, rec.Header().Get("X-Wasmfyi-Cache"), tc.wantHeader)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/summary/darwin-arm64.json", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var sum struct {
		Rankings []struct {
			Engine   struct{ ID string } `json:"engine"`
			RankLow  int                 `json:"rank_low"`
			RankHigh int                 `json:"rank_high"`
		} `json:"rankings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sum); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}
	if len(sum.Rankings) != 2 {
		t.Fatalf("expected 2 ranked engines, got %d", len(sum.Rankings))
	}
	for _, r := range sum.Rankings {
		if r.RankLow < 1 || r.RankHigh < r.RankLow {
			t.Errorf("invalid rank interval for %s: %d..%d", r.Engine.ID, r.RankLow, r.RankHigh)
		}
	}
}

func TestMachinesFallbackWhenDefaultMissing(t *testing.T) {
	root := t.TempDir()
	adaptersDir := filepath.Join(root, "adapters")
	machinesSub := filepath.Join(adaptersDir, "_machines", "official")
	if err := os.MkdirAll(machinesSub, 0o755); err != nil {
		t.Fatal(err)
	}
	spec := `{
		"schema": 1,
		"id": "darwin-arm64",
		"slug": "official-apple-m4-max",
		"tier": "official",
		"name": "Apple M4 Max",
		"owner": {"name": "Official", "github": "wasm-fyi"},
		"status": "active",
		"default": true,
		"os": "darwin",
		"arch": "arm64",
		"hardware": {"cpu": "Apple M4 Max", "cores": 16}
	}`
	if err := os.WriteFile(filepath.Join(machinesSub, "apple-m4-max.json"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(root, "data")
	seedFixtureData(t, dataDir)

	srv, err := New(Config{
		DataDir:     dataDir,
		AdaptersDir: adaptersDir,
		MachinesDir: filepath.Join(root, "does-not-exist"),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/summary/official-apple-m4-max.json", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("GET /api/v1/summary/official-apple-m4-max.json: got %d (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"machine_slug":"official-apple-m4-max"`) {
		t.Fatalf("expected canonical slug in summary, got %s", rec.Body.String())
	}
}

func TestPairedHashAndInvocationContractMatching(t *testing.T) {
	dir := t.TempDir()
	mach := machine.Info{ID: "darwin-arm64", Label: "Apple M4 Max · darwin/arm64", OS: "darwin", Arch: "arm64", Kernel: "Darwin", CPU: "Apple M4 Max", Cores: 16}
	mkCell := func(med float64) *stats.CellSummary {
		return &stats.CellSummary{Median: med, Min: med * 0.98, P95: med * 1.02, CI95: [2]float64{med * 0.99, med * 1.01}, Launches: 5, SteadyN: 5, Warmup: stats.WarmupFlat}
	}
	mkRep := func(eid, adapter, name, backend, inv string, w1SHA string, w1First float64, w2SHA string, w2First float64) runner.EngineReport {
		return runner.EngineReport{
			Schema:      2,
			GeneratedAt: "2026-12-15T00:00:00Z",
			Machine:     mach,
			Engine: runner.EngineMetadata{
				ID: eid, Adapter: adapter, Name: name, Backend: backend, Kind: "jit",
				Version: "1.0.0", Language: "Go", Repository: "https://example.com/" + adapter, Invocation: inv,
			},
			CorpusSHA256: "fixture",
			Policy:       runner.RunPolicy{Launches: 5, Iterations: 5, WarmupMode: "detected-barrett", OutlierFilter: "tukey-iqr-1.5"},
			Results: map[string]runner.WorkloadResult{
				"kernels/shared-hash": {
					Status: "ok", WasmSHA256: w1SHA, WasmBytes: 1024, ChecksumOK: true, PeakRSS: 9_000_000,
					Compile: mkCell(100_000), Instantiate: mkCell(20_000), FirstCall: mkCell(w1First), Steady: mkCell(w1First),
				},
				"kernels/divergent-hash": {
					Status: "ok", WasmSHA256: w2SHA, WasmBytes: 2048, ChecksumOK: true, PeakRSS: 10_000_000,
					Compile: mkCell(100_000), Instantiate: mkCell(20_000), FirstCall: mkCell(w2First), Steady: mkCell(w2First),
				},
			},
		}
	}
	writeRep := func(name string, rep runner.EngineReport) {
		p := filepath.Join(dir, "results", "darwin-arm64", "latest", name+".json")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(rep)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// On shared-hash, wasmtime (100us) beats wago (200us).
	// On divergent-hash (different Wasm SHA-256 bytes!), wago (50us) looks 10x faster than wasmtime (500us).
	// Matching by ID would falsely rank wago ahead; matching by hash must rank wasmtime #1 over 1 row and report 1 exclusion.
	writeRep("wago-railshot", mkRep("wago-railshot", "wago", "Wago", "railshot", "embedded", "sha-same", 200_000, "sha-new", 50_000))
	writeRep("wasmtime-cranelift", mkRep("wasmtime-cranelift", "wasmtime", "Wasmtime", "cranelift", "embedded", "sha-same", 100_000, "sha-old", 500_000))
	writeRep("w2c2-cc", mkRep("w2c2-cc", "w2c2", "w2c2", "cc", "aot", "sha-same", 80_000, "sha-new", 40_000))

	srv, err := New(Config{DataDir: dir, FrontendDir: seedFixtureFrontend(t)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h := srv.Handler()

	// 1. Paired compare of wago vs wasmtime must exclude divergent-hash and rank wasmtime #1.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/compare?machine=darwin-arm64&engines=wago-railshot,wasmtime-cranelift&metric=first&corpora=public&coverage=intersection", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("compare status %d: %s", rec.Code, rec.Body.String())
	}
	var cmp struct {
		Cohort struct {
			HashMatched             bool   `json:"hash_matched"`
			InvocationContract      string `json:"invocation_contract"`
			InvocationMatched       bool   `json:"invocation_matched"`
			MatchedPublicWorkloads  int    `json:"matched_public_workloads"`
			ExcludedPublicWorkloads int    `json:"excluded_public_workloads"`
		} `json:"cohort"`
		Exclusions struct {
			TotalExcludedRows int            `json:"total_excluded_rows"`
			ByReason          map[string]int `json:"by_reason"`
		} `json:"exclusions"`
		Rankings []struct {
			EngineID  string  `json:"engine_id"`
			Value     float64 `json:"value"`
			Workloads int     `json:"workloads"`
		} `json:"rankings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cmp); err != nil {
		t.Fatalf("unmarshal compare: %v", err)
	}
	if !cmp.Cohort.HashMatched || cmp.Cohort.InvocationContract != "embedded" || !cmp.Cohort.InvocationMatched {
		t.Fatalf("unexpected cohort flags: %+v", cmp.Cohort)
	}
	if cmp.Cohort.MatchedPublicWorkloads != 1 || cmp.Cohort.ExcludedPublicWorkloads != 1 {
		t.Fatalf("expected 1 matched / 1 excluded, got %+v", cmp.Cohort)
	}
	if cmp.Exclusions.TotalExcludedRows != 1 || cmp.Exclusions.ByReason["wasm_sha256_mismatch"] != 1 {
		t.Fatalf("expected 1 wasm_sha256_mismatch exclusion, got %+v", cmp.Exclusions)
	}
	if len(cmp.Rankings) != 2 || cmp.Rankings[0].EngineID != "wasmtime-cranelift" || cmp.Rankings[1].EngineID != "wago-railshot" {
		t.Fatalf("expected wasmtime #1 then wago #2 after hash matching, got %+v", cmp.Rankings)
	}

	// 2. Broad intersection compare must lock to dominant invocation ("embedded") and exclude w2c2-cc ("aot").
	req = httptest.NewRequest(http.MethodGet, "/api/v1/compare?machine=darwin-arm64&metric=first&corpora=public&coverage=intersection", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var broad struct {
		MatchedEngines int `json:"matched_engines"`
		Exclusions     struct {
			Engines []struct {
				EngineID string `json:"engine_id"`
				Reason   string `json:"reason"`
			} `json:"engines"`
		} `json:"exclusions"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &broad)
	if broad.MatchedEngines != 2 || len(broad.Exclusions.Engines) != 1 || broad.Exclusions.Engines[0].EngineID != "w2c2-cc" || broad.Exclusions.Engines[0].Reason != "invocation_contract_mismatch" {
		t.Fatalf("expected broad compare to exclude aot engine w2c2-cc, got %+v", broad)
	}

	// 3. Explicit mixed invocation engines without invocation=any must report invocation_conflict instead of silently ranking mixed contracts.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/compare?machine=darwin-arm64&engines=wago-railshot,w2c2-cc&metric=first&corpora=public&coverage=intersection", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var conflict struct {
		MatchedEngines int `json:"matched_engines"`
		Cohort         struct {
			InvocationConflict bool `json:"invocation_conflict"`
		} `json:"cohort"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &conflict)
	if conflict.MatchedEngines != 0 || !conflict.Cohort.InvocationConflict {
		t.Fatalf("expected invocation conflict for explicit embedded+aot without invocation=any, got %+v", conflict)
	}

	// 4. Passing invocation=any explicitly allows cross-invocation comparison (still enforcing Wasm SHA-256 match).
	req = httptest.NewRequest(http.MethodGet, "/api/v1/compare?machine=darwin-arm64&engines=wago-railshot,w2c2-cc&metric=first&corpora=public&coverage=intersection&invocation=any", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var cross struct {
		MatchedEngines int `json:"matched_engines"`
		Cohort         struct {
			InvocationMatched      bool `json:"invocation_matched"`
			MatchedPublicWorkloads int  `json:"matched_public_workloads"`
		} `json:"cohort"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &cross)
	if cross.MatchedEngines != 2 || cross.Cohort.InvocationMatched || cross.Cohort.MatchedPublicWorkloads != 2 {
		t.Fatalf("expected cross-invocation comparison to match 2 shared-hash workloads, got %+v", cross)
	}

	// 5. /api/aggregates (cohort=shared) must exclude wasm_sha256_mismatch and report exclusions.
	req = httptest.NewRequest(http.MethodGet, "/api/aggregates?metric=first&cohort=shared&corpora=public&engines=wago-go,wasmtime", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("aggregates status %d: %s", rec.Code, rec.Body.String())
	}
	var agg struct {
		Exclusions struct {
			TotalExcluded int            `json:"totalExcluded"`
			ByReason      map[string]int `json:"byReason"`
		} `json:"exclusions"`
		Cards []struct {
			Engine string   `json:"engine"`
			Value  *float64 `json:"value"`
			Count  int      `json:"count"`
		} `json:"cards"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &agg); err != nil {
		t.Fatalf("unmarshal aggregates: %v", err)
	}
	if agg.Exclusions.TotalExcluded != 1 || agg.Exclusions.ByReason["wasm_sha256_mismatch"] != 1 {
		t.Fatalf("expected 1 wasm_sha256_mismatch in /api/aggregates, got %+v", agg.Exclusions)
	}
	for _, c := range agg.Cards {
		if (c.Engine == "wago-go" || c.Engine == "wasmtime") && c.Count != 1 {
			t.Fatalf("expected count=1 for %s, got %+v", c.Engine, c)
		}
	}

	// 6. /api/v1/summary must exclude hash-mismatched rows from paired baseline ratios.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/summary/darwin-arm64.json?metric=first&baseline=wasmtime-cranelift", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("summary status %d: %s", rec.Code, rec.Body.String())
	}
	var sum struct {
		Scope struct {
			HashMatched bool `json:"hash_matched"`
		} `json:"scope"`
		Rankings []struct {
			Engine struct {
				ID string `json:"id"`
			} `json:"engine"`
			PairedBaselineCount  int  `json:"paired_baseline_count"`
			ExcludedHashMismatch int  `json:"excluded_hash_mismatch"`
			InvocationMismatch   bool `json:"invocation_mismatch"`
		} `json:"rankings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sum); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}
	if !sum.Scope.HashMatched {
		t.Fatalf("expected scope.hash_matched=true")
	}
	for _, r := range sum.Rankings {
		if r.Engine.ID == "wago-railshot" && (r.PairedBaselineCount != 1 || r.ExcludedHashMismatch != 1 || r.InvocationMismatch) {
			t.Fatalf("unexpected wago summary pairing: %+v", r)
		}
		if r.Engine.ID == "w2c2-cc" && !r.InvocationMismatch {
			t.Fatalf("expected invocation_mismatch=true for w2c2-cc vs embedded baseline")
		}
	}
}

func TestMatrixPublishesConfidenceWithoutHoldoutTimings(t *testing.T) {
	t.Setenv("WASMFYI_DISABLE_SCORP", "1")
	root := filepath.Join("..", "..", "..")
	dir := t.TempDir()
	seedFixtureData(t, dir)
	path := filepath.Join(dir, "results", "darwin-arm64", "latest", "v8-turbofan.json")
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var report runner.EngineReport
	if err := json.Unmarshal(payload, &report); err != nil {
		t.Fatal(err)
	}
	report.Scorp = &runner.ScorpSummary{
		Confidence: 0, ConfidenceTier: "investigate", CorpusCount: 150, Passed: 149, SteadyGeomeanMs: 1.2,
	}
	payload, err = json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	srv, err := New(Config{
		DataDir: dir, AdaptersDir: filepath.Join(root, "engines"), CorporaDir: filepath.Join(root, "corpora"),
		FrontendDir: seedFixtureFrontend(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/matrix?platform=darwin-arm64", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"scorp":{"confidence":0,"tier":"investigate"}`) {
		t.Fatalf("matrix did not include public confidence: HTTP %d %s", rec.Code, body)
	}
	if strings.Contains(body, `"workload":"scorp/`) || strings.Contains(body, `"steadyMs"`) {
		t.Fatal("matrix included blind-holdout timings")
	}
}

func TestPrivateCorporaAggregatesPopulatedWithoutLeakingWorkloads(t *testing.T) {
	t.Setenv("WASMFYI_DISABLE_SCORP", "")
	root := filepath.Join("..", "..", "..")
	dir := t.TempDir()
	seedFixtureData(t, dir)

	patchScorp := func(file string, sc *runner.ScorpSummary) {
		t.Helper()
		p := filepath.Join(dir, "results", "darwin-arm64", "latest", file)
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var rep runner.EngineReport
		if err := json.Unmarshal(raw, &rep); err != nil {
			t.Fatal(err)
		}
		rep.Scorp = sc
		out, err := json.Marshal(rep)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, out, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// v8-turbofan passes all 150 private workloads; wago-railshot passes 143/150 on the same vault.
	// Include dummy per-workload entries in memory to prove they are NEVER leaked by any endpoint.
	patchScorp("v8-turbofan.json", &runner.ScorpSummary{
		VaultSHA256: "deadbeef", CorpusCount: 150, Passed: 150,
		CompileGeomeanMs: 1.5, InstGeomeanMs: 0.4, FirstGeomeanMs: 2.1, SteadyGeomeanMs: 3.2,
		RSSCompileBytes: 12 << 20, RSSInstBytes: 14 << 20, RSSFirstBytes: 15 << 20, RSSSteadyBytes: 16 << 20, PeakRSSBytes: 16 << 20,
		Workloads: map[string]runner.ScorpWorkloadEntry{"scorp/secret_prog_1": {Status: "ok"}},
	})
	patchScorp("wago-railshot.json", &runner.ScorpSummary{
		VaultSHA256: "deadbeef", CorpusCount: 150, Passed: 143, Failed: 7,
		CompileGeomeanMs: 2.0, InstGeomeanMs: 0.5, FirstGeomeanMs: 2.5, SteadyGeomeanMs: 4.0,
		RSSCompileBytes: 10 << 20, RSSInstBytes: 11 << 20, RSSFirstBytes: 12 << 20, RSSSteadyBytes: 13 << 20, PeakRSSBytes: 13 << 20,
		Workloads: map[string]runner.ScorpWorkloadEntry{"scorp/secret_prog_1": {Status: "ok"}},
	})

	srv, err := New(Config{
		DataDir: dir, AdaptersDir: filepath.Join(root, "engines"), CorporaDir: filepath.Join(root, "corpora"),
		FrontendDir: seedFixtureFrontend(t),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Private corpora + shared cohort: complete 150/150 engine gets populated values across all leader metrics;
	// incomplete 143/150 engine stays unavailable (incomplete-reference) instead of blanking out complete engines.
	for _, metric := range []string{"compile", "inst", "first", "steady", "rssAverage"} {
		req := httptest.NewRequest(http.MethodGet, "/api/aggregates?platform=darwin-arm64&corpora=private&cohort=shared&metric="+metric+"&engines=v8,wago-go", nil)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Fatalf("metric %s: HTTP %d %s", metric, rec.Code, body)
		}
		if strings.Contains(body, "secret_prog_1") {
			t.Fatalf("metric %s leaked individual scorp workload name", metric)
		}
		var resp struct {
			Cards []struct {
				Engine            string   `json:"engine"`
				Value             *float64 `json:"value"`
				Count             int      `json:"count"`
				UnavailableReason string   `json:"unavailableReason"`
			} `json:"cards"`
			Exclusions struct {
				TotalExcluded int `json:"totalExcluded"`
			} `json:"exclusions"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("metric %s unmarshal: %v", metric, err)
		}
		if resp.Exclusions.TotalExcluded != 0 {
			t.Fatalf("metric %s: expected 0 excluded, got %d", metric, resp.Exclusions.TotalExcluded)
		}
		byEng := map[string]struct {
			val    *float64
			count  int
			reason string
		}{}
		for _, c := range resp.Cards {
			byEng[c.Engine] = struct {
				val    *float64
				count  int
				reason string
			}{c.Value, c.Count, c.UnavailableReason}
		}
		v8 := byEng["v8"]
		if v8.val == nil || *v8.val <= 0 || v8.count != 150 {
			t.Fatalf("metric %s: expected v8 to have positive value and count=150, got %+v", metric, v8)
		}
		wago := byEng["wago-go"]
		if wago.val != nil || wago.count != 0 || wago.reason != "incomplete-reference" {
			t.Fatalf("metric %s: expected incomplete wago-go to be nil/0/incomplete-reference, got %+v", metric, wago)
		}
	}

	// 2. Private corpora + per-engine cohort: both engines get their own aggregate values.
	req := httptest.NewRequest(http.MethodGet, "/api/aggregates?platform=darwin-arm64&corpora=private&cohort=per-engine&metric=steady&engines=v8,wago-go", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "secret_prog_1") {
		t.Fatalf("per-engine private aggregates failed or leaked: HTTP %d", rec.Code)
	}
	var perEngResp struct {
		Cards []struct {
			Engine string   `json:"engine"`
			Value  *float64 `json:"value"`
			Count  int      `json:"count"`
		} `json:"cards"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &perEngResp); err != nil {
		t.Fatal(err)
	}
	for _, c := range perEngResp.Cards {
		if c.Engine == "wago-go" && (c.Value == nil || c.Count != 143) {
			t.Fatalf("expected wago-go per-engine count=143 with value, got %+v", c)
		}
	}

	// 3. All corpora (default) + shared cohort: combines public + private (scorp) for complete engines.
	allReq := httptest.NewRequest(http.MethodGet, "/api/aggregates?platform=darwin-arm64&corpora=all&cohort=shared&metric=steady&engines=v8,wago-go", nil)
	allRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(allRec, allReq)
	if allRec.Code != http.StatusOK || strings.Contains(allRec.Body.String(), "secret_prog_1") {
		t.Fatalf("all corpora aggregates failed or leaked: HTTP %d", allRec.Code)
	}
	var allResp struct {
		Cards []struct {
			Engine            string   `json:"engine"`
			Value             *float64 `json:"value"`
			Count             int      `json:"count"`
			UnavailableReason string   `json:"unavailableReason"`
		} `json:"cards"`
	}
	if err := json.Unmarshal(allRec.Body.Bytes(), &allResp); err != nil {
		t.Fatal(err)
	}
	for _, c := range allResp.Cards {
		if c.Engine == "v8" && (c.Value == nil || c.Count <= 150) {
			t.Fatalf("expected v8 in corpora=all to combine public+private (>150 workloads), got %+v", c)
		}
		if c.Engine == "wago-go" && (c.Value != nil || c.UnavailableReason != "incomplete-reference") {
			t.Fatalf("expected incomplete wago-go in corpora=all shared to be unavailable, got %+v", c)
		}
	}

	// 4. Matrix endpoint also never leaks individual scorp workloads.
	mReq := httptest.NewRequest(http.MethodGet, "/api/matrix?platform=darwin-arm64", nil)
	mRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusOK || strings.Contains(mRec.Body.String(), "secret_prog_1") {
		t.Fatalf("matrix failed or leaked individual scorp workload")
	}
}
