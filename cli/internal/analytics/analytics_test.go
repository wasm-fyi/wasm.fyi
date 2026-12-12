package analytics

import (
	"context"
	"testing"
	"time"
)

func TestStoreRecordQueryAuthAndLive(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, "")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC()
	id1 := st.Identity(now, "198.51.100.10", "Chrome/130")
	id2 := st.Identity(now, "198.51.100.11", "Firefox/131")

	st.Enqueue(Input{
		IP: "198.51.100.10",
		Event: Event{
			At: now.Add(-1 * time.Second), ID: id1, Origin: 0, Pageview: true,
			Path: "/benchmarks", Referrer: "github.com", Device: "Desktop", Browser: "Chrome", Agent: "Chrome/130",
			Workload: "kernels/image-blur",
			City:     "San Francisco", Country: "United States", Lat: 37.8, Lon: -122.4, Geo: true,
		},
	})
	st.Enqueue(Input{
		IP: "198.51.100.11",
		Event: Event{
			At: now.Add(-1 * time.Second), ID: id2, Origin: 0, Pageview: true,
			Path: "/", Referrer: "Direct / none", Device: "Mobile", Browser: "Firefox", Agent: "Firefox/131",
		},
	})
	st.Enqueue(Input{
		IP: "198.51.100.10",
		Event: Event{
			At: now.Add(-1 * time.Second), ID: id1, Origin: 0, API: true, Status: 200,
			Method: "GET", Path: "/api/table", Agent: "Chrome/130", Browser: "Chrome",
			Runtime: "wago-go", Down: 12000, Up: 0, MS: 14.5,
		},
	})
	st.Enqueue(Input{
		IP: "203.0.113.5",
		Event: Event{
			At: now.Add(-1 * time.Second), Origin: 1, API: true, Status: 200,
			Method: "GET", Path: "/api/v1/index.json", Agent: "curl/8", Network: "AS15169 Google",
			Down: 4096, Up: 128, MS: 8.2,
		},
	})
	st.Enqueue(Input{
		IP: "203.0.113.9",
		Event: Event{
			At: now.Add(-1 * time.Second), Origin: 2, API: true, Status: 500,
			Method: "GET", Path: "/llms.txt", Agent: "ClaudeBot/1", Network: "AS16509 Amazon",
			Down: 512, Up: 0, MS: 45.0,
		},
	})
	st.Flush()

	ctx := context.Background()
	tot, err := st.Totals(ctx)
	if err != nil {
		t.Fatalf("Totals: %v", err)
	}
	if tot.Visitors != 2 || tot.Pageviews != 2 || tot.APIRequests != 3 || tot.Clients != 1 {
		t.Fatalf("unexpected totals: %+v", tot)
	}
	if tot.TotalDown != 16608 || tot.TotalUp != 128 {
		t.Fatalf("unexpected byte totals: down=%d up=%d", tot.TotalDown, tot.TotalUp)
	}

	for _, rng := range []string{"1h", "24h", "7d", "30d"} {
		an, err := st.Analytics(ctx, rng, now)
		if err != nil {
			t.Fatalf("Analytics(%s): %v", rng, err)
		}
		if len(an.KPIs) != 8 {
			t.Fatalf("Analytics(%s): want 8 KPIs, got %d", rng, len(an.KPIs))
		}
		for _, k := range an.KPIs {
			if !k.Available {
				t.Errorf("KPI %s should be available", k.Key)
			}
		}
		if an.StatusBreakdown.S2xx != 2 || an.StatusBreakdown.S5xx != 1 {
			t.Errorf("Analytics(%s): unexpected status breakdown %+v", rng, an.StatusBreakdown)
		}
		if len(an.Log) != 3 {
			t.Errorf("Analytics(%s): want 3 log entries, got %d", rng, len(an.Log))
		}
		if len(an.Clients) != 2 {
			t.Errorf("Analytics(%s): want 2 clients, got %d", rng, len(an.Clients))
		}
		if len(an.Runtimes) != 1 || an.Runtimes[0].Label != "wago-go" {
			t.Errorf("Analytics(%s): unexpected runtimes %+v", rng, an.Runtimes)
		}
		if len(an.Workloads) != 1 || an.Workloads[0].Label != "kernels/image-blur" {
			t.Errorf("Analytics(%s): unexpected workloads %+v", rng, an.Workloads)
		}
	}

	for _, win := range []string{"1h", "1d", "1w", "1m"} {
		bw, err := st.Bandwidth(ctx, win, now)
		if err != nil {
			t.Fatalf("Bandwidth(%s): %v", win, err)
		}
		if bw.Down != 16608 || bw.Up != 128 {
			t.Errorf("Bandwidth(%s): unexpected bytes down=%d up=%d", win, bw.Down, bw.Up)
		}
	}

	live := st.Live(now)
	if live.Rate.Down != 16608 || live.RPS.Total != 5 || live.RPS.Errors != 1 {
		t.Errorf("unexpected live snapshot: %+v", live)
	}
	if len(live.Pings) != 1 || live.Pings[0].City != "San Francisco" {
		t.Errorf("expected live ping for San Francisco, got %+v", live.Pings)
	}
	if len(live.Recent) != 3 {
		t.Errorf("expected 3 live recent entries, got %d", len(live.Recent))
	}

	// Auth pinning and revocation
	allowed, err := st.Allow(ctx, []string{"JairusSW"}, "jairussw", 42)
	if err != nil || !allowed {
		t.Fatalf("Allow failed: allowed=%v err=%v", allowed, err)
	}
	if !st.Pinned(ctx, []string{"JairusSW"}, 42) {
		t.Fatal("expected ID 42 to be pinned")
	}
	allowedOther, err := st.Allow(ctx, []string{"JairusSW"}, "JairusSW", 99)
	if err != nil || allowedOther {
		t.Fatalf("expected renamed alias impersonator to be rejected: allowed=%v err=%v", allowedOther, err)
	}
	if st.Revoked(ctx, "nonce-1") {
		t.Fatal("nonce-1 should not be revoked yet")
	}
	if err := st.Revoke(ctx, "nonce-1", now.Add(time.Hour).Unix()); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if !st.Revoked(ctx, "nonce-1") {
		t.Fatal("nonce-1 should be revoked")
	}
	if st.DBSizeBytes() <= 0 {
		t.Fatal("expected DBSizeBytes > 0")
	}
}

func TestPrivacyHelpers(t *testing.T) {
	cases := map[string]string{
		"/":                                "/other", // handled separately below
		"/benchmarks":                      "/benchmarks",
		"/bench/kernels/image-blur":        "/bench/…",
		"/runs/abc123":                     "/runs/…",
		"/api/table":                       "/api/table",
		"/api/v1/index.json":               "/api/v1/index.json",
		"/api/v1/summary/linux-amd64.json": "/api/v1/summary/…",
		"/api/v1/results/linux-amd64/v8.json": "/api/v1/results/…",
		"/api/v1/raw/linux-amd64/v8.json":     "/api/v1/raw/…",
		"/api/v1/history/linux-amd64.json":    "/api/v1/history/…",
		"/llms.txt":                        "/llms.txt",
		"/corpora/wasm/kernels/blur.wasm":  "/corpora/…",
		"/install.sh":                      "/install.sh",
		"/cli/abc/wasmfyi.tar.gz":          "/cli/…",
		"/random-secret-path":              "/other",
	}
	cases["/"] = "/"
	for in, want := range cases {
		if got := CleanPath(in); got != want {
			t.Errorf("CleanPath(%q) = %q, want %q", in, got, want)
		}
	}
	if got := ExtractRuntimeFromPath("/api/v1/results/darwin-arm64/wago-railshot.json"); got != "wago-railshot" {
		t.Errorf("ExtractRuntimeFromPath got %q", got)
	}
	if got := ExtractWorkloadFromPage("/bench/kernels/image-blur"); got != "kernels/image-blur" {
		t.Errorf("ExtractWorkloadFromPage got %q", got)
	}
}
