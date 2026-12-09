package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type request struct {
	Op         string   `json:"op"`
	Path       string   `json:"path,omitempty"`
	ModuleID   string   `json:"module_id,omitempty"`
	InstanceID string   `json:"instance_id,omitempty"`
	Imports    string   `json:"imports,omitempty"`
	Export     string   `json:"export,omitempty"`
	Args       []uint64 `json:"args,omitempty"`
	Samples    int      `json:"samples,omitempty"`
	Warmup     int      `json:"warmup,omitempty"`
	Repeat     int      `json:"repeat,omitempty"`
}

type compiledMod struct {
	dir     string
	cFile   string
	hFile   string
	objFile string
}

type instanceEntry struct {
	mod     *compiledMod
	imports string
}

func childMaxRSS(ps *os.ProcessState) int64 {
	if ps == nil {
		return 0
	}
	ru, ok := ps.SysUsage().(*syscall.Rusage)
	if !ok || ru == nil {
		return 0
	}
	if runtime.GOOS == "darwin" {
		return int64(ru.Maxrss)
	}
	return int64(ru.Maxrss) * 1024
}

func findWasm2cRT() string {
	if d := os.Getenv("WASM2C_RT_DIR"); d != "" {
		return d
	}
	candidates := []string{
		"/opt/homebrew/share/wabt/wasm2c",
		"/usr/local/share/wabt/wasm2c",
		"/usr/share/wabt/wasm2c",
	}
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(c, "wasm-rt-impl.c")); err == nil {
			return c
		}
	}
	return ""
}

func wasm2cVersion() string {
	out, err := exec.Command("wasm2c", "--version").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

func main() {
	ccFlag := flag.String("cc", "cc", "C compiler binary")
	flag.Parse()

	rtDir := findWasm2cRT()
	modules := map[string]*compiledMod{}
	instances := map[string]*instanceEntry{}
	nextMod, nextInst := 1, 1

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(os.Stdout)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": err.Error()})
			continue
		}

		switch req.Op {
		case "info":
			_ = enc.Encode(map[string]any{
				"ok":           true,
				"id":           "wasm2c",
				"version":      wasm2cVersion(),
				"backend":      *ccFlag,
				"kind":         "aot",
				"capabilities": []string{"compile", "instantiate", "call", "host_call"},
			})

		case "compile":
			if rtDir == "" {
				_ = enc.Encode(map[string]any{"ok": false, "status": "unsupported", "error": "wasm-rt-impl.c not found (install wabt or set WASM2C_RT_DIR)"})
				continue
			}
			tmpDir, err := os.MkdirTemp("", "wasmfyi-wasm2c-*")
			if err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": err.Error()})
				continue
			}
			cFile := filepath.Join(tmpDir, "mod.c")
			hFile := filepath.Join(tmpDir, "mod.h")
			objFile := filepath.Join(tmpDir, "mod.o")

			t0 := time.Now()
			cmd1 := exec.Command("wasm2c", req.Path, "-o", cFile, "-n", "mod")
			if out, err := cmd1.CombinedOutput(); err != nil {
				_ = os.RemoveAll(tmpDir)
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": fmt.Sprintf("wasm2c: %v: %s", err, strings.TrimSpace(string(out)))})
				continue
			}
			rss1 := childMaxRSS(cmd1.ProcessState)

			incDir := filepath.Clean(filepath.Join(rtDir, "..", "..", "..", "include"))
			cmd2 := exec.Command(*ccFlag, "-O3", "-march=native", "-fno-fast-math", "-ffp-contract=off", "-fomit-frame-pointer", "-I", rtDir, "-I", incDir, "-c", cFile, "-o", objFile)
			if out, err := cmd2.CombinedOutput(); err != nil {
				_ = os.RemoveAll(tmpDir)
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": fmt.Sprintf("%s: %v: %s", *ccFlag, err, strings.TrimSpace(string(out)))})
				continue
			}
			dt := time.Since(t0).Nanoseconds()
			rss2 := childMaxRSS(cmd2.ProcessState)
			peakRSS := rss1
			if rss2 > peakRSS {
				peakRSS = rss2
			}
			id := fmt.Sprintf("m%d", nextMod)
			nextMod++
			modules[id] = &compiledMod{dir: tmpDir, cFile: cFile, hFile: hFile, objFile: objFile}
			_ = enc.Encode(map[string]any{
				"ok":        true,
				"module_id": id,
				"time_ns":   dt,
				"rss_bytes": peakRSS,
			})

		case "instantiate":
			mod, ok := modules[req.ModuleID]
			if !ok {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "unknown module"})
				continue
			}
			id := fmt.Sprintf("i%d", nextInst)
			nextInst++
			instances[id] = &instanceEntry{mod: mod, imports: req.Imports}
			// Instantiation happens inside the native AOT harness and is timed precisely there during call.
			_ = enc.Encode(map[string]any{
				"ok":          true,
				"instance_id": id,
				"time_ns":     0,
				"rss_bytes":   0,
			})

		case "call":
			inst, ok := instances[req.InstanceID]
			if !ok {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "unknown instance"})
				continue
			}
			samples := req.Samples
			if samples < 1 {
				samples = 1
			}
			repeat := req.Repeat
			if repeat < 1 {
				repeat = 1
			}
			harnessSrc := buildHarnessC(req.Export, req.Args, inst.imports == "host_bench", samples, req.Warmup, repeat)
			harnessC := filepath.Join(inst.mod.dir, "harness.c")
			harnessBin := filepath.Join(inst.mod.dir, "harness")
			if err := os.WriteFile(harnessC, []byte(harnessSrc), 0o600); err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": err.Error()})
				continue
			}
			incDir := filepath.Clean(filepath.Join(rtDir, "..", "..", "..", "include"))
			ccArgs := []string{
				"-O3", "-march=native", "-fno-fast-math", "-ffp-contract=off", "-flto", "-fomit-frame-pointer", "-I", rtDir, "-I", incDir, "-I", inst.mod.dir,
				harnessC, inst.mod.objFile,
				filepath.Join(rtDir, "wasm-rt-impl.c"),
			}
			if _, err := os.Stat(filepath.Join(rtDir, "wasm-rt-mem-impl.c")); err == nil {
				ccArgs = append(ccArgs, filepath.Join(rtDir, "wasm-rt-mem-impl.c"))
			}
			ccArgs = append(ccArgs, "-lm", "-o", harnessBin)
			if out, err := exec.Command(*ccFlag, ccArgs...).CombinedOutput(); err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": fmt.Sprintf("link harness: %v: %s", err, strings.TrimSpace(string(out)))})
				continue
			}
			runCmd := exec.Command(harnessBin)
			out, err := runCmd.CombinedOutput()
			if err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": fmt.Sprintf("exec: %v: %s", err, strings.TrimSpace(string(out)))})
				continue
			}
			// Harness prints JSON directly; augment with OS peak RSS if needed.
			var res map[string]any
			if err := json.Unmarshal(out, &res); err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "invalid harness output: " + string(out)})
				continue
			}
			if r := childMaxRSS(runCmd.ProcessState); r > 0 {
				res["rss_bytes"] = r
			}
			_ = enc.Encode(res)

		case "drop":
			if req.InstanceID != "" {
				delete(instances, req.InstanceID)
			}
			if req.ModuleID != "" {
				if m, ok := modules[req.ModuleID]; ok {
					_ = os.RemoveAll(m.dir)
					delete(modules, req.ModuleID)
				}
			}
			_ = enc.Encode(map[string]any{"ok": true})

		case "quit":
			for _, m := range modules {
				_ = os.RemoveAll(m.dir)
			}
			_ = enc.Encode(map[string]any{"ok": true})
			return
		}
	}
}

func mangleExport(name string) string {
	var b strings.Builder
	for _, ch := range name {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' {
			b.WriteRune(ch)
		} else {
			b.WriteString(fmt.Sprintf("_%02X", ch))
		}
	}
	return b.String()
}

func buildHarnessC(export string, args []uint64, hostBench bool, samples, warmup, repeat int) string {
	argExprs := make([]string, len(args))
	for i, a := range args {
		argExprs[i] = strconv.FormatUint(a, 10) + "u"
	}
	callArgs := "&inst"
	if len(argExprs) > 0 {
		callArgs += ", " + strings.Join(argExprs, ", ")
	}
	hostCode := ""
	initCall := "wasm2c_mod_instantiate(&inst);"
	if hostBench {
		hostCode = `
struct w2c_env { int dummy; };
u32 w2c_env_host_id(struct w2c_env* env, u32 x) { (void)env; return x; }
u32 w2c_env_host_add(struct w2c_env* env, u32 a, u32 b) { (void)env; return a + b; }
`
		initCall = "struct w2c_env env = {0}; wasm2c_mod_instantiate(&inst, &env);"
	}
	fnName := "w2c_mod_" + mangleExport(export)
	return fmt.Sprintf(`#include <stdio.h>
#include <stdint.h>
#include <time.h>
#include "wasm-rt.h"
#include "mod.h"
%s
static uint64_t now_ns(void) {
  struct timespec ts;
#ifdef __APPLE__
  clock_gettime(CLOCK_UPTIME_RAW, &ts);
#else
  clock_gettime(CLOCK_MONOTONIC, &ts);
#endif
  return (uint64_t)ts.tv_sec * 1000000000ULL + (uint64_t)ts.tv_nsec;
}
int main(void) {
  wasm_rt_init();
  w2c_mod inst;
  uint64_t ti0 = now_ns();
  %s
  uint64_t inst_ns = now_ns() - ti0;
  uint64_t last = 0;
  for (int w = 0; w < %d; w++) { last = (uint64_t)%s(%s); }
  uint64_t first_ns = 0;
  printf("{\"ok\":true,\"inst_ns\":%%llu,\"samples_ns\":[", (unsigned long long)inst_ns);
  for (int s = 0; s < %d; s++) {
    uint64_t t0 = now_ns();
    for (int r = 0; r < %d; r++) { last = (uint64_t)%s(%s); }
    uint64_t dt = now_ns() - t0;
    if (s == 0) first_ns = dt;
    printf("%%s%%llu", s ? "," : "", (unsigned long long)dt);
  }
  printf("],\"first_ns\":%%llu,\"results\":[\"%%llu\"]}\n", (unsigned long long)first_ns, (unsigned long long)last);
  wasm2c_mod_free(&inst);
  wasm_rt_free();
  return 0;
}
`, hostCode, initCall, warmup, fnName, callArgs, samples, repeat, fnName, callArgs)
}
