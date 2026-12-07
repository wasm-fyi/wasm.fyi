package schedule

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Config is the top-level schedules.json file configuring automated benchmark runs.
type Config struct {
	Schema    int        `json:"schema"`
	UpdatedAt string     `json:"updated_at,omitempty"`
	Schedules []Schedule `json:"schedules"`
}

// Schedule defines one recurring or on-demand benchmark job.
type Schedule struct {
	ID             string            `json:"id"`
	Name           string            `json:"name,omitempty"`
	Enabled        bool              `json:"enabled"`
	Cron           string            `json:"cron"`
	Host           string            `json:"host,omitempty"`            // "local" (default) or SSH target e.g. "hub@hub"
	RemoteDir      string            `json:"remote_dir,omitempty"`      // working dir on SSH host
	Engines        []string          `json:"engines"`                   // adapter/backend selectors (e.g. ["wago-railshot", "v8-turbofan"])
	EngineRefs     map[string]string `json:"engine_refs,omitempty"`     // optional git ref overrides before run, e.g. {"wago": "main"}
	Corpora        string            `json:"corpora,omitempty"`         // "all" (default) or comma-separated selectors
	Launches       int               `json:"launches,omitempty"`        // default 10
	Iters          int               `json:"iters,omitempty"`           // default 10
	PinCPU         int               `json:"pin_cpu,omitempty"`         // Linux taskset core (-1 disables)
	Perf           bool              `json:"perf,omitempty"`            // Linux perf counters
	PlannedMinutes int               `json:"planned_minutes,omitempty"` // planned lock hold per engine (Mac lock wrapper)
	LockWrapper    string            `json:"lock_wrapper,omitempty"`    // e.g. "~/benchmark-lock.py" or "/home/hub/benchmark-lock.py"
	HandoffSeconds int               `json:"handoff_seconds,omitempty"` // pause between engine batches (e.g. 10 on Hub)
	DataDir        string            `json:"data_dir,omitempty"`        // default "data"
	SyncBefore     bool              `json:"sync_before,omitempty"`     // git pull data repo before run
	PushAfter      bool              `json:"push_after,omitempty"`      // push data repo after run (disabled by default)
	Notes          string            `json:"notes,omitempty"`
}

// CronSpec represents a parsed 5-field standard cron expression: min hour dom mon dow.
type CronSpec struct {
	Minute [60]bool
	Hour   [24]bool
	DOM    [32]bool
	Month  [13]bool
	DOW    [7]bool
}

// ParseCron parses standard 5-field cron expressions and @hourly/@daily/@weekly/@monthly aliases.
func ParseCron(expr string) (*CronSpec, error) {
	s := strings.TrimSpace(expr)
	switch strings.ToLower(s) {
	case "@hourly":
		s = "0 * * * *"
	case "@daily", "@midnight":
		s = "0 0 * * *"
	case "@weekly":
		s = "0 0 * * 0"
	case "@monthly":
		s = "0 0 1 * *"
	}
	fields := strings.Fields(s)
	if len(fields) != 5 {
		return nil, fmt.Errorf("cron %q: expected 5 fields (min hour dom mon dow)", expr)
	}
	var spec CronSpec
	if err := parseField(fields[0], 0, 59, spec.Minute[:]); err != nil {
		return nil, fmt.Errorf("cron minute %q: %w", fields[0], err)
	}
	if err := parseField(fields[1], 0, 23, spec.Hour[:]); err != nil {
		return nil, fmt.Errorf("cron hour %q: %w", fields[1], err)
	}
	if err := parseField(fields[2], 1, 31, spec.DOM[:]); err != nil {
		return nil, fmt.Errorf("cron day-of-month %q: %w", fields[2], err)
	}
	if err := parseField(fields[3], 1, 12, spec.Month[:]); err != nil {
		return nil, fmt.Errorf("cron month %q: %w", fields[3], err)
	}
	if err := parseField(fields[4], 0, 6, spec.DOW[:]); err != nil {
		// Allow 7 as Sunday alias.
		if fields[4] == "7" {
			spec.DOW[0] = true
		} else {
			return nil, fmt.Errorf("cron day-of-week %q: %w", fields[4], err)
		}
	}
	return &spec, nil
}

func parseField(field string, minVal, maxVal int, bits []bool) error {
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return fmt.Errorf("empty token")
		}
		step := 1
		rangePart := part
		if strings.Contains(part, "/") {
			halves := strings.SplitN(part, "/", 2)
			rangePart = halves[0]
			n, err := strconv.Atoi(halves[1])
			if err != nil || n <= 0 {
				return fmt.Errorf("invalid step %q", halves[1])
			}
			step = n
		}
		lo, hi := minVal, maxVal
		if rangePart != "*" {
			if strings.Contains(rangePart, "-") {
				bounds := strings.SplitN(rangePart, "-", 2)
				a, err1 := strconv.Atoi(bounds[0])
				b, err2 := strconv.Atoi(bounds[1])
				if err1 != nil || err2 != nil {
					return fmt.Errorf("invalid range %q", rangePart)
				}
				lo, hi = a, b
			} else {
				v, err := strconv.Atoi(rangePart)
				if err != nil {
					return fmt.Errorf("invalid value %q", rangePart)
				}
				lo, hi = v, v
				if strings.Contains(part, "/") {
					hi = maxVal
				}
			}
		}
		if lo < minVal || hi > maxVal || lo > hi {
			return fmt.Errorf("range %d-%d out of bounds [%d,%d]", lo, hi, minVal, maxVal)
		}
		for v := lo; v <= hi; v += step {
			bits[v] = true
		}
	}
	return nil
}

// Next returns the next matching time strictly after `after` (truncated to minute boundaries).
func (c *CronSpec) Next(after time.Time) time.Time {
	t := after.Truncate(time.Minute).Add(time.Minute)
	limit := t.Add(366 * 24 * time.Hour)
	for !t.After(limit) {
		if !c.Month[int(t.Month())] {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, t.Location())
			continue
		}
		if !c.DOM[t.Day()] || !c.DOW[int(t.Weekday())] {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
			continue
		}
		if !c.Hour[t.Hour()] {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, t.Location())
			continue
		}
		if !c.Minute[t.Minute()] {
			t = t.Add(time.Minute)
			continue
		}
		return t
	}
	return time.Time{}
}

// Validate checks a Schedule's required fields and cron syntax.
func (s *Schedule) Validate() error {
	if strings.TrimSpace(s.ID) == "" {
		return fmt.Errorf("schedule id is required")
	}
	if _, err := ParseCron(s.Cron); err != nil {
		return err
	}
	if len(s.Engines) == 0 {
		return fmt.Errorf("schedule %q: at least one engine is required", s.ID)
	}
	return nil
}

// NextRun returns the next scheduled execution time after `now`, or zero if disabled/invalid.
func (s *Schedule) NextRun(now time.Time) time.Time {
	if !s.Enabled {
		return time.Time{}
	}
	spec, err := ParseCron(s.Cron)
	if err != nil {
		return time.Time{}
	}
	return spec.Next(now)
}

// Load reads schedules.json; returns an empty Config if the file does not exist.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Config{Schema: 1, Schedules: []Schedule{}}, nil
		}
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if cfg.Schema == 0 {
		cfg.Schema = 1
	}
	return &cfg, nil
}

// Save writes schedules.json atomically.
func Save(path string, cfg *Config) error {
	cfg.Schema = 1
	cfg.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	sort.Slice(cfg.Schedules, func(i, j int) bool {
		return cfg.Schedules[i].ID < cfg.Schedules[j].ID
	})
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Upsert inserts or replaces a schedule by ID.
func (c *Config) Upsert(s Schedule) error {
	if err := s.Validate(); err != nil {
		return err
	}
	for i := range c.Schedules {
		if c.Schedules[i].ID == s.ID {
			c.Schedules[i] = s
			return nil
		}
	}
	c.Schedules = append(c.Schedules, s)
	return nil
}

// Find returns a pointer to the schedule with the given ID.
func (c *Config) Find(id string) *Schedule {
	for i := range c.Schedules {
		if c.Schedules[i].ID == id {
			return &c.Schedules[i]
		}
	}
	return nil
}

// Remove deletes a schedule by ID. Returns true if found.
func (c *Config) Remove(id string) bool {
	for i := range c.Schedules {
		if c.Schedules[i].ID == id {
			c.Schedules = append(c.Schedules[:i], c.Schedules[i+1:]...)
			return true
		}
	}
	return false
}

// Run executes one schedule cleanly, wrapping each individual engine in the host's
// configured benchmark lock so waiting jobs on other repositories can interleave.
func Run(ctx context.Context, s Schedule, binPath string, logf func(string, ...any)) error {
	if err := s.Validate(); err != nil {
		return err
	}
	launches := s.Launches
	if launches <= 0 {
		launches = 10
	}
	iters := s.Iters
	if iters <= 0 {
		iters = 10
	}
	corpora := s.Corpora
	if corpora == "" {
		corpora = "all"
	}
	dataDir := s.DataDir
	if dataDir == "" {
		dataDir = "data"
	}
	host := s.Host
	if host == "" {
		host = "local"
	}
	planned := s.PlannedMinutes
	if planned <= 0 {
		planned = 10
	}

	// Optional pre-run adapter ref builds (e.g. wago=main) — non-timing, runs without lock.
	if host == "local" && len(s.EngineRefs) > 0 {
		for adapterID, ref := range s.EngineRefs {
			logf("building adapter %s at ref %s (non-timing)...", adapterID, ref)
			cmd := exec.CommandContext(ctx, binPath, "adapters", "build", adapterID)
			cmd.Env = append(os.Environ(), fmt.Sprintf("WASMFYI_%s_REF=%s", strings.ToUpper(adapterID), ref))
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				return fmt.Errorf("build adapter %s@%s: %w", adapterID, ref, err)
			}
		}
	}

	// Execute one engine per lock hold for ~/LOCK.md fairness.
	for i, eng := range s.Engines {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if i > 0 && s.HandoffSeconds > 0 {
			logf("handoff pause (%ds) before %s...", s.HandoffSeconds, eng)
			select {
			case <-time.After(time.Duration(s.HandoffSeconds) * time.Second):
			case <-ctx.Done():
				return ctx.Err()
			}
		}

		owner := fmt.Sprintf("wasm.fyi[%s]: %s (%s)", s.ID, eng, corpora)
		runArgs := []string{
			"run",
			"-e", eng,
			"-c", corpora,
			"--launches", strconv.Itoa(launches),
			"--iters", strconv.Itoa(iters),
			"--data", dataDir,
		}
		if s.PinCPU != 0 {
			runArgs = append(runArgs, "--pin-cpu", strconv.Itoa(s.PinCPU))
		}
		if !s.Perf {
			runArgs = append(runArgs, "--perf=false")
		}

		var cmd *exec.Cmd
		if host == "local" {
			lockScript := expandHome(s.LockWrapper)
			if lockScript != "" {
				args := []string{lockScript, "--wait", "--planned-minutes", strconv.Itoa(planned), "--owner", owner, "--", binPath}
				args = append(args, runArgs...)
				cmd = exec.CommandContext(ctx, "python3", args...)
			} else {
				cmd = exec.CommandContext(ctx, binPath, runArgs...)
			}
		} else {
			remoteDir := s.RemoteDir
			if remoteDir == "" {
				remoteDir = "/tmp/wasmfyi-hub"
			}
			remoteBin := "./bin/wasmfyi"
			remoteCmd := remoteBin + " " + shellJoin(runArgs)
			if s.LockWrapper != "" {
				remoteCmd = fmt.Sprintf("python3 %s --wait --owner %s -- %s", shellQuote(s.LockWrapper), shellQuote(owner), remoteCmd)
			}
			cmd = exec.CommandContext(ctx, "ssh", host, fmt.Sprintf("cd %s && %s", shellQuote(remoteDir), remoteCmd))
		}

		logf("[%s] running %s on %s...", s.ID, eng, host)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("schedule %s engine %s failed: %w", s.ID, eng, err)
		}
	}

	// Pull remote results back locally when targeting an SSH host.
	if host != "local" {
		remoteDir := s.RemoteDir
		if remoteDir == "" {
			remoteDir = "/tmp/wasmfyi-hub"
		}
		logf("[%s] syncing results from %s...", s.ID, host)
		rs := exec.CommandContext(ctx, "rsync", "-az", fmt.Sprintf("%s:%s/%s/results/", host, remoteDir, dataDir), filepath.Join(dataDir, "results")+"/")
		rs.Stdout = os.Stdout
		rs.Stderr = os.Stderr
		if err := rs.Run(); err != nil {
			return fmt.Errorf("rsync from %s: %w", host, err)
		}
	}
	return nil
}

// Export renders schedules into cron, launchd, systemd, or GitHub Actions format.
func Export(cfg *Config, format, binPath, workDir, configPath string) (string, error) {
	var b strings.Builder
	switch strings.ToLower(format) {
	case "cron", "crontab":
		b.WriteString("# Generated by `wasmfyi schedule export --format cron`\n")
		for _, s := range cfg.Schedules {
			prefix := ""
			if !s.Enabled {
				prefix = "# (disabled) "
			}
			fmt.Fprintf(&b, "%s%s cd %s && %s schedule run %s --config %s >> /tmp/wasmfyi-schedule-%s.log 2>&1\n",
				prefix, s.Cron, shellQuote(workDir), shellQuote(binPath), shellQuote(s.ID), shellQuote(configPath), s.ID)
		}
	case "launchd":
		b.WriteString("<!-- Generated by `wasmfyi schedule export --format launchd` -->\n")
		b.WriteString("<!-- Save to ~/Library/LaunchAgents/dev.wasmfyi.scheduler.plist and load with `launchctl load -w ...` -->\n")
		fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>dev.wasmfyi.scheduler</string>
  <key>WorkingDirectory</key>
  <string>%s</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>schedule</string>
    <string>daemon</string>
    <string>--config</string>
    <string>%s</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>/tmp/wasmfyi-scheduler.log</string>
  <key>StandardErrorPath</key>
  <string>/tmp/wasmfyi-scheduler.err.log</string>
</dict>
</plist>
`, workDir, binPath, configPath)
	case "systemd":
		fmt.Fprintf(&b, `# Generated by wasmfyi schedule export --format systemd
# Save to ~/.config/systemd/user/wasmfyi-scheduler.service and run:
#   systemctl --user enable --now wasmfyi-scheduler.service

[Unit]
Description=wasm.fyi benchmark schedule daemon
After=network-online.target

[Service]
Type=simple
WorkingDirectory=%s
ExecStart=%s schedule daemon --config %s
Restart=on-failure
RestartSec=10

[Install]
WantedBy=default.target
`, workDir, binPath, configPath)
	case "gha", "github":
		b.WriteString("# Generated by `wasmfyi schedule export --format gha`\n")
		b.WriteString("name: Scheduled Benchmarks\non:\n  workflow_dispatch:\n  schedule:\n")
		seen := map[string]bool{}
		for _, s := range cfg.Schedules {
			if !s.Enabled || seen[s.Cron] {
				continue
			}
			seen[s.Cron] = true
			fmt.Fprintf(&b, "    - cron: %q # %s\n", s.Cron, s.ID)
		}
		b.WriteString("\njobs:\n")
		for _, s := range cfg.Schedules {
			if !s.Enabled {
				continue
			}
			jobID := strings.ReplaceAll(s.ID, "-", "_")
			fmt.Fprintf(&b, "  %s:\n    runs-on: self-hosted\n    steps:\n      - uses: actions/checkout@v4\n      - run: ./bin/wasmfyi schedule run %s --config %s\n",
				jobID, shellQuote(s.ID), shellQuote(configPath))
		}
	default:
		return "", fmt.Errorf("unknown export format %q (expected cron|launchd|systemd|gha)", format)
	}
	return b.String(), nil
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[2:])
		}
	}
	return p
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func shellJoin(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = shellQuote(a)
	}
	return strings.Join(out, " ")
}
