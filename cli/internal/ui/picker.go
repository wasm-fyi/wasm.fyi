package ui

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// PickItem represents an interactive selector option.
type PickItem struct {
	ID          string
	Label       string
	Detail      string
	Recommended bool
}

// MultiSelect prompts interactively in a terminal without hijacking the full alternate screen
// (matching Wago CLI's clean inline terminal design).
func MultiSelect(title string, items []PickItem) ([]string, error) {
	if !StdoutColor {
		return nil, fmt.Errorf("interactive selection requires a terminal")
	}
	fmt.Fprintf(os.Stdout, "\n%s\n", Bold(title))
	for i, it := range items {
		mark := ""
		if it.Recommended {
			mark = " " + Cyan("(ready)")
		}
		fmt.Fprintf(os.Stdout, "  %s  %-24s %s%s\n", Dim(fmt.Sprintf("%2d)", i+1)), it.Label, Dim(it.Detail), mark)
	}
	fmt.Fprintf(os.Stdout, "\n%s ", Dim("Enter numbers or IDs comma-separated (blank for ready defaults, 'q' to cancel):"))
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSpace(line)
	if line == "q" || line == "quit" {
		return nil, fmt.Errorf("cancelled")
	}
	if line == "" {
		var defaults []string
		for _, it := range items {
			if it.Recommended {
				defaults = append(defaults, it.ID)
			}
		}
		if len(defaults) == 0 && len(items) > 0 {
			defaults = append(defaults, items[0].ID)
		}
		return defaults, nil
	}
	byID := map[string]string{}
	for _, it := range items {
		byID[strings.ToLower(it.ID)] = it.ID
	}
	seen := map[string]bool{}
	var chosen []string
	for _, tok := range strings.Split(line, ",") {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		if idx, err := strconv.Atoi(tok); err == nil && idx >= 1 && idx <= len(items) {
			id := items[idx-1].ID
			if !seen[id] {
				seen[id] = true
				chosen = append(chosen, id)
			}
			continue
		}
		if id, ok := byID[strings.ToLower(tok)]; ok {
			if !seen[id] {
				seen[id] = true
				chosen = append(chosen, id)
			}
		}
	}
	if len(chosen) == 0 {
		return nil, fmt.Errorf("no valid items selected")
	}
	return chosen, nil
}
