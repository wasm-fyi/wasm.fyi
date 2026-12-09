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

func findIncludeDir() string {
	if d := os.Getenv("W2C2_INCLUDE_DIR"); d != "" {
		return d
	}
	candidates := []string{"/opt/homebrew/include/w2c2", "/usr/local/include/w2c2", "/usr/include/w2c2"}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates,
			filepath.Join(home, ".local", "include", "w2c2"),
			filepath.Join(home, ".cache", "wasm-fyi", "toolchains", "w2c2", "w2c2"),
		)
	}
	if bin, err := exec.LookPath("w2c2"); err == nil {
		if real, err := filepath.EvalSymlinks(bin); err == nil {
			dir := filepath.Dir(real)
			candidates = append(candidates, dir, filepath.Join(filepath.Dir(dir), "w2c2"), filepath.Join(filepath.Dir(filepath.Dir(dir)), "w2c2"))
		}
	}
	for _, d := range candidates {
		if _, err := os.Stat(filepath.Join(d, "w2c2_base.h")); err == nil {
			return d
		}
	}
	return ""
}

func main() {
	ccFlag := flag.String("cc", "cc", "C compiler binary")
	flag.Parse()

	incDir := findIncludeDir()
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
				"id":           "w2c2",
				"version":      "git",
				"backend":      *ccFlag,
				"kind":         "aot",
				"capabilities": []string{"compile", "instantiate", "call", "host_call"},
			})

		case "compile":
			if _, err := exec.LookPath("w2c2"); err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "unsupported", "error": "w2c2 not found on PATH"})
				continue
			}
			tmpDir, err := os.MkdirTemp("", "wasmfyi-w2c2-*")
			if err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": err.Error()})
				continue
			}
			wasmCopy := filepath.Join(tmpDir, "mod.wasm")
			wasmBytes, err := os.ReadFile(req.Path)
			if err != nil {
				_ = os.RemoveAll(tmpDir)
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": err.Error()})
				continue
			}
			if err := os.WriteFile(wasmCopy, wasmBytes, 0o600); err != nil {
				_ = os.RemoveAll(tmpDir)
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": err.Error()})
				continue
			}
			cFile := filepath.Join(tmpDir, "mod.c")
			objFile := filepath.Join(tmpDir, "mod.o")

			t0 := time.Now()
			cmd1 := exec.Command("w2c2", "-t", "1", wasmCopy, cFile)
			if out, err := cmd1.CombinedOutput(); err != nil {
				_ = os.RemoveAll(tmpDir)
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": fmt.Sprintf("w2c2: %v: %s", err, strings.TrimSpace(string(out)))})
				continue
			}
			rss1 := childMaxRSS(cmd1.ProcessState)

			ccArgs := []string{"-O3", "-march=native", "-fno-fast-math", "-ffp-contract=off", "-fomit-frame-pointer", "-c", cFile, "-o", objFile}
			if incDir != "" {
				ccArgs = append([]string{"-I", incDir}, ccArgs...)
			}
			cmd2 := exec.Command(*ccFlag, ccArgs...)
			if out, err := cmd2.CombinedOutput(); err != nil {
				_ = os.RemoveAll(tmpDir)
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": fmt.Sprintf("%s: %v: %s", *ccFlag, err, strings.TrimSpace(string(out)))})
				continue
			}
			dt := time.Since(t0).Nanoseconds()
			peakRSS := max(rss1, childMaxRSS(cmd2.ProcessState))
			id := fmt.Sprintf("m%d", nextMod)
			nextMod++
			modules[id] = &compiledMod{dir: tmpDir, objFile: objFile}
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
			_ = enc.Encode(map[string]any{"ok": true, "instance_id": id, "time_ns": 0, "rss_bytes": 0})

		case "call":
			inst, ok := instances[req.InstanceID]
			if !ok {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "unknown instance"})
				continue
			}
			samples := max(req.Samples, 1)
			repeat := max(req.Repeat, 1)
			argExprs := make([]string, len(req.Args))
			for i, a := range req.Args {
				argExprs[i] = strconv.FormatUint(a, 10) + "u"
			}
			callArgs := "&inst"
			if len(argExprs) > 0 {
				callArgs += ", " + strings.Join(argExprs, ", ")
			}
			hostDecl := ""
			if inst.imports == "host_bench" {
				hostDecl = "U32 env__host_id(void* ctx, U32 x) { (void)ctx; return x; }\nU32 i3_env7_hostX5Fid(wasmModuleInstance* ctx, U32 x) { (void)ctx; return x; }\nU32 env__host_add(void* ctx, U32 a, U32 b) { (void)ctx; return a + b; }\nU32 i3_env8_hostX5Fadd(wasmModuleInstance* ctx, U32 a, U32 b) { (void)ctx; return a + b; }\n"
			}
			// Detect module prefix and exported C symbol from generated mod.h.
			prefix := "mod"
			exportSym := "mod_" + req.Export
			escapedExport := strings.ReplaceAll(req.Export, "_", "X5F")
			if hdr, err := os.ReadFile(filepath.Join(inst.mod.dir, "mod.h")); err == nil {
				for _, line := range strings.Split(string(hdr), "\n") {
					line = strings.TrimSpace(line)
					if strings.HasPrefix(line, "void ") && strings.Contains(line, "Instantiate(") {
						idx := strings.Index(line, "Instantiate(")
						if idx > len("void ") {
							prefix = strings.TrimSpace(line[len("void "):idx])
						}
					}
				}
				cand1 := fmt.Sprintf("%sExport%d_%s", prefix, len(req.Export), escapedExport)
				cand2 := fmt.Sprintf("%sExport%d_%s", prefix, len(req.Export), req.Export)
				cand3 := fmt.Sprintf("%s_%s", prefix, req.Export)
				if strings.Contains(string(hdr), cand1+"(") {
					exportSym = cand1
				} else if strings.Contains(string(hdr), cand2+"(") {
					exportSym = cand2
				} else if strings.Contains(string(hdr), cand3+"(") {
					exportSym = cand3
				}
			}
			harnessSrc := fmt.Sprintf(`#include <stdio.h>
#include <stdint.h>
#include <stdlib.h>
#include <time.h>
#include "w2c2_base.h"
#include "mod.h"
void trap(Trap trap) { (void)trap; abort(); }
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
  %sInstance inst;
  uint64_t ti0 = now_ns();
  %sInstantiate(&inst, NULL);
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
  %sFreeInstance(&inst);
  return 0;
}
`, hostDecl, prefix, prefix, req.Warmup, exportSym, callArgs, samples, repeat, exportSym, callArgs, prefix)
			harnessC := filepath.Join(inst.mod.dir, "harness.c")
			harnessBin := filepath.Join(inst.mod.dir, "harness")
			_ = os.WriteFile(harnessC, []byte(harnessSrc), 0o600)
			ccArgs := []string{"-O3", "-march=native", "-fno-fast-math", "-ffp-contract=off", "-flto", "-fomit-frame-pointer", "-I", inst.mod.dir, harnessC, inst.mod.objFile, "-lm", "-o", harnessBin}
			if incDir != "" {
				ccArgs = append([]string{"-I", incDir}, ccArgs...)
			}
			if out, err := exec.Command(*ccFlag, ccArgs...).CombinedOutput(); err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": fmt.Sprintf("link: %v: %s", err, strings.TrimSpace(string(out)))})
				continue
			}
			runCmd := exec.Command(harnessBin)
			out, err := runCmd.CombinedOutput()
			if err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": fmt.Sprintf("exec: %v: %s", err, strings.TrimSpace(string(out)))})
				continue
			}
			var res map[string]any
			if err := json.Unmarshal(out, &res); err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": string(out)})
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
