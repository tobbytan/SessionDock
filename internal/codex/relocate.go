package codex

import (
	"database/sql"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Relocate rewrites the working directory of every Codex thread whose cwd is
// oldWin or lives under oldWin, replacing the prefix with newWin. It also
// updates project_roots entries. A consistent backup of the state database is
// written to backupDir (best effort) before any change.
//
// When oldWin is a POSIX absolute path (Linux / WSL local data), POSIX paths
// are rewritten; otherwise local Windows drive paths are handled (not UNC).
func Relocate(home, backupDir, oldWin, newWin string) (int, error) {
	dbPath := StateDBPath(home)
	if dbPath == "" {
		return 0, fmt.Errorf("未找到 Codex 状态数据库（state_*.sqlite）")
	}
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		abs = dbPath
	}
	dsn := "file:" + filepath.ToSlash(abs) + "?_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return 0, err
	}

	if backupDir != "" {
		if mkErr := os.MkdirAll(backupDir, 0o755); mkErr == nil {
			bak := filepath.Join(backupDir, fmt.Sprintf("codex-%s-%s.sqlite", filepath.Base(dbPath), time.Now().Format("20060102-150405")))
			q := "VACUUM INTO '" + strings.ReplaceAll(filepath.ToSlash(bak), "'", "''") + "'"
			_, _ = db.Exec(q)
		}
	}

	oldClean := filepath.Clean(oldWin)
	newClean := filepath.Clean(newWin)
	if strings.HasPrefix(oldWin, "/") {
		// POSIX mode must not use Windows-style filepath.Clean.
		oldClean = path.Clean(oldWin)
		newClean = path.Clean(newWin)
	}

	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	// threads.cwd
	rows, err := tx.Query("SELECT CAST(id AS TEXT), COALESCE(cwd,'') FROM threads")
	if err != nil {
		return 0, err
	}
	type upd struct{ id, cwd string }
	var updates []upd
	for rows.Next() {
		var id, cwd string
		if err := rows.Scan(&id, &cwd); err != nil {
			_ = rows.Close()
			return 0, err
		}
		if nc, ok := RewriteCwd(cwd, oldClean, newClean); ok {
			updates = append(updates, upd{id, nc})
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, err
	}
	_ = rows.Close()

	if len(updates) > 0 {
		stmt, err := tx.Prepare("UPDATE threads SET cwd = ? WHERE id = ?")
		if err != nil {
			return 0, err
		}
		for _, u := range updates {
			if _, err := stmt.Exec(u.cwd, u.id); err != nil {
				_ = stmt.Close()
				return 0, err
			}
		}
		_ = stmt.Close()
	}

	// project_roots.path (plain paths without \\?\ prefix)
	var hasRoots int
	if err := tx.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='project_roots'").Scan(&hasRoots); err == nil && hasRoots > 0 {
		rrows, err := tx.Query("SELECT project_id, position, COALESCE(path,'') FROM project_roots")
		if err == nil {
			type rupd struct {
				projectID string
				position  int
				path      string
			}
			var rups []rupd
			for rrows.Next() {
				var pid, p string
				var pos int
				if err := rrows.Scan(&pid, &pos, &p); err != nil {
					break
				}
				if np, ok := rewritePlainPath(p, oldClean, newClean); ok {
					rups = append(rups, rupd{pid, pos, np})
				}
			}
			_ = rrows.Close()
			if len(rups) > 0 {
				rstmt, err := tx.Prepare("UPDATE project_roots SET path = ? WHERE project_id = ? AND position = ?")
				if err != nil {
					return 0, err
				}
				for _, u := range rups {
					if _, err := rstmt.Exec(u.path, u.projectID, u.position); err != nil {
						_ = rstmt.Close()
						return 0, err
					}
				}
				_ = rstmt.Close()
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(updates), nil
}

// RewriteCwd rewrites a raw Codex cwd value, preserving the \\?\ extended
// prefix style used by the original row. Matching is case-insensitive on
// Windows paths and respects path boundaries.
func RewriteCwd(raw, oldBase, newBase string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	if strings.HasPrefix(oldBase, "/") {
		return rewritePOSIX(trimmed, oldBase, newBase)
	}
	if strings.HasPrefix(trimmed, `\\?\UNC\`) {
		return "", false
	}
	ext := false
	s := trimmed
	if strings.HasPrefix(s, `\\?\`) {
		s = s[len(`\\?\`):]
		ext = true
	}
	if !isDrivePath(s) {
		return "", false
	}
	n, ok := rewritePlainPath(s, oldBase, newBase)
	if !ok {
		return "", false
	}
	if ext {
		n = `\\?\` + n
	}
	return n, true
}

func rewritePlainPath(p, oldBase, newBase string) (string, bool) {
	s := strings.TrimSpace(p)
	if strings.HasPrefix(oldBase, "/") {
		return rewritePOSIX(s, oldBase, newBase)
	}
	if s == "" || !isDrivePath(s) {
		return "", false
	}
	old := strings.TrimRight(oldBase, `\`)
	newBaseClean := strings.TrimRight(newBase, `\`)
	ls := strings.ToLower(s)
	lo := strings.ToLower(old)
	if ls == lo {
		return newBaseClean, true
	}
	prefix := lo
	if !strings.HasSuffix(prefix, `\`) {
		prefix += `\`
	}
	if strings.HasPrefix(ls, prefix) {
		return newBaseClean + `\` + s[len(prefix):], true
	}
	return "", false
}

func isDrivePath(p string) bool {
	return len(p) >= 2 && p[1] == ':' &&
		((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z'))
}

// rewritePOSIX rewrites a POSIX absolute path under oldBase to newBase.
// Matching is case-sensitive (Linux semantics) and respects path boundaries.
func rewritePOSIX(raw, oldBase, newBase string) (string, bool) {
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "", false
	}
	cleanRaw := path.Clean(raw)
	cleanOld := path.Clean(oldBase)
	cleanNew := path.Clean(newBase)
	if cleanRaw == cleanOld {
		return cleanNew, true
	}
	prefix := cleanOld
	if prefix != "/" {
		prefix += "/"
	}
	if !strings.HasPrefix(cleanRaw, prefix) {
		return "", false
	}
	rest := strings.TrimPrefix(cleanRaw, prefix)
	if cleanNew == "/" {
		return "/" + rest, true
	}
	return cleanNew + "/" + rest, true
}
