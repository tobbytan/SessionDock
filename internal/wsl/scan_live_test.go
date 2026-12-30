//go:build windows

package wsl

import (
	"os"
	"testing"
	"time"
)

func TestLiveScanWSL(t *testing.T) {
	if os.Getenv("SM_LIVE") == "" {
		t.Skip("set SM_LIVE=1 to scan WSL")
	}
	start := time.Now()
	res, err := Scan()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("distro=%s sessions=%d codexAvailable=%v claudeAvailable=%v provider=%s model=%s elapsed=%s warnings=%v",
		res.Distro, len(res.Sessions), res.CodexAvailable, res.ClaudeAvailable, res.CodexProvider, res.CodexModel, time.Since(start), res.Warnings)
	seen := 0
	for _, s := range res.Sessions {
		if s.IsSubagent || s.Archived {
			continue
		}
		t.Logf("  %-6s %-8s cwd=%-46s title=%q", s.Tool, s.ID[:8], s.CwdRaw, trunc(s.Title, 28))
		seen++
		if seen >= 5 {
			break
		}
	}
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
