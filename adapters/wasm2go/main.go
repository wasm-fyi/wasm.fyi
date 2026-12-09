package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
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

func parseExportSig(goSrc, export string) (fnName string, paramTypes []string, retType string, ok bool) {
	// wasm2go names exported methods X<export> (or X_<export> if sanitized).
	re := regexp.MustCompile(`func \(m \*Module\) (X` + regexp.QuoteMeta(export) + `)\(([^)]*)\)\s*([a-z0-9]*)`)
	m := re.FindStringSubmatch(goSrc)
	if m == nil {
		return "", nil, "", false
	}
	fnName = m[1]
	paramsRaw := strings.TrimSpace(m[2])
	retType = strings.TrimSpace(m[3])
	if paramsRaw != "" {
		// Handle grouped types like "v0, v1 int32"
		parts := strings.Split(paramsRaw, ",")
		// Walk backwards to propagate types
		types := make([]string, len(parts))
		lastType := "int32"
		for i := len(parts) - 1; i >= 0; i-- {
			fields := strings.Fields(strings.TrimSpace(parts[i]))
			if len(fields) >= 2 {
				lastType = fields[len(fields)-1]
			}
			types[i] = lastType
		}
		paramTypes = types
	}
	return fnName, paramTypes, retType, true
}

func main() {
	modules := map[string]string{}
	type instEntry struct {
		mid     string
		imports string
	}
	instances := map[string]instEntry{}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(os.Stdout)
	nextMod, nextInst := 1, 1

	for scanner.Scan() {
		var req request
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			continue
		}
		switch req.Op {
		case "info":
			_ = enc.Encode(map[string]any{
				"ok": true, "id": "wasm2go", "version": "v0.4.24", "backend": "go", "kind": "aot",
				"capabilities": []string{"compile", "instantiate", "call"},
			})
		case "compile":
			if _, err := exec.LookPath("wasm2go"); err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "unsupported", "error": "wasm2go binary not found on PATH"})
				continue
			}
			tmpDir, err := os.MkdirTemp("", "wasmfyi-wasm2go-*")
			if err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": err.Error()})
				continue
			}
			goOut := filepath.Join(tmpDir, "mod.go")
			_ = os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module modbench\n\ngo 1.24\n"), 0o600)
			t0 := time.Now()
			cmd := exec.Command("wasm2go", "-pkg", "main", "-o", goOut, req.Path)
			if out, err := cmd.CombinedOutput(); err != nil {
				_ = os.RemoveAll(tmpDir)
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": strings.TrimSpace(string(out))})
				continue
			}
			dt := time.Since(t0).Nanoseconds()
			id := fmt.Sprintf("m%d", nextMod)
			nextMod++
			modules[id] = tmpDir
			_ = enc.Encode(map[string]any{"ok": true, "module_id": id, "time_ns": dt, "rss_bytes": childMaxRSS(cmd.ProcessState)})
		case "instantiate":
			if _, ok := modules[req.ModuleID]; !ok {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "unknown module"})
				continue
			}
			id := fmt.Sprintf("i%d", nextInst)
			nextInst++
			instances[id] = instEntry{mid: req.ModuleID, imports: req.Imports}
			_ = enc.Encode(map[string]any{"ok": true, "instance_id": id, "time_ns": 0})
		case "call":
			ie, ok := instances[req.InstanceID]
			if !ok {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "unknown instance"})
				continue
			}
			tmpDir := modules[ie.mid]
			srcBytes, err := os.ReadFile(filepath.Join(tmpDir, "mod.go"))
			if err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": err.Error()})
				continue
			}
			fnName, paramTypes, retType, found := parseExportSig(string(srcBytes), req.Export)
			if !found {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "export not found: " + req.Export})
				continue
			}
			var argExprs []string
			for i, pt := range paramTypes {
				var raw uint64
				if i < len(req.Args) {
					raw = req.Args[i]
				}
				switch pt {
				case "int32":
					argExprs = append(argExprs, fmt.Sprintf("int32(uint32(%d))", uint32(raw)))
				case "int64":
					argExprs = append(argExprs, fmt.Sprintf("int64(uint64(%d))", raw))
				case "float32":
					argExprs = append(argExprs, fmt.Sprintf("math.Float32frombits(uint32(%d))", uint32(raw)))
				case "float64":
					argExprs = append(argExprs, fmt.Sprintf("math.Float64frombits(uint64(%d))", raw))
				default:
					argExprs = append(argExprs, fmt.Sprintf("int32(%d)", int32(raw)))
				}
			}
			callExpr := fmt.Sprintf("m.%s(%s)", fnName, strings.Join(argExprs, ", "))
			convExpr := "uint64(0)"
			switch retType {
			case "int32":
				convExpr = fmt.Sprintf("uint64(uint32(%s))", callExpr)
			case "int64":
				convExpr = fmt.Sprintf("uint64(%s)", callExpr)
			case "float32":
				convExpr = fmt.Sprintf("uint64(math.Float32bits(%s))", callExpr)
			case "float64":
				convExpr = fmt.Sprintf("math.Float64bits(%s)", callExpr)
			case "":
				convExpr = fmt.Sprintf("func() uint64 { %s; return 0 }()", callExpr)
			}
			samples := req.Samples
			if samples < 1 {
				samples = 1
			}
			repeat := req.Repeat
			if repeat < 1 {
				repeat = 1
			}
			hostCode := ""
			newExpr := "New()"
			if ie.imports == "host_bench" {
				hostCode = "type hostEnv struct{}\nfunc (hostEnv) Xhost_id(x int32) int32 { return x }\nfunc (hostEnv) Xhost_add(a, b int32) int32 { return a + b }\n"
				newExpr = "New(hostEnv{})"
			}
			harness := fmt.Sprintf(`package main

import (
	"fmt"
	"math"
	"time"
)

var _ = math.Float32bits
%s
func main() {
	ti0 := time.Now()
	m := %s
	instNs := time.Since(ti0).Nanoseconds()
	var last uint64
	for w := 0; w < %d; w++ {
		last = %s
	}
	samplesNs := make([]int64, %d)
	var firstNs int64
	for s := 0; s < %d; s++ {
		t0 := time.Now()
		for r := 0; r < %d; r++ {
			last = %s
		}
		dt := time.Since(t0).Nanoseconds()
		if s == 0 {
			firstNs = dt
		}
		samplesNs[s] = dt
	}
	fmt.Printf("{\"ok\":true,\"inst_ns\":%%d,\"first_ns\":%%d,\"samples_ns\":[", instNs, firstNs)
	for s, d := range samplesNs {
		if s > 0 {
			fmt.Print(",")
		}
		fmt.Printf("%%d", d)
	}
	fmt.Printf("],\"results\":[\"%%d\"]}\n", last)
}
`, hostCode, newExpr, req.Warmup, convExpr, samples, samples, repeat, convExpr)
			harnessFile := filepath.Join(tmpDir, "harness.go")
			harnessBin := filepath.Join(tmpDir, "harness")
			_ = os.WriteFile(harnessFile, []byte(harness), 0o600)
			buildCmd := exec.Command("go", "build", "-o", harnessBin, ".")
			buildCmd.Dir = tmpDir
			if out, err := buildCmd.CombinedOutput(); err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "go build: " + strings.TrimSpace(string(out))})
				continue
			}
			runCmd := exec.Command(harnessBin)
			out, err := runCmd.CombinedOutput()
			if err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "run: " + strings.TrimSpace(string(out))})
				continue
			}
			var res map[string]any
			if err := json.Unmarshal(out, &res); err != nil {
				_ = enc.Encode(map[string]any{"ok": false, "status": "failed", "error": "parse: " + strings.TrimSpace(string(out))})
				continue
			}
			res["rss_bytes"] = childMaxRSS(runCmd.ProcessState)
			_ = enc.Encode(res)
		case "drop":
			if req.InstanceID != "" {
				delete(instances, req.InstanceID)
			}
			if d, ok := modules[req.ModuleID]; ok {
				_ = os.RemoveAll(d)
				delete(modules, req.ModuleID)
			}
			_ = enc.Encode(map[string]any{"ok": true})
		case "quit":
			for _, d := range modules {
				_ = os.RemoveAll(d)
			}
			_ = enc.Encode(map[string]any{"ok": true})
			return
		}
	}
}
