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

	"github.com/samyfodil/wazy"
	"github.com/samyfodil/wazy/api"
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

func wazyVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range bi.Deps {
			if dep.Path == "github.com/samyfodil/wazy" {
				return dep.Version
			}
		}
	}
	return "v0.8.2"
}

func main() {
	backend := flag.String("backend", "compiler", "compiler or interpreter")
	flag.Parse()

	ctx := context.Background()
	var cfg wazy.RuntimeConfig
	kind := "jit"
	if *backend == "interpreter" {
		cfg = wazy.NewRuntimeConfigInterpreter()
		kind = "interpreter"
	} else {
		cfg = wazy.NewRuntimeConfigCompiler()
	}

	rt := wazy.NewRuntimeWithConfig(ctx, cfg)
	defer rt.Close(ctx)

	hostInstalled := false
	modules := map[string]wazy.CompiledModule{}
	instances := map[string]api.Module{}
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
				"id":           "wazy",
				"version":      wazyVersion(),
				"backend":      *backend,
				"kind":         kind,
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
			compiled, err := rt.CompileModule(ctx, data)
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
			if req.Imports == "host_bench" && !hostInstalled {
				_, err := rt.NewHostModuleBuilder("env").
					NewFunctionBuilder().
					WithGoFunction(api.GoFunc(func(ctx context.Context, stack []uint64) {
						stack[0] = api.EncodeI32(api.DecodeI32(stack[0]))
					}), []api.ValueType{api.ValueTypeI32}, []api.ValueType{api.ValueTypeI32}).
					Export("host_id").
					NewFunctionBuilder().
					WithGoFunction(api.GoFunc(func(ctx context.Context, stack []uint64) {
						x, y := api.DecodeI32(stack[0]), api.DecodeI32(stack[1])
						stack[0] = api.EncodeI32(x + y)
					}), []api.ValueType{api.ValueTypeI32, api.ValueTypeI32}, []api.ValueType{api.ValueTypeI32}).
					Export("host_add").
					Instantiate(ctx)
				if err != nil {
					_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": err.Error()})
					continue
				}
				hostInstalled = true
			}
			t0 := time.Now()
			mod, err := rt.InstantiateModule(ctx, compiled, wazy.NewModuleConfig().WithName(""))
			dt := time.Since(t0).Nanoseconds()
			if err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": err.Error()})
				continue
			}
			id := fmt.Sprintf("i%d", nextInst)
			nextInst++
			instances[id] = mod
			_ = enc.Encode(map[string]any{
				"ok":          true,
				"instance_id": id,
				"time_ns":     dt,
				"rss_bytes":   maxRSSBytes(),
			})

		case "call":
			mod, ok := instances[req.InstanceID]
			if !ok {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "unknown instance"})
				continue
			}
			fn := mod.ExportedFunction(req.Export)
			if fn == nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "export not found: " + req.Export})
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
			var last []uint64
			var callErr error
			for w := 0; w < req.Warmup; w++ {
				last, callErr = fn.Call(ctx, req.Args...)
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
				for r := 0; r < repeat; r++ {
					last, callErr = fn.Call(ctx, req.Args...)
					if callErr != nil {
						break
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
			if callErr != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": callErr.Error()})
				continue
			}

			resStrs := make([]string, len(last))
			for i, v := range last {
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
					_ = inst.Close(ctx)
					delete(instances, req.InstanceID)
				}
			}
			if req.ModuleID != "" {
				if mod, ok := modules[req.ModuleID]; ok {
					_ = mod.Close(ctx)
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
