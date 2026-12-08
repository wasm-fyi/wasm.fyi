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
		AdaptersDir:   filepath.Join(root, "adapters"),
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
		AdaptersDir:   filepath.Join(root, "adapters"),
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
		{"/api/table?corpus=features", 200, `"features/gc/declared"`, "baked"},
		{"/api/aggregates?metric=steady", 200, `"cards"`, "baked"},
		{"/api/aggregates?metrics=compile,steady&average=both", 200, `"items"`, "baked"},
		{"/api/history/summary?metric=exec", 200, `"lanes"`, "baked"},
		{"/api/history/comparison?metric=exec&fromDate=2026-07-05&toDate=2026-11-29", 200, `"ratio"`, "baked"},
		{"/api/history/report?metric=exec&engine=wago&fromDate=2026-07-05&toDate=2026-11-29", 200, `"workload"`, "baked"},
		{"/api/history/report?metric=exec&engine=wago-go&fromDate=2026-07-05&toDate=2026-11-29", 200, `"workload"`, "baked"},
		{"/healthz", 200, `"ok":true`, ""},
		{"/api/v1/index.json", 200, `"corpora_count":163`, "baked"},
		{"/api/v1/engines.json", 200, `"wasmtime"`, "baked"},
		{"/api/v1/features.json", 200, `"-W gc=y"`, "baked"},
		{"/api/v1/corpora.json", 200, `"wasm_version":"1.0"`, "baked"},
		{"/api/v1/schedules.json", 200, `"wago-main-mac"`, "live"},
		{"/api/v1/summary/darwin-arm64.json", 200, `"cat_weighted_ratio"`, "baked"},
		{"/api/v1/summary/darwin-arm64.json?metric=compile", 200, `"metric":"compile"`, "baked"},
		{"/api/v1/raw/darwin-arm64/wago-railshot.json", 200, `"steady_runs"`, "raw"},
		{"/api/v1/history/darwin-arm64.json", 200, `"points"`, "baked"},
		{"/corpora/manifest.json", 200, `"kernels/image-blur"`, ""},
		{"/corpora/wasm/kernels/image-blur.wasm", 200, "\x00asm", ""},
		{"/corpora/wasm/polybench/polybench-gemm.wasm", 200, "\x00asm", ""},
		{"/corpora/wasm/realworld/net-http1-parse.wasm", 200, "\x00asm", ""},
		{"/llms.txt", 200, "/api/v1/index.json", "baked"},
		{"/llms-full.txt", 200, "Cat-Weighted Ratio", "baked"},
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
