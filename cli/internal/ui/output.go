// Package ui provides Wago-style terminal presentation for wasmfyi.
// Follows the Wago CLI conventions: bold headings, dim syntax/secondary text,
// cyan success/completion, red errors with dim hints, NO_COLOR and TTY aware.
package ui

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var (
	StdoutColor = isTTY(os.Stdout)
	StderrColor = isTTY(os.Stderr)
	JSONMode    = false
)

func isTTY(f *os.File) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func paint(color bool, code, s string) string {
	if !color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func Bold(s string) string   { return paint(StdoutColor, "1", s) }
func Dim(s string) string    { return paint(StdoutColor, "2", s) }
func Red(s string) string    { return paint(StdoutColor, "31", s) }
func Green(s string) string  { return paint(StdoutColor, "32", s) }
func Yellow(s string) string { return paint(StdoutColor, "33", s) }
func Cyan(s string) string   { return paint(StdoutColor, "36", s) }

func ErrRed(s string) string { return paint(StderrColor, "31", s) }
func ErrDim(s string) string { return paint(StderrColor, "2", s) }

// DimSyntax dims <placeholder> and [optional] spans inside help lines.
func DimSyntax(value string) string {
	var b strings.Builder
	for len(value) > 0 {
		start := strings.IndexAny(value, "<[")
		if start < 0 {
			b.WriteString(value)
			break
		}
		b.WriteString(value[:start])
		closeCh := byte('>')
		if value[start] == '[' {
			closeCh = ']'
		}
		end := strings.IndexByte(value[start+1:], closeCh)
		if end < 0 {
			b.WriteString(value[start:])
			break
		}
		end += start + 1
		b.WriteString(Dim(value[start : end+1]))
		value = value[end+1:]
	}
	return b.String()
}

func Detail(out io.Writer, label, value string) {
	fmt.Fprintf(out, "  %s %s\n", Dim(fmt.Sprintf("%-13s", label)), value)
}

func Fatal(format string, args ...any) {
	FailHint(1, "operational_error", "", format, args...)
}

func FatalHint(hint, format string, args ...any) {
	FailHint(1, "operational_error", hint, format, args...)
}

func Usage(format string, args ...any) {
	FailHint(2, "usage_error", "", format, args...)
}

func UsageHint(hint, format string, args ...any) {
	FailHint(2, "usage_error", hint, format, args...)
}

func FailHint(exitCode int, code, hint, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if JSONMode {
		details := map[string]any{"code": code, "message": msg}
		if hint != "" {
			details["hint"] = hint
		}
		_ = json.NewEncoder(os.Stderr).Encode(map[string]any{"error": details})
	} else {
		fmt.Fprintf(os.Stderr, "%s %s\n", ErrRed("wasmfyi:"), msg)
		if hint != "" {
			fmt.Fprintf(os.Stderr, "%s %s\n", ErrDim("hint:"), hint)
		}
	}
	os.Exit(exitCode)
}

func DisplayPath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	path, home = filepath.Clean(path), filepath.Clean(home)
	if path == home {
		return "~"
	}
	if strings.HasPrefix(path, home+string(filepath.Separator)) {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}

// Suggest returns the closest candidate within edit distance <= 3.
func Suggest(input string, candidates []string) string {
	best, bestDist := "", 4
	inLow := strings.ToLower(input)
	for _, c := range candidates {
		d := levenshtein(inLow, strings.ToLower(c))
		if d < bestDist {
			bestDist = d
			best = c
		}
	}
	return best
}

func levenshtein(a, b string) int {
	la, lb := len(a), len(b)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, min(curr[j-1]+1, prev[j-1]+cost))
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

// FormatDurationNs formats nanoseconds into compact human-readable units.
func FormatDurationNs(ns float64) string {
	switch {
	case ns < 1_000:
		return fmt.Sprintf("%.1f ns", ns)
	case ns < 1_000_000:
		return fmt.Sprintf("%.2f µs", ns/1e3)
	case ns < 1_000_000_000:
		return fmt.Sprintf("%.2f ms", ns/1e6)
	default:
		return fmt.Sprintf("%.2f s", ns/1e9)
	}
}

// FormatBytes formats byte counts cleanly (KiB / MiB).
func FormatBytes(b int64) string {
	if b <= 0 {
		return "—"
	}
	switch {
	case b < 1024:
		return fmt.Sprintf("%d B", b)
	case b < 1024*1024:
		return fmt.Sprintf("%.1f KiB", float64(b)/1024)
	default:
		return fmt.Sprintf("%.1f MiB", float64(b)/(1024*1024))
	}
}

// ProgressLine updates a single compact line in place on a TTY, or emits plain lines when redirected.
func ProgressLine(out io.Writer, msg string) {
	if StdoutColor {
		fmt.Fprintf(out, "\r\x1b[2K%s", msg)
	} else {
		fmt.Fprintln(out, msg)
	}
}

func FinishProgress(out io.Writer) {
	if StdoutColor {
		fmt.Fprint(out, "\r\x1b[2K")
	}
}
