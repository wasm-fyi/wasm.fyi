package server

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// StartDevWatcher polls frontend source files and rebuilds the baked static
// frontend against the running server whenever any source file changes.
func (s *Server) StartDevWatcher(apiOrigin string, stopCh <-chan struct{}) {
	repoRoot := findDevRepoRoot(s.cfg.FrontendDir)
	if repoRoot == "" {
		fmt.Fprintf(os.Stderr, "dev: cannot locate repo root for frontend rebuilds\n")
		return
	}

	lastMtime := scanFrontendMtime(repoRoot)
	buildDir := filepath.Join(repoRoot, "build")
	if _, err := os.Stat(filepath.Join(buildDir, "index.html")); err != nil {
		lastMtime = time.Time{} // trigger initial build
	}

	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				cur := scanFrontendMtime(repoRoot)
				if cur.After(lastMtime) {
					// Debounce rapid multi-file saves.
					time.Sleep(150 * time.Millisecond)
					cur = scanFrontendMtime(repoRoot)
					lastMtime = cur
					runFrontendBake(repoRoot, apiOrigin)
				}
			}
		}
	}()
}

func runFrontendBake(repoRoot, apiOrigin string) {
	t0 := time.Now()
	fmt.Printf("dev: rebuilding baked frontend against %s...\n", apiOrigin)
	cmd := exec.Command("pnpm", "build")
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "WASMFYI_PRERENDER_API_ORIGIN="+apiOrigin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "dev: frontend rebuild failed (%s):\n%s\n", time.Since(t0).Round(time.Millisecond), strings.TrimSpace(string(out)))
		return
	}
	fmt.Printf("dev: frontend rebuilt in %s\n", time.Since(t0).Round(time.Millisecond))
}

func findDevRepoRoot(frontendDir string) string {
	candidates := []string{"."}
	if frontendDir != "" {
		candidates = append([]string{filepath.Dir(filepath.Clean(frontendDir))}, candidates...)
	}
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(c, "package.json")); err == nil {
			if _, err := os.Stat(filepath.Join(c, "src")); err == nil {
				abs, err := filepath.Abs(c)
				if err == nil {
					return abs
				}
				return c
			}
		}
	}
	return ""
}

func scanFrontendMtime(repoRoot string) time.Time {
	var newest time.Time
	checkFile := func(p string) {
		if info, err := os.Stat(p); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	for _, f := range []string{"package.json", "svelte.config.js", "vite.config.ts", "tsconfig.json"} {
		checkFile(filepath.Join(repoRoot, f))
	}
	for _, dir := range []string{"src", "static"} {
		root := filepath.Join(repoRoot, dir)
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if name == "node_modules" || name == ".svelte-kit" || name == "build" {
					return filepath.SkipDir
				}
				return nil
			}
			if info, err := d.Info(); err == nil && info.ModTime().After(newest) {
				newest = info.ModTime()
			}
			return nil
		})
	}
	return newest
}
