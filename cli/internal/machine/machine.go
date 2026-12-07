// Package machine probes host reproducibility metadata (CPU, kernel, pinning,
// isolated cores, governor, turbo, SMT) and optional Linux perf hardware counters.
package machine

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// Info captures complete host reproducibility metadata stored alongside every benchmark report.
type Info struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	Kernel        string `json:"kernel"`
	CPU           string `json:"cpu"`
	Cores         int    `json:"cores"`
	PinnedCPU     string `json:"pinned_cpu,omitempty"`
	IsolatedCores string `json:"isolated_cores,omitempty"`
	Governor      string `json:"governor,omitempty"`
	Turbo         string `json:"turbo,omitempty"`
	SMT           string `json:"smt,omitempty"`
	PerfAvailable bool   `json:"perf_available"`
}

// PerfCounters holds optional hardware performance counters collected via Linux `perf stat`.
type PerfCounters struct {
	Instructions int64   `json:"instructions,omitempty"`
	Cycles       int64   `json:"cycles,omitempty"`
	IPC          float64 `json:"ipc,omitempty"`
	BranchMisses int64   `json:"branch_misses,omitempty"`
	L1iMisses    int64   `json:"l1i_misses,omitempty"`
	ITLBMisses   int64   `json:"itlb_misses,omitempty"`
}

// Probe collects full machine reproducibility metadata on macOS and Linux.
func Probe(pinCPU int) Info {
	info := Info{
		OS:    runtime.GOOS,
		Arch:  runtime.GOARCH,
		Cores: runtime.NumCPU(),
	}
	if out, err := exec.Command("uname", "-sr").Output(); err == nil {
		info.Kernel = strings.TrimSpace(string(out))
	}
	if pinCPU >= 0 && runtime.GOOS == "linux" {
		info.PinnedCPU = fmt.Sprintf("cpu%d", pinCPU)
	} else if runtime.GOOS == "darwin" {
		info.PinnedCPU = "macos-unpinned (no strict CPU affinity API)"
	}

	switch runtime.GOOS {
	case "darwin":
		if out, err := exec.Command("sysctl", "-n", "machdep.cpu.brand_string").Output(); err == nil {
			info.CPU = strings.TrimSpace(string(out))
		}
		info.Governor = "macos-qos"
		info.Turbo = "managed"
		info.SMT = "none"
	case "linux":
		info.CPU = linuxCPUModel()
		info.IsolatedCores = readTrim("/sys/devices/system/cpu/isolated")
		info.Governor = readTrim("/sys/devices/system/cpu/cpu0/cpufreq/scaling_governor")
		info.SMT = readTrim("/sys/devices/system/cpu/smt/control")
		if boost := readTrim("/sys/devices/system/cpu/cpufreq/boost"); boost != "" {
			if boost == "1" {
				info.Turbo = "enabled"
			} else {
				info.Turbo = "disabled"
			}
		} else if noTurbo := readTrim("/sys/devices/system/cpu/intel_pstate/no_turbo"); noTurbo != "" {
			if noTurbo == "0" {
				info.Turbo = "enabled"
			} else {
				info.Turbo = "disabled"
			}
		}
		info.PerfAvailable = perfWorks()
	}

	if info.CPU == "" {
		info.CPU = runtime.GOOS + "/" + runtime.GOARCH
	}
	info.ID = slugify(info.OS + "-" + info.Arch)
	if customID := strings.TrimSpace(os.Getenv("WASMFYI_MACHINE_ID")); customID != "" {
		info.ID = slugify(customID)
	}
	info.Label = fmt.Sprintf("%s · %s/%s", info.CPU, info.OS, info.Arch)
	return info
}

func linuxCPUModel() string {
	raw, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "model name") {
			if idx := strings.IndexByte(line, ':'); idx >= 0 {
				return strings.TrimSpace(line[idx+1:])
			}
		}
	}
	return ""
}

func readTrim(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func slugify(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

func perfWorks() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	if _, err := exec.LookPath("perf"); err != nil {
		return false
	}
	cmd := exec.Command("perf", "stat", "-x,", "-e", "instructions", "--", "true")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return false
	}
	return !strings.Contains(stderr.String(), "<not supported>") && !strings.Contains(stderr.String(), "Access to performance monitoring")
}

// MeasurePerf runs a single command under `perf stat` on Linux and parses hardware counters.
func MeasurePerf(ctx context.Context, pinCPU int, bin string, args []string, dir string, stdinData []byte) (*PerfCounters, error) {
	if runtime.GOOS != "linux" {
		return nil, nil
	}
	perfBin, err := exec.LookPath("perf")
	if err != nil {
		return nil, nil
	}
	events := "instructions,cycles,branch-misses,L1-icache-load-misses,iTLB-load-misses"
	perfArgs := []string{"stat", "-x,", "-e", events}
	if pinCPU >= 0 {
		perfArgs = append(perfArgs, "-C", strconv.Itoa(pinCPU))
	}
	perfArgs = append(perfArgs, "--", bin)
	perfArgs = append(perfArgs, args...)

	cmd := exec.CommandContext(ctx, perfBin, perfArgs...)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(stdinData)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, err
	}

	pc := &PerfCounters{}
	for _, line := range strings.Split(stderr.String(), "\n") {
		parts := strings.Split(line, ",")
		if len(parts) < 3 {
			continue
		}
		val, err := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
		if err != nil {
			continue
		}
		ev := strings.TrimSpace(parts[2])
		switch {
		case strings.HasPrefix(ev, "instructions"):
			pc.Instructions = val
		case strings.HasPrefix(ev, "cycles"):
			pc.Cycles = val
		case strings.HasPrefix(ev, "branch-misses"):
			pc.BranchMisses = val
		case strings.HasPrefix(ev, "L1-icache"):
			pc.L1iMisses = val
		case strings.HasPrefix(ev, "iTLB"):
			pc.ITLBMisses = val
		}
	}
	if pc.Instructions > 0 && pc.Cycles > 0 {
		pc.IPC = float64(int(float64(pc.Instructions)/float64(pc.Cycles)*1000)) / 1000
	}
	if pc.Instructions == 0 && pc.Cycles == 0 {
		return nil, nil
	}
	return pc, nil
}
