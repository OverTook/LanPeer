package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// sessionInfo is what Claude Code's own listing shows about a session.
type sessionInfo struct {
	Title   string `json:"title"` // set by /rename, or derived from the folder
	Kind    string `json:"kind,omitempty"`
	Status  string `json:"status,omitempty"`
	Started int64  `json:"started,omitempty"` // Unix milliseconds
}

// info reads the file Claude Code keeps per running session (undocumented, seen in 2.1.358).
// Without it, only the folder name is known.
func (s session) info() sessionInfo {
	var r struct {
		Socket  string `json:"messagingSocketPath"`
		Name    string `json:"name"`
		Kind    string `json:"kind"`
		Status  string `json:"status"`
		Started int64  `json:"startedAt"`
	}
	b, err := os.ReadFile(filepath.Join(s.ConfigDir, "sessions", strconv.Itoa(s.PID)+".json"))
	if err != nil || json.Unmarshal(b, &r) != nil || r.Socket != s.Socket || r.Name == "" {
		return sessionInfo{Title: baseName(s.Cwd)}
	}
	return sessionInfo{r.Name, r.Kind, r.Status, r.Started}
}

// line formats a session like a row of the built-in listing, with the title where that has its ref.
func (i sessionInfo) line(name string) string {
	parts := []string{name + " [" + oneLine(i.Title) + "]"}
	for _, p := range []string{oneLine(i.Kind), oneLine(i.Status)} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if i.Started > 0 {
		parts = append(parts, "started "+ago(time.Since(time.UnixMilli(i.Started)))+" ago")
	}
	return strings.Join(parts, "  ·  ")
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", max(0, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// oneLine keeps a remote value from breaking out of its row.
func oneLine(s string) string {
	r := []rune(strings.Join(strings.Fields(dropControls(s)), " "))
	return string(r[:min(len(r), 80)])
}

func dropControls(s string) string {
	return strings.Map(func(c rune) rune {
		if (c < 0x20 && c != '\n' && c != '\t') || (c >= 0x7f && c < 0xa0) {
			return -1
		}
		return c
	}, s)
}
