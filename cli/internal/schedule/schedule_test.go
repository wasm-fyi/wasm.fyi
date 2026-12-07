package schedule

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCronParseAndNext(t *testing.T) {
	spec, err := ParseCron("30 3 * * 1-5")
	if err != nil {
		t.Fatalf("ParseCron: %v", err)
	}
	// Sunday 2026-12-06 04:00 UTC -> next weekday is Monday 2026-12-07 03:30 UTC
	base := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	got := spec.Next(base)
	want := time.Date(2026, 12, 7, 3, 30, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("Next(%v) = %v, want %v", base, got, want)
	}

	stepSpec, err := ParseCron("*/15 * * * *")
	if err != nil {
		t.Fatalf("ParseCron step: %v", err)
	}
	t0 := time.Date(2026, 12, 6, 10, 14, 20, 0, time.UTC)
	if next := stepSpec.Next(t0); !next.Equal(time.Date(2026, 12, 6, 10, 15, 0, 0, time.UTC)) {
		t.Fatalf("step Next = %v", next)
	}

	if _, err := ParseCron("invalid cron"); err == nil {
		t.Fatal("expected error for invalid cron")
	}
}

func TestConfigRoundTripAndExport(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "schedules.json")
	cfg := &Config{Schema: 1}
	err := cfg.Upsert(Schedule{
		ID:             "wago-main-mac",
		Name:           "Wago main daily (Mac)",
		Enabled:        true,
		Cron:           "0 3 * * *",
		Host:           "local",
		Engines:        []string{"wago-railshot"},
		EngineRefs:     map[string]string{"wago": "main"},
		Corpora:        "all",
		Launches:       10,
		Iters:          10,
		PlannedMinutes: 5,
		LockWrapper:    "~/benchmark-lock.py",
	})
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(loaded.Schedules) != 1 || loaded.Schedules[0].EngineRefs["wago"] != "main" {
		t.Fatalf("unexpected loaded config: %+v", loaded)
	}

	for _, format := range []string{"cron", "launchd", "systemd", "gha"} {
		out, err := Export(loaded, format, "/usr/local/bin/wasmfyi", "/repo", path)
		if err != nil {
			t.Fatalf("Export(%s): %v", format, err)
		}
		if !strings.Contains(out, "wasmfyi") {
			t.Fatalf("Export(%s) missing binary reference: %s", format, out)
		}
	}
}
