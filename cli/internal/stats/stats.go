// Package stats implements statistically rigorous benchmark summarization:
// - Barrett et al. warmup classification (flat / warms_up / slows_down / never_steadies)
// - Kalibera & Jones hierarchical bootstrap (95% CI across launches & iterations)
// - Coefficient of variation and instability flagging
// - Per-workload ratios with bootstrapped 95% CIs and ±2% tie equivalence bands
// - Category-weighted geometric means and bootstrapped rank intervals.
package stats

import (
	"math"
	"sort"
)

// WarmupClass classifies the iteration trajectory within a launch (Barrett et al.).
type WarmupClass string

const (
	WarmupFlat          WarmupClass = "flat"
	WarmupWarmsUp       WarmupClass = "warms_up"
	WarmupSlowsDown     WarmupClass = "slows_down"
	WarmupNeverSteadies WarmupClass = "never_steadies"
)

// CellSummary holds all per-cell summary statistics (one workload × runtime × phase).
type CellSummary struct {
	Median      float64     `json:"med"`
	Min         float64     `json:"min"`
	IQR         float64     `json:"iqr"`
	P95         float64     `json:"p95"`
	CI95        [2]float64  `json:"ci95"`
	CV          float64     `json:"cv"`
	Unstable    bool        `json:"unstable,omitempty"`
	Launches        int         `json:"launches"`
	SteadyN         int         `json:"n"`
	OutliersRemoved int         `json:"outliers_removed,omitempty"`
	Warmup          WarmupClass `json:"warmup,omitempty"`
	WarmupIndex     int         `json:"warmup_idx,omitempty"`
}

// FilterOutliers removes extreme jitter spikes outside the Tukey 1.5*IQR fence
// ([Q1 - 1.5*IQR, Q3 + 1.5*IQR]). Requires at least 5 samples and positive IQR,
// and caps removal at 25% of samples (always preserving at least 3 samples) so
// legitimate heavy-tailed or bimodal distributions are never distorted.
func FilterOutliers(xs []float64) ([]float64, int) {
	n := len(xs)
	if n < 5 {
		cp := make([]float64, n)
		copy(cp, xs)
		return cp, 0
	}
	sorted := make([]float64, n)
	copy(sorted, xs)
	sort.Float64s(sorted)

	q1 := Quantile(sorted, 0.25)
	q3 := Quantile(sorted, 0.75)
	iqr := q3 - q1
	if iqr <= 0 {
		cp := make([]float64, n)
		copy(cp, xs)
		return cp, 0
	}

	lo := q1 - 1.5*iqr
	hi := q3 + 1.5*iqr
	maxDrop := n / 4
	if n-maxDrop < 3 {
		maxDrop = n - 3
	}

	var kept []float64
	dropped := 0
	for _, v := range xs {
		if v < lo || v > hi {
			dropped++
		} else {
			kept = append(kept, v)
		}
	}
	if dropped == 0 || dropped > maxDrop || len(kept) < 3 {
		cp := make([]float64, n)
		copy(cp, xs)
		return cp, 0
	}
	return kept, dropped
}

// RelativeCIHalfWidth returns the ± relative half-width of a 95% confidence interval
// around the median: ((ci[1] - ci[0]) / 2) / median.
func RelativeCIHalfWidth(ci [2]float64, med float64) float64 {
	if med <= 0 {
		return math.Inf(1)
	}
	half := (ci[1] - ci[0]) / 2.0
	if half < 0 {
		half = 0
	}
	return half / med
}

// UnstableCVThreshold flags cells whose steady-state CV exceeds 15% so they are
// annotated rather than silently ranked.
const UnstableCVThreshold = 0.15

// TieBand defines the ±2% equivalence region around ratio 1.0 for win/loss/tie counts.
const TieBand = 0.02

// Quantile returns the linear-interpolated p-quantile (0 <= p <= 1) of a sorted slice.
func Quantile(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 || p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[n-1]
	}
	pos := p * float64(n-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

// Median returns the median of a slice without mutating the input.
func Median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	cp := make([]float64, len(xs))
	copy(cp, xs)
	sort.Float64s(cp)
	return Quantile(cp, 0.5)
}

// MeanStd returns arithmetic mean and sample standard deviation.
func MeanStd(xs []float64) (mean, std float64) {
	n := len(xs)
	if n == 0 {
		return 0, 0
	}
	for _, x := range xs {
		mean += x
	}
	mean /= float64(n)
	if n < 2 {
		return mean, 0
	}
	var sumSq float64
	for _, x := range xs {
		d := x - mean
		sumSq += d * d
	}
	std = math.Sqrt(sumSq / float64(n-1))
	return mean, std
}

// SummarizeLaunches computes the full statistical summary from multi-launch raw samples
// with Tukey IQR outlier trimming enabled.
func SummarizeLaunches(launches [][]float64, detectWarmup bool) CellSummary {
	return SummarizeLaunchesWithOptions(launches, detectWarmup, true)
}

// SummarizeLaunchesWithOptions computes the full statistical summary from multi-launch raw samples.
// Each element of launches is the ordered slice of timed iterations from one fresh process launch.
// If detectWarmup is true, steady-state detection (Barrett et al.) trims warmup iterations per launch.
// If trimOutliers is true, extreme jitter spikes outside the Tukey 1.5*IQR fence are excluded from summary stats.
func SummarizeLaunchesWithOptions(launches [][]float64, detectWarmup, trimOutliers bool) CellSummary {
	if len(launches) == 0 {
		return CellSummary{}
	}

	var steadyLaunches [][]float64
	var allSteady []float64
	classCounts := map[WarmupClass]int{}
	warmupSum := 0
	outliersRemoved := 0

	for _, run := range launches {
		if len(run) == 0 {
			continue
		}
		start := 0
		if detectWarmup && len(run) >= 4 {
			cls, idx := DetectWarmup(run)
			classCounts[cls]++
			start = idx
			warmupSum += idx
		} else {
			classCounts[WarmupFlat]++
		}
		if start >= len(run) {
			start = len(run) - 1
		}
		steady := run[start:]
		if trimOutliers && len(steady) >= 5 {
			filtered, dropped := FilterOutliers(steady)
			steady = filtered
			outliersRemoved += dropped
		}
		steadyLaunches = append(steadyLaunches, steady)
		allSteady = append(allSteady, steady...)
	}

	if len(allSteady) == 0 {
		return CellSummary{}
	}

	// For scalar-per-launch series (each launch has 1 sample), filter across launches.
	if trimOutliers && len(allSteady) == len(steadyLaunches) && len(allSteady) >= 5 {
		filtered, dropped := FilterOutliers(allSteady)
		if dropped > 0 {
			outliersRemoved += dropped
			allSteady = filtered
			steadyLaunches = make([][]float64, len(filtered))
			for i, v := range filtered {
				steadyLaunches[i] = []float64{v}
			}
		}
	}

	sorted := make([]float64, len(allSteady))
	copy(sorted, allSteady)
	sort.Float64s(sorted)

	med := Quantile(sorted, 0.5)
	minVal := sorted[0]
	iqr := Quantile(sorted, 0.75) - Quantile(sorted, 0.25)
	p95 := Quantile(sorted, 0.95)
	mean, std := MeanStd(allSteady)
	cv := 0.0
	if mean > 0 {
		cv = std / mean
	}

	ci := HierarchicalBootstrapCI(steadyLaunches, 1000, 42)
	warmupCls := dominantWarmupClass(classCounts)
	unstable := cv > UnstableCVThreshold || warmupCls == WarmupNeverSteadies

	avgWarmup := 0
	if len(steadyLaunches) > 0 {
		avgWarmup = int(math.Round(float64(warmupSum) / float64(len(steadyLaunches))))
	}

	return CellSummary{
		Median:          round2(med),
		Min:             round2(minVal),
		IQR:             round2(iqr),
		P95:             round2(p95),
		CI95:            [2]float64{round2(ci[0]), round2(ci[1])},
		CV:              round4(cv),
		Unstable:        unstable,
		Launches:        len(steadyLaunches),
		SteadyN:         len(allSteady),
		OutliersRemoved: outliersRemoved,
		Warmup:          warmupCls,
		WarmupIndex:     avgWarmup,
	}
}

// SummarizeScalars summarizes one scalar value per fresh launch (e.g. cold compile, instantiate, first call, e2e).
func SummarizeScalars(values []float64) CellSummary {
	return SummarizeScalarsWithOptions(values, true)
}

// SummarizeScalarsWithOptions summarizes one scalar value per fresh launch with configurable outlier trimming.
func SummarizeScalarsWithOptions(values []float64, trimOutliers bool) CellSummary {
	launches := make([][]float64, 0, len(values))
	for _, v := range values {
		launches = append(launches, []float64{v})
	}
	s := SummarizeLaunchesWithOptions(launches, false, trimOutliers)
	s.Warmup = ""
	return s
}

func dominantWarmupClass(counts map[WarmupClass]int) WarmupClass {
	if counts[WarmupNeverSteadies]*2 > totalCounts(counts) {
		return WarmupNeverSteadies
	}
	best := WarmupFlat
	bestN := -1
	for _, cls := range []WarmupClass{WarmupFlat, WarmupWarmsUp, WarmupSlowsDown, WarmupNeverSteadies} {
		if counts[cls] > bestN {
			bestN = counts[cls]
			best = cls
		}
	}
	return best
}

func totalCounts(m map[WarmupClass]int) int {
	t := 0
	for _, v := range m {
		t += v
	}
	return t
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
