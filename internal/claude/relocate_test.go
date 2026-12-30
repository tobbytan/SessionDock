package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSession(t *testing.T, home, dirName, sessionID, cwd string) string {
	t.Helper()
	dir := filepath.Join(home, "projects", dirName)
	if err := os.MkdirAll(filepath.Join(dir, sessionID, "tool-results"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "memory"), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`{"type":"summary","summary":"s"}`,
		`{"type":"user","cwd":"` + strings.ReplaceAll(cwd, `\`, `\\`) + `","sessionId":"` + sessionID + `","message":{"content":[{"type":"text","text":"hello"}]}}`,
	}
	if err := os.WriteFile(filepath.Join(dir, sessionID+".jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, sessionID, "tool-results", "r.txt"), []byte("result"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "memory", "MEMORY.md"), []byte("memory"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRelocateWindowsPaths(t *testing.T) {
	home := t.TempDir()
	oldMain := writeSession(t, home, "d--Projects-OldProject", "sess-main", `d:\Projects\OldProject`)
	oldSub := writeSession(t, home, "d--Projects-OldProject-sub", "sess-sub", `d:\Projects\OldProject\sub`)
	otherDir := writeSession(t, home, "d--Projects-Other", "sess-other", `D:\Projects\Other`)
	history := `{"display":"quit","project":"d:\\Projects\\OldProject","sessionId":"sess-main"}` + "\n" +
		`{"display":"quit","project":"D:\\Projects\\Other","sessionId":"sess-other"}` + "\n"
	if err := os.WriteFile(filepath.Join(home, "history.jsonl"), []byte(history), 0o600); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(t.TempDir(), "backups")

	stats, err := Relocate(home, backup, `D:\Projects\OldProject`, `D:\Projects\SessionDock`)
	if err != nil {
		t.Fatalf("Relocate: %v", err)
	}
	if stats.Sessions != 2 {
		t.Fatalf("Sessions = %d, want 2 (warnings=%v)", stats.Sessions, stats.Warnings)
	}
	for _, old := range []string{oldMain, oldSub} {
		if _, err := os.Stat(old); !os.IsNotExist(err) {
			t.Errorf("old dir still exists: %s", old)
		}
	}
	newMain := filepath.Join(home, "projects", "D--Projects-SessionDock")
	newSub := filepath.Join(home, "projects", "D--Projects-SessionDock-sub")
	for _, tc := range []struct{ dir, id, wantCwd string }{
		{newMain, "sess-main", `D:\Projects\SessionDock`},
		{newSub, "sess-sub", `D:\Projects\SessionDock\sub`},
	} {
		data, err := os.ReadFile(filepath.Join(tc.dir, tc.id+".jsonl"))
		if err != nil {
			t.Errorf("read moved session: %v", err)
			continue
		}
		if !strings.Contains(string(data), strings.ReplaceAll(tc.wantCwd, `\`, `\\`)) {
			t.Errorf("%s: cwd not rewritten to %s: %s", tc.id, tc.wantCwd, data)
		}
		if _, err := os.Stat(filepath.Join(tc.dir, "memory", "MEMORY.md")); err != nil {
			t.Errorf("memory not moved: %v", err)
		}
		if _, err := os.Stat(filepath.Join(tc.dir, tc.id, "tool-results", "r.txt")); err != nil {
			t.Errorf("tool-results not moved: %v", err)
		}
	}
	// unrelated project untouched
	if _, err := os.Stat(filepath.Join(otherDir, "sess-other.jsonl")); err != nil {
		t.Errorf("unrelated project touched: %v", err)
	}
	// history updated
	hdata, _ := os.ReadFile(filepath.Join(home, "history.jsonl"))
	hs := string(hdata)
	if !strings.Contains(hs, `D:\\Projects\\SessionDock`) || !strings.Contains(hs, `D:\\Projects\\Other`) {
		t.Errorf("history.jsonl not updated correctly: %s", hs)
	}
	entries, _ := os.ReadDir(filepath.Join(backup))
	if len(entries) == 0 {
		t.Errorf("expected backup directory contents")
	}
}

func TestRelocatePOSIXPaths(t *testing.T) {
	home := t.TempDir()
	// Note: dir names on disk are created with filepath.Join (host semantics);
	// the encoded names are just directory names.
	oldDir := writeSession(t, home, "-home-tobby-old", "sess-posix", `/home/tobby/old`)
	stats, err := Relocate(home, "", `/home/tobby/old`, `/mnt/d/new`)
	if err != nil {
		t.Fatalf("Relocate: %v", err)
	}
	if stats.Sessions != 1 {
		t.Fatalf("Sessions = %d, want 1", stats.Sessions)
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Errorf("old dir still exists")
	}
	newDir := filepath.Join(home, "projects", "-mnt-d-new")
	data, err := os.ReadFile(filepath.Join(newDir, "sess-posix.jsonl"))
	if err != nil {
		t.Fatalf("read moved session: %v", err)
	}
	if !strings.Contains(string(data), `"cwd":"/mnt/d/new"`) {
		t.Errorf("cwd not rewritten: %s", data)
	}
	if _, err := os.Stat(filepath.Join(newDir, "memory", "MEMORY.md")); err != nil {
		t.Errorf("memory not moved: %v", err)
	}
}
