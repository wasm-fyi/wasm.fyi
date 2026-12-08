// Package adapter handles discovery, building, spawning, and NDJSON-over-stdio
// communication with wasm.fyi runtime adapters in adapters/.
package adapter

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// FeatureState captures self-declared feature support, including exact CLI/API flags.
type FeatureState struct {
	Status string `json:"status"`          // default | flag | partial | unsupported | na
	Flag   string `json:"flag,omitempty"`  // exact flag when status == "flag"
	Since  string `json:"since,omitempty"` // optional release version
	Note   string `json:"note,omitempty"`  // human-readable caveat
}

// Backend describes one selectable backend configuration of a runtime adapter.
type Backend struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"` // jit | baseline-jit | tiered-jit | aot | interpreter
	Default     bool     `json:"default,omitempty"`
	Args        []string `json:"args,omitempty"`
	NodeFlags   []string `json:"node_flags,omitempty"`
	ShellFlags  []string `json:"shell_flags,omitempty"`
	Description string   `json:"description,omitempty"`
}

// Manifest mirrors adapters/<id>/adapter.json.
type Manifest struct {
	Schema     int                     `json:"schema"`
	ID         string                  `json:"id"`
	Name       string                  `json:"name"`
	Language   string                  `json:"language"`
	License    string                  `json:"license"`
	Repository string                  `json:"repository"`
	Website    string                  `json:"website,omitempty"`
	Color      string                  `json:"color"`
	Platforms  []string                `json:"platforms"`
	Backends   []Backend               `json:"backends"`
	Build      []string                `json:"build,omitempty"`
	Run        []string                `json:"run"`
	Notes      []string                `json:"notes,omitempty"`
	Features   map[string]FeatureState `json:"features"`
	Dir        string                  `json:"-"`
}

// Target is a resolved (adapter, backend) pair identified by canonical ID (e.g. "wasmtime-cranelift").
type Target struct {
	CanonicalID string
	Manifest    *Manifest
	Backend     Backend
}

// Discover loads every adapters/*/adapter.json under adaptersRoot, sorted by ID.
func Discover(adaptersRoot string) ([]*Manifest, error) {
	entries, err := os.ReadDir(adaptersRoot)
	if err != nil {
		return nil, err
	}
	var out []*Manifest
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), "_") || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := filepath.Join(adaptersRoot, e.Name(), "adapter.json")
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var m Manifest
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, fmt.Errorf("parse %s: %w", p, err)
		}
		m.Dir = filepath.Join(adaptersRoot, e.Name())
		out = append(out, &m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// AllTargets expands all manifests into canonical (adapter-backend) targets.
func AllTargets(manifests []*Manifest) []Target {
	var out []Target
	for _, m := range manifests {
		for _, b := range m.Backends {
			out = append(out, Target{
				CanonicalID: m.ID + "-" + b.ID,
				Manifest:    m,
				Backend:     b,
			})
		}
	}
	return out
}

// ResolveSelectors maps selectors like "v8", "wasmtime-winch", "wago-railshot" to Targets.
func ResolveSelectors(manifests []*Manifest, selectors []string) ([]Target, error) {
	byCanonical := map[string]Target{}
	byAdapter := map[string]*Manifest{}
	for _, m := range manifests {
		byAdapter[m.ID] = m
		for _, b := range m.Backends {
			t := Target{CanonicalID: m.ID + "-" + b.ID, Manifest: m, Backend: b}
			byCanonical[t.CanonicalID] = t
		}
	}
	seen := map[string]bool{}
	var resolved []Target
	for _, raw := range selectors {
		sel := strings.TrimSpace(strings.ToLower(raw))
		if sel == "" {
			continue
		}
		if sel == "all" {
			for _, t := range AllTargets(manifests) {
				if !seen[t.CanonicalID] {
					seen[t.CanonicalID] = true
					resolved = append(resolved, t)
				}
			}
			continue
		}
		if t, ok := byCanonical[sel]; ok {
			if !seen[t.CanonicalID] {
				seen[t.CanonicalID] = true
				resolved = append(resolved, t)
			}
			continue
		}
		if m, ok := byAdapter[sel]; ok {
			var def Backend
			found := false
			for _, b := range m.Backends {
				if b.Default {
					def = b
					found = true
					break
				}
			}
			if !found && len(m.Backends) > 0 {
				def = m.Backends[0]
				found = true
			}
			if found {
				cid := m.ID + "-" + def.ID
				if !seen[cid] {
					seen[cid] = true
					resolved = append(resolved, Target{CanonicalID: cid, Manifest: m, Backend: def})
				}
				continue
			}
		}
		return nil, fmt.Errorf("unknown adapter %q", raw)
	}
	return resolved, nil
}

// IsReady reports whether the adapter's runnable binary/script exists locally.
func (m *Manifest) IsReady() bool {
	if len(m.Run) == 0 {
		return false
	}
	cmd := m.Run[0]
	if strings.HasPrefix(cmd, "./") || strings.HasPrefix(cmd, "/") {
		p := cmd
		if !filepath.IsAbs(p) {
			p = filepath.Join(m.Dir, p)
		}
		st, err := os.Stat(p)
		return err == nil && !st.IsDir()
	}
	if _, err := exec.LookPath(cmd); err != nil {
		return false
	}
	if len(m.Run) > 1 && !strings.HasPrefix(m.Run[1], "-") {
		script := filepath.Join(m.Dir, m.Run[1])
		if _, err := os.Stat(script); err == nil {
			return true
		}
	}
	return true
}

// BuildAdapter runs the adapter's declared build command inside its directory.
func BuildAdapter(ctx context.Context, m *Manifest, stdout, stderr io.Writer) error {
	if len(m.Build) == 0 {
		return nil
	}
	cmd := exec.CommandContext(ctx, m.Build[0], m.Build[1:]...)
	cmd.Dir = m.Dir
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

// CommandLine builds the full executable + arguments for a Target.
func (t Target) CommandLine() (string, []string) {
	run := t.Manifest.Run
	if len(run) == 0 {
		return "", nil
	}
	bin := run[0]
	if strings.HasPrefix(bin, "./") {
		bin = filepath.Join(t.Manifest.Dir, bin)
	}
	var args []string
	// For Node / JS shells, runtime flags go BEFORE the script path.
	if len(t.Backend.NodeFlags) > 0 {
		args = append(args, t.Backend.NodeFlags...)
	}
	if len(t.Backend.ShellFlags) > 0 {
		args = append(args, t.Backend.ShellFlags...)
	}
	args = append(args, run[1:]...)
	args = append(args, t.Backend.Args...)
	return bin, args
}

// Session represents one live NDJSON-over-stdio adapter process.
type Session struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	reader *bufio.Reader
	Target Target
}

// Response is a decoded NDJSON message from an adapter.
type Response struct {
	OK           bool     `json:"ok"`
	Status       string   `json:"status,omitempty"`
	Error        string   `json:"error,omitempty"`
	ID           string   `json:"id,omitempty"`
	Version      string   `json:"version,omitempty"`
	HostVersion  string   `json:"host_version,omitempty"`
	Backend      string   `json:"backend,omitempty"`
	Kind         string   `json:"kind,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
	ModuleID     string   `json:"module_id,omitempty"`
	InstanceID   string   `json:"instance_id,omitempty"`
	TimeNs       int64    `json:"time_ns,omitempty"`
	ValidateNs   int64    `json:"validate_ns,omitempty"`
	InstNs       int64    `json:"inst_ns,omitempty"`
	FirstNs      int64    `json:"first_ns,omitempty"`
	SamplesNs    []int64  `json:"samples_ns,omitempty"`
	RSSBytes     int64    `json:"rss_bytes,omitempty"`
	Results      []string `json:"results,omitempty"`
}

// Start launches a fresh adapter process (optionally pinned to a Linux CPU via taskset).
func Start(ctx context.Context, t Target, pinCPU int) (*Session, error) {
	bin, args := t.CommandLine()
	if bin == "" {
		return nil, fmt.Errorf("adapter %s has empty run command", t.CanonicalID)
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "linux" && pinCPU >= 0 {
		if taskset, err := exec.LookPath("taskset"); err == nil {
			pinArgs := append([]string{"-c", strconv.Itoa(pinCPU), bin}, args...)
			cmd = exec.CommandContext(ctx, taskset, pinArgs...)
		}
	}
	if cmd == nil {
		cmd = exec.CommandContext(ctx, bin, args...)
	}
	cmd.Dir = t.Manifest.Dir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &Session{
		cmd:    cmd,
		stdin:  stdin,
		reader: bufio.NewReaderSize(stdout, 256*1024),
		Target: t,
	}, nil
}

// Send writes one NDJSON request and reads one NDJSON response.
func (s *Session) Send(req map[string]any) (Response, error) {
	data, err := json.Marshal(req)
	if err != nil {
		return Response{}, err
	}
	data = append(data, '\n')
	if _, err := s.stdin.Write(data); err != nil {
		return Response{}, err
	}
	line, err := s.reader.ReadBytes('\n')
	if err != nil {
		return Response{}, fmt.Errorf("read adapter response: %w", err)
	}
	var resp Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return Response{}, fmt.Errorf("decode adapter JSON %q: %w", strings.TrimSpace(string(line)), err)
	}
	return resp, nil
}

// probeProcStatusKB reads a KiB field (e.g. "VmSize:" or "VmHWM:") from /proc/<pid>/status on Linux.
func probeProcStatusKB(pid int, prefix string) int64 {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, prefix) {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
					return kb * 1024
				}
			}
		}
	}
	return 0
}

// ProbeVMBytes reads the live process's reserved virtual memory (VmSize on Linux, VSZ on macOS).
func (s *Session) ProbeVMBytes() int64 {
	if s.cmd == nil || s.cmd.Process == nil {
		return 0
	}
	pid := s.cmd.Process.Pid
	if runtime.GOOS == "linux" {
		return probeProcStatusKB(pid, "VmSize:")
	}
	// macOS fallback: ps -o vsz= -p <pid> (KiB)
	out, err := exec.Command("ps", "-o", "vsz=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0
	}
	kb, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return 0
	}
	return kb * 1024
}

// Close gracefully terminates the adapter process and returns its OS kernel peak RSS.
// On Linux, /proc/<pid>/status VmHWM is sampled before quit because wait4/getrusage
// ru_maxrss inherits the parent wasmfyi process's hiwater_rss across fork()+execve().
func (s *Session) Close() (peakRSSBytes int64, err error) {
	if s.cmd == nil {
		return 0, nil
	}
	var linuxVmHWM int64
	if runtime.GOOS == "linux" && s.cmd.Process != nil {
		linuxVmHWM = probeProcStatusKB(s.cmd.Process.Pid, "VmHWM:")
	}
	_, _ = s.Send(map[string]any{"op": "quit"})
	_ = s.stdin.Close()

	done := make(chan error, 1)
	go func() { done <- s.cmd.Wait() }()
	select {
	case err = <-done:
	case <-time.After(3 * time.Second):
		_ = s.cmd.Process.Kill()
		err = <-done
	}
	if linuxVmHWM > 0 {
		return linuxVmHWM, err
	}
	if s.cmd.ProcessState != nil {
		if ru, ok := s.cmd.ProcessState.SysUsage().(*syscall.Rusage); ok && ru != nil {
			if runtime.GOOS == "darwin" {
				peakRSSBytes = int64(ru.Maxrss)
			} else {
				peakRSSBytes = int64(ru.Maxrss) * 1024
			}
		}
	}
	return peakRSSBytes, err
}

// Scaffold creates a minimal new adapter directory under adapters/<name>/.
func Scaffold(adaptersRoot, name, lang string) (string, error) {
	id := strings.ToLower(strings.TrimSpace(name))
	if id == "" || strings.ContainsAny(id, "/\\ ") {
		return "", fmt.Errorf("invalid adapter name %q", name)
	}
	dir := filepath.Join(adaptersRoot, id)
	if _, err := os.Stat(dir); err == nil {
		return "", fmt.Errorf("adapter directory %s already exists", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	var runCmd, buildCmd []string
	var langLabel string
	switch strings.ToLower(lang) {
	case "go":
		langLabel = "Go"
		buildCmd = []string{"go", "build", "-trimpath", "-ldflags=-s -w", "-o", "bin/wasmfyi-" + id, "."}
		runCmd = []string{"./bin/wasmfyi-" + id}
		_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte(fmt.Sprintf("module wasmfyi-%s\n\ngo 1.24\n", id)), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "main.go"), []byte(goTemplate(id)), 0o644)
	case "node", "js":
		langLabel = "JavaScript"
		runCmd = []string{"node", "adapter.mjs"}
		_ = os.WriteFile(filepath.Join(dir, "adapter.mjs"), []byte(nodeTemplate(id)), 0o755)
	default:
		langLabel = "Python"
		runCmd = []string{"python3", "adapter.py"}
		tmpl, err := os.ReadFile(filepath.Join(adaptersRoot, "_template", "python", "adapter.py"))
		if err != nil {
			tmpl = []byte("#!/usr/bin/env python3\n# Implement NDJSON-over-stdio protocol (see adapters/PROTOCOL.md)\n")
		}
		_ = os.WriteFile(filepath.Join(dir, "adapter.py"), []byte(strings.ReplaceAll(string(tmpl), "my-runtime", id)), 0o755)
	}

	manifest := Manifest{
		Schema:     1,
		ID:         id,
		Name:       strings.ToUpper(id[:1]) + id[1:],
		Language:   langLabel,
		License:    "MIT",
		Repository: "https://github.com/example/" + id,
		Color:      "oklch(0.74 0.13 210)",
		Platforms:  []string{"darwin/arm64", "darwin/amd64", "linux/arm64", "linux/amd64"},
		Backends: []Backend{
			{ID: "default", Name: "Default", Kind: "interpreter", Default: true, Description: "Default backend"},
		},
		Build: buildCmd,
		Run:   runCmd,
		Features: map[string]FeatureState{
			"mvp": {Status: "default"},
		},
	}
	raw, _ := json.MarshalIndent(manifest, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "adapter.json"), append(raw, '\n'), 0o644); err != nil {
		return "", err
	}
	return dir, nil
}

func goTemplate(id string) string {
	return fmt.Sprintf(`package main

import (
	"bufio"
	"encoding/json"
	"os"
	"runtime"
	"syscall"
	"time"
)

func maxRSS() int64 {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}
	if runtime.GOOS == "darwin" {
		return int64(ru.Maxrss)
	}
	return int64(ru.Maxrss) * 1024
}

func main() {
	sc := bufio.NewScanner(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	for sc.Scan() {
		var req map[string]any
		if json.Unmarshal(sc.Bytes(), &req) != nil {
			continue
		}
		switch req["op"] {
		case "info":
			_ = enc.Encode(map[string]any{"ok": true, "id": %q, "version": "0.1.0", "backend": "default", "kind": "interpreter", "rss_bytes": maxRSS()})
		case "compile":
			t0 := time.Now()
			// TODO: compile req["path"].(string)
			_ = enc.Encode(map[string]any{"ok": true, "module_id": "m1", "time_ns": time.Since(t0).Nanoseconds(), "rss_bytes": maxRSS()})
		case "instantiate":
			t0 := time.Now()
			// TODO: instantiate module
			_ = enc.Encode(map[string]any{"ok": true, "instance_id": "i1", "time_ns": time.Since(t0).Nanoseconds(), "rss_bytes": maxRSS()})
		case "call":
			t0 := time.Now()
			// TODO: invoke export
			dt := time.Since(t0).Nanoseconds()
			_ = enc.Encode(map[string]any{"ok": true, "first_ns": dt, "samples_ns": []int64{dt}, "rss_bytes": maxRSS(), "results": []string{"0"}})
		case "drop":
			_ = enc.Encode(map[string]any{"ok": true})
		case "quit":
			_ = enc.Encode(map[string]any{"ok": true})
			return
		}
	}
}
`, id)
}

func nodeTemplate(id string) string {
	return fmt.Sprintf(`#!/usr/bin/env node
import readline from 'node:readline';
const rl = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
rl.on('line', (line) => {
  if (!line.trim()) return;
  const req = JSON.parse(line);
  if (req.op === 'info') console.log(JSON.stringify({ ok: true, id: %q, version: '0.1.0', backend: 'default', kind: 'interpreter', rss_bytes: process.resourceUsage().maxRSS * 1024 }));
  else if (req.op === 'quit') { console.log('{"ok":true}'); process.exit(0); }
  else console.log(JSON.stringify({ ok: false, status: 'unsupported', error: 'implement ' + req.op }));
});
`, id)
}
