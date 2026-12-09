package stats

import "testing"

func TestDetectWarmup(t *testing.T) {
	// Tiered JIT (e.g. V8 Liftoff -> TurboFan): fast drop then steady.
	tiered := []float64{2200, 195, 198, 194, 196, 195, 197, 194, 195, 196}
	cls, idx := DetectWarmup(tiered)
	if cls != WarmupWarmsUp {
		t.Fatalf("expected warms_up, got %s (idx=%d)", cls, idx)
	}
	if idx < 1 || idx > 3 {
		t.Fatalf("expected warmup index 1..3, got %d", idx)
	}

	// Flat AOT/compiler: immediate steady state.
	flat := []float64{101, 100, 102, 99, 100, 101, 100, 99, 101, 100}
	cls, idx = DetectWarmup(flat)
	if cls != WarmupFlat || idx != 0 {
		t.Fatalf("expected flat@0, got %s@%d", cls, idx)
	}

	// Slows down: thermal/GC degradation.
	slow := []float64{100, 102, 130, 150, 152, 151, 149, 150, 151, 150}
	cls, _ = DetectWarmup(slow)
	if cls != WarmupSlowsDown {
		t.Fatalf("expected slows_down, got %s", cls)
	}

	// Never steadies: wildly oscillating tail.
	noisy := []float64{100, 250, 80, 300, 90, 280, 75, 310, 85, 295}
	cls, _ = DetectWarmup(noisy)
	if cls != WarmupNeverSteadies {
		t.Fatalf("expected never_steadies, got %s", cls)
	}
}

func TestHierarchicalBootstrapAndTieBand(t *testing.T) {
	a := [][]float64{{100, 101, 99}, {102, 100, 101}, {99, 100, 100}}
	b := [][]float64{{101, 100, 100}, {100, 101, 99}, {101, 100, 100}}
	cmp := CompareRatio(a, b, 500, 42)
	if cmp.Verdict != "tie" {
		t.Fatalf("expected tie within ±2%% band, got %+v", cmp)
	}

	fast := [][]float64{{50, 51, 49}, {50, 50, 51}, {49, 50, 50}}
	cmp2 := CompareRatio(fast, b, 500, 42)
	if cmp2.Verdict != "win" || cmp2.Ratio >= 0.6 {
		t.Fatalf("expected clear win ~0.5, got %+v", cmp2)
	}
}

func TestCategoryWeightedGeomeanAndRankIntervals(t *testing.T) {
	byCat := map[string][]float64{
		"Crypto": {0.5, 0.5, 0.5, 0.5, 0.5, 0.5}, // 6 workloads
		"Audio":  {2.0},                          // 1 workload
	}
	overall, _, perCat := CategoryWeightedGeomean(byCat, 500, 42)
	// Equal category weighting: sqrt(0.5 * 2.0) == 1.0!
	if overall < 0.99 || overall > 1.01 {
		t.Fatalf("expected category-weighted geomean ~1.0, got %.4f (perCat=%v)", overall, perCat)
	}

	ranks := BootstrapRankIntervals(map[string]map[string]float64{
		"fast": {"w1": 0.5, "w2": 0.5, "w3": 0.5},
		"mid":  {"w1": 1.0, "w2": 1.0, "w3": 1.0},
		"slow": {"w1": 2.0, "w2": 2.0, "w3": 2.0},
	}, 500, 42)
	if ranks["fast"].RankLow != 1 || ranks["fast"].RankHi != 1 {
		t.Fatalf("expected fast rank 1-1, got %+v", ranks["fast"])
	}
	if ranks["slow"].RankLow != 3 || ranks["slow"].RankHi != 3 {
		t.Fatalf("expected slow rank 3-3, got %+v", ranks["slow"])
	}
}

func TestFilterOutliersAndRelativeCI(t *testing.T) {
	// One extreme OS spike (9999) among clean ~100ms samples should be trimmed.
	samples := []float64{100, 101, 99, 102, 100, 98, 101, 9999}
	kept, dropped := FilterOutliers(samples)
	if dropped != 1 || len(kept) != 7 {
		t.Fatalf("expected 1 outlier dropped (len 7), got dropped=%d len=%d", dropped, len(kept))
	}

	s := SummarizeScalarsWithOptions(samples, true)
	if s.OutliersRemoved != 1 {
		t.Fatalf("expected OutliersRemoved=1, got %d", s.OutliersRemoved)
	}
	rel := RelativeCIHalfWidth(s.CI95, s.Median)
	if rel > 0.05 {
		t.Fatalf("expected tight relative CI half-width <= 5%% after outlier trim, got %.4f", rel)
	}
}
