package stats

import (
	"math"
	"math/rand"
	"sort"
)

// HierarchicalBootstrapCI computes a 95% confidence interval for the median using
// Kalibera & Jones hierarchical bootstrap: resample launches with replacement, then
// resample iterations within each selected launch with replacement.
func HierarchicalBootstrapCI(launches [][]float64, reps int, seed int64) [2]float64 {
	L := len(launches)
	if L == 0 {
		return [2]float64{0, 0}
	}
	totalLen := 0
	for _, run := range launches {
		totalLen += len(run)
	}
	if totalLen <= 1 {
		v := 0.0
		if totalLen == 1 {
			v = launches[0][0]
		}
		return [2]float64{v, v}
	}
	if reps < 100 {
		reps = 1000
	}

	rng := rand.New(rand.NewSource(seed))
	ests := make([]float64, reps)
	buf := make([]float64, 0, totalLen)

	for r := 0; r < reps; r++ {
		buf = buf[:0]
		for i := 0; i < L; i++ {
			run := launches[rng.Intn(L)]
			m := len(run)
			for j := 0; j < m; j++ {
				buf = append(buf, run[rng.Intn(m)])
			}
		}
		sort.Float64s(buf)
		ests[r] = Quantile(buf, 0.5)
	}
	sort.Float64s(ests)
	return [2]float64{Quantile(ests, 0.025), Quantile(ests, 0.975)}
}

// RatioComparison compares candidate A against baseline B on one workload using
// Kalibera & Jones hierarchical bootstrap on the ratio A / B.
// Ratio < 1.0 means A is faster (lower latency/memory); > 1.0 means A is slower.
type RatioComparison struct {
	Ratio   float64    `json:"ratio"`
	CI95    [2]float64 `json:"ci95"`
	Verdict string     `json:"verdict"` // "win" | "loss" | "tie"
}

// CompareRatio computes ratio A/B and its 95% bootstrap CI.
// A comparison is classified as "tie" whenever its 95% CI overlaps [1-TieBand, 1+TieBand].
func CompareRatio(launchesA, launchesB [][]float64, reps int, seed int64) RatioComparison {
	medA := flatMedian(launchesA)
	medB := flatMedian(launchesB)
	if medA <= 0 || medB <= 0 {
		return RatioComparison{Ratio: 0, Verdict: "tie"}
	}
	point := medA / medB
	if reps < 100 {
		reps = 1000
	}
	rng := rand.New(rand.NewSource(seed))
	ratios := make([]float64, reps)
	bufA := make([]float64, 0, 64)
	bufB := make([]float64, 0, 64)

	lA, lB := len(launchesA), len(launchesB)
	for r := 0; r < reps; r++ {
		bufA = sampleHierarchy(rng, launchesA, lA, bufA[:0])
		bufB = sampleHierarchy(rng, launchesB, lB, bufB[:0])
		sort.Float64s(bufA)
		sort.Float64s(bufB)
		mA := Quantile(bufA, 0.5)
		mB := Quantile(bufB, 0.5)
		if mB > 0 {
			ratios[r] = mA / mB
		} else {
			ratios[r] = point
		}
	}
	sort.Float64s(ratios)
	lo := Quantile(ratios, 0.025)
	hi := Quantile(ratios, 0.975)

	verdict := "tie"
	if hi < 1.0-TieBand {
		verdict = "win"
	} else if lo > 1.0+TieBand {
		verdict = "loss"
	}
	return RatioComparison{
		Ratio:   round4(point),
		CI95:    [2]float64{round4(lo), round4(hi)},
		Verdict: verdict,
	}
}

// CompareSummaryRatio estimates ratio & verdict from summary CIs when only summary JSON is loaded.
func CompareSummaryRatio(a, b CellSummary) RatioComparison {
	if a.Median <= 0 || b.Median <= 0 {
		return RatioComparison{Verdict: "tie"}
	}
	point := a.Median / b.Median
	lo := point
	hi := point
	if b.CI95[1] > 0 && a.CI95[0] > 0 {
		lo = a.CI95[0] / b.CI95[1]
	}
	if b.CI95[0] > 0 && a.CI95[1] > 0 {
		hi = a.CI95[1] / b.CI95[0]
	}
	verdict := "tie"
	if hi < 1.0-TieBand {
		verdict = "win"
	} else if lo > 1.0+TieBand {
		verdict = "loss"
	}
	return RatioComparison{
		Ratio:   round4(point),
		CI95:    [2]float64{round4(lo), round4(hi)},
		Verdict: verdict,
	}
}

// GeomeanCI computes the geometric mean of positive ratios and a bootstrap 95% CI over workloads.
func GeomeanCI(ratios []float64, reps int, seed int64) (gm float64, ci [2]float64) {
	clean := make([]float64, 0, len(ratios))
	for _, r := range ratios {
		if r > 0 && !math.IsNaN(r) && !math.IsInf(r, 0) {
			clean = append(clean, math.Log(r))
		}
	}
	n := len(clean)
	if n == 0 {
		return 0, [2]float64{0, 0}
	}
	sum := 0.0
	for _, l := range clean {
		sum += l
	}
	gm = math.Exp(sum / float64(n))
	if n == 1 {
		return round4(gm), [2]float64{round4(gm), round4(gm)}
	}
	if reps < 100 {
		reps = 1000
	}
	rng := rand.New(rand.NewSource(seed))
	ests := make([]float64, reps)
	for r := 0; r < reps; r++ {
		s := 0.0
		for i := 0; i < n; i++ {
			s += clean[rng.Intn(n)]
		}
		ests[r] = math.Exp(s / float64(n))
	}
	sort.Float64s(ests)
	return round4(gm), [2]float64{round4(Quantile(ests, 0.025)), round4(Quantile(ests, 0.975))}
}

// CategoryWeightedGeomean computes per-category geomeans, then takes the geomean of
// category geomeans (with bootstrap 95% CI across categories & workloads) so dense
// duplicate families cannot dominate the aggregate score.
func CategoryWeightedGeomean(byCategory map[string][]float64, reps int, seed int64) (overall float64, ci [2]float64, perCat map[string]float64) {
	perCat = make(map[string]float64, len(byCategory))
	cats := make([]string, 0, len(byCategory))
	catLogs := make([][]float64, 0, len(byCategory))

	for cat, vals := range byCategory {
		var logs []float64
		for _, v := range vals {
			if v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) {
				logs = append(logs, math.Log(v))
			}
		}
		if len(logs) == 0 {
			continue
		}
		cats = append(cats, cat)
	}
	sort.Strings(cats)

	sumCatMean := 0.0
	for _, cat := range cats {
		var logs []float64
		for _, v := range byCategory[cat] {
			if v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) {
				logs = append(logs, math.Log(v))
			}
		}
		catLogs = append(catLogs, logs)
		m := 0.0
		for _, l := range logs {
			m += l
		}
		m /= float64(len(logs))
		perCat[cat] = round4(math.Exp(m))
		sumCatMean += m
	}

	C := len(catLogs)
	if C == 0 {
		return 0, [2]float64{0, 0}, perCat
	}
	overall = math.Exp(sumCatMean / float64(C))
	if reps < 100 {
		reps = 1000
	}
	rng := rand.New(rand.NewSource(seed))
	ests := make([]float64, reps)
	for r := 0; r < reps; r++ {
		s := 0.0
		for i := 0; i < C; i++ {
			logs := catLogs[rng.Intn(C)]
			k := len(logs)
			cm := 0.0
			for j := 0; j < k; j++ {
				cm += logs[rng.Intn(k)]
			}
			s += cm / float64(k)
		}
		ests[r] = math.Exp(s / float64(C))
	}
	sort.Float64s(ests)
	return round4(overall), [2]float64{round4(Quantile(ests, 0.025)), round4(Quantile(ests, 0.975))}, perCat
}

// RankInterval holds bootstrapped [lowRank, highRank] (1-indexed, lower is better).
type RankInterval struct {
	Engine  string `json:"engine"`
	RankLow int    `json:"rank_low"`
	RankHi  int    `json:"rank_high"`
	Point   int    `json:"rank"`
}

// BootstrapRankIntervals bootstraps workloads to produce 95% rank intervals (e.g. "rank 2-4")
// instead of overconfident single-number ranks.
// engineWorkloads maps engineID -> workloadID -> positive ratio (lower is better).
func BootstrapRankIntervals(engineWorkloads map[string]map[string]float64, reps int, seed int64) map[string]RankInterval {
	engines := make([]string, 0, len(engineWorkloads))
	wlSet := map[string]bool{}
	for e, wmap := range engineWorkloads {
		if len(wmap) == 0 {
			continue
		}
		engines = append(engines, e)
		for w := range wmap {
			wlSet[w] = true
		}
	}
	sort.Strings(engines)
	workloads := make([]string, 0, len(wlSet))
	for w := range wlSet {
		workloads = append(workloads, w)
	}
	sort.Strings(workloads)

	E, W := len(engines), len(workloads)
	out := make(map[string]RankInterval, E)
	if E == 0 || W == 0 {
		return out
	}

	// Precompute log ratios matrix [E][W], NaN if missing.
	mat := make([][]float64, E)
	pointScores := make([]float64, E)
	for i, e := range engines {
		mat[i] = make([]float64, W)
		sum, cnt := 0.0, 0
		for j, w := range workloads {
			if v, ok := engineWorkloads[e][w]; ok && v > 0 {
				l := math.Log(v)
				mat[i][j] = l
				sum += l
				cnt++
			} else {
				mat[i][j] = math.NaN()
			}
		}
		if cnt > 0 {
			pointScores[i] = sum / float64(cnt)
		} else {
			pointScores[i] = math.Inf(1)
		}
	}
	pointOrder := rankOrder(pointScores)

	if reps < 100 {
		reps = 1000
	}
	rng := rand.New(rand.NewSource(seed))
	rankHist := make([][]float64, E)
	for i := range rankHist {
		rankHist[i] = make([]float64, reps)
	}
	scores := make([]float64, E)
	picked := make([]int, W)

	for r := 0; r < reps; r++ {
		for j := 0; j < W; j++ {
			picked[j] = rng.Intn(W)
		}
		for i := 0; i < E; i++ {
			sum, cnt := 0.0, 0
			for _, j := range picked {
				if !math.IsNaN(mat[i][j]) {
					sum += mat[i][j]
					cnt++
				}
			}
			if cnt > 0 {
				scores[i] = sum / float64(cnt)
			} else {
				scores[i] = math.Inf(1)
			}
		}
		ord := rankOrder(scores)
		for i := 0; i < E; i++ {
			rankHist[i][r] = float64(ord[i])
		}
	}

	for i, e := range engines {
		sort.Float64s(rankHist[i])
		lo := int(math.Round(Quantile(rankHist[i], 0.025)))
		hi := int(math.Round(Quantile(rankHist[i], 0.975)))
		if lo < 1 {
			lo = 1
		}
		if hi < lo {
			hi = lo
		}
		out[e] = RankInterval{
			Engine:  e,
			Point:   pointOrder[i],
			RankLow: lo,
			RankHi:  hi,
		}
	}
	return out
}

func rankOrder(scores []float64) []int {
	idx := make([]int, len(scores))
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(a, b int) bool { return scores[idx[a]] < scores[idx[b]] })
	ranks := make([]int, len(scores))
	for pos, i := range idx {
		ranks[i] = pos + 1
	}
	return ranks
}

func flatMedian(launches [][]float64) float64 {
	var all []float64
	for _, r := range launches {
		all = append(all, r...)
	}
	return Median(all)
}

func sampleHierarchy(rng *rand.Rand, launches [][]float64, L int, dst []float64) []float64 {
	for i := 0; i < L; i++ {
		run := launches[rng.Intn(L)]
		m := len(run)
		for j := 0; j < m; j++ {
			dst = append(dst, run[rng.Intn(m)])
		}
	}
	return dst
}
