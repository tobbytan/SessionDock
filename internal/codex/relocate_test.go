package codex

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func createRelocateFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	dbPath := filepath.Join(home, "state_9.sqlite")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stmts := []string{
		`CREATE TABLE threads (id TEXT PRIMARY KEY, cwd TEXT NOT NULL)`,
		`CREATE TABLE project_roots (project_id TEXT NOT NULL, position INTEGER NOT NULL, path TEXT NOT NULL, PRIMARY KEY(project_id, position))`,
		`INSERT INTO threads VALUES ('a', '\\?\C:\Users\tobby\Desktop\ns-link')`,
		`INSERT INTO threads VALUES ('b', '\\?\C:\Users\tobby\Desktop\ns-link\ns-flash')`,
		`INSERT INTO threads VALUES ('c', 'C:\Users\tobby\Desktop\ns-link')`,
		`INSERT INTO threads VALUES ('d', '\\?\C:\Users\tobby\Desktop\ns-link-other')`,
		`INSERT INTO threads VALUES ('e', '\\?\D:\Projects\other')`,
		`INSERT INTO project_roots VALUES ('p1', 0, 'C:\Users\tobby\Desktop\ns-link')`,
		`INSERT INTO project_roots VALUES ('p2', 0, 'C:\Users\tobby\Desktop\ns-link\ns-flash')`,
		`INSERT INTO project_roots VALUES ('p3', 0, 'C:\Users\tobby\Desktop\unrelated')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("fixture %q: %v", s, err)
		}
	}
	return home
}

func TestRelocate(t *testing.T) {
	home := createRelocateFixture(t)
	backupDir := filepath.Join(t.TempDir(), "backups")
	n, err := Relocate(home, backupDir, `C:\Users\tobby\Desktop\ns-link`, `D:\Projects\ns-link`)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("updated = %d, want 3", n)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(home, "state_9.sqlite")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	want := map[string]string{
		"a": `\\?\D:\Projects\ns-link`,
		"b": `\\?\D:\Projects\ns-link\ns-flash`,
		"c": `D:\Projects\ns-link`,
		"d": `\\?\C:\Users\tobby\Desktop\ns-link-other`,
		"e": `\\?\D:\Projects\other`,
	}
	for id, w := range want {
		var got string
		if err := db.QueryRow("SELECT cwd FROM threads WHERE id=?", id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != w {
			t.Errorf("thread %s cwd = %q, want %q", id, got, w)
		}
	}
	var p1, p2, p3 string
	_ = db.QueryRow("SELECT path FROM project_roots WHERE project_id='p1'").Scan(&p1)
	_ = db.QueryRow("SELECT path FROM project_roots WHERE project_id='p2'").Scan(&p2)
	_ = db.QueryRow("SELECT path FROM project_roots WHERE project_id='p3'").Scan(&p3)
	if p1 != `D:\Projects\ns-link` || p2 != `D:\Projects\ns-link\ns-flash` || p3 != `C:\Users\tobby\Desktop\unrelated` {
		t.Errorf("project_roots = %q, %q, %q", p1, p2, p3)
	}
	// backup should have been written
	entries, _ := os.ReadDir(backupDir)
	if len(entries) == 0 {
		t.Errorf("expected a backup file in %s", backupDir)
	}
}

func TestRelocatePOSIX(t *testing.T) {
	home := t.TempDir()
	dbPath := filepath.Join(home, "state_9.sqlite")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`CREATE TABLE threads (id TEXT PRIMARY KEY, cwd TEXT NOT NULL)`,
		`CREATE TABLE project_roots (project_id TEXT NOT NULL, position INTEGER NOT NULL, path TEXT NOT NULL, PRIMARY KEY(project_id, position))`,
		`INSERT INTO threads VALUES ('a', '/mnt/c/users/tobby/desktop/ns-link')`,
		`INSERT INTO threads VALUES ('b', '/mnt/c/users/tobby/desktop/ns-link/ns-flash')`,
		`INSERT INTO threads VALUES ('c', '/mnt/c/users/tobby/desktop/ns-link-other')`,
		`INSERT INTO threads VALUES ('d', '/home/tobby/projects/sub2api')`,
		`INSERT INTO project_roots VALUES ('p1', 0, '/mnt/c/users/tobby/desktop/ns-link')`,
		`INSERT INTO project_roots VALUES ('p2', 0, '/mnt/c/users/tobby/desktop/ns-link/ns-flash')`,
		`INSERT INTO project_roots VALUES ('p3', 0, '/mnt/c/users/tobby/desktop/unrelated')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			db.Close()
			t.Fatalf("fixture %q: %v", s, err)
		}
	}
	db.Close()

	n, err := Relocate(home, "", "/mnt/c/users/tobby/desktop/ns-link", "/mnt/d/Projects/ns-link")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("updated = %d, want 2", n)
	}
	db, err = sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	want := map[string]string{
		"a": "/mnt/d/Projects/ns-link",
		"b": "/mnt/d/Projects/ns-link/ns-flash",
		"c": "/mnt/c/users/tobby/desktop/ns-link-other",
		"d": "/home/tobby/projects/sub2api",
	}
	for id, w := range want {
		var got string
		if err := db.QueryRow("SELECT cwd FROM threads WHERE id=?", id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != w {
			t.Errorf("thread %s cwd = %q, want %q", id, got, w)
		}
	}
	var p1, p2, p3 string
	_ = db.QueryRow("SELECT path FROM project_roots WHERE project_id='p1'").Scan(&p1)
	_ = db.QueryRow("SELECT path FROM project_roots WHERE project_id='p2'").Scan(&p2)
	_ = db.QueryRow("SELECT path FROM project_roots WHERE project_id='p3'").Scan(&p3)
	if p1 != "/mnt/d/Projects/ns-link" || p2 != "/mnt/d/Projects/ns-link/ns-flash" || p3 != "/mnt/c/users/tobby/desktop/unrelated" {
		t.Errorf("project_roots = %q, %q, %q", p1, p2, p3)
	}
}
