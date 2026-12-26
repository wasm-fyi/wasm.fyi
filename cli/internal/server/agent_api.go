package server

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/wasm-fyi/wasm.fyi/cli/internal/adapter"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/data"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/runner"
)

// resolveV1Machine resolves a machine identifier or canonical slug (e.g.
// "official-apple-m4-max" or "darwin-arm64") into its internal machine ID.
func resolveV1Machine(ds *data.Dataset, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ds.DefaultMachineID()
	}
	if _, ok := ds.Latest[raw]; ok {
		return raw
	}
	low := strings.ToLower(raw)
	for mid, spec := range ds.MachineSpecs {
		if strings.ToLower(spec.Slug) == low || strings.ToLower(spec.ID) == low {
			return mid
		}
	}
	// Accept short slug without tier prefix (e.g. "apple-m4-max" -> "official-apple-m4-max").
	for mid, spec := range ds.MachineSpecs {
		if strings.HasSuffix(strings.ToLower(spec.Slug), "-"+low) {
			return mid
		}
	}
	return ""
}

func machineSlugFor(ds *data.Dataset, mid string) string {
	if spec, ok := ds.MachineSpecs[mid]; ok && spec.Slug != "" {
		return spec.Slug
	}
	return mid
}

func adapterIndex(ds *data.Dataset) map[string]adapter.Manifest {
	out := make(map[string]adapter.Manifest, len(ds.Adapters))
	for _, a := range ds.Adapters {
		if a != nil {
			out[a.ID] = *a
		}
	}
	return out
}

func engineMatchesLang(langFilter, adapterLang string) bool {
	if langFilter == "" || strings.EqualFold(langFilter, "all") {
		return true
	}
	lf := strings.ToLower(strings.TrimSpace(langFilter))
	al := strings.ToLower(strings.TrimSpace(adapterLang))
	if lf == "c/c++" || lf == "c" || lf == "c++" {
		return al == "c" || al == "c++" || al == "c/c++" || al == "c++ / c" || strings.Contains(al, "c++")
	}
	return al == lf || strings.Contains(al, lf)
}

func engineIsInterpreter(rep *runner.EngineReport) bool {
	k := strings.ToLower(rep.Engine.Kind)
	be := strings.ToLower(rep.Engine.Backend)
	return k == "interpreter" || strings.Contains(be, "interp") || strings.Contains(be, "int")
}

func extractV1ComparePublic(wr runner.WorkloadResult, metric string) float64 {
	if wr.Status != "ok" || !wr.ChecksumOK {
		return 0
	}
	switch metric {
	case "rss_compile", "rssCompile":
		if v := wr.BaselineRSS + wr.CompileRSSDelta; v > 0 {
			return float64(v)
		}
		return 0
	case "rss_inst", "rssInst":
		if v := wr.BaselineRSS + wr.InstRSSDelta; v > 0 {
			return float64(v)
		}
		return 0
	case "rss_average", "rssAverage":
		sum, n := 0.0, 0
		for _, v := range []int64{wr.BaselineRSS + wr.CompileRSSDelta, wr.BaselineRSS + wr.InstRSSDelta, wr.PeakRSS, wr.PeakRSS} {
			if v > 0 {
				sum += float64(v)
				n++
			}
		}
		if n > 0 {
			return sum / float64(n)
		}
		return 0
	default:
		v, _ := data.ExtractMetric(wr, metric)
		return v
	}
}

func extractV1CompareScorp(sc *runner.ScorpSummary, metric, agg string) float64 {
	if sc == nil || sc.Passed <= 0 {
		return 0
	}
	switch metric {
	case "rss_compile", "rssCompile":
		if sc.RSSCompileBytes > 0 {
			return float64(sc.RSSCompileBytes)
		}
		return float64(sc.PeakRSSBytes)
	case "rss_inst", "rssInst":
		if sc.RSSInstBytes > 0 {
			return float64(sc.RSSInstBytes)
		}
		return float64(sc.PeakRSSBytes)
	case "rss":
		if sc.RSSSteadyBytes > 0 {
			return float64(sc.RSSSteadyBytes)
		}
		return float64(sc.PeakRSSBytes)
	case "rss_average", "rssAverage":
		sum, n := 0.0, 0
		for _, v := range []int64{sc.RSSCompileBytes, sc.RSSInstBytes, sc.RSSFirstBytes, sc.RSSSteadyBytes} {
			if v > 0 {
				sum += float64(v)
				n++
			}
		}
		if n > 0 {
			return sum / float64(n)
		}
		return float64(sc.PeakRSSBytes)
	case "compile":
		ms := sc.CompileGeomeanMs
		if agg == "mean" && sc.CompileMeanMs > 0 {
			ms = sc.CompileMeanMs
		}
		return ms * 1e6
	case "inst":
		ms := sc.InstGeomeanMs
		if agg == "mean" && sc.InstMeanMs > 0 {
			ms = sc.InstMeanMs
		}
		return ms * 1e6
	case "first":
		ms := sc.FirstGeomeanMs
		if agg == "mean" && sc.FirstMeanMs > 0 {
			ms = sc.FirstMeanMs
		}
		if ms <= 0 {
			ms = sc.SteadyGeomeanMs
			if agg == "mean" && sc.SteadyMeanMs > 0 {
				ms = sc.SteadyMeanMs
			}
		}
		return ms * 1e6
	case "e2e":
		return sc.E2EGeomeanMs * 1e6
	default:
		ms := sc.SteadyGeomeanMs
		if agg == "mean" && sc.SteadyMeanMs > 0 {
			ms = sc.SteadyMeanMs
		}
		return ms * 1e6
	}
}

func metricUnit(metric string) string {
	switch metric {
	case "rss", "rss_delta", "rss_compile", "rssCompile", "rss_inst", "rssInst", "rss_average", "rssAverage":
		return "bytes"
	case "compile_us_per_kb":
		return "us/KiB"
	default:
		return "ns"
	}
}

// handleV1Compare serves GET /api/v1/compare — a query-oriented comparison endpoint for agents.
func (s *Server) handleV1Compare(w http.ResponseWriter, r *http.Request, snap *bakedSnapshot) {
	ds := snap.dataset
	q := r.URL.Query()
	mid := resolveV1Machine(ds, q.Get("machine"))
	if mid == "" || len(ds.Latest[mid]) == 0 {
		http.Error(w, `{"error":"machine not found"}`, http.StatusNotFound)
		return
	}
	metric := q.Get("metric")
	if metric == "" {
		metric = "steady"
	}
	corpora := strings.ToLower(strings.TrimSpace(q.Get("corpora")))
	if corpora == "" {
		corpora = strings.ToLower(strings.TrimSpace(q.Get("cohort")))
	}
	if corpora != "public" && corpora != "private" && corpora != "all" {
		corpora = "public"
	}
	agg := strings.ToLower(strings.TrimSpace(q.Get("aggregation")))
	if agg != "mean" {
		agg = "geomean"
	}
	coverage := strings.ToLower(strings.TrimSpace(q.Get("coverage")))
	if coverage != "per-engine" {
		coverage = "intersection"
	}
	invParam := strings.ToLower(strings.TrimSpace(q.Get("invocation")))
	if invParam == "" {
		if coverage == "intersection" {
			invParam = "match"
		} else {
			invParam = "any"
		}
	}
	switch invParam {
	case "match", "embedded", "aot", "cli", "any":
	default:
		invParam = "match"
	}
	execFilter := strings.ToLower(strings.TrimSpace(q.Get("exec")))
	langFilter := strings.TrimSpace(q.Get("lang"))
	catFilter := strings.ToLower(strings.TrimSpace(q.Get("category")))
	baselineParam := strings.TrimSpace(q.Get("baseline"))

	var wantedEngines map[string]bool
	if ep := strings.TrimSpace(q.Get("engines")); ep != "" {
		wantedEngines = map[string]bool{}
		for _, tok := range strings.Split(ep, ",") {
			tok = strings.TrimSpace(tok)
			if tok != "" {
				wantedEngines[strings.ToLower(tok)] = true
			}
		}
	}

	adaptersByID := adapterIndex(ds)
	wlCats := map[string]string{}
	manifestSHA := map[string]string{}
	if ds.Corpus != nil {
		for _, cw := range ds.Corpus.Workloads {
			if strings.HasPrefix(cw.ID, "calls/") {
				continue
			}
			wlCats[cw.ID] = strings.ToLower(cw.Category)
			manifestSHA[cw.ID] = strings.ToLower(strings.TrimSpace(cw.SHA256))
		}
	}

	normInv := func(inv string) string {
		inv = strings.ToLower(strings.TrimSpace(inv))
		if inv == "" {
			return "embedded"
		}
		return inv
	}

	reports := ds.Latest[mid]
	selectedIDs := make([]string, 0, len(reports))
	for eid, rep := range reports {
		if len(wantedEngines) > 0 {
			uiID := strings.ToLower(mapEngineToUI(eid))
			if !wantedEngines[strings.ToLower(eid)] && !wantedEngines[uiID] && !wantedEngines[strings.ToLower(rep.Engine.Adapter)] {
				continue
			}
		}
		if execFilter == "compiler" && engineIsInterpreter(rep) {
			continue
		}
		if execFilter == "interpreter" && !engineIsInterpreter(rep) {
			continue
		}
		if langFilter != "" {
			ad := adaptersByID[rep.Engine.Adapter]
			if !engineMatchesLang(langFilter, ad.Language) {
				continue
			}
		}
		selectedIDs = append(selectedIDs, eid)
	}
	sort.Strings(selectedIDs)

	type excludedEngine struct {
		EngineID           string `json:"engine_id"`
		Reason             string `json:"reason"`
		Invocation         string `json:"invocation"`
		RequiredInvocation string `json:"required_invocation,omitempty"`
	}
	excludedEngines := []excludedEngine{}
	warnings := []string{}
	requiredInvocation := ""
	invocationConflict := false
	invocationMatched := true

	if len(selectedIDs) > 0 && invParam != "any" {
		if invParam == "embedded" || invParam == "aot" || invParam == "cli" {
			requiredInvocation = invParam
		} else {
			// invParam == "match": require all compared engines to share the same invocation contract.
			invCounts := map[string]int{}
			for _, eid := range selectedIDs {
				invCounts[normInv(reports[eid].Engine.Invocation)]++
			}
			if len(invCounts) == 1 {
				for inv := range invCounts {
					requiredInvocation = inv
				}
			} else if len(invCounts) > 1 {
				// If a baseline engine is in the selected set, lock to its invocation contract.
				baseInv := ""
				if baselineParam != "" {
					for _, eid := range selectedIDs {
						if strings.EqualFold(eid, baselineParam) || strings.EqualFold(mapEngineToUI(eid), baselineParam) {
							baseInv = normInv(reports[eid].Engine.Invocation)
							break
						}
					}
				}
				if baseInv != "" {
					requiredInvocation = baseInv
				} else if len(wantedEngines) == 0 {
					// Broad query without explicit engines=: lock to the dominant invocation contract (tie-break: embedded > aot > cli).
					bestInv, bestN := "", -1
					invPriority := func(inv string) int {
						switch inv {
						case "embedded":
							return 0
						case "aot":
							return 1
						case "cli":
							return 2
						default:
							return 3
						}
					}
					for inv, n := range invCounts {
						if n > bestN || (n == bestN && (invPriority(inv) < invPriority(bestInv) || (invPriority(inv) == invPriority(bestInv) && inv < bestInv))) {
							bestInv, bestN = inv, n
						}
					}
					requiredInvocation = bestInv
				} else {
					// Explicitly enumerated engines have conflicting invocation contracts: refuse to silently rank mixed contracts.
					invocationConflict = true
					invocationMatched = false
					invList := make([]string, 0, len(invCounts))
					for inv := range invCounts {
						invList = append(invList, inv)
					}
					sort.Strings(invList)
					for _, eid := range selectedIDs {
						excludedEngines = append(excludedEngines, excludedEngine{
							EngineID:   eid,
							Reason:     "invocation_contract_mismatch",
							Invocation: normInv(reports[eid].Engine.Invocation),
						})
					}
					warnings = append(warnings, fmt.Sprintf("Explicitly requested engines have incompatible invocation contracts (%s); filter to a single invocation contract or pass invocation=any to opt into cross-contract comparison.", strings.Join(invList, " vs ")))
					selectedIDs = nil
				}
			}
		}

		if requiredInvocation != "" && len(selectedIDs) > 0 {
			kept := make([]string, 0, len(selectedIDs))
			for _, eid := range selectedIDs {
				inv := normInv(reports[eid].Engine.Invocation)
				if inv != requiredInvocation {
					excludedEngines = append(excludedEngines, excludedEngine{
						EngineID:           eid,
						Reason:             "invocation_contract_mismatch",
						Invocation:         inv,
						RequiredInvocation: requiredInvocation,
					})
					continue
				}
				kept = append(kept, eid)
			}
			selectedIDs = kept
		}
	} else if len(selectedIDs) > 0 {
		invSet := map[string]bool{}
		for _, eid := range selectedIDs {
			invSet[normInv(reports[eid].Engine.Invocation)] = true
		}
		if len(invSet) == 1 {
			for inv := range invSet {
				requiredInvocation = inv
			}
		} else {
			invocationMatched = false
			invList := make([]string, 0, len(invSet))
			for inv := range invSet {
				invList = append(invList, inv)
			}
			sort.Strings(invList)
			warnings = append(warnings, fmt.Sprintf("Cross-invocation comparison enabled (invocation=any): engines span multiple invocation contracts (%s).", strings.Join(invList, ", ")))
		}
	}

	perEngVals := make(map[string]map[string]float64, len(selectedIDs))
	perEngHash := make(map[string]map[string]string, len(selectedIDs))
	scorpWeight := make(map[string]int, len(selectedIDs))
	candidatePublicSet := map[string]bool{}
	if corpora != "private" {
		for wid := range manifestSHA {
			if catFilter != "" && wlCats[wid] != catFilter {
				continue
			}
			candidatePublicSet[wid] = true
		}
	}

	for _, eid := range selectedIDs {
		rep := reports[eid]
		m := map[string]float64{}
		hm := map[string]string{}
		if corpora != "private" {
			for wid, wr := range rep.Results {
				if strings.HasPrefix(wid, "calls/") {
					continue
				}
				if catFilter != "" && wlCats[wid] != catFilter {
					continue
				}
				candidatePublicSet[wid] = true
				if v := extractV1ComparePublic(wr, metric); v > 0 {
					m[wid] = v
					hm[wid] = strings.ToLower(strings.TrimSpace(wr.WasmSHA256))
				}
			}
		}
		if corpora != "public" && catFilter == "" && scorpEnabled() && rep.Scorp != nil && rep.Scorp.Passed > 0 {
			if v := extractV1CompareScorp(rep.Scorp, metric, agg); v > 0 {
				m["scorp/aggregate"] = v
				scorpWeight[eid] = rep.Scorp.Passed
			}
		}
		perEngVals[eid] = m
		perEngHash[eid] = hm
	}

	type excludedWorkload struct {
		Workload       string            `json:"workload"`
		Reason         string            `json:"reason"`
		RowCount       int               `json:"row_count"`
		Hashes         map[string]string `json:"hashes,omitempty"`
		MissingEngines []string          `json:"missing_engines,omitempty"`
		Details        string            `json:"details,omitempty"`
	}
	excludedWorkloads := []excludedWorkload{}
	excludedByReason := map[string]int{}
	totalExcludedRows := 0
	matchedPublicCount := 0
	excludedPublicCount := 0
	candidatePrivateCount := 0
	matchedPrivateCount := 0
	excludedPrivateCount := 0
	staleVsManifestCount := 0

	var sharedWids []string
	if coverage == "intersection" && len(selectedIDs) > 0 {
		var nonEmpty []string
		for _, eid := range selectedIDs {
			if len(perEngVals[eid]) > 0 {
				nonEmpty = append(nonEmpty, eid)
			}
		}
		if len(nonEmpty) > 0 {
			// Evaluate every candidate public application workload for presence + exact Wasm SHA-256 identity.
			if corpora != "private" {
				candPub := make([]string, 0, len(candidatePublicSet))
				for wid := range candidatePublicSet {
					candPub = append(candPub, wid)
				}
				sort.Strings(candPub)
				for _, wid := range candPub {
					var missing []string
					hashes := make(map[string]string, len(nonEmpty))
					distinctHash := map[string]bool{}
					anyEmptyHash := false
					for _, eid := range nonEmpty {
						if _, ok := perEngVals[eid][wid]; !ok {
							missing = append(missing, eid)
							continue
						}
						h := perEngHash[eid][wid]
						hashes[eid] = h
						if h == "" {
							anyEmptyHash = true
						} else {
							distinctHash[h] = true
						}
					}
					if len(missing) > 0 {
						excludedPublicCount++
						totalExcludedRows++
						excludedByReason["missing_or_failed"]++
						excludedWorkloads = append(excludedWorkloads, excludedWorkload{
							Workload:       wid,
							Reason:         "missing_or_failed",
							RowCount:       1,
							MissingEngines: missing,
						})
						continue
					}
					if anyEmptyHash {
						excludedPublicCount++
						totalExcludedRows++
						excludedByReason["missing_wasm_sha256"]++
						excludedWorkloads = append(excludedWorkloads, excludedWorkload{
							Workload: wid,
							Reason:   "missing_wasm_sha256",
							RowCount: 1,
							Hashes:   hashes,
						})
						continue
					}
					if len(distinctHash) != 1 {
						excludedPublicCount++
						totalExcludedRows++
						excludedByReason["wasm_sha256_mismatch"]++
						excludedWorkloads = append(excludedWorkloads, excludedWorkload{
							Workload: wid,
							Reason:   "wasm_sha256_mismatch",
							RowCount: 1,
							Hashes:   hashes,
						})
						continue
					}
					sharedWids = append(sharedWids, wid)
					matchedPublicCount++
					for h := range distinctHash {
						if want := manifestSHA[wid]; want != "" && h != want {
							staleVsManifestCount++
						}
					}
				}
			}

			// Evaluate blind-holdout scorp/aggregate for exact vault hash, corpus size, and full-cohort intersection.
			if corpora != "public" && catFilter == "" && scorpEnabled() {
				for _, eid := range nonEmpty {
					if sc := reports[eid].Scorp; sc != nil && sc.CorpusCount > candidatePrivateCount {
						candidatePrivateCount = sc.CorpusCount
					}
				}
				if candidatePrivateCount > 0 {
					var missingScorp []string
					vaults := map[string]bool{}
					counts := map[int]bool{}
					var incompleteEngines []string
					completeVaults := map[string]bool{}
					completeCount := 0
					for _, eid := range nonEmpty {
						if _, ok := perEngVals[eid]["scorp/aggregate"]; !ok {
							missingScorp = append(missingScorp, eid)
							continue
						}
						sc := reports[eid].Scorp
						if sc.VaultSHA256 != "" {
							vaults[strings.ToLower(strings.TrimSpace(sc.VaultSHA256))] = true
						}
						counts[sc.CorpusCount] = true
						if sc.CorpusCount > 0 && sc.Passed < sc.CorpusCount {
							incompleteEngines = append(incompleteEngines, fmt.Sprintf("%s (%d/%d)", eid, sc.Passed, sc.CorpusCount))
						} else if sc.CorpusCount == candidatePrivateCount && sc.Passed == sc.CorpusCount {
							completeCount++
							if sc.VaultSHA256 != "" {
								completeVaults[strings.ToLower(strings.TrimSpace(sc.VaultSHA256))] = true
							}
						}
					}
					if completeCount > 0 && len(completeVaults) <= 1 {
						sharedWids = append(sharedWids, "scorp/aggregate")
						matchedPrivateCount = candidatePrivateCount
					} else if len(completeVaults) > 1 || len(vaults) > 1 || len(counts) > 1 {
						excludedPrivateCount = candidatePrivateCount
						totalExcludedRows += candidatePrivateCount
						excludedByReason["scorp_vault_mismatch"] += candidatePrivateCount
						excludedWorkloads = append(excludedWorkloads, excludedWorkload{
							Workload: "scorp/aggregate",
							Reason:   "scorp_vault_mismatch",
							RowCount: candidatePrivateCount,
							Details:  "Private holdout vault SHA-256 or corpus size differs across compared engines.",
						})
					} else if len(incompleteEngines) > 0 {
						excludedPrivateCount = candidatePrivateCount
						totalExcludedRows += candidatePrivateCount
						excludedByReason["scorp_incomplete_cohort"] += candidatePrivateCount
						excludedWorkloads = append(excludedWorkloads, excludedWorkload{
							Workload: "scorp/aggregate",
							Reason:   "scorp_incomplete_cohort",
							RowCount: candidatePrivateCount,
							Details:  "Aggregate-only blind holdout cannot prove row-for-row intersection when an engine has failures: " + strings.Join(incompleteEngines, ", "),
						})
					} else if len(missingScorp) > 0 {
						excludedPrivateCount = candidatePrivateCount
						totalExcludedRows += candidatePrivateCount
						excludedByReason["scorp_missing"] += candidatePrivateCount
						excludedWorkloads = append(excludedWorkloads, excludedWorkload{
							Workload:       "scorp/aggregate",
							Reason:         "scorp_missing",
							RowCount:       candidatePrivateCount,
							MissingEngines: missingScorp,
						})
					}
				}
			}
			sort.Strings(sharedWids)
		}
	}

	// Check sampling policy consistency across compared engines.
	policySigs := map[string]bool{}
	for _, eid := range selectedIDs {
		pol := reports[eid].Policy
		policySigs[fmt.Sprintf("warmup=%s,outlier=%s,iters=%d", pol.WarmupMode, pol.OutlierFilter, pol.Iterations)] = true
	}
	policyConsistent := len(policySigs) <= 1
	if !policyConsistent {
		sigs := make([]string, 0, len(policySigs))
		for s := range policySigs {
			sigs = append(sigs, s)
		}
		sort.Strings(sigs)
		warnings = append(warnings, "Sampling policy differs across compared engines: "+strings.Join(sigs, "; "))
	}
	if staleVsManifestCount > 0 {
		warnings = append(warnings, fmt.Sprintf("%d hash-matched workload(s) share an older Wasm SHA-256 than the current corpora/manifest.json.", staleVsManifestCount))
	}

	type compareRow struct {
		Rank         int                   `json:"rank"`
		EngineID     string                `json:"engine_id"`
		UIEngineID   string                `json:"ui_engine_id"`
		Engine       runner.EngineMetadata `json:"engine"`
		Language     string                `json:"language,omitempty"`
		Value        float64               `json:"value"`
		RatioVsBest  float64               `json:"ratio_vs_best"`
		RatioVsBase  *float64              `json:"ratio_vs_baseline,omitempty"`
		Workloads    int                   `json:"workloads"`
		PublicPassed int                   `json:"public_passed"`
		PublicFailed int                   `json:"public_failed"`
		ScorpPassed  int                   `json:"scorp_passed,omitempty"`
		ScorpFailed  int                   `json:"scorp_failed,omitempty"`
		ScorpTotal   int                   `json:"scorp_total,omitempty"`
		CapturedAt   string                `json:"captured_at"`
		CitationURL  string                `json:"citation_url"`
		RawURL       string                `json:"raw_samples_url"`
	}

	slug := machineSlugFor(ds, mid)
	effAgg := agg
	if metric == "rss_average" || metric == "rssAverage" {
		effAgg = "mean"
	}

	rows := make([]compareRow, 0, len(selectedIDs))
	valByEng := map[string]float64{}
	for _, eid := range selectedIDs {
		rep := reports[eid]
		m := perEngVals[eid]
		var wids []string
		if coverage == "intersection" {
			wids = sharedWids
		} else {
			for wid := range m {
				wids = append(wids, wid)
			}
		}
		wSum, logSum, linSum := 0.0, 0.0, 0.0
		cnt := 0
		for _, wid := range wids {
			if wid == "scorp/aggregate" && coverage == "intersection" {
				if rep.Scorp == nil || (candidatePrivateCount > 0 && (rep.Scorp.CorpusCount != candidatePrivateCount || rep.Scorp.Passed < rep.Scorp.CorpusCount)) {
					continue
				}
			}
			v, ok := m[wid]
			if !ok || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			wt := 1
			if wid == "scorp/aggregate" && scorpWeight[eid] > 0 {
				wt = scorpWeight[eid]
			}
			fw := float64(wt)
			wSum += fw
			logSum += fw * math.Log(v)
			linSum += fw * v
			cnt += wt
		}
		if wSum <= 0 {
			continue
		}
		val := linSum / wSum
		if effAgg != "mean" {
			val = math.Exp(logSum / wSum)
		}
		if val <= 0 || math.IsNaN(val) || math.IsInf(val, 0) {
			continue
		}
		pubPass, pubFail := 0, 0
		for wid, wr := range rep.Results {
			if strings.HasPrefix(wid, "calls/") {
				continue
			}
			if wr.Status == "ok" && wr.ChecksumOK {
				pubPass++
			} else {
				pubFail++
			}
		}
		ad := adaptersByID[rep.Engine.Adapter]
		row := compareRow{
			EngineID:     eid,
			UIEngineID:   mapEngineToUI(eid),
			Engine:       rep.Engine,
			Language:     ad.Language,
			Value:        math.Round(val*1000) / 1000,
			Workloads:    cnt,
			PublicPassed: pubPass,
			PublicFailed: pubFail,
			CapturedAt:   rep.GeneratedAt,
			CitationURL:  fmt.Sprintf("/api/v1/results/%s/%s/%s.json", ds.Revision, slug, eid),
			RawURL:       fmt.Sprintf("/api/v1/raw/%s/%s.json", mid, eid),
		}
		if scorpEnabled() && rep.Scorp != nil {
			row.ScorpPassed = rep.Scorp.Passed
			row.ScorpFailed = rep.Scorp.Failed + rep.Scorp.Timeout + rep.Scorp.Unsupported
			row.ScorpTotal = rep.Scorp.CorpusCount
		}
		rows = append(rows, row)
		valByEng[eid] = val
		valByEng[mapEngineToUI(eid)] = val
	}

	sort.Slice(rows, func(i, j int) bool { return rows[i].Value < rows[j].Value })
	bestVal := 0.0
	if len(rows) > 0 {
		bestVal = rows[0].Value
	}
	baseVal := valByEng[baselineParam]
	for i := range rows {
		rows[i].Rank = i + 1
		if bestVal > 0 {
			rows[i].RatioVsBest = math.Round((rows[i].Value/bestVal)*10000) / 10000
		}
		if baseVal > 0 {
			r := math.Round((rows[i].Value/baseVal)*10000) / 10000
			rows[i].RatioVsBase = &r
		}
	}

	cohortSummary := map[string]any{
		"coverage":                    coverage,
		"hash_matched":                coverage == "intersection",
		"invocation_policy":           invParam,
		"invocation_contract":         requiredInvocation,
		"invocation_matched":          invocationMatched,
		"invocation_conflict":         invocationConflict,
		"candidate_public_workloads":  len(candidatePublicSet),
		"matched_public_workloads":    matchedPublicCount,
		"excluded_public_workloads":   excludedPublicCount,
		"candidate_private_workloads": candidatePrivateCount,
		"matched_private_workloads":   matchedPrivateCount,
		"excluded_private_workloads":  excludedPrivateCount,
		"matched_total_workloads":     matchedPublicCount + matchedPrivateCount,
		"stale_vs_manifest_workloads": staleVsManifestCount,
		"policy_consistent":           policyConsistent,
	}
	if len(warnings) > 0 {
		cohortSummary["warnings"] = warnings
	}

	w.Header().Set("X-Wasmfyi-Cache", "live")
	_, _ = w.Write(mustJSON(map[string]any{
		"schema":       2,
		"revision":     ds.Revision,
		"machine_id":   mid,
		"machine_slug": slug,
		"machine":      ds.Machines[mid],
		"query": map[string]any{
			"metric":      metric,
			"units":       metricUnit(metric),
			"corpora":     corpora,
			"aggregation": effAgg,
			"coverage":    coverage,
			"invocation":  invParam,
			"exec":        execFilter,
			"lang":        langFilter,
			"category":    catFilter,
			"baseline":    baselineParam,
		},
		"cohort": cohortSummary,
		"exclusions": map[string]any{
			"total_excluded_rows": totalExcludedRows,
			"by_reason":           excludedByReason,
			"workloads":           excludedWorkloads,
			"engines":             excludedEngines,
		},
		"matched_engines": len(rows),
		"rankings":        rows,
	}))
}

// handleV1Provenance serves GET /api/v1/results/{revision}/{machine}/{engine}.json
// returning a self-contained, citable provenance record for a single runtime measurement.
func (s *Server) handleV1Provenance(w http.ResponseWriter, snap *bakedSnapshot, rev, rawMachine, eng string) {
	ds := snap.dataset
	if rev != ds.Revision && rev != "latest" {
		mid := resolveV1Machine(ds, rawMachine)
		slug := rawMachine
		if mid != "" {
			slug = machineSlugFor(ds, mid)
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write(mustJSON(map[string]any{
			"error":              "revision_not_found",
			"message":            "The requested dataset revision is not currently retained by this server; refusing to silently substitute newer measurements.",
			"requested_revision": rev,
			"current_revision":   ds.Revision,
			"latest_url":         fmt.Sprintf("/api/v1/results/%s/%s/%s.json", ds.Revision, slug, eng),
		}))
		return
	}
	mid := resolveV1Machine(ds, rawMachine)
	if mid == "" {
		http.Error(w, `{"error":"machine not found"}`, http.StatusNotFound)
		return
	}
	rep := ds.Latest[mid][eng]
	if rep == nil {
		// Also accept UI engine ID aliases (e.g. "wasmtime" -> "wasmtime-cranelift").
		for eid, cand := range ds.Latest[mid] {
			if mapEngineToUI(eid) == eng {
				rep = cand
				eng = eid
				break
			}
		}
	}
	if rep == nil {
		http.Error(w, `{"error":"engine result not found"}`, http.StatusNotFound)
		return
	}
	slug := machineSlugFor(ds, mid)
	adaptersByID := adapterIndex(ds)
	ad := adaptersByID[rep.Engine.Adapter]

	pubPass, pubFail, pubUnsupported, callPass := 0, 0, 0, 0
	var compileVals, instVals, firstVals, steadyVals, e2eVals, rssVals []float64
	var hostToWasmNs, wasmToHostNs float64
	for wid, wr := range rep.Results {
		if strings.HasPrefix(wid, "calls/") {
			if wr.Status == "ok" && wr.ChecksumOK {
				callPass++
				v := wr.CallPerOpNs
				if v <= 0 && wr.Steady != nil {
					v = wr.Steady.Median
				}
				if wid == "calls/host-to-wasm" {
					hostToWasmNs = v
				} else if wid == "calls/wasm-to-host" {
					wasmToHostNs = v
				}
			}
			continue
		}
		if wr.Status == "ok" && wr.ChecksumOK {
			pubPass++
			if wr.Compile != nil && wr.Compile.Median > 0 {
				compileVals = append(compileVals, wr.Compile.Median)
			}
			if wr.Instantiate != nil && wr.Instantiate.Median > 0 {
				instVals = append(instVals, wr.Instantiate.Median)
			}
			if wr.FirstCall != nil && wr.FirstCall.Median > 0 {
				firstVals = append(firstVals, wr.FirstCall.Median)
			}
			if wr.Steady != nil && wr.Steady.Median > 0 {
				steadyVals = append(steadyVals, wr.Steady.Median)
			}
			if wr.EndToEnd != nil && wr.EndToEnd.Median > 0 {
				e2eVals = append(e2eVals, wr.EndToEnd.Median)
			}
			if wr.PeakRSS > 0 {
				rssVals = append(rssVals, float64(wr.PeakRSS))
			}
		} else if wr.Status == "unsupported" {
			pubUnsupported++
		} else {
			pubFail++
		}
	}
	gm := func(xs []float64) float64 {
		if len(xs) == 0 {
			return 0
		}
		s := 0.0
		for _, v := range xs {
			s += math.Log(v)
		}
		return math.Round(math.Exp(s/float64(len(xs)))*100) / 100
	}
	mean := func(xs []float64) float64 {
		if len(xs) == 0 {
			return 0
		}
		s := 0.0
		for _, v := range xs {
			s += v
		}
		return math.Round((s/float64(len(xs)))*100) / 100
	}

	var specAny any = ds.Machines[mid]
	if spec, ok := ds.MachineSpecs[mid]; ok {
		specAny = spec
	}
	var scorpAny any
	if scorpEnabled() && rep.Scorp != nil {
		scorpAny = rep.Scorp
	}

	w.Header().Set("X-Wasmfyi-Cache", "live")
	_, _ = w.Write(mustJSON(map[string]any{
		"schema":             1,
		"citation_url":       fmt.Sprintf("https://wasm.fyi/api/v1/results/%s/%s/%s.json", ds.Revision, slug, eng),
		"dataset_revision":   ds.Revision,
		"requested_revision": rev,
		"revision_matched":   rev == ds.Revision || rev == "latest",
		"captured_at":        rep.GeneratedAt,
		"corpus_sha256":      rep.CorpusSHA256,
		"machine_id":         mid,
		"machine_slug":       slug,
		"machine":            specAny,
		"engine":             rep.Engine,
		"adapter": map[string]any{
			"id":         ad.ID,
			"name":       ad.Name,
			"language":   ad.Language,
			"license":    ad.License,
			"repository": ad.Repository,
			"website":    ad.Website,
			"notes":      ad.Notes,
		},
		"policy": rep.Policy,
		"cohort": map[string]any{
			"public_passed":      pubPass,
			"public_failed":      pubFail,
			"public_unsupported": pubUnsupported,
			"public_total":       pubPass + pubFail + pubUnsupported,
			"call_workloads":     callPass,
		},
		"public_aggregates": map[string]any{
			"units_latency":     "ns",
			"units_memory":      "bytes",
			"compile_geomean":   gm(compileVals),
			"inst_geomean":      gm(instVals),
			"first_geomean":     gm(firstVals),
			"steady_geomean":    gm(steadyVals),
			"e2e_geomean":       gm(e2eVals),
			"peak_rss_mean":     mean(rssVals),
			"host_to_wasm_ns":   hostToWasmNs,
			"wasm_to_host_ns":   wasmToHostNs,
		},
		"scorp_holdout": scorpAny,
		"evidence": map[string]any{
			"compact_report": fmt.Sprintf("/api/v1/results/%s/%s.json", mid, eng),
			"raw_samples":    fmt.Sprintf("/api/v1/raw/%s/%s.json", mid, eng),
			"methodology":    "/llms/methodology.txt",
			"governance":     "https://github.com/wasm-fyi/wasm.fyi/blob/main/GOVERNANCE.md",
		},
	}))
}

// buildSitemapXML builds a complete XML sitemap including all main routes and every public workload page.
// datasetCorpusCounts derives live public, private (scorp), FFI, and feature test counts directly from loaded manifests & reports.
func datasetCorpusCounts(ds *data.Dataset) (pubCount int, pubBytes int64, scorpCount int, ffiCount int, featCount int) {
	if ds.Corpus != nil {
		for _, w := range ds.Corpus.Workloads {
			if strings.HasPrefix(w.ID, "calls/") {
				ffiCount++
				continue
			}
			pubCount++
			pubBytes += w.Bytes
		}
	}
	for _, byEng := range ds.Latest {
		for _, rep := range byEng {
			if rep.Scorp != nil && rep.Scorp.CorpusCount > scorpCount {
				scorpCount = rep.Scorp.CorpusCount
			}
		}
	}
	if ds.FeatureCorpus != nil {
		featCount = ds.FeatureCorpus.Count
	}
	return
}

// loadProposalPageIDs reads proposal IDs with `page: true` from engines/features-catalog.json.
func loadProposalPageIDs(adaptersDir string) []string {
	var cands []string
	if adaptersDir != "" {
		cands = append(cands,
			filepath.Join(adaptersDir, "features-catalog.json"),
			filepath.Join(filepath.Dir(adaptersDir), "engines", "features-catalog.json"),
		)
	}
	for _, p := range cands {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var doc struct {
			Groups []struct {
				Features []struct {
					ID   string `json:"id"`
					Page bool   `json:"page"`
				} `json:"features"`
			} `json:"groups"`
		}
		if err := json.Unmarshal(raw, &doc); err == nil {
			var ids []string
			for _, g := range doc.Groups {
				for _, f := range g.Features {
					if f.Page && f.ID != "" {
						ids = append(ids, f.ID)
					}
				}
			}
			if len(ids) > 0 {
				return ids
			}
		}
	}
	return nil
}

// buildSitemapXML builds /sitemap.xml dynamically from live routes, proposal catalog pages, and public workloads.
func buildSitemapXML(ds *data.Dataset, adaptersDir string) []byte {
	lastmod := ds.LoadedAt
	if len(lastmod) >= 10 {
		lastmod = lastmod[:10]
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	writeURL := func(path, prio string) {
		fmt.Fprintf(&b, "  <url><loc>https://wasm.fyi%s</loc>", path)
		if lastmod != "" {
			fmt.Fprintf(&b, "<lastmod>%s</lastmod>", lastmod)
		}
		if prio != "" {
			fmt.Fprintf(&b, "<priority>%s</priority>", prio)
		}
		b.WriteString("</url>\n")
	}

	for _, p := range []struct{ path, prio string }{
		{"/", "1.0"},
		{"/benchmarks/", "0.9"},
		{"/features/", "0.9"},
		{"/history/", "0.8"},
		{"/runtimes/", "0.9"},
		{"/compare/", "0.8"},
		{"/health/", "0.5"},
	} {
		writeURL(p.path, p.prio)
	}
	for _, ad := range ds.Adapters {
		if ad != nil && ad.ID != "" {
			writeURL("/runtimes/"+ad.ID+"/", "0.8")
		}
	}
	for _, pid := range loadProposalPageIDs(adaptersDir) {
		writeURL("/"+pid+"/", "0.8")
	}

	if ds.Corpus != nil {
		wls := make([]string, 0, len(ds.Corpus.Workloads))
		for _, w := range ds.Corpus.Workloads {
			if strings.HasPrefix(w.ID, "calls/") {
				continue
			}
			wls = append(wls, w.ID)
		}
		sort.Strings(wls)
		for _, wid := range wls {
			writeURL("/bench/"+wid+"/", "0.6")
		}
	}

	b.WriteString("</urlset>\n")
	return []byte(b.String())
}

// buildOpenAPISpec builds a live OpenAPI 3.1.0 JSON spec documenting all machine-readable endpoints.
func buildOpenAPISpec(ds *data.Dataset) []byte {
	machineEnums := make([]string, 0, len(ds.MachineOrder)*2)
	for _, mid := range ds.OrderedMachines() {
		if slug := machineSlugFor(ds, mid); slug != "" && slug != mid {
			machineEnums = append(machineEnums, slug)
		}
		machineEnums = append(machineEnums, mid)
	}
	pubCount, _, scorpCount, _, featCount := datasetCorpusCounts(ds)
	totalWorkloads := pubCount + scorpCount
	defMid := ds.DefaultMachineID()
	defSlug := machineSlugFor(ds, defMid)
	if defSlug == "" {
		defSlug = defMid
	}
	corpusDesc := fmt.Sprintf("%d public pure Wasm 1.0 MVP workloads", pubCount)
	if scorpCount > 0 {
		corpusDesc = fmt.Sprintf("%d public pure Wasm 1.0 MVP workloads + %d private blind-holdout scorp workloads = %d workloads total", pubCount, scorpCount, totalWorkloads)
	}
	featDesc := "Wasm 2.0 / 3.0 & proposal feature support matrix"
	if featCount > 0 {
		featDesc = fmt.Sprintf("%d single-shot Wasm spec conformance tests and declared feature support matrix", featCount)
	}
	spec := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "wasm.fyi Benchmark & Feature Support API",
			"version":     "1.0.0",
			"description": fmt.Sprintf("Open, source-built, reproducible WebAssembly runtime benchmark database (%s; host-call FFI tests reported separately) and %s. All endpoints are read-only, CORS-enabled, and accept both canonical machine slugs (e.g. %s) and internal machine IDs (e.g. %s).", corpusDesc, featDesc, defSlug, defMid),
			"license":     map[string]any{"name": "Apache-2.0", "url": "https://github.com/wasm-fyi/wasm.fyi/blob/main/LICENSE"},
		},
		"servers": []map[string]any{
			{"url": "https://wasm.fyi", "description": "Production"},
			{"url": "https://stage.wasm.fyi", "description": "Staging"},
		},
		"paths": map[string]any{
			"/api/v1/index.json": map[string]any{
				"get": map[string]any{
					"summary":     "Dataset index (machines, adapters, corpus stats, revision)",
					"operationId": "getIndex",
					"responses":   map[string]any{"200": map[string]any{"description": "Index JSON"}},
				},
			},
			"/api/v1/machines.json": map[string]any{
				"get": map[string]any{
					"summary":     "Hardware profiles and benchmark policies (machines/<tier>/*.json)",
					"operationId": "listMachines",
					"responses":   map[string]any{"200": map[string]any{"description": "Machine declarations"}},
				},
			},
			"/api/v1/engines.json": map[string]any{
				"get": map[string]any{
					"summary":     "Active runtime adapters, backends, languages, licenses, and notes",
					"operationId": "listEngines",
					"responses":   map[string]any{"200": map[string]any{"description": "Adapter manifests"}},
				},
			},
			"/api/v1/features.json": map[string]any{
				"get": map[string]any{
					"summary":     "Wasm 2.0 / 3.0 & proposal feature support matrix, spec tests, and required flags",
					"operationId": "getFeatures",
					"responses":   map[string]any{"200": map[string]any{"description": "Feature support matrix"}},
				},
			},
			"/api/v1/corpora.json": map[string]any{
				"get": map[string]any{
					"summary":     "Public pure Wasm 1.0 MVP workload manifest (SHA-256, bytes, categories, oracles)",
					"operationId": "getCorpora",
					"responses":   map[string]any{"200": map[string]any{"description": "Public corpora manifest"}},
				},
			},
			"/api/v1/summary/{machine}.json": map[string]any{
				"get": map[string]any{
					"summary":     "Public corpus summary with category-weighted geomean ratios, 95% CIs, rank intervals, and W/L/T",
					"operationId": "getMachineSummary",
					"parameters": []map[string]any{
						{"name": "machine", "in": "path", "required": true, "schema": map[string]any{"type": "string", "enum": machineEnums}},
						{"name": "metric", "in": "query", "schema": map[string]any{"type": "string", "default": "steady", "enum": []string{"steady", "compile", "compile_us_per_kb", "inst", "first", "e2e", "rss", "rss_delta"}}},
						{"name": "baseline", "in": "query", "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{"200": map[string]any{"description": "Machine summary with explicit scope metadata"}},
				},
			},
			"/api/v1/compare": map[string]any{
				"get": map[string]any{
					"summary":     "Query-oriented filtered runtime comparison with explicit cohort, aggregation, and citation URLs",
					"operationId": "compareRuntimes",
					"parameters": []map[string]any{
						{"name": "machine", "in": "query", "schema": map[string]any{"type": "string", "enum": machineEnums}},
						{"name": "engines", "in": "query", "description": "Comma-separated canonical, UI, or adapter IDs", "schema": map[string]any{"type": "string"}},
						{"name": "metric", "in": "query", "schema": map[string]any{"type": "string", "default": "steady", "enum": []string{"steady", "compile", "inst", "first", "e2e", "rss", "rss_compile", "rss_inst", "rss_average"}}},
						{"name": "corpora", "in": "query", "schema": map[string]any{"type": "string", "default": "public", "enum": []string{"public", "private", "all"}}},
						{"name": "aggregation", "in": "query", "schema": map[string]any{"type": "string", "default": "geomean", "enum": []string{"geomean", "mean"}}},
						{"name": "coverage", "in": "query", "description": "intersection requires identical Wasm SHA-256 hashes and matching invocation contracts (default); per-engine averages each engine's passing workloads independently", "schema": map[string]any{"type": "string", "default": "intersection", "enum": []string{"intersection", "per-engine"}}},
						{"name": "invocation", "in": "query", "description": "Invocation contract policy: match (default for intersection — requires identical embedded/aot/cli contract), embedded, aot, cli, or any", "schema": map[string]any{"type": "string", "default": "match", "enum": []string{"match", "embedded", "aot", "cli", "any"}}},
						{"name": "exec", "in": "query", "schema": map[string]any{"type": "string", "enum": []string{"all", "compiler", "interpreter"}}},
						{"name": "lang", "in": "query", "description": "Implementation language filter (e.g. Rust, Go, C/C++, Zig, CleverLang)", "schema": map[string]any{"type": "string"}},
						{"name": "category", "in": "query", "description": "Public workload category filter (e.g. compression, crypto, serialization, text)", "schema": map[string]any{"type": "string"}},
						{"name": "baseline", "in": "query", "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{"200": map[string]any{"description": "Filtered comparison rankings with provenance URLs"}},
				},
			},
			"/api/v1/results/{revision}/{machine}/{engine}.json": map[string]any{
				"get": map[string]any{
					"summary":     "Self-contained citable provenance record for a single engine result at a dataset revision",
					"operationId": "getResultProvenance",
					"parameters": []map[string]any{
						{"name": "revision", "in": "path", "required": true, "schema": map[string]any{"type": "string"}, "description": "Dataset revision hash (or 'latest')"},
						{"name": "machine", "in": "path", "required": true, "schema": map[string]any{"type": "string", "enum": machineEnums}},
						{"name": "engine", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{"200": map[string]any{"description": "Self-contained provenance record"}},
				},
			},
			"/api/v1/results/{machine}/{engine}.json": map[string]any{
				"get": map[string]any{
					"summary":     "Full compact per-workload report for one engine on one machine",
					"operationId": "getEngineReport",
					"parameters": []map[string]any{
						{"name": "machine", "in": "path", "required": true, "schema": map[string]any{"type": "string", "enum": machineEnums}},
						{"name": "engine", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{"200": map[string]any{"description": "Compact engine report"}},
				},
			},
			"/api/v1/raw/{machine}/{engine}.json": map[string]any{
				"get": map[string]any{
					"summary":     "Downloadable raw per-launch/per-iteration timing arrays (unfiltered)",
					"operationId": "getRawSamples",
					"parameters": []map[string]any{
						{"name": "machine", "in": "path", "required": true, "schema": map[string]any{"type": "string", "enum": machineEnums}},
						{"name": "engine", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{"200": map[string]any{"description": "Raw timing sample arrays"}},
				},
			},
			"/api/v1/history/{machine}.json": map[string]any{
				"get": map[string]any{
					"summary":     "Weekly historical progression snapshots for one machine",
					"operationId": "getMachineHistory",
					"parameters": []map[string]any{
						{"name": "machine", "in": "path", "required": true, "schema": map[string]any{"type": "string", "enum": machineEnums}},
					},
					"responses": map[string]any{"200": map[string]any{"description": "Historical snapshots"}},
				},
			},
		},
	}
	return mustJSON(spec)
}

// buildModularLLMs generates focused per-topic / per-machine plain-text Markdown files under /llms/*.
func buildModularLLMs(ds *data.Dataset, precomputed map[string]map[string]*data.MachineSummary) map[string][]byte {
	out := map[string][]byte{}

	// 1. /llms/methodology.txt
	var meth strings.Builder
	meth.WriteString("# wasm.fyi — Methodology, Scope Reconciliation & Limitations\n\n")
	fmt.Fprintf(&meth, "- **Dataset Revision**: `%s` · **Loaded At**: `%s`\n", ds.Revision, ds.LoadedAt)
	meth.WriteString("- **OpenAPI Spec**: https://wasm.fyi/openapi.json\n")
	meth.WriteString("- **Governance**: https://github.com/wasm-fyi/wasm.fyi/blob/main/GOVERNANCE.md\n\n")
	meth.WriteString("## Corpus Scope Reconciliation\n\n")
	meth.WriteString("Different views intentionally default to different cohorts. Always verify the cohort before comparing rankings across endpoints:\n\n")
	pubCount, _, scorpCount, _, _ := datasetCorpusCounts(ds)
	totalWorkloads := pubCount + scorpCount
	meth.WriteString("| Surface | Default Cohort | Pass Filter | Aggregation |\n")
	meth.WriteString("| --- | --- | --- | --- |\n")
	if scorpCount > 0 {
		fmt.Fprintf(&meth, "| Homepage (`/`) & `/benchmarks` | %d workloads (%d public + %d private `scorp` aggregate) | 100%% passing compilers, shared intersection | Unweighted geometric mean |\n", totalWorkloads, pubCount, scorpCount)
		fmt.Fprintf(&meth, "| `/benchmarks?corpora=public` | %d public workloads | Configurable (default 100%% passing compilers) | Geometric or arithmetic mean |\n", pubCount)
		fmt.Fprintf(&meth, "| `/benchmarks?corpora=private` | %d private `scorp` holdout workloads (`scorp/aggregate`) | Configurable | Scorp aggregate geomean & RSS |\n", scorpCount)
	} else {
		fmt.Fprintf(&meth, "| Homepage (`/`) & `/benchmarks` | %d public workloads | 100%% passing compilers, shared intersection | Unweighted geometric mean |\n", pubCount)
	}
	fmt.Fprintf(&meth, "| `/api/v1/summary/{machine}.json` | %d public workloads (FFI call tests reported separately in `host_to_wasm_ns` / `wasm_to_host_ns`) | All enabled engines (per-engine passing) | Category-weighted & unweighted geomean ratios vs baseline |\n", pubCount)
	meth.WriteString("| `/api/v1/compare?...` | Caller-selected (`corpora=public|private|all`, `exec`, `lang`, `category`, `invocation=match|embedded|aot|cli|any`) | `coverage=intersection` enforces identical Wasm SHA-256 hashes, matching invocation contracts, and exact holdout vault overlap, and reports all excluded rows + reasons in `exclusions` | `geomean` or `mean` |\n\n")
	meth.WriteString("## Coverage & Limitations\n\n")
	meth.WriteString("- **Measured**: Pure Wasm 1.0 MVP execution, single-threaded fresh compilation, instantiation, end-to-end latency, kernel peak RSS per phase, and host ↔ Wasm call latency (`ns/op`).\n")
	meth.WriteString("- **Not established / separate evidence needed**: Full WebAssembly spec conformance (use official spec testsuite), real WASI/I/O workloads, multi-instance concurrency scaling, and full browser builds (V8/SpiderMonkey/JSC run in standalone shells).\n")
	out["/llms/methodology.txt"] = []byte(meth.String())

	// 2. /llms/features.txt
	var feat strings.Builder
	feat.WriteString("# wasm.fyi — WebAssembly Feature Support Matrix\n\n")
	fmt.Fprintf(&feat, "- **Dataset Revision**: `%s` · **JSON API**: https://wasm.fyi/api/v1/features.json\n", ds.Revision)
	if ds.FeatureCorpus != nil {
		fmt.Fprintf(&feat, "- **Spec Test Suite**: %d single-shot conformance tests (`corpora/features/manifest.json`)\n", ds.FeatureCorpus.Count)
	}
	feat.WriteString("- **Declared Statuses**: `default`, `flag`, `plugin`, `partial`, `in-progress`, `unsupported`, `not-planned`, `na`\n\n")
	feat.WriteString("| Engine | Runtime | Ecosystem | Language | Default | Flag | Plugin | Partial | In Progress | Unsupported | Not Planned / N/A | Repository |\n")
	feat.WriteString("| --- | --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |\n")
	for _, a := range ds.Adapters {
		nDef, nFlag, nPlug, nPart, nProg, nUns, nNP := 0, 0, 0, 0, 0, 0, 0
		for _, fs := range a.Features {
			switch fs.Status {
			case "default":
				nDef++
			case "flag":
				nFlag++
			case "plugin":
				nPlug++
			case "partial":
				nPart++
			case "in-progress":
				nProg++
			case "unsupported":
				nUns++
			case "not-planned", "na":
				nNP++
			}
		}
		fmt.Fprintf(&feat, "| `%s` | %s | %s | %s | %d | %d | %d | %d | %d | %d | %d | %s |\n",
			a.ID, a.Name, a.Ecosystem, a.Language, nDef, nFlag, nPlug, nPart, nProg, nUns, nNP, a.Repository)
	}
	if len(ds.FeatureReports) > 0 {
		feat.WriteString("\n## Latest Spec Test Results\n\n")
		for _, mid := range ds.OrderedMachines() {
			reps := ds.FeatureReports[mid]
			if len(reps) == 0 {
				continue
			}
			slug := machineSlugFor(ds, mid)
			fmt.Fprintf(&feat, "### %s (`%s`)\n\n", slug, mid)
			feat.WriteString("| Engine | Version | Passed | Unsupported | Failed | Run Time |\n")
			feat.WriteString("| --- | --- | ---: | ---: | ---: | ---: |\n")
			keys := make([]string, 0, len(reps))
			for k := range reps {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			sort.Slice(keys, func(i, j int) bool {
				if reps[keys[i]].Passed != reps[keys[j]].Passed {
					return reps[keys[i]].Passed > reps[keys[j]].Passed
				}
				return keys[i] < keys[j]
			})
			for _, k := range keys {
				r := reps[k]
				fmt.Fprintf(&feat, "| `%s` | `%s` | %d/%d | %d | %d | %d ms |\n",
					r.Engine, r.Version, r.Passed, r.Total, r.Unsupported, r.Failed, r.DurationMs)
			}
			feat.WriteString("\n")
		}
	}
	out["/llms/features.txt"] = []byte(feat.String())

	// 3. /llms/machines/{slug}.txt (and {id}.txt alias)
	for _, mid := range ds.OrderedMachines() {
		slug := machineSlugFor(ds, mid)
		var mb strings.Builder
		name := mid
		if spec, ok := ds.MachineSpecs[mid]; ok && spec.Name != "" {
			name = spec.Name
		} else if mi, ok := ds.Machines[mid]; ok && mi.Label != "" {
			name = mi.Label
		}
		fmt.Fprintf(&mb, "# wasm.fyi — %s (`%s` / `%s`)\n\n", name, slug, mid)
		fmt.Fprintf(&mb, "- **Dataset Revision**: `%s` · **UI**: https://wasm.fyi/benchmarks?m=%s\n", ds.Revision, slug)
		fmt.Fprintf(&mb, "- **Summary JSON**: https://wasm.fyi/api/v1/summary/%s.json?metric=steady\n", slug)
		fmt.Fprintf(&mb, "- **Filtered Compare API**: https://wasm.fyi/api/v1/compare?machine=%s&metric=steady&corpora=public\n\n", slug)
		if spec, ok := ds.MachineSpecs[mid]; ok {
			fmt.Fprintf(&mb, "## Hardware\n\n- **CPU**: %s (%d cores)\n- **Platform**: `%s/%s` · Kernel `%s`\n- **Policy**: pin=`%s`, governor=`%s`, turbo=`%s`\n\n",
				spec.Hardware.CPU, spec.Hardware.CoresTotal, spec.OS, spec.Arch, spec.Kernel,
				spec.BenchmarkPolicy.PinnedCPU, spec.BenchmarkPolicy.Governor, spec.BenchmarkPolicy.Turbo)
		}
		if sum := precomputed[mid]["steady"]; sum != nil && len(sum.Rankings) > 0 {
			fmt.Fprintf(&mb, "## Steady Execution Leaderboard (Public Corpus · Baseline `%s`)\n\n", sum.Baseline)
			mb.WriteString("| Rank | Engine | Backend | Version | Cat-Weighted Ratio (95% CI) | Passed | Peak RSS | Provenance |\n")
			mb.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- |\n")
			for _, r := range sum.Rankings {
				fmt.Fprintf(&mb, "| #%d | %s | `%s` | `%s` | %.3fx [%.3f, %.3f] | %d/%d | %.1f MiB | `/api/v1/results/%s/%s/%s.json` |\n",
					r.Rank, r.Engine.Name, r.Engine.Backend, r.Engine.Version,
					r.CatWeightedRatio, r.CatWeightedCI95[0], r.CatWeightedCI95[1],
					r.Measured, r.Total, float64(r.AvgPeakRSSBytes)/(1024*1024),
					ds.Revision, slug, r.Engine.ID)
			}
			mb.WriteString("\n")
		}
		payload := []byte(mb.String())
		out["/llms/machines/"+slug+".txt"] = payload
		if mid != slug {
			out["/llms/machines/"+mid+".txt"] = payload
		}
	}

	return out
}
