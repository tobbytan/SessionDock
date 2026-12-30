package app

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"sessiondock/internal/model"
)

// TestLiveScan exercises the scanners against the real local session stores.
// Run with SM_LIVE=1 go test ./internal/app -run TestLiveScan -v
func TestLiveScan(t *testing.T) {
	if os.Getenv("SM_LIVE") == "" {
		t.Skip("set SM_LIVE=1 to scan real local data")
	}
	svc := NewService()
	ov, err := svc.GetOverview()
	if err != nil {
		t.Fatal(err)
	}
	tools, _ := json.MarshalIndent(ov.Tools, "", "  ")
	t.Logf("tools: %s", tools)
	t.Logf("projects=%d warnings=%v", len(ov.Projects), ov.Warnings)

	total, visible, sub, archived, wsl, unknownCwd := 0, 0, 0, 0, 0, 0
	for _, p := range ov.Projects {
		pTotal, pVis, pSub, pArch := len(p.Sessions), 0, 0, 0
		for _, s := range p.Sessions {
			if s.IsSubagent {
				pSub++
			} else if s.Archived {
				pArch++
			} else {
				pVis++
			}
			if s.PathKind == "wsl" {
				wsl++
			}
			if s.Cwd == "" {
				unknownCwd++
			}
		}
		total += pTotal
		visible += pVis
		sub += pSub
		archived += pArch
		t.Logf("%-62s kind=%-7s total=%3d visible=%3d sub=%2d arch=%d", p.Path, p.Kind, pTotal, pVis, pSub, pArch)
	}
	t.Logf("TOTAL sessions=%d visible=%d subagent=%d archived=%d wsl-path=%d empty-cwd=%d", total, visible, sub, archived, wsl, unknownCwd)

	// Most recent visible sessions by last conversation event time.
	var recent []model.Session
	for _, p := range ov.Projects {
		for _, s := range p.Sessions {
			if !s.IsSubagent && !s.Archived {
				recent = append(recent, s)
			}
		}
	}
	sort.Slice(recent, func(i, j int) bool { return recent[i].UpdatedAt > recent[j].UpdatedAt })
	for i := 0; i < len(recent) && i < 8; i++ {
		s := recent[i]
		t.Logf("recent[%d] %s %-6s %s %q", i, time.UnixMilli(s.UpdatedAt).Format("01-02 15:04"), s.Tool, s.ID[:8], truncStr(s.Title, 24))
	}

	// Show a few visible WSL-path sessions and their resume commands.
	shown := 0
	for _, p := range ov.Projects {
		if p.Kind != "wsl" {
			continue
		}
		for _, s := range p.Sessions {
			if s.IsSubagent || s.Archived {
				continue
			}
			cmd, cerr := svc.CopyCommand(s.ID)
			if cerr != nil {
				t.Logf("WSL session %s resume err: %v", s.ID[:8], cerr)
			} else {
				t.Logf("WSL session %s provider=%s model=%s cmd=%s", s.ID[:8], s.Provider, s.Model, cmd)
			}
			shown++
			if shown >= 4 {
				break
			}
		}
		if shown >= 4 {
			break
		}
	}

	// Show provider-override plans for a few codex sessions with differing providers.
	seenProv := map[string]int{}
	for _, p := range ov.Projects {
		for _, s := range p.Sessions {
			if s.Tool != model.ToolCodex || s.IsSubagent {
				continue
			}
			key := s.Provider
			if seenProv[key] >= 1 {
				continue
			}
			seenProv[key]++
			cmd, cerr := svc.CopyCommand(s.ID)
			if cerr != nil {
				t.Logf("codex provider=%q resume err: %v", key, cerr)
			} else {
				t.Logf("codex provider=%q title=%q cmd=%s", key, s.Title, cmd)
			}
		}
	}
	// Claude samples
	claudeShown := 0
	for _, p := range ov.Projects {
		for _, s := range p.Sessions {
			if s.Tool != model.ToolClaude {
				continue
			}
			cmd, cerr := svc.CopyCommand(s.ID)
			if cerr != nil {
				t.Logf("claude session %s err: %v title=%q", s.ID[:8], cerr, s.Title)
			} else {
				t.Logf("claude session %s title=%q model=%q summary=%q cmd=%s", s.ID[:8], s.Title, s.Model, truncStr(s.Summary, 40), cmd)
			}
			claudeShown++
			if claudeShown >= 3 {
				break
			}
		}
		if claudeShown >= 3 {
			break
		}
	}
	if !strings.Contains(strings.Join(ov.Warnings, ","), "Codex") && len(ov.Warnings) > 0 {
		t.Logf("warnings: %v", ov.Warnings)
	}
}

func truncStr(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// TestLiveDeleteIsolated exercises DeleteSession against an isolated CODEX_HOME
// copy (never the real one). Set SM_TEST_CODEX_HOME and SM_TEST_DELETE_ID.
func TestLiveDeleteIsolated(t *testing.T) {
	home := os.Getenv("SM_TEST_CODEX_HOME")
	id := os.Getenv("SM_TEST_DELETE_ID")
	if home == "" || id == "" {
		t.Skip("set SM_TEST_CODEX_HOME and SM_TEST_DELETE_ID")
	}
	t.Setenv("CODEX_HOME", home)
	svc := NewService()
	ov, err := svc.GetOverview()
	if err != nil {
		t.Fatal(err)
	}
	before := 0
	for _, p := range ov.Projects {
		for _, s := range p.Sessions {
			if s.ID == id {
				before++
			}
		}
	}
	if before == 0 {
		t.Fatalf("seed session %s not found in isolated home", id)
	}
	ov, err = svc.DeleteSession(id)
	if err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	for _, p := range ov.Projects {
		for _, s := range p.Sessions {
			if s.ID == id {
				t.Fatalf("session %s still present after delete", id)
			}
		}
	}
	t.Log("deleted and rescanned ok")
}

// TestLiveRelocateIsolated exercises RelocateProject against an isolated
// CODEX_HOME copy. Set SM_TEST_CODEX_HOME, SM_TEST_RELOCATE_OLD, SM_TEST_RELOCATE_NEW.
func TestLiveRelocateIsolated(t *testing.T) {
	home := os.Getenv("SM_TEST_CODEX_HOME")
	oldPath := os.Getenv("SM_TEST_RELOCATE_OLD")
	newPath := os.Getenv("SM_TEST_RELOCATE_NEW")
	if home == "" || oldPath == "" || newPath == "" {
		t.Skip("set SM_TEST_CODEX_HOME, SM_TEST_RELOCATE_OLD, SM_TEST_RELOCATE_NEW")
	}
	t.Setenv("CODEX_HOME", home)
	svc := NewService()
	ov, err := svc.GetOverview()
	if err != nil {
		t.Fatal(err)
	}
	key := ""
	for _, p := range ov.Projects {
		if strings.EqualFold(p.Path, oldPath) {
			key = p.Key
		}
	}
	if key == "" {
		t.Fatalf("old project %q not found", oldPath)
	}
	res, err := svc.RelocateProject(key, newPath)
	if err != nil {
		t.Fatalf("RelocateProject: %v", err)
	}
	found := false
	for _, p := range res.Overview.Projects {
		if strings.EqualFold(p.Path, newPath) {
			found = true
			if p.PathMissing {
				t.Errorf("relocated project still marked missing")
			}
		}
	}
	if !found {
		t.Errorf("relocated project %q not found after rescan", newPath)
	}
	t.Logf("relocated %d sessions from %s to %s (newKey=%s)", res.Updated, oldPath, newPath, res.NewKey)
}

// TestLiveLaunch actually launches a session via Windows Terminal when
// SM_LAUNCH_ID is set.
func TestLiveLaunch(t *testing.T) {
	id := os.Getenv("SM_LAUNCH_ID")
	if id == "" {
		t.Skip("set SM_LAUNCH_ID=<session-id> to launch a session")
	}
	svc := NewService()
	if _, err := svc.GetOverview(); err != nil {
		t.Fatal(err)
	}
	cmd, err := svc.CopyCommand(id)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("command: %s", cmd)
	if err := svc.Resume(id); err != nil {
		t.Fatal(err)
	}
	t.Log("launched")
}

// TestLiveSyncWSL syncs real WSL sessions and prints summary.
// Run with SM_LIVE_WSL=1 go test ./internal/app -run TestLiveSyncWSL -v
func TestLiveSyncWSL(t *testing.T) {
	if os.Getenv("SM_LIVE_WSL") == "" {
		t.Skip("set SM_LIVE_WSL=1 to sync real WSL sessions")
	}
	svc := NewService()
	st, err := svc.SyncWSL()
	if err != nil {
		t.Fatal(err)
	}
	total, visible := 0, 0
	for _, p := range st.Overview.Projects {
		total += len(p.Sessions)
		vis := 0
		for _, s := range p.Sessions {
			if !s.IsSubagent && !s.Archived {
				vis++
			}
		}
		visible += vis
		if vis > 0 {
			t.Logf("%-52s kind=%-7s distro=%-6s vis=%3d total=%3d", p.Path, p.Kind, p.Distro, vis, len(p.Sessions))
		}
	}
	t.Logf("WSL distro=%s projects=%d sessions=%d visible=%d codex=%v claude=%v provider=%s model=%s warnings=%v",
		st.Distro, len(st.Overview.Projects), total, visible, st.CodexAvailable, st.ClaudeAvailable, st.CodexProvider, st.CodexModel, st.Warnings)

	// Print a sample resume command / copy command for a visible WSL codex session.
	for _, p := range st.Overview.Projects {
		for _, s := range p.Sessions {
			if s.IsSubagent || s.Archived || s.Tool != model.ToolCodex {
				continue
			}
			cmd, cerr := svc.CopyCommand(s.ID)
			if cerr != nil {
				t.Fatalf("CopyCommand(%s): %v", s.ID[:8], cerr)
			}
			t.Logf("sample cmd: %s", cmd)
			return
		}
	}
}
