package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"syscall"
	"time"

	wago "github.com/wago-org/wago"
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

func maxRSSBytes() int64 {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0
	}
	if runtime.GOOS == "darwin" {
		return int64(ru.Maxrss)
	}
	return int64(ru.Maxrss) * 1024
}

var buildVersion string

func wagoVersion() string {
	if buildVersion != "" {
		return buildVersion
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range bi.Deps {
			if dep.Path == "github.com/wago-org/wago" {
				if dep.Replace != nil && dep.Replace.Version != "" && dep.Replace.Version != "(devel)" {
					return dep.Replace.Version
				}
				return dep.Version
			}
		}
	}
	return "dev"
}

func main() {
	backend := flag.String("backend", "railshot", "backend id")
	flag.Parse()

	ctx := context.Background()
	cfg := wago.NewRuntimeConfig().
		WithDeferBoundsChecks(true).
		WithFunctionWorkers(1)
	if wago.GuardPageSupported() {
		cfg = cfg.WithBoundsChecks(wago.BoundsChecksSignalsBased)
	}
	rt := wago.NewRuntime(wago.WithRuntimeConfig(cfg))
	defer rt.Close()

	modules := map[string]*wago.Module{}
	instances := map[string]*wago.Instance{}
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
				"id":           "wago",
				"version":      wagoVersion(),
				"backend":      *backend,
				"kind":         "jit",
				"rss_bytes":    maxRSSBytes(),
				"capabilities": []string{"compile", "instantiate", "call", "host_call"},
			})

		case "compile":
			data, err := os.ReadFile(req.Path)
			if err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": err.Error()})
				continue
			}
			t0 := time.Now()
			compiled, err := rt.Compile(data)
			dt := time.Since(t0).Nanoseconds()
			if err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": err.Error()})
				continue
			}
			id := fmt.Sprintf("m%d", nextMod)
			nextMod++
			modules[id] = compiled
			_ = enc.Encode(map[string]any{
				"ok":        true,
				"module_id": id,
				"time_ns":   dt,
				"rss_bytes": maxRSSBytes(),
			})

		case "instantiate":
			compiled, ok := modules[req.ModuleID]
			if !ok {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "unknown module"})
				continue
			}
			var opts []wago.InstantiateOption
			if req.Imports == "host_bench" {
				imports := wago.NewImports()
				imports.HostFunc("env", "host_id", func(x int32) int32 { return x })
				opts = append(opts, wago.WithImports(imports), wago.WithSynchronousHostCalls())
			}
			t0 := time.Now()
			inst, err := rt.Instantiate(ctx, compiled, opts...)
			dt := time.Since(t0).Nanoseconds()
			if err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": err.Error()})
				continue
			}
			id := fmt.Sprintf("i%d", nextInst)
			nextInst++
			instances[id] = inst
			_ = enc.Encode(map[string]any{
				"ok":          true,
				"instance_id": id,
				"time_ns":     dt,
				"rss_bytes":   maxRSSBytes(),
			})

		case "call":
			inst, ok := instances[req.InstanceID]
			if !ok {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "unknown instance"})
				continue
			}
			fn, err := inst.WasmFunc(req.Export)
			if err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": err.Error()})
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
			sess, sessErr := fn.OpenSession()
			if sessErr == nil {
				defer sess.Close()
			}
			invoke := func() ([]uint64, error) {
				if sess != nil {
					switch len(req.Args) {
					case 0:
						return sess.Invoke0()
					case 1:
						return sess.Invoke1(req.Args[0])
					case 2:
						return sess.Invoke2(req.Args[0], req.Args[1])
					case 3:
						return sess.Invoke3(req.Args[0], req.Args[1], req.Args[2])
					case 4:
						return sess.Invoke4(req.Args[0], req.Args[1], req.Args[2], req.Args[3])
					default:
						return sess.Invoke(req.Args...)
					}
				}
				return fn.Invoke(req.Args...)
			}
			var out []uint64
			var callErr error
			for w := 0; w < req.Warmup; w++ {
				out, callErr = invoke()
				if callErr != nil {
					break
				}
			}
			if callErr != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": callErr.Error()})
				continue
			}

			samplesNs := make([]int64, samples)
			var firstNs int64
			for s := 0; s < samples; s++ {
				t0 := time.Now()
				if sess != nil && len(req.Args) == 1 {
					a0 := req.Args[0]
					for r := 0; r < repeat; r++ {
						out, callErr = sess.Invoke1(a0)
						if callErr != nil {
							break
						}
					}
				} else if sess != nil && len(req.Args) == 0 {
					for r := 0; r < repeat; r++ {
						out, callErr = sess.Invoke0()
						if callErr != nil {
							break
						}
					}
				} else if sess != nil && len(req.Args) == 2 {
					a0, a1 := req.Args[0], req.Args[1]
					for r := 0; r < repeat; r++ {
						out, callErr = sess.Invoke2(a0, a1)
						if callErr != nil {
							break
						}
					}
				} else {
					for r := 0; r < repeat; r++ {
						out, callErr = invoke()
						if callErr != nil {
							break
						}
					}
				}
				dt := time.Since(t0).Nanoseconds()
				if callErr != nil {
					break
				}
				if s == 0 {
					firstNs = dt
				}
				samplesNs[s] = dt
			}
			if sess != nil {
				sess.Close()
			}
			if callErr != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": callErr.Error()})
				continue
			}

			resStrs := make([]string, len(out))
			for i, v := range out {
				resStrs[i] = strconv.FormatUint(v, 10)
			}
			_ = enc.Encode(map[string]any{
				"ok":         true,
				"first_ns":   firstNs,
				"samples_ns": samplesNs,
				"rss_bytes":  maxRSSBytes(),
				"results":    resStrs,
			})

		case "drop":
			if req.InstanceID != "" {
				if inst, ok := instances[req.InstanceID]; ok {
					inst.Close()
					delete(instances, req.InstanceID)
				}
			}
			if req.ModuleID != "" {
				if mod, ok := modules[req.ModuleID]; ok {
					mod.Close()
					delete(modules, req.ModuleID)
				}
			}
			_ = enc.Encode(map[string]any{"ok": true})

		case "quit":
			_ = enc.Encode(map[string]any{"ok": true})
			return

		default:
			_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "unknown op: " + req.Op})
		}
	}
}
