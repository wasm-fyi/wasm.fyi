// wasmfyi — statistically rigorous WebAssembly benchmark CLI & live server.
// Terminal presentation follows Wago CLI conventions (bold headings, dim syntax,
// cyan completions, red errors with dim hints, NO_COLOR & TTY aware).
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/wasm-fyi/wasm.fyi/cli/internal/adapter"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/corpus"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/data"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/machine"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/runner"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/schedule"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/server"
	"github.com/wasm-fyi/wasm.fyi/cli/internal/ui"
)

var cliVersion = "dev"

func defaultDataDir() string {
	if v := os.Getenv("WASMFYI_DATA_DIR"); v != "" {
		return v
	}
	if _, err := os.Stat("data/results"); err == nil {
		abs, _ := filepath.Abs("data")
		return abs
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".wasmfyi", "data")
}

func findRepoDir(name string) string {
	if v := os.Getenv("WASMFYI_" + strings.ToUpper(name) + "_DIR"); v != "" {
		return v
	}
	candidates := []string{name, filepath.Join("..", name)}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "..", "share", "wasmfyi", name),
			filepath.Join(dir, "..", name),
		)
	}
	home, _ := os.UserHomeDir()
	candidates = append(candidates, filepath.Join(home, ".wasmfyi", name))
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			abs, _ := filepath.Abs(c)
			return abs
		}
	}
	return name
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		if len(args) > 1 && args[0] == "help" {
			printSubHelp(args[1])
			return
		}
		printRootHelp()
		return
	}
	if args[0] == "-v" || args[0] == "--version" || args[0] == "version" {
		fmt.Printf("wasmfyi %s (%s/%s)\n", cliVersion, runtime.GOOS, runtime.GOARCH)
		return
	}

	cmd := args[0]
	rest := args[1:]
	switch cmd {
	case "run", "bench":
		cmdRun(rest)
	case "adapters", "engines", "plugins":
		cmdAdapters(rest)
	case "corpora":
		cmdCorpora(rest)
	case "sync", "pull":
		cmdSync(rest)
	case "compare":
		cmdCompare(rest)
	case "schedule", "schedules":
		cmdSchedule(rest)
	case "serve":
		cmdServe(rest)
	case "doctor":
		cmdDoctor(rest)
	case "uninstall":
		cmdUninstall(rest)
	default:
		known := []string{"run", "bench", "adapters", "engines", "corpora", "sync", "pull", "compare", "schedule", "serve", "doctor", "uninstall", "version", "help"}
		hint := "Run `wasmfyi --help` to list available commands."
		if s := ui.Suggest(cmd, known); s != "" {
			hint = fmt.Sprintf("did you mean %q? Run `wasmfyi --help` for usage.", s)
		}
		ui.UsageHint(hint, "unknown command %q", cmd)
	}
}

func printRootHelp() {
	fmt.Printf("%s — %s\n\n", ui.Bold("wasmfyi"), "statistically rigorous WebAssembly runtime benchmarks")
	fmt.Printf("%s wasmfyi %s %s\n\n", ui.Bold("Usage:"), ui.Dim("<command>"), ui.Dim("[flags]"))
	fmt.Printf("%s\n", ui.Bold("Commands:"))
	rows := [][3]string{
		{"run", "[flags]", "measure adapters on Wasm 1.0 corpora or local .wasm files"},
		{"adapters", "[build|test|init|id]", "list, build, verify, or scaffold runtime adapters"},
		{"corpora", "[verify|family]", "list and verify pure Wasm 1.0 benchmark corpora"},
		{"sync", "[--repo|--origin]", "shallow-clone or pull latest compact JSON benchmark data"},
		{"compare", "<a> <b>", "compare two engines with Kalibera & Jones CIs and W/L/T"},
		{"schedule", "[list|add|run|export]", "configure, run, or export recurring benchmark schedules"},
		{"serve", "[-p port]", "serve live API + real-time baked static website locally"},
		{"doctor", "", "inspect machine setup, perf counters, and adapter toolchains"},
		{"uninstall", "[--yes]", "cleanly remove wasmfyi binary, cache, and local installation"},
		{"version", "", "show CLI version and platform"},
	}
	for _, r := range rows {
		fmt.Printf("  %-11s %s  %s\n", r[0], ui.Dim(fmt.Sprintf("%-20s", r[1])), r[2])
	}
	fmt.Printf("\n%s\n", ui.Bold("Flags:"))
	fmt.Printf("  %s  %s\n", ui.DimSyntax(fmt.Sprintf("%-22s", "--json")), "print machine-readable JSON output")
	fmt.Printf("  %s  %s\n", ui.DimSyntax(fmt.Sprintf("%-22s", "--help, -h")), "show help for any command")
	fmt.Printf("  %s  %s\n", ui.DimSyntax(fmt.Sprintf("%-22s", "--version, -v")), "show version information")
	fmt.Printf("\n%s\n", ui.Dim("Run `wasmfyi <command> --help` for flags and examples. Alias: bench -> run, engines -> adapters, pull -> sync."))
}

func printSubHelp(sub string) {
	switch sub {
	case "run", "bench":
		cmdRun([]string{"--help"})
	case "adapters", "engines":
		cmdAdapters([]string{"--help"})
	case "corpora":
		cmdCorpora([]string{"--help"})
	case "sync", "pull":
		cmdSync([]string{"--help"})
	case "compare":
		cmdCompare([]string{"--help"})
	case "schedule", "schedules":
		cmdSchedule([]string{"--help"})
	case "serve":
		cmdServe([]string{"--help"})
	default:
		printRootHelp()
	}
}

func cmdRun(args []string) {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var (
		enginesStr  string
		corporaStr  string
		wasmPath    string
		exportName  string
		argsStr     string
		expectedStr string
		launches     int
		maxLaunches  int
		targetErr    float64
		trimOutliers bool
		autoBuild    bool
		iters        int
		pinCPU       int
		timeoutStr    string
		softBudgetStr string
		dataDir       string
		adaptersDir  string
		corporaDir   string
		origin       string
		usePerf      bool
		noSave       bool
		mergeSave    bool
		jsonOut      bool
		historyDates string
	)
	fs.StringVar(&enginesStr, "e", "", "comma-separated adapter/backend selectors")
	fs.StringVar(&enginesStr, "engines", "", "comma-separated adapter/backend selectors")
	fs.StringVar(&corporaStr, "c", "", "comma-separated corpus selectors (default: all)")
	fs.StringVar(&corporaStr, "corpora", "", "comma-separated corpus selectors")
	fs.StringVar(&wasmPath, "wasm", "", "benchmark a custom local .wasm file")
	fs.StringVar(&exportName, "export", "benchmark", "exported function name for --wasm")
	fs.StringVar(&argsStr, "args", "", "comma-separated integer arguments for --wasm")
	fs.StringVar(&expectedStr, "expected", "", "expected output checksum for --wasm")
	fs.IntVar(&launches, "launches", 5, "minimum fresh process launches per workload (min 1, default 5)")
	fs.IntVar(&maxLaunches, "max-launches", 50, "maximum fresh launches when adaptive stopping is active (default 50)")
	fs.Float64Var(&targetErr, "target-err", 0.05, "stop early once steady 95% CI half-width <= target-err (default 0.05 = ±5%; 0 disables)")
	fs.BoolVar(&trimOutliers, "trim-outliers", true, "trim extreme jitter outliers via Tukey 1.5*IQR fence in final summary (raw samples preserved)")
	fs.BoolVar(&autoBuild, "auto-build", true, "automatically build selected runtime adapters if not built yet")
	fs.IntVar(&iters, "iters", 10, "timed iterations per launch for warmup detection (default 10)")
	fs.IntVar(&pinCPU, "pin-cpu", 0, "Linux CPU core to pin (-1 to disable)")
	fs.StringVar(&timeoutStr, "timeout", "3m", "max hard duration per workload")
	fs.StringVar(&softBudgetStr, "soft-budget", "15s", "soft wall-time budget per workload; finishes current sample before exiting early (0 disables)")
	fs.StringVar(&dataDir, "data", defaultDataDir(), "compact JSON data directory")
	fs.StringVar(&adaptersDir, "adapters", findRepoDir("adapters"), "adapters directory")
	fs.StringVar(&corporaDir, "corpora-dir", findRepoDir("corpora"), "corpora directory")
	fs.StringVar(&origin, "origin", "https://wasm.fyi", "origin for downloading missing .wasm artifacts")
	fs.BoolVar(&usePerf, "perf", true, "collect Linux perf stat hardware counters when available")
	fs.BoolVar(&noSave, "no-save", false, "do not save results into data directory")
	fs.BoolVar(&mergeSave, "merge", false, "merge measured workloads into existing latest/history reports instead of overwriting")
	fs.BoolVar(&jsonOut, "json", false, "emit machine-readable JSON summary")
	fs.StringVar(&historyDates, "history-dates", "", "comma-separated YYYY-MM-DD dates to save history snapshots only (does not overwrite latest/)")
	fs.Usage = func() {
		fmt.Printf("%s wasmfyi run %s\n\n", ui.Bold("Usage:"), ui.Dim("[flags]"))
		fmt.Println("Measure compile, instantiate, first call, steady exec, end-to-end, RSS deltas, and call latency.")
		fmt.Printf("\n%s\n", ui.Bold("Flags:"))
		flagHelp := [][2]string{
			{"--engines, -e <ids>", "adapter/backend selectors (e.g. v8,wasmtime-cranelift,wago)"},
			{"--corpora, -c <ids>", "corpus selectors (e.g. kernels/image-blur,micro,calls,all)"},
			{"--wasm <file.wasm>", "benchmark a custom local .wasm file"},
			{"--export <name>", "exported function for --wasm (default: benchmark)"},
			{"--args <a,b,...>", "unsigned integer args for --wasm"},
			{"--expected <val>", "expected return checksum for --wasm"},
			{"--launches <n>", "fresh process launches per workload (default: 10)"},
			{"--iters <n>", "timed iterations inside each launch (default: 10)"},
			{"--pin-cpu <core>", "Linux CPU core for taskset pinning (default: 0; -1 disables)"},
			{"--perf", "collect Linux perf hardware counters when available (default: true)"},
			{"--data <dir>", "data directory for saving compact JSON reports"},
			{"--no-save", "print results without writing JSON files"},
			{"--json", "output JSON summary to stdout"},
		}
		for _, r := range flagHelp {
			fmt.Printf("  %s  %s\n", ui.DimSyntax(fmt.Sprintf("%-22s", r[0])), r[1])
		}
		fmt.Printf("\n%s\n", ui.Bold("Examples:"))
		fmt.Println("  wasmfyi run -e v8,wazero-compiler,wago -c kernels/image-blur")
		fmt.Println("  wasmfyi run -e wasmtime-cranelift,wasmtime-winch -c micro,calls --launches 10")
		fmt.Println("  wasmfyi run -e v8 --wasm ./my.wasm --export fib --args 28 --expected 317811")
	}
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	ui.JSONMode = jsonOut

	manifests, err := adapter.Discover(adaptersDir)
	if err != nil {
		ui.FatalHint("Pass --adapters <path> or run inside the wasm.fyi repository.", "cannot discover adapters in %s: %v", adaptersDir, err)
	}

	var selectors []string
	if enginesStr != "" {
		selectors = strings.Split(enginesStr, ",")
	} else {
		// Interactive Wago-style inline picker when run in a terminal without -e
		all := adapter.AllTargets(manifests)
		var items []ui.PickItem
		for _, t := range all {
			items = append(items, ui.PickItem{
				ID:          t.CanonicalID,
				Label:       t.CanonicalID,
				Detail:      fmt.Sprintf("%s (%s)", t.Backend.Name, t.Backend.Kind),
				Recommended: t.Manifest.IsReady(),
			})
		}
		picked, err := ui.MultiSelect("Select adapters to benchmark:", items)
		if err != nil {
			ui.UsageHint("Pass -e <adapter> (e.g. -e v8,wazero-compiler). See `wasmfyi adapters`.", "no adapters selected: %v", err)
		}
		selectors = picked
	}

	targets, err := adapter.ResolveSelectors(manifests, selectors)
	if err != nil {
		var known []string
		for _, t := range adapter.AllTargets(manifests) {
			known = append(known, t.CanonicalID)
		}
		hint := "Run `wasmfyi adapters` to list available adapters."
		if s := ui.Suggest(enginesStr, known); s != "" {
			hint = fmt.Sprintf("did you mean %q? Run `wasmfyi adapters` to list all.", s)
		}
		ui.UsageHint(hint, "%v", err)
	}

	// Verify selected adapters are built/ready (auto-building missing ones when --auto-build is enabled).
	builtAdapters := map[string]bool{}
	for _, t := range targets {
		if !t.Manifest.IsReady() {
			if !autoBuild {
				ui.FatalHint(fmt.Sprintf("Run `wasmfyi adapters build %s` first (or omit --auto-build=false).", t.Manifest.ID), "adapter %s is not built yet", t.CanonicalID)
			}
			if !builtAdapters[t.Manifest.ID] {
				if !jsonOut {
					fmt.Printf("  %s building adapter %s...\n", ui.Cyan("→"), ui.Bold(t.Manifest.ID))
				}
				if err := adapter.BuildAdapter(context.Background(), t.Manifest, os.Stderr, os.Stderr); err != nil {
					ui.Fatal("auto-build adapter %s failed: %v", t.Manifest.ID, err)
				}
				builtAdapters[t.Manifest.ID] = true
			}
			if !t.Manifest.IsReady() {
				ui.Fatal("adapter %s is still not ready after build", t.CanonicalID)
			}
		}
	}

	// Resolve workloads (either custom --wasm or corpora manifest).
	var workloads []corpus.Workload
	corpusSHA := "custom"
	if wasmPath != "" {
		abs, err := filepath.Abs(wasmPath)
		if err != nil {
			ui.Fatal("invalid wasm path: %v", err)
		}
		st, err := os.Stat(abs)
		if err != nil {
			ui.Fatal("cannot open %s: %v", abs, err)
		}
		var parsedArgs []uint64
		if argsStr != "" {
			for _, tok := range strings.Split(argsStr, ",") {
				v, err := strconv.ParseUint(strings.TrimSpace(tok), 10, 64)
				if err != nil {
					ui.Usage("invalid --args integer %q", tok)
				}
				parsedArgs = append(parsedArgs, v)
			}
		}
		var expected []string
		if expectedStr != "" {
			expected = []string{strings.TrimSpace(expectedStr)}
		}
		workloads = []corpus.Workload{{
			ID:          "custom/" + strings.TrimSuffix(filepath.Base(abs), ".wasm"),
			Name:        strings.TrimSuffix(filepath.Base(abs), ".wasm"),
			Family:      "custom",
			Kind:        "custom",
			Category:    "Custom",
			WasmVersion: "1.0",
			ABI:         "core",
			Imports:     "none",
			Export:      exportName,
			Args:        parsedArgs,
			Expected:    expected,
			Bytes:       st.Size(),
			AbsPath:     abs,
		}}
	} else {
		if err := corpus.EnsureManifest(corporaDir, origin); err != nil {
			ui.FatalHint("Run `node corpora/build.mjs` or pass --corpora-dir <path>.", "cannot fetch corpora manifest: %v", err)
		}
		cm, err := corpus.Load(corporaDir)
		if err != nil {
			ui.FatalHint("Run `node corpora/build.mjs` or pass --corpora-dir <path>.", "cannot load corpora manifest: %v", err)
		}
		corpusSHA = cm.SHA256
		var cSelectors []string
		if corporaStr != "" {
			cSelectors = strings.Split(corporaStr, ",")
		}
		workloads, err = cm.Resolve(cSelectors)
		if err != nil {
			ui.UsageHint("Run `wasmfyi corpora` to see available selectors.", "%v", err)
		}
	}

	timeout, err := time.ParseDuration(timeoutStr)
	if err != nil {
		ui.Usage("invalid --timeout %q: %v", timeoutStr, err)
	}
	var softBudget time.Duration
	if softBudgetStr != "" && softBudgetStr != "0" {
		softBudget, err = time.ParseDuration(softBudgetStr)
		if err != nil {
			ui.Usage("invalid --soft-budget %q: %v", softBudgetStr, err)
		}
	}
	mach := machine.Probe(pinCPU)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if !jsonOut {
		fmt.Printf("\n%s\n", ui.Bold("wasmfyi run"))
		ui.Detail(os.Stdout, "Machine", mach.Label)
		var names []string
		for _, t := range targets {
			names = append(names, t.CanonicalID)
		}
		ui.Detail(os.Stdout, "Adapters", strings.Join(names, ", "))
		ui.Detail(os.Stdout, "Workloads", fmt.Sprintf("%d pure Wasm 1.0 module(s)", len(workloads)))
		if targetErr > 0 {
			ui.Detail(os.Stdout, "Sampling", fmt.Sprintf("%d..%d adaptive launches (stop ≤ ±%.1f%% 95%% CI) × %d iters · Barrett warmup · Tukey IQR trim=%v", launches, maxLaunches, targetErr*100, iters, trimOutliers))
		} else {
			ui.Detail(os.Stdout, "Sampling", fmt.Sprintf("%d fresh launches × %d iters · Barrett warmup · Kalibera 95%% CI · Tukey IQR trim=%v", launches, iters, trimOutliers))
		}
		if mach.PerfAvailable && usePerf {
			ui.Detail(os.Stdout, "Perf PMU", "enabled (instructions, cycles, IPC, branch/L1i/iTLB misses)")
		}
		fmt.Println()
	}

	store := data.Open(dataDir)
	var allReports []*runner.EngineReport
	for _, t := range targets {
		rep, rawRep, err := runner.RunEngine(ctx, t, workloads, corpusSHA, mach, runner.Options{
			Launches:     launches,
			MaxLaunches:  maxLaunches,
			TargetErr:    targetErr,
			TrimOutliers: trimOutliers,
			Iterations:   iters,
			Timeout:      timeout,
			SoftBudget:   softBudget,
			PinCPU:       pinCPU,
			CollectPerf:  usePerf,
			Origin:       origin,
			OnProgress: func(done, total int, eng, wl, status string) {
				if !jsonOut {
					mark := ui.Cyan("✓")
					if status != "ok" {
						mark = ui.Red("✗")
					}
					ui.ProgressLine(os.Stdout, fmt.Sprintf("  %-22s %3d/%-3d %s %s", eng, done, total, mark, ui.Dim(wl)))
				}
			},
		})
		if !jsonOut {
			ui.FinishProgress(os.Stdout)
		}
		if err != nil {
			ui.Fatal("engine %s failed: %v", t.CanonicalID, err)
		}
		allReports = append(allReports, rep)

		if !noSave && wasmPath == "" {
			if strings.TrimSpace(historyDates) != "" {
				dates := strings.Split(historyDates, ",")
				var paths []string
				var err error
				if mergeSave {
					paths, err = store.MergeHistoryReport(rep, dates)
				} else {
					paths, err = store.SaveHistoryReport(rep, dates)
				}
				if err != nil {
					ui.Fatal("save history report: %v", err)
				}
				if !jsonOut {
					verb := "saved"
					if mergeSave {
						verb = "merged"
					}
					fmt.Printf("  %s %-22s %s\n", ui.Cyan("✓"), t.CanonicalID, ui.Dim(fmt.Sprintf("%s %d history snapshot(s) → %s", verb, len(paths), historyDates)))
				}
			} else {
				var sp, rp string
				var err error
				if mergeSave {
					sp, rp, err = store.MergeReport(rep, rawRep)
				} else {
					sp, rp, err = store.SaveReport(rep, rawRep)
				}
				if err != nil {
					ui.Fatal("save report: %v", err)
				}
				if !jsonOut {
					verb := "saved"
					if mergeSave {
						verb = "merged"
					}
					fmt.Printf("  %s %-22s %s\n", ui.Cyan("✓"), t.CanonicalID, ui.Dim(fmt.Sprintf("%s → %s (+ %s)", verb, ui.DisplayPath(sp), filepath.Base(rp))))
				}
			}
		}
		if !jsonOut {
			printReportTable(rep, workloads)
		}
	}

	if jsonOut {
		_ = json.NewEncoder(os.Stdout).Encode(allReports)
	}
}

func printReportTable(rep *runner.EngineReport, workloads []corpus.Workload) {
	fmt.Printf("\n%s %s %s\n", ui.Bold(rep.Engine.ID), ui.Dim(rep.Engine.Version), ui.Dim("("+rep.Engine.Kind+")"))
	fmt.Printf("  %-26s %10s %10s %10s %10s %9s %s\n",
		ui.Dim("Workload"), ui.Dim("Compile"), ui.Dim("Inst"), ui.Dim("First"), ui.Dim("Steady"), ui.Dim("Peak RSS"), ui.Dim("Warmup / Status"))
	shown := 0
	for _, w := range workloads {
		r, ok := rep.Results[w.ID]
		if !ok {
			continue
		}
		if shown >= 25 && len(workloads) > 30 {
			fmt.Printf("  %s\n", ui.Dim(fmt.Sprintf("... and %d more workloads (use --json or `wasmfyi serve` to inspect all)", len(workloads)-shown)))
			break
		}
		shown++
		if r.Status != "ok" || !r.ChecksumOK {
			fmt.Printf("  %-26s %s %s\n", w.Name, ui.Red(r.Status), ui.Dim(r.Error))
			continue
		}
		comp := ui.FormatDurationNs(r.Compile.Median)
		inst := ui.FormatDurationNs(r.Instantiate.Median)
		first := ui.FormatDurationNs(r.FirstCall.Median)
		steady := ui.FormatDurationNs(r.Steady.Median)
		if r.CallPerOpNs > 0 {
			steady = fmt.Sprintf("%.1f ns/op", r.CallPerOpNs)
		}
		note := string(r.Steady.Warmup)
		if r.Steady.Unstable {
			note = ui.Yellow(fmt.Sprintf("unstable (CV %.0f%%)", r.Steady.CV*100))
		} else {
			note = ui.Dim(note)
		}
		fmt.Printf("  %-26s %10s %10s %10s %10s %9s %s\n",
			truncate(w.Name, 26), comp, inst, first, steady, ui.FormatBytes(r.PeakRSS), note)
	}
	fmt.Println()
}

func cmdAdapters(args []string) {
	fs := flag.NewFlagSet("adapters", flag.ContinueOnError)
	var adaptersDir string
	var jsonOut bool
	var lang string
	fs.StringVar(&adaptersDir, "adapters", findRepoDir("adapters"), "adapters directory")
	fs.BoolVar(&jsonOut, "json", false, "JSON output")
	fs.StringVar(&lang, "lang", "go", "template language for init (go|node|python)")
	fs.Usage = func() {
		fmt.Printf("%s wasmfyi adapters %s\n\n", ui.Bold("Usage:"), ui.Dim("[list|build <id>|test <id>|init <name>|<id>]"))
		fmt.Println("Inspect, build, protocol-test, or scaffold WebAssembly runtime adapters.")
		fmt.Printf("\n%s\n", ui.Bold("Examples:"))
		fmt.Println("  wasmfyi adapters")
		fmt.Println("  wasmfyi adapters wasmtime")
		fmt.Println("  wasmfyi adapters build wazero")
		fmt.Println("  wasmfyi adapters test v8")
		fmt.Println("  wasmfyi adapters init myruntime --lang go")
	}
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	ui.JSONMode = jsonOut
	pos := fs.Args()

	manifests, err := adapter.Discover(adaptersDir)
	if err != nil {
		ui.Fatal("discover adapters: %v", err)
	}
	byID := map[string]*adapter.Manifest{}
	for _, m := range manifests {
		byID[m.ID] = m
	}

	if len(pos) == 0 || pos[0] == "list" {
		if jsonOut {
			_ = json.NewEncoder(os.Stdout).Encode(manifests)
			return
		}
		fmt.Printf("%-14s %-10s %-8s %-32s %s\n",
			ui.Bold("Adapter"), ui.Bold("Lang"), ui.Bold("Ready"), ui.Bold("Backends"), ui.Bold("Repository"))
		for _, m := range manifests {
			ready := ui.Dim("build")
			if m.IsReady() {
				ready = ui.Cyan("ready")
			}
			var bs []string
			for _, b := range m.Backends {
				bs = append(bs, b.ID)
			}
			fmt.Printf("%-14s %-10s %-8s %-32s %s\n", m.ID, m.Language, ready, strings.Join(bs, ", "), ui.Dim(strings.TrimPrefix(m.Repository, "https://")))
		}
		return
	}

	switch pos[0] {
	case "init":
		if len(pos) < 2 {
			ui.Usage("wasmfyi adapters init <name> [--lang go|node|python]")
		}
		dir, err := adapter.Scaffold(adaptersDir, pos[1], lang)
		if err != nil {
			ui.Fatal("%v", err)
		}
		fmt.Printf("%s Created adapter template at %s\n", ui.Cyan("✓"), ui.DisplayPath(dir))
		fmt.Printf("%s Edit adapter.json + source, then run `wasmfyi adapters test %s`.\n", ui.Dim("next:"), pos[1])
		return

	case "build":
		if len(pos) < 2 {
			ui.Usage("wasmfyi adapters build <id>")
		}
		m := byID[pos[1]]
		if m == nil {
			ui.Usage("unknown adapter %q", pos[1])
		}
		fmt.Printf("Building adapter %s (%s)...\n", ui.Bold(m.ID), strings.Join(m.Build, " "))
		if err := adapter.BuildAdapter(context.Background(), m, os.Stdout, os.Stderr); err != nil {
			ui.Fatal("build %s failed: %v", m.ID, err)
		}
		fmt.Printf("%s Built %s\n", ui.Cyan("✓"), m.ID)
		return

	case "test":
		if len(pos) < 2 {
			ui.Usage("wasmfyi adapters test <id>")
		}
		targets, err := adapter.ResolveSelectors(manifests, []string{pos[1]})
		if err != nil {
			ui.Usage("%v", err)
		}
		cm, err := corpus.Load(findRepoDir("corpora"))
		if err != nil {
			ui.Fatal("load corpora: %v", err)
		}
		wls, _ := cm.Resolve([]string{"micro/tiny-add", "kernels/image-blur"})
		t := targets[0]
		if !t.Manifest.IsReady() {
			ui.FatalHint(fmt.Sprintf("Run `wasmfyi adapters build %s` first.", t.Manifest.ID), "adapter %s is not built", t.CanonicalID)
		}
		rep, _, err := runner.RunEngine(context.Background(), t, wls, cm.SHA256, machine.Probe(-1), runner.Options{Launches: 2, Iterations: 3})
		if err != nil {
			ui.Fatal("conformance test failed: %v", err)
		}
		for _, w := range wls {
			r := rep.Results[w.ID]
			if r.Status != "ok" || !r.ChecksumOK {
				ui.Fatal("protocol test failed on %s: %s (%s)", w.ID, r.Status, r.Error)
			}
			fmt.Printf("  %s %-22s compile=%s inst=%s steady=%s rss=%s\n",
				ui.Cyan("✓"), w.ID, ui.FormatDurationNs(r.Compile.Median), ui.FormatDurationNs(r.Instantiate.Median),
				ui.FormatDurationNs(r.Steady.Median), ui.FormatBytes(r.PeakRSS))
		}
		fmt.Printf("%s Adapter %s passed protocol & oracle checks.\n", ui.Cyan("✓"), t.CanonicalID)
		return
	}

	// Otherwise inspect one adapter including all its self-declared features & flags!
	m := byID[pos[0]]
	if m == nil {
		ui.Usage("unknown adapter %q", pos[0])
	}
	if jsonOut {
		_ = json.NewEncoder(os.Stdout).Encode(m)
		return
	}
	fmt.Printf("%s (%s · %s)\n", ui.Bold(m.Name), m.Language, m.License)
	ui.Detail(os.Stdout, "Repository", m.Repository)
	ui.Detail(os.Stdout, "Platforms", strings.Join(m.Platforms, ", "))
	fmt.Printf("\n%s\n", ui.Bold("Backends:"))
	for _, b := range m.Backends {
		def := ""
		if b.Default {
			def = " " + ui.Cyan("(default)")
		}
		fmt.Printf("  %-18s %-13s %s%s\n", m.ID+"-"+b.ID, ui.Dim(b.Kind), b.Description, def)
	}
	fmt.Printf("\n%s\n", ui.Bold("Self-Declared Features:"))
	fids := make([]string, 0, len(m.Features))
	for k := range m.Features {
		fids = append(fids, k)
	}
	sort.Strings(fids)
	for _, k := range fids {
		f := m.Features[k]
		st := f.Status
		switch st {
		case "default":
			st = ui.Green("default")
		case "flag":
			st = ui.Yellow("flag")
		case "partial":
			st = ui.Cyan("partial")
		default:
			st = ui.Dim(st)
		}
		extra := ""
		if f.Flag != "" {
			extra += " " + ui.Bold(f.Flag)
		}
		if f.Note != "" {
			extra += " " + ui.Dim("— "+f.Note)
		}
		fmt.Printf("  %-26s %-18s%s\n", k, st, extra)
	}
}

func cmdCorpora(args []string) {
	fs := flag.NewFlagSet("corpora", flag.ContinueOnError)
	var corporaDir string
	var jsonOut bool
	fs.StringVar(&corporaDir, "corpora-dir", findRepoDir("corpora"), "corpora directory")
	fs.BoolVar(&jsonOut, "json", false, "JSON output")
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	cm, err := corpus.Load(corporaDir)
	if err != nil {
		ui.Fatal("load corpora: %v", err)
	}
	pos := fs.Args()
	if len(pos) > 0 && pos[0] == "verify" {
		for _, w := range cm.Workloads {
			if err := corpus.VerifyFile(w); err != nil {
				ui.Fatal("%v", err)
			}
		}
		fmt.Printf("%s Verified %d pure Wasm 1.0 (MVP) artifacts (%.1f KiB total, SHA-256 matched).\n",
			ui.Cyan("✓"), cm.Count, float64(cm.TotalBytes)/1024)
		return
	}
	wls, err := cm.Resolve(pos)
	if err != nil {
		ui.Usage("%v", err)
	}
	if jsonOut {
		_ = json.NewEncoder(os.Stdout).Encode(wls)
		return
	}
	fmt.Printf("%s (%d workloads · Wasm %s · %.1f KiB)\n\n", ui.Bold("Corpora"), len(wls), cm.WasmVersion, float64(cm.TotalBytes)/1024)
	fmt.Printf("  %-30s %-26s %8s  %s\n", ui.Dim("ID"), ui.Dim("Category"), ui.Dim("Size"), ui.Dim("Description"))
	for _, w := range wls {
		fmt.Printf("  %-30s %-26s %8s  %s\n", w.ID, truncate(w.Category, 26), ui.FormatBytes(w.Bytes), truncate(w.Description, 60))
	}
}

func cmdSync(args []string) {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	var dataDir, repoURL, origin string
	var useHTTP bool
	fs.StringVar(&dataDir, "data", defaultDataDir(), "target local data directory")
	fs.StringVar(&repoURL, "repo", data.DefaultDataRepoSSH, "git repo URL for shallow clone/pull")
	fs.StringVar(&origin, "origin", "https://wasm.fyi", "HTTP API origin when using --http")
	fs.BoolVar(&useHTTP, "http", false, "pull compact JSON reports via HTTP API instead of git")
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	store := data.Open(dataDir)
	if useHTTP {
		n, err := store.SyncHTTP(origin)
		if err != nil {
			ui.Fatal("HTTP sync failed: %v", err)
		}
		fmt.Printf("%s Synced %d engine reports from %s → %s\n", ui.Cyan("✓"), n, origin, ui.DisplayPath(dataDir))
		return
	}
	fmt.Printf("Shallow-syncing %s (--depth=1) → %s...\n", ui.Bold(repoURL), ui.DisplayPath(dataDir))
	if err := store.SyncGit(repoURL, os.Stdout, os.Stderr); err != nil {
		ui.FatalHint("If SSH keys are unavailable, retry with `--http` or `--repo https://github.com/wasm-fyi/data.git`.", "git sync failed: %v", err)
	}
	fmt.Printf("%s Data repository synced.\n", ui.Cyan("✓"))
}

func cmdCompare(args []string) {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	var dataDir, machineID, metric string
	var jsonOut bool
	fs.StringVar(&dataDir, "data", defaultDataDir(), "data directory")
	fs.StringVar(&machineID, "machine", "", "machine ID (defaults to first available)")
	fs.StringVar(&metric, "metric", "steady", "metric (steady|first|compile|inst|e2e|rss|code)")
	fs.BoolVar(&jsonOut, "json", false, "JSON output")
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	pos := fs.Args()
	if len(pos) < 2 {
		ui.Usage("wasmfyi compare <candidate> <baseline> [--metric steady]")
	}
	ds, err := data.Open(dataDir).LoadAll(findRepoDir("adapters"), findRepoDir("corpora"))
	if err != nil {
		ui.Fatal("load data: %v", err)
	}
	if machineID == "" {
		for id := range ds.Latest {
			machineID = id
			break
		}
	}
	sum := ds.ComputeSummary(machineID, metric, pos[1])
	if jsonOut {
		_ = json.NewEncoder(os.Stdout).Encode(sum)
		return
	}
	var cand *data.EngineRanking
	for i := range sum.Rankings {
		if sum.Rankings[i].Engine.ID == pos[0] {
			cand = &sum.Rankings[i]
		}
	}
	if cand == nil {
		ui.Fatal("engine %q not found on machine %s", pos[0], machineID)
	}
	fmt.Printf("\n%s %s vs %s (%s · %s)\n", ui.Bold("Compare"), ui.Bold(pos[0]), ui.Bold(pos[1]), machineID, metric)
	ui.Detail(os.Stdout, "Cat-weighted", fmt.Sprintf("%.3fx  95%% CI [%.3f, %.3f]  (lower is faster)", cand.CatWeightedRatio, cand.CatWeightedCI95[0], cand.CatWeightedCI95[1]))
	ui.Detail(os.Stdout, "Geomean", fmt.Sprintf("%.3fx  95%% CI [%.3f, %.3f]", cand.GeomeanRatio, cand.GeomeanCI95[0], cand.GeomeanCI95[1]))
	ui.Detail(os.Stdout, "Win/Loss/Tie", fmt.Sprintf("%s / %s / %s  (±2%% equivalence band)", ui.Green(fmt.Sprintf("%d wins", cand.Wins)), ui.Red(fmt.Sprintf("%d losses", cand.Losses)), ui.Dim(fmt.Sprintf("%d ties", cand.Ties))))
	ui.Detail(os.Stdout, "Rank interval", fmt.Sprintf("rank %d–%d", cand.RankLow, cand.RankHigh))
	fmt.Println()
}

func cmdServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	var (
		port           int
		host           string
		listenAddr     string
		trustedProxies string
		dataDir        string
		analyticsDir   string
		adaptersDir    string
		corporaDir     string
		frontendDir    string
		syncRepo       string
		refreshSec     int
		devMode        bool
	)
	fs.IntVar(&port, "p", 8788, "HTTP listen port")
	fs.IntVar(&port, "port", 8788, "HTTP listen port")
	fs.StringVar(&host, "host", "127.0.0.1", "HTTP listen host")
	fs.StringVar(&listenAddr, "listen", "", "HTTP listen address (host:port, overrides -host/-port)")
	fs.StringVar(&trustedProxies, "trusted-proxies", "", "comma-separated trusted proxy CIDRs for client IP extraction")
	fs.StringVar(&dataDir, "data", defaultDataDir(), "compact JSON data directory")
	fs.StringVar(&analyticsDir, "analytics-dir", "", "directory for analytics.sqlite and session-secret (defaults outside git data dir)")
	fs.StringVar(&adaptersDir, "adapters", findRepoDir("adapters"), "adapters directory")
	fs.StringVar(&corporaDir, "corpora", findRepoDir("corpora"), "corpora directory")
	fs.StringVar(&frontendDir, "frontend", findRepoDir("build"), "built static SvelteKit frontend directory")
	fs.StringVar(&syncRepo, "sync-repo", "", "optional git repo URL for periodic shallow background refresh")
	fs.IntVar(&refreshSec, "refresh", 30, "background data re-bake check interval in seconds (0 disables)")
	fs.BoolVar(&devMode, "dev", false, "watch frontend sources and rebuild baked static output automatically")
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	addr := listenAddr
	if addr == "" {
		addr = fmt.Sprintf("%s:%d", host, port)
	}
	srv, err := server.New(server.Config{
		ListenAddr:     addr,
		TrustedProxies: trustedProxies,
		DataDir:        dataDir,
		AnalyticsDir:   analyticsDir,
		AdaptersDir:    adaptersDir,
		CorporaDir:     corporaDir,
		FrontendDir:    frontendDir,
		SyncRepoURL:    syncRepo,
		RefreshEvery:   time.Duration(refreshSec) * time.Second,
	})
	if err != nil {
		ui.Fatal("start server: %v", err)
	}
	defer srv.Close()
	stopCh := make(chan struct{})
	srv.StartBackgroundRefresh(stopCh)
	if devMode {
		srv.StartDevWatcher("http://"+addr, stopCh)
	}

	httpSrv := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	sigCtx, stopSig := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSig()
	go func() {
		<-sigCtx.Done()
		close(stopCh)
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
	}()

	fmt.Printf("%s Serving wasm.fyi at %s\n", ui.Cyan("●"), ui.Bold("http://"+addr))
	if devMode {
		ui.Detail(os.Stdout, "Mode", "dev (watching src/ & static/ -> baked rebuild)")
	}
	ui.Detail(os.Stdout, "Data", ui.DisplayPath(dataDir))
	ui.Detail(os.Stdout, "API", "http://"+addr+"/api/v1/index.json")
	ui.Detail(os.Stdout, "Corpora", "http://"+addr+"/corpora/manifest.json")
	ui.Detail(os.Stdout, "LLMs", "http://"+addr+"/llms.txt")
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		ui.Fatal("listen %s: %v", addr, err)
	}
}

func cmdDoctor(args []string) {
	mach := machine.Probe(0)
	fmt.Printf("%s\n", ui.Bold("Machine"))
	ui.Detail(os.Stdout, "Host", mach.Label)
	ui.Detail(os.Stdout, "Kernel", mach.Kernel)
	ui.Detail(os.Stdout, "Cores", strconv.Itoa(mach.Cores))
	if mach.Governor != "" {
		ui.Detail(os.Stdout, "Governor", mach.Governor)
	}
	if mach.IsolatedCores != "" {
		ui.Detail(os.Stdout, "Isolated", mach.IsolatedCores)
	}
	perfStr := ui.Dim("unavailable")
	if mach.PerfAvailable {
		perfStr = ui.Cyan("available")
	}
	ui.Detail(os.Stdout, "Linux perf", perfStr)

	fmt.Printf("\n%s\n", ui.Bold("Toolchains"))
	for _, tool := range []string{"go", "node", "cargo", "clang", "gcc", "cmake", "wasm-tools", "wasm2c", "w2c2", "java", "git"} {
		if p, err := exec.LookPath(tool); err == nil {
			ui.Detail(os.Stdout, tool, ui.Cyan("ok")+" "+ui.Dim(p))
		} else {
			ui.Detail(os.Stdout, tool, ui.Dim("not found"))
		}
	}

	if manifests, err := adapter.Discover(findRepoDir("adapters")); err == nil {
		ready := 0
		for _, m := range manifests {
			if m.IsReady() {
				ready++
			}
		}
		fmt.Printf("\n%s %d/%d ready\n", ui.Bold("Adapters:"), ready, len(manifests))
	}
}

func cmdUninstall(args []string) {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	var yes bool
	fs.BoolVar(&yes, "yes", false, "skip confirmation prompt")
	fs.BoolVar(&yes, "y", false, "skip confirmation prompt")
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	home, _ := os.UserHomeDir()
	root := filepath.Join(home, ".wasmfyi")
	exe, _ := os.Executable()

	if !yes {
		fmt.Printf("This will remove %s", ui.Bold(ui.DisplayPath(root)))
		if exe != "" && !strings.HasPrefix(exe, root) {
			fmt.Printf(" and %s", ui.Bold(ui.DisplayPath(exe)))
		}
		fmt.Print(".\nProceed? [y/N] ")
		ans, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		ans = strings.TrimSpace(strings.ToLower(ans))
		if ans != "y" && ans != "yes" {
			fmt.Println("Cancelled.")
			return
		}
	}
	if err := os.RemoveAll(root); err != nil {
		ui.Fatal("remove %s: %v", root, err)
	}
	if exe != "" && strings.Contains(filepath.Base(exe), "wasmfyi") && !strings.HasPrefix(exe, root) {
		_ = os.Remove(exe)
	}
	fmt.Printf("%s Uninstalled wasmfyi.\n", ui.Cyan("✓"))
}

func defaultSchedulesPath() string {
	if v := os.Getenv("WASMFYI_SCHEDULES"); v != "" {
		return v
	}
	if _, err := os.Stat("schedules.json"); err == nil {
		abs, _ := filepath.Abs("schedules.json")
		return abs
	}
	return "schedules.json"
}

func cmdSchedule(args []string) {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printScheduleHelp()
		return
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "list", "ls":
		cmdScheduleList(rest)
	case "add", "set":
		cmdScheduleAdd(rest)
	case "enable", "disable":
		cmdScheduleToggle(sub == "enable", rest)
	case "remove", "rm", "delete":
		cmdScheduleRemove(rest)
	case "run":
		cmdScheduleRun(rest)
	case "daemon":
		cmdScheduleDaemon(rest)
	case "export":
		cmdScheduleExport(rest)
	default:
		ui.UsageHint("Run `wasmfyi schedule --help` to see subcommands.", "unknown schedule subcommand %q", sub)
	}
}

func printScheduleHelp() {
	fmt.Printf("%s wasmfyi schedule %s %s\n\n", ui.Bold("Usage:"), ui.Dim("<subcommand>"), ui.Dim("[flags]"))
	fmt.Println("Configure, run, daemonize, or export recurring benchmark schedules (lock-aware per ~/LOCK.md).")
	fmt.Printf("\n%s\n", ui.Bold("Subcommands:"))
	rows := [][3]string{
		{"list", "[--config path] [--json]", "list configured schedules and next run times"},
		{"add", "<id> --cron ... --engines ...", "add or update a schedule in schedules.json"},
		{"enable", "<id>", "enable a configured schedule"},
		{"disable", "<id>", "pause a configured schedule"},
		{"remove", "<id>", "delete a schedule from schedules.json"},
		{"run", "<id>", "execute a named schedule immediately (one lock hold per engine)"},
		{"daemon", "[--config path]", "run foreground cron loop (reloads schedules.json live)"},
		{"export", "--format cron|launchd|systemd|gha", "export OS scheduler or GitHub Actions config"},
	}
	for _, r := range rows {
		fmt.Printf("  %-9s %s  %s\n", r[0], ui.Dim(fmt.Sprintf("%-34s", r[1])), r[2])
	}
}

func cmdScheduleList(args []string) {
	fs := flag.NewFlagSet("schedule list", flag.ContinueOnError)
	var cfgPath string
	var jsonOut bool
	fs.StringVar(&cfgPath, "config", defaultSchedulesPath(), "path to schedules.json")
	fs.BoolVar(&jsonOut, "json", false, "JSON output")
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	cfg, err := schedule.Load(cfgPath)
	if err != nil {
		ui.Fatal("load %s: %v", cfgPath, err)
	}
	now := time.Now()
	if jsonOut {
		type item struct {
			schedule.Schedule
			NextRun string `json:"next_run,omitempty"`
		}
		out := make([]item, 0, len(cfg.Schedules))
		for _, s := range cfg.Schedules {
			it := item{Schedule: s}
			if nxt := s.NextRun(now); !nxt.IsZero() {
				it.NextRun = nxt.Format(time.RFC3339)
			}
			out = append(out, it)
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"config": cfgPath, "schedules": out})
		return
	}
	if len(cfg.Schedules) == 0 {
		fmt.Printf("%s No schedules configured in %s.\n", ui.Dim("·"), ui.DisplayPath(cfgPath))
		fmt.Printf("  Add one with: %s\n", ui.Cyan(`wasmfyi schedule add wago-main --cron "0 3 * * *" --engines wago-railshot --ref wago=main`))
		return
	}
	fmt.Printf("%s %s\n\n", ui.Bold("Run schedules"), ui.Dim("("+ui.DisplayPath(cfgPath)+")"))
	fmt.Printf("  %-18s %-8s %-14s %-10s %-24s %s\n",
		ui.Dim("ID"), ui.Dim("State"), ui.Dim("Cron"), ui.Dim("Host"), ui.Dim("Engines"), ui.Dim("Next Run"))
	for _, s := range cfg.Schedules {
		state := ui.Dim(fmt.Sprintf("%-8s", "paused"))
		nextStr := ui.Dim("—")
		if s.Enabled {
			state = ui.Cyan(fmt.Sprintf("%-8s", "enabled"))
			if nxt := s.NextRun(now); !nxt.IsZero() {
				nextStr = nxt.Format("2006-01-02 15:04")
			}
		}
		host := s.Host
		if host == "" {
			host = "local"
		}
		engSummary := strings.Join(s.Engines, ",")
		if len(s.Engines) > 2 {
			engSummary = fmt.Sprintf("%s (+%d)", strings.Join(s.Engines[:2], ","), len(s.Engines)-2)
		}
		fmt.Printf("  %-18s %s %-14s %-10s %-24s %s\n",
			truncate(s.ID, 18), state, s.Cron, truncate(host, 10), truncate(engSummary, 24), nextStr)
	}
}

func cmdScheduleAdd(args []string) {
	fs := flag.NewFlagSet("schedule add", flag.ContinueOnError)
	var (
		cfgPath        string
		id             string
		name           string
		cronExpr       string
		host           string
		remoteDir      string
		enginesStr     string
		refsStr        string
		corporaStr     string
		launches       int
		iters          int
		pinCPU         int
		perf           bool
		plannedMinutes int
		lockWrapper    string
		handoffSecs    int
		dataDir        string
		disabled       bool
		notes          string
	)
	fs.StringVar(&cfgPath, "config", defaultSchedulesPath(), "path to schedules.json")
	fs.StringVar(&id, "id", "", "schedule ID")
	fs.StringVar(&name, "name", "", "human-readable description")
	fs.StringVar(&cronExpr, "cron", "0 3 * * *", "5-field cron expression or @hourly/@daily/@weekly")
	fs.StringVar(&host, "host", "local", "target host (local or SSH target like hub@hub)")
	fs.StringVar(&remoteDir, "remote-dir", "", "working directory on remote SSH host")
	fs.StringVar(&enginesStr, "engines", "", "comma-separated adapter/backend selectors")
	fs.StringVar(&refsStr, "ref", "", "comma-separated adapter=gitref overrides (e.g. wago=main)")
	fs.StringVar(&corporaStr, "corpora", "all", "corpus selector (all, kernels, realworld, etc.)")
	fs.IntVar(&launches, "launches", 10, "fresh process launches per workload")
	fs.IntVar(&iters, "iters", 10, "timed iterations inside each launch")
	fs.IntVar(&pinCPU, "pin-cpu", 0, "Linux CPU core for taskset pinning")
	fs.BoolVar(&perf, "perf", true, "collect Linux perf counters when available")
	fs.IntVar(&plannedMinutes, "planned-minutes", 10, "planned lock hold minutes per engine (Mac lock)")
	fs.StringVar(&lockWrapper, "lock-wrapper", "", "shared benchmark lock script (auto-defaults for Mac/Hub)")
	fs.IntVar(&handoffSecs, "handoff-seconds", 0, "handoff pause between engine batches")
	fs.StringVar(&dataDir, "data", "data", "data directory")
	fs.BoolVar(&disabled, "disabled", false, "create schedule in paused state")
	fs.StringVar(&notes, "notes", "", "optional notes")

	// Allow positional ID before flags: `wasmfyi schedule add my-id --cron ...`
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		id = args[0]
		args = args[1:]
	}
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	if id == "" && fs.NArg() > 0 {
		id = fs.Arg(0)
	}
	if id == "" {
		ui.UsageHint(`Example: wasmfyi schedule add wago-main --cron "0 3 * * *" --engines wago-railshot --ref wago=main`, "schedule ID is required")
	}
	if enginesStr == "" {
		ui.UsageHint("Specify --engines (e.g. --engines wago-railshot,v8-turbofan)", "--engines is required")
	}
	var engines []string
	for _, e := range strings.Split(enginesStr, ",") {
		if e = strings.TrimSpace(e); e != "" {
			engines = append(engines, e)
		}
	}
	refs := map[string]string{}
	if refsStr != "" {
		for _, pair := range strings.Split(refsStr, ",") {
			kv := strings.SplitN(strings.TrimSpace(pair), "=", 2)
			if len(kv) == 2 && kv[0] != "" && kv[1] != "" {
				refs[kv[0]] = kv[1]
			}
		}
	}
	if lockWrapper == "" {
		if host == "local" {
			lockWrapper = "~/benchmark-lock.py"
		} else if strings.Contains(host, "hub") {
			lockWrapper = "/home/hub/benchmark-lock.py"
			if handoffSecs == 0 {
				handoffSecs = 10
			}
		}
	}

	cfg, err := schedule.Load(cfgPath)
	if err != nil {
		ui.Fatal("load %s: %v", cfgPath, err)
	}
	s := schedule.Schedule{
		ID:             id,
		Name:           name,
		Enabled:        !disabled,
		Cron:           cronExpr,
		Host:           host,
		RemoteDir:      remoteDir,
		Engines:        engines,
		EngineRefs:     refs,
		Corpora:        corporaStr,
		Launches:       launches,
		Iters:          iters,
		PinCPU:         pinCPU,
		Perf:           perf,
		PlannedMinutes: plannedMinutes,
		LockWrapper:    lockWrapper,
		HandoffSeconds: handoffSecs,
		DataDir:        dataDir,
		Notes:          notes,
	}
	if err := cfg.Upsert(s); err != nil {
		ui.Fatal("%v", err)
	}
	if err := schedule.Save(cfgPath, cfg); err != nil {
		ui.Fatal("save %s: %v", cfgPath, err)
	}
	nextStr := "paused"
	if nxt := s.NextRun(time.Now()); !nxt.IsZero() {
		nextStr = "next run " + nxt.Format("2006-01-02 15:04")
	}
	fmt.Printf("%s Saved schedule %s (%s · %s) → %s\n", ui.Cyan("✓"), ui.Bold(s.ID), s.Cron, nextStr, ui.DisplayPath(cfgPath))
}

func cmdScheduleToggle(enable bool, args []string) {
	fs := flag.NewFlagSet("schedule toggle", flag.ContinueOnError)
	var cfgPath string
	fs.StringVar(&cfgPath, "config", defaultSchedulesPath(), "path to schedules.json")
	var id string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		id = args[0]
		args = args[1:]
	}
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	if id == "" && fs.NArg() > 0 {
		id = fs.Arg(0)
	}
	if id == "" {
		ui.UsageHint("Pass a schedule ID from `wasmfyi schedule list`.", "schedule ID is required")
	}
	cfg, err := schedule.Load(cfgPath)
	if err != nil {
		ui.Fatal("load %s: %v", cfgPath, err)
	}
	s := cfg.Find(id)
	if s == nil {
		ui.Fatal("schedule %q not found in %s", id, cfgPath)
	}
	s.Enabled = enable
	if err := schedule.Save(cfgPath, cfg); err != nil {
		ui.Fatal("save %s: %v", cfgPath, err)
	}
	verb := "Disabled"
	if enable {
		verb = "Enabled"
	}
	fmt.Printf("%s %s schedule %s.\n", ui.Cyan("✓"), verb, ui.Bold(id))
}

func cmdScheduleRemove(args []string) {
	fs := flag.NewFlagSet("schedule remove", flag.ContinueOnError)
	var cfgPath string
	fs.StringVar(&cfgPath, "config", defaultSchedulesPath(), "path to schedules.json")
	var id string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		id = args[0]
		args = args[1:]
	}
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	if id == "" && fs.NArg() > 0 {
		id = fs.Arg(0)
	}
	if id == "" {
		ui.UsageHint("Pass a schedule ID from `wasmfyi schedule list`.", "schedule ID is required")
	}
	cfg, err := schedule.Load(cfgPath)
	if err != nil {
		ui.Fatal("load %s: %v", cfgPath, err)
	}
	if !cfg.Remove(id) {
		ui.Fatal("schedule %q not found in %s", id, cfgPath)
	}
	if err := schedule.Save(cfgPath, cfg); err != nil {
		ui.Fatal("save %s: %v", cfgPath, err)
	}
	fmt.Printf("%s Removed schedule %s.\n", ui.Cyan("✓"), ui.Bold(id))
}

func cmdScheduleRun(args []string) {
	fs := flag.NewFlagSet("schedule run", flag.ContinueOnError)
	var cfgPath string
	fs.StringVar(&cfgPath, "config", defaultSchedulesPath(), "path to schedules.json")
	var id string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		id = args[0]
		args = args[1:]
	}
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	if id == "" && fs.NArg() > 0 {
		id = fs.Arg(0)
	}
	if id == "" {
		ui.UsageHint("Pass a schedule ID from `wasmfyi schedule list`.", "schedule ID is required")
	}
	cfg, err := schedule.Load(cfgPath)
	if err != nil {
		ui.Fatal("load %s: %v", cfgPath, err)
	}
	s := cfg.Find(id)
	if s == nil {
		ui.Fatal("schedule %q not found in %s", id, cfgPath)
	}
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := schedule.Run(ctx, *s, exe, func(f string, a ...any) {
		fmt.Printf("%s %s\n", ui.Dim("▸"), fmt.Sprintf(f, a...))
	}); err != nil {
		ui.Fatal("%v", err)
	}
	fmt.Printf("%s Completed schedule %s.\n", ui.Cyan("✓"), ui.Bold(id))
}

func cmdScheduleDaemon(args []string) {
	fs := flag.NewFlagSet("schedule daemon", flag.ContinueOnError)
	var cfgPath string
	fs.StringVar(&cfgPath, "config", defaultSchedulesPath(), "path to schedules.json")
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	fmt.Printf("%s Watching %s (Ctrl-C to stop)\n", ui.Bold("wasmfyi schedule daemon"), ui.DisplayPath(cfgPath))
	lastFired := map[string]time.Time{}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		cfg, err := schedule.Load(cfgPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "schedule daemon: reload %s: %v\n", cfgPath, err)
		} else {
			now := time.Now().Truncate(time.Minute)
			for _, s := range cfg.Schedules {
				if !s.Enabled {
					continue
				}
				if lastFired[s.ID].Equal(now) {
					continue
				}
				spec, err := schedule.ParseCron(s.Cron)
				if err != nil {
					continue
				}
				if spec.Next(now.Add(-time.Minute)).Equal(now) {
					lastFired[s.ID] = now
					fmt.Printf("%s [%s] triggered at %s\n", ui.Cyan("▸"), ui.Bold(s.ID), now.Format(time.RFC3339))
					if err := schedule.Run(ctx, s, exe, func(f string, a ...any) {
						fmt.Printf("  %s\n", fmt.Sprintf(f, a...))
					}); err != nil {
						fmt.Fprintf(os.Stderr, "schedule %s error: %v\n", s.ID, err)
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			fmt.Println("\nScheduler stopped.")
			return
		case <-ticker.C:
		}
	}
}

func cmdScheduleExport(args []string) {
	fs := flag.NewFlagSet("schedule export", flag.ContinueOnError)
	var cfgPath, format string
	fs.StringVar(&cfgPath, "config", defaultSchedulesPath(), "path to schedules.json")
	fs.StringVar(&format, "format", "cron", "export format: cron|launchd|systemd|gha")
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	cfg, err := schedule.Load(cfgPath)
	if err != nil {
		ui.Fatal("load %s: %v", cfgPath, err)
	}
	exe, _ := os.Executable()
	if exe == "" {
		exe = "wasmfyi"
	}
	wd, _ := os.Getwd()
	absCfg, _ := filepath.Abs(cfgPath)
	out, err := schedule.Export(cfg, format, exe, wd, absCfg)
	if err != nil {
		ui.Fatal("%v", err)
	}
	fmt.Print(out)
}

func truncate(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen-1]) + "…"
}
