package stats

import (
	"math"
	"sort"
)

// DetectWarmup classifies an ordered iteration sequence from a single process launch
// following Barrett et al. ("Virtual Machine Warmup Blows Hot and Cold").
//
// It detects the earliest steady-state index `k` after which the tail remains within a
// tight tolerance of its final median and exhibits no significant trend.
// Returns (classification, steadyStartIndex).
func DetectWarmup(samples []float64) (WarmupClass, int) {
	n := len(samples)
	if n < 4 {
		return WarmupFlat, 0
	}

	// Tail reference: last third (at least 3 samples) defines candidate steady-state distribution.
	tailLen := max(3, n/3)
	tail := samples[n-tailLen:]
	tailSorted := make([]float64, len(tail))
	copy(tailSorted, tail)
	sort.Float64s(tailSorted)

	tailMed := Quantile(tailSorted, 0.5)
	tailIQR := Quantile(tailSorted, 0.75) - Quantile(tailSorted, 0.25)
	if tailMed <= 0 {
		return WarmupFlat, 0
	}

	// Check whether the tail itself is still drifting or unstable.
	tailMean, tailStd := MeanStd(tail)
	tailCV := 0.0
	if tailMean > 0 {
		tailCV = tailStd / tailMean
	}
	// Check monotonic drift inside the second half using split medians.
	half := n / 2
	midHalf := half + (n-half)/2
	firstQuarterTail := Median(samples[half:midHalf])
	lastQuarterTail := Median(samples[midHalf:])
	tailDrift := 0.0
	if firstQuarterTail > 0 {
		tailDrift = math.Abs(lastQuarterTail-firstQuarterTail) / firstQuarterTail
	}
	if tailCV > 0.20 || tailDrift > 0.12 {
		// Still moving or high noise in the tail -> never steadies.
		return WarmupNeverSteadies, half
	}

	// Tolerance band around tail median: max(5% of median, 2.5 * IQR).
	tol := math.Max(0.05*tailMed, 2.5*tailIQR)

	// Walk backward from the end to find the earliest index where samples stay inside the band
	// (allowing a single isolated GC/OS spike if the surrounding samples are inside).
	steadyIdx := 0
	for i := n - 1; i >= 0; i-- {
		if math.Abs(samples[i]-tailMed) > tol {
			// Check if it's an isolated single-point spike surrounded by steady points.
			isolated := i > 0 && i+1 < n &&
				math.Abs(samples[i-1]-tailMed) <= tol &&
				math.Abs(samples[i+1]-tailMed) <= tol
			if !isolated {
				steadyIdx = i + 1
				break
			}
		}
	}
	if steadyIdx > n-tailLen {
		steadyIdx = n - tailLen
	}

	// Compare initial segment vs steady segment to distinguish flat / warms_up / slows_down.
	headEnd := max(1, min(steadyIdx, n/3))
	if steadyIdx == 0 {
		headEnd = max(1, n/4)
	}
	headMed := Median(samples[:headEnd])
	steadyMed := Median(samples[steadyIdx:])
	if steadyMed <= 0 {
		return WarmupFlat, 0
	}
	relChange := (headMed - steadyMed) / steadyMed

	// > 8% faster after warmup -> warms_up; > 8% slower -> slows_down; else flat.
	if relChange > 0.08 {
		if steadyIdx == 0 {
			steadyIdx = headEnd
		}
		return WarmupWarmsUp, steadyIdx
	}
	if relChange < -0.08 {
		return WarmupSlowsDown, steadyIdx
	}
	return WarmupFlat, 0
}
