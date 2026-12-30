package claude

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDelete(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "projects", "d--demo")
	keep := filepath.Join(proj, "keep-session.jsonl")
	victim := filepath.Join(proj, "victim.jsonl")
	if err := os.MkdirAll(filepath.Join(proj, "victim", "tool-results"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "file-history", "victim"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "session-env", "victim"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{keep, victim, filepath.Join(proj, "victim", "tool-results", "x.txt"), filepath.Join(home, "file-history", "victim", "f"), filepath.Join(home, "session-env", "victim", "e")} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := Delete(home, "victim", victim); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	for _, gone := range []string{victim, filepath.Join(proj, "victim"), filepath.Join(home, "file-history", "victim"), filepath.Join(home, "session-env", "victim")} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("expected %s to be removed, stat err=%v", gone, err)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("unrelated session was touched: %v", err)
	}

	// A path outside the projects directory must be rejected.
	outside := filepath.Join(t.TempDir(), "victim.jsonl")
	_ = os.WriteFile(outside, []byte("x"), 0o600)
	if err := Delete(home, "victim", outside); err == nil {
		t.Errorf("expected Delete to reject path outside projects dir")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("outside file should not have been deleted: %v", err)
	}
}
