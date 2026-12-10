// Package runner executes statistically rigorous, multi-launch benchmark campaigns
// against NDJSON-over-stdio adapters and emits compact summary + raw sample reports.
package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"runtime"
	"strings"
	"time"

	"github.com/wasm-fyi/wasm.fyi/cli/internal/adapter"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/corpus"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/machine"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/stats"
)

// Options controls benchmark precision and resource measurement.
type Options struct {
	Launches     int           // Minimum fresh process launches per workload (default 5 when adaptive, else 10)
	MaxLaunches  int           // Maximum fresh launches when adaptive stopping is active (default 50)
	TargetErr    float64       // Stop early once steady 95% CI half-width <= TargetErr (e.g. 0.05 = ±5%; 0 disables adaptive)
	TrimOutliers bool          // Apply Tukey 1.5*IQR outlier trimming on summary stats (raw samples kept intact)
	Iterations   int           // Timed iterations inside each launch (default 10)
	Timeout      time.Duration // Max hard duration per workload (default 3m)
	SoftBudget   time.Duration // Soft wall-time budget per workload; finishes current sample before exiting early (0 disables)
	PinCPU       int           // Linux CPU core to pin (-1 = unpinned)
	CollectPerf  bool          // Collect Linux `perf stat` hardware counters when available
	Origin       string        // Origin for downloading missing .wasm artifacts
	OnProgress   func(done, total int, engine, workload, status string)
}

// WorkloadResult is the compact per-workload measurement stored in results JSON.
type WorkloadResult struct {
	Status          string                `json:"status"` // ok | failed | unsupported | timeout
	Error           string                `json:"error,omitempty"`
	WasmSHA256      string                `json:"sha256"`
	WasmBytes       int64                 `json:"bytes"`
	Validate        *stats.CellSummary    `json:"validate,omitempty"`
	Compile         *stats.CellSummary    `json:"compile,omitempty"`
	CompileUsPerKB  float64               `json:"compile_us_per_kb,omitempty"`
	Instantiate     *stats.CellSummary    `json:"inst,omitempty"`
	FirstCall       *stats.CellSummary    `json:"first,omitempty"`
	Steady          *stats.CellSummary    `json:"steady,omitempty"`
	EndToEnd        *stats.CellSummary    `json:"e2e,omitempty"`
	CallPerOpNs     float64               `json:"call_ns,omitempty"`
	BaselineRSS     int64                 `json:"baseline_rss,omitempty"`
	CompileRSSDelta int64                 `json:"compile_rss_delta,omitempty"`
	InstRSSDelta    int64                 `json:"inst_rss_delta,omitempty"`
	ExecRSSDelta    int64                 `json:"exec_rss_delta,omitempty"`
	PeakRSS         int64                 `json:"peak_rss,omitempty"`
	VMBytes         int64                 `json:"vm_bytes,omitempty"`
	Perf            *machine.PerfCounters `json:"perf,omitempty"`
	ChecksumOK      bool                  `json:"checksum_ok"`
}

// RawWorkloadSamples stores downloadable raw per-launch timing arrays compactly.
type RawWorkloadSamples struct {
	CompileNs  []int64   `json:"compile_ns,omitempty"`
	InstNs     []int64   `json:"inst_ns,omitempty"`
	FirstNs    []int64   `json:"first_ns,omitempty"`
	E2ENs      []int64   `json:"e2e_ns,omitempty"`
	SteadyRuns [][]int64 `json:"steady_runs,omitempty"`
}

// ScorpWorkloadEntry stores anonymized per-workload metrics under an opaque
// incremental ID (scorp/001 .. scorp/205) with zero workload names, hashes, or paths.
type ScorpWorkloadEntry struct {
	Status     string  `json:"status"`
	ChecksumOK bool    `json:"checksum_ok"`
	CompileMs  float64 `json:"compile_ms,omitempty"`
	InstMs     float64 `json:"inst_ms,omitempty"`
	FirstMs    float64 `json:"first_ms,omitempty"`
	SteadyMs   float64 `json:"steady_ms,omitempty"`
	E2EMs      float64 `json:"e2e_ms,omitempty"`
	PeakRSS    int64   `json:"peak_rss,omitempty"`
	Error      string  `json:"error,omitempty"`
}

// ScorpSummary holds privacy-preserving aggregate metrics and anonymized
// per-ID results (scorp/001..scorp/205) from the blind-holdout suite (scorp).
// Real workload names, source tracks, hashes, and paths are never published.
type ScorpSummary struct {
	CorpusCount        int                           `json:"corpus_count"`
	Passed             int                           `json:"passed"`
	Failed             int                           `json:"failed"`
	Unsupported        int                           `json:"unsupported"`
	Timeout            int                           `json:"timeout"`
	Shuffled           bool                          `json:"shuffled"`
	VaultSHA256        string                        `json:"vault_sha256,omitempty"`
	WallTimeSec        float64                       `json:"wall_time_s,omitempty"`
	Launches           int                           `json:"launches,omitempty"`
	Iterations         int                           `json:"iterations,omitempty"`
	SteadyGeomeanMs    float64                       `json:"steady_geomean_ms,omitempty"`
	SteadyTotalMs      float64                       `json:"steady_total_ms,omitempty"`
	CompileGeomeanMs   float64                       `json:"compile_geomean_ms,omitempty"`
	InstGeomeanMs      float64                       `json:"inst_geomean_ms,omitempty"`
	E2EGeomeanMs       float64                       `json:"e2e_geomean_ms,omitempty"`
	MeanRelCI          float64                       `json:"mean_rel_ci,omitempty"`
	WeightedGeomeanMs  float64                       `json:"weighted_geomean_ms,omitempty"`
	BaselineFirstVer   string                        `json:"baseline_first_version,omitempty"`
	PublicVsFirstRatio float64                       `json:"public_vs_first_ratio,omitempty"`
	ScorpVsFirstRatio  float64                       `json:"scorp_vs_first_ratio,omitempty"`
	DevianceRatio      float64                       `json:"deviance_ratio,omitempty"`
	DeviancePct        float64                       `json:"deviance_pct,omitempty"`
	RefEngine          string                        `json:"ref_engine,omitempty"`
	RefDevianceRatio   float64                       `json:"ref_deviance_ratio,omitempty"`
	RefDeviancePct     float64                       `json:"ref_deviance_pct,omitempty"`
	Confidence         float64                       `json:"confidence,omitempty"`
	ConfidenceTier     string                        `json:"confidence_tier,omitempty"`
	Workloads          map[string]ScorpWorkloadEntry `json:"workloads,omitempty"`
}

// EngineReport is the complete compact JSON report for one engine on one machine.
type EngineReport struct {
	Schema       int                       `json:"schema"`
	GeneratedAt  string                    `json:"generated_at"`
	WallTimeSec  float64                   `json:"wall_time_s,omitempty"`
	Machine      machine.Info              `json:"machine"`
	Engine       EngineMetadata            `json:"engine"`
	CorpusSHA256 string                    `json:"corpus_sha256"`
	Policy       RunPolicy                 `json:"policy"`
	Results      map[string]WorkloadResult `json:"results"`
	Scorp        *ScorpSummary             `json:"scorp,omitempty"`
}

// RawReport holds downloadable raw launch/iteration samples for one engine on one machine.
type RawReport struct {
	Schema      int                           `json:"schema"`
	GeneratedAt string                        `json:"generated_at"`
	MachineID   string                        `json:"machine_id"`
	EngineID    string                        `json:"engine_id"`
	Samples     map[string]RawWorkloadSamples `json:"samples"`
}

// EngineMetadata stores complete reproducibility metadata for the measured engine.
type EngineMetadata struct {
	ID         string   `json:"id"`
	Adapter    string   `json:"adapter"`
	Name       string   `json:"name"`
	Backend    string   `json:"backend"`
	Kind       string   `json:"kind"`
	Version    string   `json:"version"`
	Host       string   `json:"host_version,omitempty"`
	Language   string   `json:"language"`
	Repository string   `json:"repository"`
	Flags      []string `json:"flags,omitempty"`
	Invocation string   `json:"invocation"` // embedded | aot | cli
}

// RunPolicy documents the exact statistical sampling policy used for this report.
type RunPolicy struct {
	Launches      int     `json:"launches"`
	MaxLaunches   int     `json:"max_launches,omitempty"`
	TargetErr     float64 `json:"target_err,omitempty"`
	OutlierFilter string  `json:"outlier_filter,omitempty"`
	Iterations    int     `json:"iterations"`
	WarmupMode    string  `json:"warmup_mode"`
	Bootstrap     string  `json:"bootstrap"`
}

// RunEngine benchmarks all selected workloads on one Target across fresh process launches.
func RunEngine(ctx context.Context, t adapter.Target, workloads []corpus.Workload, corpusSHA string, mach machine.Info, opts Options) (*EngineReport, *RawReport, error) {
	if opts.Launches < 1 {
		opts.Launches = 5
	}
	if opts.MaxLaunches < opts.Launches {
		if opts.TargetErr > 0 {
			opts.MaxLaunches = max(50, opts.Launches)
		} else {
			opts.MaxLaunches = opts.Launches
		}
	}
	if opts.Iterations < 1 {
		opts.Iterations = 10
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 3 * time.Minute
	}

	// Probe engine info & empty baseline RSS from a fresh process.
	infoResp, baselineRSS, err := probeEngineInfo(ctx, t, opts.PinCPU)
	if err != nil {
		return nil, nil, fmt.Errorf("probe %s: %w", t.CanonicalID, err)
	}

	invMode := "embedded"
	if t.Backend.Kind == "aot" {
		invMode = "aot"
	}
	_, cmdArgs := t.CommandLine()

	now := time.Now().UTC().Format(time.RFC3339)
	runStart := time.Now()
	report := &EngineReport{
		Schema:       2,
		GeneratedAt:  now,
		Machine:      mach,
		CorpusSHA256: corpusSHA,
		Engine: EngineMetadata{
			ID:         t.CanonicalID,
			Adapter:    t.Manifest.ID,
			Name:       t.Manifest.Name,
			Backend:    t.Backend.ID,
			Kind:       t.Backend.Kind,
			Version:    nonEmpty(infoResp.Version, "unknown"),
			Host:       infoResp.HostVersion,
			Language:   t.Manifest.Language,
			Repository: t.Manifest.Repository,
			Flags:      cmdArgs,
			Invocation: invMode,
		},
		Policy: RunPolicy{
			Launches:    opts.Launches,
			MaxLaunches: opts.MaxLaunches,
			TargetErr:   opts.TargetErr,
			OutlierFilter: func() string {
				if opts.TrimOutliers {
					return "tukey-iqr-1.5"
				}
				return "none"
			}(),
			Iterations: opts.Iterations,
			WarmupMode: "detected-barrett",
			Bootstrap:  "hierarchical-1000-ci95",
		},
		Results: make(map[string]WorkloadResult, len(workloads)),
	}
	rawRep := &RawReport{
		Schema:      2,
		GeneratedAt: now,
		MachineID:   mach.ID,
		EngineID:    t.CanonicalID,
		Samples:     make(map[string]RawWorkloadSamples, len(workloads)),
	}

	isTimeoutResult := func(r WorkloadResult) bool {
		if r.Status == "timeout" {
			return true
		}
		low := strings.ToLower(r.Error)
		return strings.Contains(low, "timeout") || strings.Contains(low, "deadline exceeded")
	}

	consecTimeouts := 0
	totalTimeouts := 0
	for i, w := range workloads {
		if err := corpus.EnsureDownloaded(w, opts.Origin); err != nil {
			report.Results[w.ID] = WorkloadResult{
				Status:     "failed",
				Error:      "artifact unavailable: " + err.Error(),
				WasmSHA256: w.SHA256,
				WasmBytes:  w.Bytes,
			}
			continue
		}

		wCtx, cancel := context.WithTimeout(ctx, opts.Timeout)
		res, raw := measureWorkload(wCtx, t, w, baselineRSS, mach, opts)
		cancel()

		report.Results[w.ID] = res
		if raw != nil {
			rawRep.Samples[w.ID] = *raw
		}
		if opts.OnProgress != nil {
			opts.OnProgress(i+1, len(workloads), t.CanonicalID, w.ID, res.Status)
		}

		if isTimeoutResult(res) {
			consecTimeouts++
			totalTimeouts++
		} else {
			consecTimeouts = 0
		}

		// Circuit breaker for pathologically slow runtimes: abort early if an engine
		// hits >=8 consecutive timeouts or >=10 timeouts (>=40% rate) across >=25 workloads.
		if len(workloads) >= 25 && (consecTimeouts >= 8 || (i+1 >= 25 && totalTimeouts >= 10 && float64(totalTimeouts)/float64(i+1) >= 0.40)) {
			reason := fmt.Sprintf("pathologically slow (aborted after %d timeouts in %d/%d workloads)", totalTimeouts, i+1, len(workloads))
			for j := i + 1; j < len(workloads); j++ {
				rw := workloads[j]
				report.Results[rw.ID] = WorkloadResult{
					Status:      "timeout",
					Error:       reason,
					WasmSHA256:  rw.SHA256,
					WasmBytes:   rw.Bytes,
					BaselineRSS: baselineRSS,
				}
			}
			if opts.OnProgress != nil {
				opts.OnProgress(len(workloads), len(workloads), t.CanonicalID, reason, "timeout")
			}
			break
		}
	}

	report.WallTimeSec = math.Round(time.Since(runStart).Seconds()*1000) / 1000
	return report, rawRep, nil
}

func probeEngineInfo(ctx context.Context, t adapter.Target, pinCPU int) (adapter.Response, int64, error) {
	sess, err := adapter.Start(ctx, t, pinCPU)
	if err != nil {
		return adapter.Response{}, 0, err
	}
	resp, err := sess.Send(map[string]any{"op": "info"})
	if err != nil {
		_, _ = sess.Close()
		return adapter.Response{}, 0, err
	}
	osRSS, _ := sess.Close()
	return resp, effectiveRSS(t.Backend.Kind == "aot", osRSS, resp.RSSBytes), nil
}

// effectiveRSS picks the cleanest peak RSS reading.
// On Linux, embedded adapters' self-reported getrusage(RUSAGE_SELF) inherits the parent
// wasmfyi process's hiwater_rss across fork()+execve(), whereas osRSS comes from
// /proc/<pid>/status VmHWM (which resets on execve). AOT adapters may spawn external
// compiler subprocesses whose peak RSS is only reflected in reportedRSS.
func effectiveRSS(isAOT bool, osRSS, reportedRSS int64) int64 {
	if runtime.GOOS == "linux" && !isAOT && osRSS > 0 {
		return osRSS
	}
	return max(osRSS, reportedRSS)
}

// iterConverged returns true once at least 3 samples have been collected and the
// outlier-trimmed spread (max - min) / median is strictly below targetErr (e.g. 0.05 = 5%).
func iterConverged(samples []float64, targetErr float64, trimOutliers bool) bool {
	if targetErr <= 0 || len(samples) < 3 {
		return false
	}
	xs := samples
	if trimOutliers {
		xs, _ = stats.FilterOutliers(samples)
	}
	if len(xs) < 2 {
		return false
	}
	lo, hi := xs[0], xs[0]
	for _, v := range xs[1:] {
		if v < lo {
			lo = v
		}
		if v > hi {
			hi = v
		}
	}
	med := stats.Median(xs)
	return med > 0 && (hi-lo)/med < targetErr
}

func measureWorkload(ctx context.Context, t adapter.Target, w corpus.Workload, baselineRSS int64, mach machine.Info, opts Options) (WorkloadResult, *RawWorkloadSamples) {
	workloadStart := time.Now()
	res := WorkloadResult{
		Status:      "ok",
		WasmSHA256:  w.SHA256,
		WasmBytes:   w.Bytes,
		BaselineRSS: baselineRSS,
	}
	raw := &RawWorkloadSamples{}

	// Determine repeat count for ultra-fast Host->Wasm call latency and sub-microsecond microbenchmarks.
	repeat := 1
	perOpDivisor := 1.0
	if w.Kind == "call_host_to_wasm" {
		repeat = 10000
	} else if w.ID == "micro/tiny-add" || w.ID == "micro/dispatch-indirect" || w.ID == "micro/many-funcs" || w.ID == "micro/memory-sum" || w.ID == "kernels/numeric-simpson" {
		repeat = 1000
		perOpDivisor = 1000.0
	}

	var (
		compileSamples  []float64
		validateSamples []float64
		instSamples     []float64
		firstSamples    []float64
		e2eSamples      []float64
		steadyLaunches  [][]float64
		peakCompileRSS  int64
		peakInstRSS     int64
		peakExecRSS     int64
		peakVMBytes     int64
	)

	// Phase-isolated RSS probe on Launch 0:
	// (a) compile-only isolated process -> exact OS compile peak RSS
	if cRSS, err := isolatedCompileRSS(ctx, t, w, opts.PinCPU); err == nil {
		peakCompileRSS = cRSS
	}
	// (b) compile+instantiate isolated process -> exact OS instantiate peak RSS
	if iRSS, err := isolatedInstRSS(ctx, t, w, opts.PinCPU); err == nil {
		peakInstRSS = iRSS
	}

	// Run up to MaxLaunches fresh process launches; stop early once min Launches are
	// reached and steady-state 95% CI relative half-width <= opts.TargetErr (e.g. ±5%).
	maxLaunches := opts.MaxLaunches
	if maxLaunches < opts.Launches {
		maxLaunches = opts.Launches
	}
	for launch := 0; launch < maxLaunches; launch++ {
		if ctx.Err() != nil {
			res.Status = "timeout"
			res.Error = "workload exceeded timeout"
			return res, raw
		}
		sess, err := adapter.Start(ctx, t, opts.PinCPU)
		if err != nil {
			res.Status = "failed"
			res.Error = err.Error()
			return res, raw
		}

		// Measure true cold end-to-end wall time around compile -> instantiate -> first call.
		e2eStart := time.Now()

		cResp, err := sess.Send(map[string]any{"op": "compile", "path": w.AbsPath})
		if err != nil || !cResp.OK {
			_, _ = sess.Close()
			return failResult(res, cResp, err), raw
		}
		if cResp.ValidateNs > 0 {
			validateSamples = append(validateSamples, float64(cResp.ValidateNs))
		}
		compileSamples = append(compileSamples, float64(cResp.TimeNs))
		raw.CompileNs = append(raw.CompileNs, cResp.TimeNs)

		iResp, err := sess.Send(map[string]any{
			"op":        "instantiate",
			"module_id": cResp.ModuleID,
			"imports":   w.Imports,
		})
		if err != nil || !iResp.OK {
			_, _ = sess.Close()
			return failResult(res, iResp, err), raw
		}

		var (
			callResp       adapter.Response
			firstNs        int64
			callInstNs     int64
			callRSS        int64
			iterSamplesNs  []int64
			iterFloats     []float64
		)
		perSampleLoop := opts.Iterations > 1 && t.Backend.Kind != "aot" && (opts.SoftBudget > 0 || opts.TargetErr > 0)
		if perSampleLoop {
			for iter := 0; iter < opts.Iterations; iter++ {
				resp, sendErr := sess.Send(map[string]any{
					"op":          "call",
					"instance_id": iResp.InstanceID,
					"export":      w.Export,
					"args":        w.Args,
					"samples":     1,
					"warmup":      0,
					"repeat":      repeat,
				})
				if sendErr != nil || !resp.OK {
					_, _ = sess.Close()
					return failResult(res, resp, sendErr), raw
				}
				if !verifyExpected(resp.Results, w.Expected) {
					_, _ = sess.Close()
					res.Status = "failed"
					res.ChecksumOK = false
					res.Error = fmt.Sprintf("checksum mismatch: expected %v, got %v", w.Expected, resp.Results)
					return res, raw
				}
				if iter == 0 {
					firstNs = resp.FirstNs
					callInstNs = resp.InstNs
				}
				if resp.RSSBytes > callRSS {
					callRSS = resp.RSSBytes
				}
				var sampleNs int64
				if len(resp.SamplesNs) > 0 {
					sampleNs = resp.SamplesNs[0]
				} else {
					sampleNs = resp.FirstNs
				}
				iterSamplesNs = append(iterSamplesNs, sampleNs)
				iterFloats = append(iterFloats, float64(sampleNs)/perOpDivisor)

				// Early exit 1: soft wall-time budget reached (never cancels mid-sample).
				if opts.SoftBudget > 0 && time.Since(workloadStart) >= opts.SoftBudget {
					break
				}
				// Early exit 2: outlier-trimmed spread < targetErr (e.g. < 5%).
				if iterConverged(iterFloats, opts.TargetErr, opts.TrimOutliers) {
					break
				}
			}
			callResp.OK = true
			callResp.FirstNs = firstNs
			callResp.InstNs = callInstNs
			callResp.RSSBytes = callRSS
			callResp.SamplesNs = iterSamplesNs
		} else {
			callResp, err = sess.Send(map[string]any{
				"op":          "call",
				"instance_id": iResp.InstanceID,
				"export":      w.Export,
				"args":        w.Args,
				"samples":     opts.Iterations,
				"warmup":      0,
				"repeat":      repeat,
			})
			if err != nil || !callResp.OK {
				_, _ = sess.Close()
				return failResult(res, callResp, err), raw
			}
			// Verify exact output checksum on EVERY SINGLE LAUNCH!
			if !verifyExpected(callResp.Results, w.Expected) {
				_, _ = sess.Close()
				res.Status = "failed"
				res.ChecksumOK = false
				res.Error = fmt.Sprintf("checksum mismatch: expected %v, got %v", w.Expected, callResp.Results)
				return res, raw
			}
		}

		// Measured cold end-to-end time: subtract steady-iteration extras beyond first call if multi-iter.
		totalWall := time.Since(e2eStart).Nanoseconds()
		extraSteady := int64(0)
		for k := 1; k < len(callResp.SamplesNs); k++ {
			extraSteady += callResp.SamplesNs[k]
		}
		e2eNs := totalWall - extraSteady
		if e2eNs < cResp.TimeNs+iResp.TimeNs+callResp.FirstNs {
			e2eNs = cResp.TimeNs + iResp.TimeNs + callResp.FirstNs
		}
		e2eSamples = append(e2eSamples, float64(e2eNs))
		raw.E2ENs = append(raw.E2ENs, e2eNs)

		// Handle AOT adapters that report inst_ns during call.
		instNs := iResp.TimeNs
		if instNs == 0 && callResp.InstNs > 0 {
			instNs = callResp.InstNs
		}
		instSamples = append(instSamples, float64(instNs))
		raw.InstNs = append(raw.InstNs, instNs)

		firstSamples = append(firstSamples, float64(callResp.FirstNs)/perOpDivisor)
		raw.FirstNs = append(raw.FirstNs, callResp.FirstNs)

		runFloats := make([]float64, len(callResp.SamplesNs))
		for k, v := range callResp.SamplesNs {
			runFloats[k] = float64(v) / perOpDivisor
		}
		steadyLaunches = append(steadyLaunches, runFloats)
		raw.SteadyRuns = append(raw.SteadyRuns, callResp.SamplesNs)

		if launch == 0 {
			if vm := sess.ProbeVMBytes(); vm > peakVMBytes {
				peakVMBytes = vm
			}
		}
		osRSS, _ := sess.Close()
		execRSS := effectiveRSS(t.Backend.Kind == "aot", osRSS, callResp.RSSBytes)
		if execRSS > peakExecRSS {
			peakExecRSS = execRSS
		}

		// Soft wall-time budget early exit across launches (always finishes at least 1 full launch/sample).
		if opts.SoftBudget > 0 && time.Since(workloadStart) >= opts.SoftBudget {
			break
		}

		// Adaptive early stopping once we have at least opts.Launches and steady 95% CI is within ±TargetErr.
		if opts.TargetErr > 0 && launch+1 >= opts.Launches && launch+1 < maxLaunches {
			probe := stats.SummarizeLaunchesWithOptions(steadyLaunches, true, opts.TrimOutliers)
			if probe.Median > 0 && stats.RelativeCIHalfWidth(probe.CI95, probe.Median) <= opts.TargetErr {
				break
			}
		}
	}

	// Optional Linux hardware counters via `perf stat` on a single clean pass.
	if opts.CollectPerf && mach.PerfAvailable {
		bin, args := t.CommandLine()
		stdinPayload := fmt.Sprintf(
			"{\"op\":\"compile\",\"path\":%q}\n{\"op\":\"instantiate\",\"module_id\":\"m1\",\"imports\":%q}\n{\"op\":\"call\",\"instance_id\":\"i1\",\"export\":%q,\"args\":%s,\"samples\":1,\"repeat\":%d}\n{\"op\":\"quit\"}\n",
			w.AbsPath, w.Imports, w.Export, marshalArgs(w.Args), repeat,
		)
		if pc, err := machine.MeasurePerf(ctx, opts.PinCPU, bin, args, t.Manifest.Dir, []byte(stdinPayload)); err == nil && pc != nil {
			res.Perf = pc
		}
	}

	// Summarize every phase with full statistical rigor (and optional Tukey IQR outlier trimming).
	res.ChecksumOK = true
	if len(validateSamples) > 0 {
		s := stats.SummarizeScalarsWithOptions(validateSamples, opts.TrimOutliers)
		res.Validate = &s
	}
	compSum := stats.SummarizeScalarsWithOptions(compileSamples, opts.TrimOutliers)
	res.Compile = &compSum
	if w.Bytes > 0 {
		kb := float64(w.Bytes) / 1024.0
		res.CompileUsPerKB = math.Round(((compSum.Median/1000.0)/kb)*100) / 100
	}
	instSum := stats.SummarizeScalarsWithOptions(instSamples, opts.TrimOutliers)
	res.Instantiate = &instSum
	firstSum := stats.SummarizeScalarsWithOptions(firstSamples, opts.TrimOutliers)
	res.FirstCall = &firstSum
	steadySum := stats.SummarizeLaunchesWithOptions(steadyLaunches, true, opts.TrimOutliers)
	res.Steady = &steadySum
	e2eSum := stats.SummarizeScalarsWithOptions(e2eSamples, opts.TrimOutliers)
	res.EndToEnd = &e2eSum

	if w.Kind == "call_host_to_wasm" && repeat > 1 {
		res.CallPerOpNs = math.Round((steadySum.Median/float64(repeat))*100) / 100
	} else if w.Kind == "call_wasm_to_host" && w.Iterations > 0 {
		res.CallPerOpNs = math.Round((steadySum.Median/float64(w.Iterations))*100) / 100
	}

	res.CompileRSSDelta = max(0, peakCompileRSS-baselineRSS)
	res.InstRSSDelta = max(0, peakInstRSS-baselineRSS)
	res.ExecRSSDelta = max(0, peakExecRSS-baselineRSS)
	res.PeakRSS = max(peakExecRSS, max(peakCompileRSS, peakInstRSS))
	res.VMBytes = peakVMBytes
	return res, raw
}

func isolatedCompileRSS(ctx context.Context, t adapter.Target, w corpus.Workload, pinCPU int) (int64, error) {
	sess, err := adapter.Start(ctx, t, pinCPU)
	if err != nil {
		return 0, err
	}
	resp, err := sess.Send(map[string]any{"op": "compile", "path": w.AbsPath})
	osRSS, _ := sess.Close()
	if err != nil || !resp.OK {
		return osRSS, err
	}
	return effectiveRSS(t.Backend.Kind == "aot", osRSS, resp.RSSBytes), nil
}

func isolatedInstRSS(ctx context.Context, t adapter.Target, w corpus.Workload, pinCPU int) (int64, error) {
	sess, err := adapter.Start(ctx, t, pinCPU)
	if err != nil {
		return 0, err
	}
	cResp, err := sess.Send(map[string]any{"op": "compile", "path": w.AbsPath})
	if err != nil || !cResp.OK {
		osRSS, _ := sess.Close()
		return osRSS, err
	}
	iResp, err := sess.Send(map[string]any{"op": "instantiate", "module_id": cResp.ModuleID, "imports": w.Imports})
	osRSS, _ := sess.Close()
	if err != nil || !iResp.OK {
		return osRSS, err
	}
	return effectiveRSS(t.Backend.Kind == "aot", osRSS, iResp.RSSBytes), nil
}

func failResult(res WorkloadResult, resp adapter.Response, err error) WorkloadResult {
	res.ChecksumOK = false
	if resp.Status != "" {
		res.Status = resp.Status
	} else {
		res.Status = "failed"
	}
	if resp.Error != "" {
		res.Error = resp.Error
	} else if err != nil {
		res.Error = err.Error()
	}
	return res
}

func verifyExpected(got, expected []string) bool {
	if len(expected) == 0 {
		return true
	}
	if len(got) != len(expected) {
		return false
	}
	for i := range expected {
		if strings.TrimSpace(got[i]) != strings.TrimSpace(expected[i]) {
			return false
		}
	}
	return true
}

func marshalArgs(args []uint64) string {
	b, _ := json.Marshal(args)
	return string(b)
}

func nonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
