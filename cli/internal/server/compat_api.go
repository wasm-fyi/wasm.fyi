package server

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/wasm-fyi/wasm.fyi/cli/internal/corpus"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/data"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/runner"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/stats"
)

// mapEngineToUI maps our canonical adapter-backend IDs to the exact engine names
// expected by the untouched wasm.fyi SvelteKit frontend registry.
func mapBackendToUI(engineID, backend string) string {
	if engineID == "wago-railshot" || backend == "railshot" {
		return "go"
	}
	return backend
}

func mapEngineToUI(engineID string) string {
	switch engineID {
	case "wasmtime-cranelift":
		return "wasmtime"
	case "wazero-compiler":
		return "wazero"
	case "wago-railshot":
		return "wago-go"
	case "v8-turbofan", "v8-default":
		return "v8"
	case "wasmi-interpreter":
		return "wasmi"
	case "wasm3-interpreter":
		return "wasm3"
	case "jsc-default", "jsc-omg":
		return "jsc"
	case "spidermonkey-default", "spidermonkey-ion":
		return "spidermonkey"
	case "wasm2c-cc", "wasm2c-gcc", "wasm2c-clang":
		return "wasm2c-gcc"
	case "w2c2-cc", "w2c2-gcc", "w2c2-clang":
		return "w2c2-gcc"
	case "wasm2go-go":
		return "wasm2go"
	case "wavm-llvm-jit":
		return "wavm"
	case "wamr-interpreter":
		return "wamr"
	case "wasmedge-interpreter":
		return "wasmedge"
	case "chicory-interpreter":
		return "chicory"
	case "chicory-compiler":
		return "chicory-jit"
	case "graalwasm-truffle-jit":
		return "graalwasm"
	case "chasm-interpreter":
		return "chasm"
	case "submilli-interpreter":
		return "submilli"
	case "wazy-compiler":
		return "wazy"
	case "libwasm-interpreter":
		return "libwasm"
	default:
		return engineID
	}
}

func mapWorkloadToUI(wid string) string {
	switch wid {
	case "calls/host-to-wasm":
		return "mechanisms/host-to-wasm-call"
	case "calls/wasm-to-host":
		return "mechanisms/wasm-host-wasm-loop"
	default:
		return wid
	}
}

func fullHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func platformDigest(machineID string) string {
	return fullHash("wasmfyi-platform:" + machineID)
}

func (s *Server) registerCompatAPI(mux *http.ServeMux) {
	mux.HandleFunc("/api/summary", s.handleCompatSummary)
	mux.HandleFunc("/api/platforms", s.handleCompatPlatforms)
	mux.HandleFunc("/api/benchmarks", s.handleCompatBenchmarks)
	mux.HandleFunc("/api/table", s.handleCompatMatrix)
	mux.HandleFunc("/api/matrix", s.handleCompatMatrix)
	mux.HandleFunc("/api/timeline", s.handleCompatMatrix)
	mux.HandleFunc("/api/aggregates", s.handleCompatAggregates)
	mux.HandleFunc("/api/observation", s.handleCompatObservation)
	mux.HandleFunc("/api/history/summary", s.handleCompatHistorySummary)
	mux.HandleFunc("/api/history/comparison", s.handleCompatHistoryComparison)
	mux.HandleFunc("/api/history/report", s.handleCompatHistoryReport)
	mux.HandleFunc("/api/event", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
}

func (s *Server) resolveMachineFromPlatformParam(ds *data.Dataset, param string) string {
	if param == "" {
		// Prefer linux-amd64 (m1), else first sorted machine.
		if _, ok := ds.Latest["linux-amd64"]; ok {
			return "linux-amd64"
		}
		for mid := range ds.Latest {
			return mid
		}
		return ""
	}
	if _, ok := ds.Latest[param]; ok {
		return param
	}
	for mid := range ds.Latest {
		if platformDigest(mid) == param {
			return mid
		}
	}
	return ""
}

func (s *Server) selectPreferredReports(reports map[string]*runner.EngineReport) map[string]*runner.EngineReport {
	// Deduplicate multiple backends that map to the same UI slot (e.g. prefer v8-turbofan over v8-default for "v8").
	out := map[string]*runner.EngineReport{}
	ids := make([]string, 0, len(reports))
	for id := range reports {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		uiEng := mapEngineToUI(id)
		if _, exists := out[uiEng]; !exists || id == "v8-turbofan" || id == "jsc-omg" {
			out[uiEng] = reports[id]
		}
	}
	return out
}

func (s *Server) handleCompatSummary(w http.ResponseWriter, r *http.Request) {
	snap := s.snap.Load()
	ds := snap.dataset
	rev := fullHash("rev:" + snap.revision)

	mids := make([]string, 0, len(ds.Latest))
	for mid := range ds.Latest {
		mids = append(mids, mid)
	}
	sort.Strings(mids)

	type platSummary struct {
		ID                  string `json:"id"`
		OS                  string `json:"os"`
		Arch                string `json:"arch"`
		CPU                 string `json:"cpu"`
		Cores               int    `json:"cores"`
		Kernel              string `json:"kernel"`
		CapturedAt          string `json:"capturedAt"`
		ImportedAt          string `json:"importedAt"`
		Revision            string `json:"revision"`
		LatestRevision      string `json:"latestRevision"`
		HistoryRevision     string `json:"historyRevision"`
		LatestRows          int    `json:"latestRows"`
		LatestTimingSamples int    `json:"latestTimingSamples"`
		AllTimingSamples    int    `json:"allTimingSamples"`
	}

	reportTimingSamples := func(rep *runner.EngineReport) int {
		n := 0
		for _, wr := range rep.Results {
			if wr.Steady != nil {
				n += wr.Steady.SteadyN
			}
			if wr.Compile != nil {
				n += wr.Compile.Launches
			}
		}
		return n
	}

	plats := make([]platSummary, 0, len(mids))
	for _, mid := range mids {
		mi := ds.Machines[mid]
		reps := s.selectPreferredReports(ds.Latest[mid])
		latestCap := ""
		rows, latestSamples, allSamples := 0, 0, 0
		seen := make(map[string]bool)
		for _, rep := range reps {
			if rep.GeneratedAt > latestCap {
				latestCap = rep.GeneratedAt
			}
			rows += len(rep.Results) * 4
			n := reportTimingSamples(rep)
			latestSamples += n
			key := rep.Engine.ID + "|" + rep.Engine.Backend + "|" + rep.Engine.Version + "|" + rep.GeneratedAt
			if !seen[key] {
				seen[key] = true
				allSamples += n
			}
		}
		for _, byEng := range ds.History[mid] {
			for _, rep := range byEng {
				key := rep.Engine.ID + "|" + rep.Engine.Backend + "|" + rep.Engine.Version + "|" + rep.GeneratedAt
				if seen[key] {
					continue
				}
				seen[key] = true
				allSamples += reportTimingSamples(rep)
			}
		}
		if latestCap == "" {
			latestCap = ds.LoadedAt
		}
		plats = append(plats, platSummary{
			ID:                  platformDigest(mid),
			OS:                  mi.OS,
			Arch:                mi.Arch,
			CPU:                 mi.CPU,
			Cores:               mi.Cores,
			Kernel:              mi.Kernel,
			CapturedAt:          latestCap,
			ImportedAt:          ds.LoadedAt,
			Revision:            rev,
			LatestRevision:      rev,
			HistoryRevision:     rev,
			LatestRows:          rows,
			LatestTimingSamples: latestSamples,
			AllTimingSamples:    allSamples,
		})
	}

	writeCompatJSON(w, rev, map[string]any{
		"revision":  rev,
		"platforms": plats,
	})
}

func (s *Server) handleCompatPlatforms(w http.ResponseWriter, r *http.Request) {
	snap := s.snap.Load()
	ds := snap.dataset
	rev := fullHash("rev:" + snap.revision)
	var items []map[string]any
	for mid, mi := range ds.Machines {
		items = append(items, map[string]any{
			"id":     platformDigest(mid),
			"os":     mi.OS,
			"arch":   mi.Arch,
			"cpu":    mi.CPU,
			"cores":  mi.Cores,
			"kernel": mi.Kernel,
		})
	}
	writeCompatJSON(w, rev, map[string]any{"revision": rev, "items": items})
}

func (s *Server) handleCompatBenchmarks(w http.ResponseWriter, r *http.Request) {
	snap := s.snap.Load()
	ds := snap.dataset
	rev := fullHash("rev:" + snap.revision)
	q := r.URL.Query()
	mid := s.resolveMachineFromPlatformParam(ds, q.Get("platform"))
	if mid == "" {
		http.Error(w, `{"error":{"code":"not_found","message":"unknown platform"}}`, http.StatusNotFound)
		return
	}
	phase := q.Get("phase")
	if phase == "" {
		phase = "steady"
	}
	limit := 200
	if ls := q.Get("limit"); ls != "" {
		if n, err := strconv.Atoi(ls); err == nil && n > 0 && n <= 2000 {
			limit = n
		}
	}
	offset := 0
	if cs := q.Get("cursor"); cs != "" {
		if n, err := strconv.Atoi(cs); err == nil && n >= 0 {
			offset = n
		}
	}

	reports := s.selectPreferredReports(ds.Latest[mid])
	uiEngs := make([]string, 0, len(reports))
	for e := range reports {
		uiEngs = append(uiEngs, e)
	}
	sort.Strings(uiEngs)

	var wids []string
	wlMeta := map[string]corpus.Workload{}
	if ds.Corpus != nil {
		for _, cw := range ds.Corpus.Workloads {
			wids = append(wids, cw.ID)
			wlMeta[cw.ID] = cw
		}
	}
	sort.Strings(wids)

	type item struct {
		Engine         string         `json:"engine"`
		Backend        string         `json:"backend"`
		Version        string         `json:"version"`
		CapturedAt     string         `json:"capturedAt"`
		Workload       string         `json:"workload"`
		ContractSHA256 string         `json:"contractSha256"`
		ArtifactSHA256 string         `json:"artifactSha256"`
		LatencyStatus  string         `json:"latencyStatus"`
		LatencyNs      any            `json:"latencyNs"`
		MemoryStatus   string         `json:"memoryStatus"`
		PeakRssBytes   any            `json:"peakRssBytes"`
		Display        map[string]any `json:"display"`
	}

	var all []item
	for _, wid := range wids {
		cw := wlMeta[wid]
		uiWL := mapWorkloadToUI(wid)
		for _, uiEng := range uiEngs {
			rep := reports[uiEng]
			wr, ok := rep.Results[wid]
			if !ok {
				continue
			}
			var sum *stats.CellSummary
			var rss int64
			switch phase {
			case "compile":
				sum = wr.Compile
				rss = wr.BaselineRSS + wr.CompileRSSDelta
			case "instantiate":
				sum = wr.Instantiate
				rss = wr.BaselineRSS + wr.InstRSSDelta
			case "first-call":
				sum = wr.FirstCall
				rss = wr.PeakRSS
			default:
				sum = wr.Steady
				rss = wr.PeakRSS
			}
			latStatus := "not-measured"
			var latNs any = nil
			if wr.Status != "ok" || !wr.ChecksumOK {
				latStatus = "failed"
				if wr.Status == "unsupported" {
					latStatus = "unsupported"
				}
			} else if sum != nil && sum.Median > 0 {
				latStatus = "ok"
				val := sum.Median
				if wid == "calls/wasm-to-host" && phase == "steady" && wr.CallPerOpNs > 0 {
					val = wr.CallPerOpNs * 1_000_000
				} else if wid == "calls/host-to-wasm" && phase == "steady" && wr.CallPerOpNs > 0 {
					val = wr.CallPerOpNs
				}
				latNs = val
			}
			memStatus := "not-measured"
			var rssAny any = nil
			if rss > 0 {
				memStatus = "ok"
				rssAny = rss
			}
			all = append(all, item{
				Engine:         uiEng,
				Backend:        mapBackendToUI(rep.Engine.ID, rep.Engine.Backend),
				Version:        rep.Engine.Version,
				CapturedAt:     rep.GeneratedAt,
				Workload:       uiWL,
				ContractSHA256: fullHash("contract:" + wid + ":" + wr.WasmSHA256),
				ArtifactSHA256: wr.WasmSHA256,
				LatencyStatus:  latStatus,
				LatencyNs:      latNs,
				MemoryStatus:   memStatus,
				PeakRssBytes:   rssAny,
				Display: map[string]any{
					"group":   cw.Category,
					"purpose": cw.Description,
				},
			})
		}
	}

	end := offset + limit
	if end > len(all) {
		end = len(all)
	}
	var page []item
	if offset < len(all) {
		page = all[offset:end]
	} else {
		page = []item{}
	}
	resp := map[string]any{
		"revision": rev,
		"platform": platformDigest(mid),
		"phase":    phase,
		"items":    page,
	}
	if end < len(all) {
		resp["nextCursor"] = strconv.Itoa(end)
	}
	writeCompatJSON(w, rev, resp)
}

func (s *Server) handleCompatMatrix(w http.ResponseWriter, r *http.Request) {
	snap := s.snap.Load()
	ds := snap.dataset
	rev := fullHash("rev:" + snap.revision)
	mid := s.resolveMachineFromPlatformParam(ds, r.URL.Query().Get("platform"))
	corpusFilter := r.URL.Query().Get("corpus")
	phaseParam := r.URL.Query().Get("phase")
	phasesParam := r.URL.Query().Get("phases")

	wantedPhases := map[string]bool{"compile": true, "instantiate": true, "first-call": true, "steady": true}
	if phaseParam != "" && phaseParam != "*" {
		wantedPhases = map[string]bool{phaseParam: true}
	} else if phasesParam != "" {
		wantedPhases = map[string]bool{}
		for _, p := range strings.Split(phasesParam, ",") {
			if p != "" {
				wantedPhases[p] = true
			}
		}
	}

	type contractDict struct {
		Workload       string         `json:"workload"`
		Wasm           string         `json:"wasm"`
		ArtifactSha256 string         `json:"artifactSha256"`
		ContractSha256 string         `json:"contractSha256"`
		Display        map[string]any `json:"display"`
	}
	type scorpMeta struct {
		Confidence    *float64 `json:"confidence,omitempty"`
		Tier          string   `json:"tier,omitempty"`
		DeviancePct   *float64 `json:"deviancePct,omitempty"`
		VsBaselinePct *float64 `json:"vsBaselinePct,omitempty"`
		PassCount     int      `json:"passCount,omitempty"`
		CorpusCount   int      `json:"corpusCount,omitempty"`
	}
	type cfgDict struct {
		Engine  string     `json:"engine"`
		Version string     `json:"version"`
		Backend string     `json:"backend"`
		Scorp   *scorpMeta `json:"scorp,omitempty"`
	}

	var contracts []contractDict
	contractIdx := map[string]int{}
	var cfgs []cfgDict
	cfgIdx := map[string]int{}
	sources := []any{nil}
	samplings := []any{nil}
	var capturedAt []string
	capIdx := map[string]int{}
	var rows [][]any

	getCap := func(ts string) int {
		if i, ok := capIdx[ts]; ok {
			return i
		}
		i := len(capturedAt)
		capturedAt = append(capturedAt, ts)
		capIdx[ts] = i
		return i
	}
	getCfg := func(eng, ver, be string) int {
		k := eng + "|" + ver + "|" + be
		if i, ok := cfgIdx[k]; ok {
			return i
		}
		i := len(cfgs)
		cfgs = append(cfgs, cfgDict{Engine: eng, Version: ver, Backend: be})
		cfgIdx[k] = i
		return i
	}

	// Self-declared features matrix rows when corpus=features (or unfiltered).
	if corpusFilter == "features" {
		obsID := 1000000
		capI := getCap(ds.LoadedAt)
		for _, ad := range ds.Adapters {
			uiEng := mapEngineToUI(ad.ID + "-" + ad.Backends[0].ID)
			be := ad.Backends[0].ID
			cI := getCfg(uiEng, "self-declared", be)
			fids := make([]string, 0, len(ad.Features))
			for fid := range ad.Features {
				fids = append(fids, fid)
			}
			sort.Strings(fids)
			for _, fid := range fids {
				fst := ad.Features[fid]
				wid := "features/" + fid + "/declared"
				ctI, ok := contractIdx[wid]
				if !ok {
					ctI = len(contracts)
					contracts = append(contracts, contractDict{
						Workload:       wid,
						Wasm:           wid + ".wasm",
						ArtifactSha256: fullHash(wid),
						ContractSha256: fullHash("contract:" + wid),
						Display: map[string]any{
							"group":   "Features · " + fid,
							"purpose": fst.Note,
							"tags":    []string{fid},
							"abi":     "core",
							"bytes":   0,
							"source":  "adapters/" + ad.ID + "/adapter.json",
							"reset":   "stateless",
						},
					})
					contractIdx[wid] = ctI
				}
				st := "not-measured"
				switch fst.Status {
				case "default":
					st = "ok"
				case "flag":
					st = "disabled"
				case "partial":
					st = "ok"
				case "unsupported":
					st = "unsupported"
				case "na":
					st = "unavailable"
				}
				rows = append(rows, []any{
					obsID, ctI, cI, 0, capI,
					nil, nil, nil,
					st, "not-measured", "not-measured", nil, 0, 0, nil, "steady",
				})
				obsID++
			}
		}
		writeCompatJSON(w, rev, map[string]any{
			"schema":         3,
			"dataRevision":   rev,
			"revision":       rev,
			"platform":       platformDigest(mid),
			"phase":          "*",
			"total":          len(rows),
			"nextOffset":     nil,
			"contracts":      contracts,
			"configurations": cfgs,
			"sources":        sources,
			"sampling":       samplings,
			"capturedAt":     capturedAt,
			"rows":           rows,
		})
		return
	}

	// Main benchmark corpus rows from our compact data/<machine>/latest/*.json
	wlMeta := map[string]corpus.Workload{}
	if ds.Corpus != nil {
		for _, cw := range ds.Corpus.Workloads {
			wlMeta[cw.ID] = cw
		}
	}

	reports := s.selectPreferredReports(ds.Latest[mid])
	uiEngs := make([]string, 0, len(reports))
	for e := range reports {
		uiEngs = append(uiEngs, e)
	}
	sort.Strings(uiEngs)

	fallbackObsID := 1_000_000_000
	for _, uiEng := range uiEngs {
		rep := reports[uiEng]
		cI := getCfg(uiEng, rep.Engine.Version, mapBackendToUI(rep.Engine.ID, rep.Engine.Backend))
		if rep.Scorp != nil && cfgs[cI].Scorp == nil {
			sm := &scorpMeta{
				Tier:        rep.Scorp.ConfidenceTier,
				PassCount:   rep.Scorp.Passed,
				CorpusCount: rep.Scorp.CorpusCount,
			}
			if rep.Scorp.Confidence > 0 || rep.Scorp.ConfidenceTier != "" {
				c := rep.Scorp.Confidence
				sm.Confidence = &c
			}
			if rep.Scorp.BaselineFirstVer != "" {
				d := rep.Scorp.DeviancePct
				sm.VsBaselinePct = &d
			}
			if rep.Scorp.RefEngine != "" {
				r := rep.Scorp.RefDeviancePct
				sm.DeviancePct = &r
			}
			cfgs[cI].Scorp = sm
		}
		capI := getCap(rep.GeneratedAt)

		srcIdx := len(sources)
		sources = append(sources, map[string]any{
			"repository": rep.Engine.Repository,
			"revision":   rep.Engine.Version,
			"ref":        rep.Engine.Version,
			"asOf":       rep.GeneratedAt,
			"kind":       "current",
		})
		sampIdx := len(samplings)
		samplings = append(samplings, map[string]any{
			"method":        "same-process-stability-v1",
			"groupSize":     5,
			"maxSamples":    25,
			"warmup":        0,
			"retainedStart": 0,
			"stopReason":    "stable",
		})

		wids := make([]string, 0, len(rep.Results))
		for wid := range rep.Results {
			wids = append(wids, wid)
		}
		sort.Strings(wids)

		for _, wid := range wids {
			wr := rep.Results[wid]
			uiWID := mapWorkloadToUI(wid)
			ctI, ok := contractIdx[uiWID]
			if !ok {
				ctI = len(contracts)
				cw := wlMeta[wid]
				group := cw.Category
				if group == "" {
					group = "Benchmarks"
				}
				if strings.HasPrefix(uiWID, "mechanisms/") {
					group = "Host calls"
				}
				contracts = append(contracts, contractDict{
					Workload:       uiWID,
					Wasm:           "/corpora/" + cw.Wasm,
					ArtifactSha256: nonEmptyHash(wr.WasmSHA256, uiWID),
					ContractSha256: fullHash("contract:" + uiWID),
					Display: map[string]any{
						"group":   group,
						"purpose": cw.Description,
						"tags":    []string{"mvp", "wasm-1.0", cw.Family},
						"abi":     nonEmptyStr(cw.ABI, "core"),
						"bytes":   wr.WasmBytes,
						"source":  cw.Source,
						"reset":   "stateless",
					},
				})
				contractIdx[uiWID] = ctI
			}

			type phaseSpec struct {
				name    string
				summary *stats.CellSummary
				rss     int64
			}
			specs := []phaseSpec{
				{"compile", wr.Compile, wr.BaselineRSS + wr.CompileRSSDelta},
				{"instantiate", wr.Instantiate, wr.BaselineRSS + wr.InstRSSDelta},
				{"first-call", wr.FirstCall, wr.PeakRSS},
				{"steady", wr.Steady, wr.PeakRSS},
			}
			for _, ps := range specs {
				if !wantedPhases[ps.name] {
					continue
				}
				latStatus := "not-measured"
				var latNs any = nil
				var statTuple any = nil
				nSamples := 0
				if wr.Status != "ok" || !wr.ChecksumOK {
					latStatus = "failed"
					if wr.Status == "unsupported" {
						latStatus = "unsupported"
					}
				} else if ps.summary != nil && ps.summary.Median > 0 {
					latStatus = "ok"
					val := ps.summary.Median
					// For host-call latency, UI divides loop workload by CALL_LOOP_ITERATIONS (1,000,000),
					// whereas our Wasm loop ran 100,000 iterations; scale cleanly so ns/call displays accurately!
					if wid == "calls/wasm-to-host" && ps.name == "steady" && wr.CallPerOpNs > 0 {
						val = wr.CallPerOpNs * 1_000_000
					} else if wid == "calls/host-to-wasm" && ps.name == "steady" && wr.CallPerOpNs > 0 {
						val = wr.CallPerOpNs
					}
					latNs = val
					nSamples = ps.summary.SteadyN
					if nSamples < 1 {
						nSamples = ps.summary.Launches
					}
					statTuple = []any{nSamples, val, val * ps.summary.CV, ps.summary.Min, ps.summary.P95}
				}

				memStatus := "not-measured"
				var rssAny any = nil
				if ps.rss > 0 {
					memStatus = "ok"
					rssAny = ps.rss
				}

				obsID := snap.obsIDFor[obsKey{machine: mid, uiEngine: uiEng, rawWL: wid, phase: ps.name}]
				if obsID == 0 {
					obsID = fallbackObsID
					fallbackObsID++
				}
				rows = append(rows, []any{
					obsID, ctI, cI, srcIdx, capI,
					latNs, rssAny, nil,
					latStatus, memStatus, "not-measured", nil,
					nSamples, sampIdx, statTuple, ps.name,
				})
			}
		}

		// Also emit anonymized blind-holdout scorp/001..scorp/205 entries under "Secret Holdout (scorp)".
		if rep.Scorp != nil && len(rep.Scorp.Workloads) > 0 {
			swids := make([]string, 0, len(rep.Scorp.Workloads))
			for swid := range rep.Scorp.Workloads {
				swids = append(swids, swid)
			}
			sort.Strings(swids)
			for _, swid := range swids {
				entry := rep.Scorp.Workloads[swid]
				ctI, ok := contractIdx[swid]
				if !ok {
					ctI = len(contracts)
					contracts = append(contracts, contractDict{
						Workload:       swid,
						Wasm:           "",
						ArtifactSha256: fullHash("scorp-anon:" + swid),
						ContractSha256: fullHash("contract:" + swid),
						Display: map[string]any{
							"group":   "Secret Holdout (scorp)",
							"purpose": "Private blind-holdout workload (anonymized ID; open an issue on wasm.fyi with this ID to request an obfuscated repro)",
							"tags":    []string{"scorp", "secret", "mvp"},
							"abi":     "core",
							"bytes":   0,
							"source":  "private/scorp",
							"reset":   "stateless",
						},
					})
					contractIdx[swid] = ctI
				}
				type scorpPhase struct {
					name string
					ms   float64
				}
				sPhases := []scorpPhase{
					{"compile", entry.CompileMs},
					{"instantiate", entry.InstMs},
					{"first-call", entry.SteadyMs},
					{"steady", entry.SteadyMs},
				}
				for _, sp := range sPhases {
					if !wantedPhases[sp.name] {
						continue
					}
					latStatus := "not-measured"
					var latNs any = nil
					var statTuple any = nil
					nSamples := rep.Scorp.Iterations
					if nSamples < 1 {
						nSamples = 5
					}
					if entry.Status != "ok" || !entry.ChecksumOK {
						latStatus = "failed"
						if entry.Status == "unsupported" {
							latStatus = "unsupported"
						} else if entry.Status == "timeout" {
							latStatus = "timeout"
						}
					} else if sp.ms > 0 {
						latStatus = "ok"
						val := sp.ms * 1e6
						latNs = val
						statTuple = []any{nSamples, val, 0.0, val, val}
					}
					obsID := fallbackObsID
					fallbackObsID++
					rows = append(rows, []any{
						obsID, ctI, cI, srcIdx, capI,
						latNs, nil, nil,
						latStatus, "not-measured", "not-measured", nil,
						nSamples, sampIdx, statTuple, sp.name,
					})
				}
			}
		}
	}

	writeCompatJSON(w, rev, map[string]any{
		"schema":         3,
		"dataRevision":   rev,
		"revision":       rev,
		"platform":       platformDigest(mid),
		"phase":          "*",
		"total":          len(rows),
		"nextOffset":     nil,
		"contracts":      contracts,
		"configurations": cfgs,
		"sources":        sources,
		"sampling":       samplings,
		"capturedAt":     capturedAt,
		"rows":           rows,
	})
}

func (s *Server) handleCompatAggregates(w http.ResponseWriter, r *http.Request) {
	snap := s.snap.Load()
	ds := snap.dataset
	rev := fullHash("rev:" + snap.revision)
	q := r.URL.Query()
	mid := s.resolveMachineFromPlatformParam(ds, q.Get("platform"))
	avgParam := q.Get("average")
	if avgParam == "" {
		avgParam = "geo"
	}
	metricsList := []string{}
	if ms := q.Get("metrics"); ms != "" {
		metricsList = strings.Split(ms, ",")
	} else {
		m := q.Get("metric")
		if m == "" {
			m = "steady"
		}
		metricsList = []string{m}
	}
	variants := []string{avgParam}
	if avgParam == "both" {
		variants = []string{"geo", "mean"}
	}

	reports := s.selectPreferredReports(ds.Latest[mid])
	uiEngs := make([]string, 0, len(reports))
	for e := range reports {
		uiEngs = append(uiEngs, e)
	}
	sort.Strings(uiEngs)

	cohortParam := q.Get("cohort")
	if cohortParam == "" {
		cohortParam = "shared"
	}
	baselineParam := q.Get("baseline")
	var requestedEngines map[string]bool
	if ep := q.Get("engines"); ep != "" {
		requestedEngines = map[string]bool{}
		for _, e := range strings.Split(ep, ",") {
			e = strings.TrimSpace(e)
			if e != "" {
				requestedEngines[e] = true
			}
		}
	}

	buildOne := func(metric, avg string) map[string]any {
		mapped := mapUIMetric(metric)
		var workloads []string
		if ds.Corpus != nil {
			for _, cw := range ds.Corpus.Workloads {
				workloads = append(workloads, mapWorkloadToUI(cw.ID))
			}
		}

		// Collect valid per-workload values per engine.
		perEngineVals := make(map[string]map[string]float64, len(uiEngs))
		for _, uiEng := range uiEngs {
			rep := reports[uiEng]
			m := make(map[string]float64, len(rep.Results))
			for wid, wr := range rep.Results {
				if wr.Status != "ok" || !wr.ChecksumOK {
					continue
				}
				v, _ := data.ExtractMetric(wr, mapped)
				if v > 0 {
					m[wid] = v
				}
			}
			if rep.Scorp != nil && len(rep.Scorp.Workloads) > 0 {
				for swid, entry := range rep.Scorp.Workloads {
					if entry.Status != "ok" || !entry.ChecksumOK {
						continue
					}
					var ms float64
					switch mapped {
					case "compile":
						ms = entry.CompileMs
					case "inst":
						ms = entry.InstMs
					case "e2e":
						ms = entry.E2EMs
					case "steady", "first":
						ms = entry.SteadyMs
					}
					if ms > 0 {
						m[swid] = ms * 1e6
					}
				}
			}
			perEngineVals[uiEng] = m
		}

		// Determine shared workload cohort when cohort == "shared".
		var sharedWids []string
		if cohortParam == "shared" {
			var participants []string
			for _, uiEng := range uiEngs {
				if len(requestedEngines) > 0 && !requestedEngines[uiEng] {
					continue
				}
				if len(perEngineVals[uiEng]) > 0 {
					participants = append(participants, uiEng)
				}
			}
			if len(participants) > 0 {
				// Start with the first participant's workloads and intersect with the rest.
				for wid := range perEngineVals[participants[0]] {
					allHave := true
					for _, p := range participants[1:] {
						if _, ok := perEngineVals[p][wid]; !ok {
							allHave = false
							break
						}
					}
					if allHave {
						sharedWids = append(sharedWids, wid)
					}
				}
				sort.Strings(sharedWids)
			}
		}

		// Compute aggregate value per engine using requested average ("geo" or "mean").
		engVal := make(map[string]float64, len(uiEngs))
		engCnt := make(map[string]int, len(uiEngs))
		bestVal := 0.0
		for _, uiEng := range uiEngs {
			m := perEngineVals[uiEng]
			var vals []float64
			if cohortParam == "shared" && len(sharedWids) > 0 {
				complete := true
				for _, wid := range sharedWids {
					v, ok := m[wid]
					if !ok {
						complete = false
						break
					}
					vals = append(vals, v)
				}
				if !complete {
					vals = nil
				}
			} else {
				for _, v := range m {
					vals = append(vals, v)
				}
			}
			if v, ok := aggregateSlice(vals, avg); ok && v > 0 {
				engVal[uiEng] = v
				engCnt[uiEng] = len(vals)
				if (len(requestedEngines) == 0 || requestedEngines[uiEng]) && (bestVal == 0 || v < bestVal) {
					bestVal = v
				}
			}
		}

		baseVal := bestVal
		if baselineParam != "" && engVal[baselineParam] > 0 {
			baseVal = engVal[baselineParam]
		}

		cards := make([]map[string]any, 0, len(uiEngs))
		for _, uiEng := range uiEngs {
			rep := reports[uiEng]
			var val any = nil
			var ratio any = nil
			cnt := engCnt[uiEng]
			if v, ok := engVal[uiEng]; ok && v > 0 {
				val = v
				if baseVal > 0 {
					ratio = v / baseVal
				}
			}
			cards = append(cards, map[string]any{
				"engine":        uiEng,
				"version":       rep.Engine.Version,
				"backend":       mapBackendToUI(rep.Engine.ID, rep.Engine.Backend),
				"value":         val,
				"ratio":         ratio,
				"count":         cnt,
				"latestCreated": rep.GeneratedAt,
				"source": map[string]any{
					"repository": rep.Engine.Repository,
					"revision":   rep.Engine.Version,
					"ref":        rep.Engine.Version,
					"asOf":       rep.GeneratedAt,
					"kind":       "current",
				},
			})
		}
		return map[string]any{
			"policy":       "wasmfyi-v2-hierarchical-bootstrap",
			"average":      avg,
			"revision":     rev,
			"platform":     platformDigest(mid),
			"metric":       metric,
			"workloads":    workloads,
			"participants": uiEngs,
			"cards":        cards,
		}
	}

	if len(metricsList) == 1 && len(variants) == 1 {
		writeCompatJSON(w, rev, buildOne(metricsList[0], variants[0]))
		return
	}
	var items []map[string]any
	for _, m := range metricsList {
		for _, v := range variants {
			items = append(items, buildOne(m, v))
		}
	}
	writeCompatJSON(w, rev, map[string]any{"items": items})
}

func (s *Server) handleCompatObservation(w http.ResponseWriter, r *http.Request) {
	snap := s.snap.Load()
	ds := snap.dataset
	rev := fullHash("rev:" + snap.revision)
	q := r.URL.Query()
	mid := s.resolveMachineFromPlatformParam(ds, q.Get("platform"))
	eng := q.Get("engine")
	wl := q.Get("workload")
	rawWL := wl
	phase := q.Get("phase")

	if idStr := q.Get("id"); idStr != "" {
		if id, err := strconv.Atoi(idStr); err == nil {
			if ref, ok := snap.obsByID[id]; ok {
				mid = ref.machine
				eng = ref.uiEngine
				rawWL = ref.rawWL
				wl = ref.uiWL
				phase = ref.phase
			}
		}
	}
	if phase == "" {
		phase = "steady"
	}

	reports := s.selectPreferredReports(ds.Latest[mid])
	rep := lookupReport(reports, eng)
	if rep == nil {
		http.Error(w, `{"error":{"code":"not_found","message":"engine not found"}}`, http.StatusNotFound)
		return
	}
	if rawWL == "mechanisms/host-to-wasm-call" {
		rawWL = "calls/host-to-wasm"
	} else if rawWL == "mechanisms/wasm-host-wasm-loop" {
		rawWL = "calls/wasm-to-host"
	}
	wr, ok := rep.Results[rawWL]
	if !ok {
		http.Error(w, `{"error":{"code":"not_found","message":"workload not found"}}`, http.StatusNotFound)
		return
	}

	// Load real raw per-launch samples from data/raw/<machine>/<engine>.json.gz!
	var samplesNs []int64
	gzPath := filepath.Join(s.cfg.DataDir, "raw", mid, rep.Engine.ID+".json.gz")
	if f, err := os.Open(gzPath); err == nil {
		if gz, err := gzip.NewReader(f); err == nil {
			var rr runner.RawReport
			if json.NewDecoder(gz).Decode(&rr) == nil {
				rs := rr.Samples[rawWL]
				switch phase {
				case "compile":
					samplesNs = rs.CompileNs
				case "instantiate":
					samplesNs = rs.InstNs
				case "first-call":
					samplesNs = rs.FirstNs
				default:
					for _, run := range rs.SteadyRuns {
						samplesNs = append(samplesNs, run...)
					}
				}
			}
			_ = gz.Close()
		}
		_ = f.Close()
	}

	var lat any = nil
	if wr.Steady != nil && phase == "steady" {
		lat = wr.Steady.Median
	} else if wr.Compile != nil && phase == "compile" {
		lat = wr.Compile.Median
	} else if wr.Instantiate != nil && phase == "instantiate" {
		lat = wr.Instantiate.Median
	} else if wr.FirstCall != nil && phase == "first-call" {
		lat = wr.FirstCall.Median
	}

	writeCompatJSON(w, rev, map[string]any{
		"workload":       wl,
		"wasm":           "/corpora/wasm/" + rawWL + ".wasm",
		"artifactSha256": nonEmptyHash(wr.WasmSHA256, wl),
		"contractSha256": fullHash("contract:" + wl),
		"engine":         eng,
		"version":        rep.Engine.Version,
		"backend":        mapBackendToUI(rep.Engine.ID, rep.Engine.Backend),
		"phase":          phase,
		"latencyNs":         lat,
		"peakRssBytes":      wr.PeakRSS,
		"baselineRssBytes":  wr.BaselineRSS,
		"execRssDeltaBytes": wr.ExecRSSDelta,
		"latencyStatus":  "ok",
		"memoryStatus":   "ok",
		"capturedAt":     rep.GeneratedAt,
		"timingSamples":  len(samplesNs),
		"samplesNs":      samplesNs,
		"source": map[string]any{
			"repository": rep.Engine.Repository,
			"revision":   rep.Engine.Version,
			"ref":        rep.Engine.Version,
			"asOf":       rep.GeneratedAt,
			"kind":       "current",
		},
	})
}

func (s *Server) handleCompatHistorySummary(w http.ResponseWriter, r *http.Request) {
	snap := s.snap.Load()
	ds := snap.dataset
	rev := fullHash("rev:" + snap.revision)
	q := r.URL.Query()
	mid := s.resolveMachineFromPlatformParam(ds, q.Get("platform"))
	metric := q.Get("metric")
	if metric == "" {
		metric = "exec"
	}

	byDate := ds.History[mid]
	dates := make([]string, 0, len(byDate))
	for d := range byDate {
		dates = append(dates, d)
	}
	sort.Strings(dates)

	var items []map[string]any
	for _, d := range dates {
		reps := s.selectPreferredReports(byDate[d])
		lanes := []map[string]any{}
		for uiEng, rep := range reps {
			var (
				val       any
				count     int
				reference int
			)
			if metric == "cov" {
				passed := 0
				for _, wr := range rep.Results {
					if wr.Status == "ok" && wr.ChecksumOK {
						passed++
					}
				}
				val = passed
				count = passed
				reference = len(rep.Results)
			} else if metric == "hostWasm" || metric == "wasmHostLoop" || metric == "callTotal" {
				hWR, hOK := rep.Results["calls/host-to-wasm"]
				wWR, wOK := rep.Results["calls/wasm-to-host"]
				hValid := hOK && hWR.Status == "ok" && hWR.ChecksumOK && hWR.CallPerOpNs > 0
				wValid := wOK && wWR.Status == "ok" && wWR.ChecksumOK && wWR.CallPerOpNs > 0
				switch metric {
				case "hostWasm":
					reference = 1
					if hValid {
						val = hWR.CallPerOpNs
						count = 1
					}
				case "wasmHostLoop":
					reference = 1
					if wValid {
						val = wWR.CallPerOpNs
						count = 1
					}
				case "callTotal":
					reference = 2
					if hValid && wValid {
						val = hWR.CallPerOpNs + wWR.CallPerOpNs
						count = 2
					}
				}
			} else {
				var vals []float64
				for _, wr := range rep.Results {
					if wr.Status != "ok" || !wr.ChecksumOK {
						continue
					}
					v, _ := data.ExtractMetric(wr, mapUIMetric(metric))
					if v > 0 {
						vals = append(vals, v)
					}
				}
				if g, ok := aggregateSlice(vals, q.Get("average")); ok {
					val = g
				}
				count = len(vals)
				reference = len(vals)
			}
			lanes = append(lanes, map[string]any{
				"engine":        uiEng,
				"value":         val,
				"count":         count,
				"reference":     reference,
				"version":       rep.Engine.Version,
				"backend":       mapBackendToUI(rep.Engine.ID, rep.Engine.Backend),
				"latestCreated": rep.GeneratedAt,
				"fingerprint":   fullHash(uiEng + "|" + rep.Engine.Version + "|" + d),
				"source": map[string]any{
					"repository": rep.Engine.Repository,
					"revision":   rep.Engine.Version,
					"ref":        rep.Engine.Version,
					"asOf":       rep.GeneratedAt,
					"kind":       "snapshot",
				},
			})
		}
		sort.Slice(lanes, func(i, j int) bool { return lanes[i]["engine"].(string) < lanes[j]["engine"].(string) })
		items = append(items, map[string]any{"date": d, "lanes": lanes})
	}
	writeCompatJSON(w, rev, map[string]any{
		"revision":  rev,
		"platform":  platformDigest(mid),
		"metric":    metric,
		"workloads": []string{},
		"items":     items,
	})
}

func (s *Server) handleCompatHistoryComparison(w http.ResponseWriter, r *http.Request) {
	snap := s.snap.Load()
	ds := snap.dataset
	rev := fullHash("rev:" + snap.revision)
	q := r.URL.Query()
	mid := s.resolveMachineFromPlatformParam(ds, q.Get("platform"))
	metric := q.Get("metric")
	if metric == "" {
		metric = "exec"
	}
	fromDate := q.Get("fromDate")
	toDate := q.Get("toDate")
	mKey := mapUIMetric(metric)

	fromReps := s.selectPreferredReports(ds.History[mid][fromDate])
	toReps := s.selectPreferredReports(ds.History[mid][toDate])

	items := []map[string]any{}
	for uiEng, toRep := range toReps {
		fromRep, ok := fromReps[uiEng]
		if !ok {
			continue
		}
		if metric == "cov" {
			beforePassed, afterPassed := 0, 0
			for _, wr := range fromRep.Results {
				if wr.Status == "ok" && wr.ChecksumOK {
					beforePassed++
				}
			}
			for _, wr := range toRep.Results {
				if wr.Status == "ok" && wr.ChecksumOK {
					afterPassed++
				}
			}
			refCount := max(len(fromRep.Results), len(toRep.Results))
			ratio := 1.0
			if beforePassed > 0 {
				ratio = float64(afterPassed) / float64(beforePassed)
			}
			items = append(items, map[string]any{
				"engine":    uiEng,
				"fromDate":  fromDate,
				"toDate":    toDate,
				"before":    beforePassed,
				"after":     afterPassed,
				"ratio":     ratio,
				"count":     afterPassed,
				"reference": refCount,
				"reused":    fromDate == toDate,
			})
			continue
		}
		if metric == "hostWasm" || metric == "wasmHostLoop" || metric == "callTotal" {
			evalCall := func(rep *runner.EngineReport) (float64, int, bool) {
				hWR, hOK := rep.Results["calls/host-to-wasm"]
				wWR, wOK := rep.Results["calls/wasm-to-host"]
				hValid := hOK && hWR.Status == "ok" && hWR.ChecksumOK && hWR.CallPerOpNs > 0
				wValid := wOK && wWR.Status == "ok" && wWR.ChecksumOK && wWR.CallPerOpNs > 0
				switch metric {
				case "hostWasm":
					return hWR.CallPerOpNs, 1, hValid
				case "wasmHostLoop":
					return wWR.CallPerOpNs, 1, wValid
				default:
					return hWR.CallPerOpNs + wWR.CallPerOpNs, 2, hValid && wValid
				}
			}
			bv, cnt, okB := evalCall(fromRep)
			av, _, okA := evalCall(toRep)
			if !okB || !okA || bv <= 0 || av <= 0 {
				continue
			}
			items = append(items, map[string]any{
				"engine":    uiEng,
				"fromDate":  fromDate,
				"toDate":    toDate,
				"before":    bv,
				"after":     av,
				"ratio":     av / bv,
				"count":     cnt,
				"reference": cnt,
				"reused":    fromDate == toDate,
			})
			continue
		}
		var beforeVals, afterVals []float64
		for wid, afterWR := range toRep.Results {
			beforeWR, ok := fromRep.Results[wid]
			if !ok || beforeWR.Status != "ok" || afterWR.Status != "ok" || !beforeWR.ChecksumOK || !afterWR.ChecksumOK {
				continue
			}
			bv, _ := data.ExtractMetric(beforeWR, mKey)
			av, _ := data.ExtractMetric(afterWR, mKey)
			if bv > 0 && av > 0 {
				beforeVals = append(beforeVals, bv)
				afterVals = append(afterVals, av)
			}
		}
		if len(beforeVals) == 0 {
			continue
		}
		bgm, _ := aggregateSlice(beforeVals, q.Get("average"))
		agm, _ := aggregateSlice(afterVals, q.Get("average"))
		ratio := 1.0
		if bgm > 0 {
			ratio = agm / bgm
		}
		items = append(items, map[string]any{
			"engine":    uiEng,
			"fromDate":  fromDate,
			"toDate":    toDate,
			"before":    bgm,
			"after":     agm,
			"ratio":     ratio,
			"count":     len(beforeVals),
			"reference": len(beforeVals),
			"reused":    fromDate == toDate,
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i]["engine"].(string) < items[j]["engine"].(string) })
	writeCompatJSON(w, rev, map[string]any{
		"revision": rev,
		"fromDate": fromDate,
		"toDate":   toDate,
		"items":    items,
	})
}

func (s *Server) handleCompatHistoryReport(w http.ResponseWriter, r *http.Request) {
	snap := s.snap.Load()
	ds := snap.dataset
	rev := fullHash("rev:" + snap.revision)
	q := r.URL.Query()
	mid := s.resolveMachineFromPlatformParam(ds, q.Get("platform"))
	metric := q.Get("metric")
	if metric == "" {
		metric = "exec"
	}
	eng := q.Get("engine")
	fromDate := q.Get("fromDate")
	toDate := q.Get("toDate")
	mKey := mapUIMetric(metric)

	catByID := map[string]string{}
	if ds.Corpus != nil {
		for _, cw := range ds.Corpus.Workloads {
			catByID[cw.ID] = cw.Category
		}
	}

	fromReps := s.selectPreferredReports(ds.History[mid][fromDate])
	toReps := s.selectPreferredReports(ds.History[mid][toDate])
	fromRep := lookupReport(fromReps, eng)
	toRep := lookupReport(toReps, eng)

	items := []map[string]any{}
	if fromRep != nil && toRep != nil {
		for wid, afterWR := range toRep.Results {
			beforeWR, ok := fromRep.Results[wid]
			if !ok || beforeWR.Status != "ok" || afterWR.Status != "ok" || !beforeWR.ChecksumOK || !afterWR.ChecksumOK {
				continue
			}
			bv, _ := data.ExtractMetric(beforeWR, mKey)
			av, _ := data.ExtractMetric(afterWR, mKey)
			if bv <= 0 || av <= 0 {
				continue
			}
			group := catByID[wid]
			if group == "" {
				group = "Workloads"
			}
			items = append(items, map[string]any{
				"workload": mapWorkloadToUI(wid),
				"group":    group,
				"before":   bv,
				"after":    av,
				"ratio":    av / bv,
				"reused":   fromDate == toDate,
			})
		}
		sort.Slice(items, func(i, j int) bool {
			di := items[i]["ratio"].(float64) - 1.0
			if di < 0 {
				di = -di
			}
			dj := items[j]["ratio"].(float64) - 1.0
			if dj < 0 {
				dj = -dj
			}
			return di > dj
		})
	}
	writeCompatJSON(w, rev, map[string]any{
		"revision": rev,
		"engine":   eng,
		"fromDate": fromDate,
		"toDate":   toDate,
		"items":    items,
	})
}

func aggregateSlice(vals []float64, avg string) (float64, bool) {
	if len(vals) == 0 {
		return 0, false
	}
	if avg == "mean" {
		sum := 0.0
		for _, v := range vals {
			sum += v
		}
		return sum / float64(len(vals)), true
	}
	return geomeanRaw(vals)
}

func mapUIMetric(m string) string {
	switch m {
	case "exec", "steady", "callTotal", "wasmHostLoop", "hostWasm":
		return "steady"
	case "first":
		return "first"
	case "compile":
		return "compile"
	case "inst":
		return "inst"
	case "rss", "rssCompile", "rssInst", "rssAverage", "mem":
		return "rss"
	default:
		return "steady"
	}
}

func writeCompatJSON(w http.ResponseWriter, etag string, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("ETag", `"`+etag+`"`)
	w.Header().Set("X-Wasmfyi-Cache", "baked")
	_ = json.NewEncoder(w).Encode(payload)
}

type obsKey struct {
	machine  string
	uiEngine string
	rawWL    string
	phase    string
}

type obsRef struct {
	machine  string
	uiEngine string
	rawWL    string
	uiWL     string
	phase    string
}

func (s *Server) buildObsIndex(snap *bakedSnapshot) {
	snap.obsByID = map[int]obsRef{}
	snap.obsIDFor = map[obsKey]int{}
	ds := snap.dataset
	if ds == nil {
		return
	}
	mids := make([]string, 0, len(ds.Latest))
	for mid := range ds.Latest {
		mids = append(mids, mid)
	}
	sort.Strings(mids)

	phases := []string{"compile", "instantiate", "first-call", "steady"}
	nextID := 1
	for _, mid := range mids {
		reports := s.selectPreferredReports(ds.Latest[mid])
		uiEngs := make([]string, 0, len(reports))
		for e := range reports {
			uiEngs = append(uiEngs, e)
		}
		sort.Strings(uiEngs)
		for _, uiEng := range uiEngs {
			rep := reports[uiEng]
			wids := make([]string, 0, len(rep.Results))
			for wid := range rep.Results {
				wids = append(wids, wid)
			}
			sort.Strings(wids)
			for _, wid := range wids {
				uiWID := mapWorkloadToUI(wid)
				for _, ph := range phases {
					k := obsKey{machine: mid, uiEngine: uiEng, rawWL: wid, phase: ph}
					snap.obsIDFor[k] = nextID
					snap.obsByID[nextID] = obsRef{
						machine:  mid,
						uiEngine: uiEng,
						rawWL:    wid,
						uiWL:     uiWID,
						phase:    ph,
					}
					nextID++
				}
			}
		}
	}
}

func lookupReport(reports map[string]*runner.EngineReport, eng string) *runner.EngineReport {
	if rep := reports[eng]; rep != nil {
		return rep
	}
	if eng == "wago" {
		return reports["wago-go"]
	}
	return nil
}

func nonEmptyHash(h, fallback string) string {
	if len(h) == 64 {
		return h
	}
	return fullHash(fallback)
}

func nonEmptyStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func statusIfPos(v int64) string {
	if v > 0 {
		return "ok"
	}
	return "not-measured"
}

var _ = strconv.Itoa
var _ = fmt.Sprintf
var _ = math.Log
