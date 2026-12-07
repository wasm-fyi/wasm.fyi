package main

import (
	"bufio"
	"encoding/json"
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
	Export     string   `json:"export,omitempty"`
	Args       []uint64 `json:"args,omitempty"`
	Samples    int      `json:"samples,omitempty"`
	Repeat     int      `json:"repeat,omitempty"`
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

func main() {
	wavmBin := os.Getenv("WASMFYI_WAVM")
	if wavmBin == "" {
		wavmBin = "wavm"
	}
	modules := map[string]struct{ wasm, obj, dir string }{}
	instances := map[string]string{}
	nextMod, nextInst := 1, 1

	scanner := bufio.NewScanner(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var req request
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			continue
		}
		switch req.Op {
		case "info":
			ver := "unknown"
			if out, err := exec.Command(wavmBin, "version").Output(); err == nil {
				ver = strings.TrimSpace(string(out))
			}
			_ = enc.Encode(map[string]any{
				"ok": true, "id": "wavm", "version": ver, "backend": "llvm-jit", "kind": "jit",
				"capabilities": []string{"compile", "instantiate", "call"},
			})
		case "compile":
			if _, err := exec.LookPath(wavmBin); err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "unsupported", "error": "wavm binary not found on PATH"})
				continue
			}
			tmpDir, _ := os.MkdirTemp("", "wasmfyi-wavm-*")
			obj := filepath.Join(tmpDir, "mod.obj")
			t0 := time.Now()
			cmd := exec.Command(wavmBin, "compile", "--format=precompiled-wasm", req.Path, obj)
			if out, err := cmd.CombinedOutput(); err != nil {
				_ = os.RemoveAll(tmpDir)
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": strings.TrimSpace(string(out))})
				continue
			}
			dt := time.Since(t0).Nanoseconds()
			id := fmt.Sprintf("m%d", nextMod)
			nextMod++
			modules[id] = struct{ wasm, obj, dir string }{req.Path, obj, tmpDir}
			_ = enc.Encode(map[string]any{
				"ok": true, "module_id": id, "time_ns": dt,
				"rss_bytes": childMaxRSS(cmd.ProcessState),
			})
		case "instantiate":
			if _, ok := modules[req.ModuleID]; !ok {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "unknown module"})
				continue
			}
			id := fmt.Sprintf("i%d", nextInst)
			nextInst++
			instances[id] = req.ModuleID
			_ = enc.Encode(map[string]any{"ok": true, "instance_id": id, "time_ns": 0})
		case "call":
			mid, ok := instances[req.InstanceID]
			if !ok {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "unknown instance"})
				continue
			}
			m := modules[mid]
			samples := max(req.Samples, 1)
			args := []string{"run", "--precompiled", "--function=" + req.Export, m.obj}
			for _, a := range req.Args {
				args = append(args, strconv.FormatUint(a, 10))
			}
			samplesNs := make([]int64, samples)
			var firstNs, peakRSS int64
			var lastOut string
			for s := 0; s < samples; s++ {
				t0 := time.Now()
				cmd := exec.Command(wavmBin, args...)
				out, err := cmd.CombinedOutput()
				dt := time.Since(t0).Nanoseconds()
				if err != nil {
					_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": strings.TrimSpace(string(out))})
					goto nextLine
				}
				if s == 0 {
					firstNs = dt
				}
				samplesNs[s] = dt
				if r := childMaxRSS(cmd.ProcessState); r > peakRSS {
					peakRSS = r
				}
				lastOut = strings.TrimSpace(string(out))
			}
			_ = enc.Encode(map[string]any{
				"ok": true, "first_ns": firstNs, "samples_ns": samplesNs,
				"rss_bytes": peakRSS, "results": []string{lastOut},
			})
		case "drop":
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
	nextLine:
	}
}
