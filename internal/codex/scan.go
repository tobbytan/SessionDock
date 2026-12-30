package codex

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"

	"sessiondock/internal/model"
)

var stateRe = regexp.MustCompile(`^state_(\d+)\.sqlite$`)

// StateDBPath returns the highest-versioned state_<N>.sqlite in home.
func StateDBPath(home string) string {
	entries, err := os.ReadDir(home)
	if err != nil {
		return ""
	}
	bestN := -1
	best := ""
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		m := stateRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		if n > bestN {
			bestN = n
			best = filepath.Join(home, e.Name())
		}
	}
	return best
}

// Scan reads all threads from the Codex state database.
func Scan(home string) ([]model.Session, error) {
	dbPath := StateDBPath(home)
	if dbPath == "" {
		return nil, fmt.Errorf("未找到 Codex 状态数据库（%s/state_*.sqlite）", home)
	}
	db, cleanup, err := openReadOnly(dbPath, "threads")
	if err != nil {
		return nil, fmt.Errorf("打开 Codex 状态数据库失败: %w", err)
	}
	defer cleanup()
	sessions, err := queryThreads(db)
	if err != nil {
		return nil, fmt.Errorf("读取 Codex threads 失败: %w", err)
	}
	return sessions, nil
}

// openReadOnly opens the SQLite database read-only. If the live database
// cannot be opened (e.g. WAL recovery needs write access), it falls back to
// copying the db + wal + shm files into a temp directory and opening that.
func openReadOnly(dbPath, verifyTable string) (*sql.DB, func(), error) {
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		abs = dbPath
	}

	ping := func(db *sql.DB) error {
		if err := db.Ping(); err != nil {
			return err
		}
		if verifyTable == "" {
			return nil
		}
		var one int
		err := db.QueryRow("SELECT 1 FROM " + verifyTable + " LIMIT 1").Scan(&one)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		return nil
	}

	dsn := "file:" + filepath.ToSlash(abs) + "?mode=ro&_pragma=busy_timeout(4000)"
	if db, err := sql.Open("sqlite", dsn); err == nil {
		if err := ping(db); err == nil {
			return db, func() { _ = db.Close() }, nil
		}
		_ = db.Close()
	}

	// Snapshot fallback.
	tmp, err := os.MkdirTemp("", "sessiondock-codex-*")
	if err != nil {
		return nil, func() {}, err
	}
	dst := filepath.Join(tmp, "state.sqlite")
	copied := false
	for _, suffix := range []string{"", "-wal", "-shm"} {
		data, rerr := os.ReadFile(abs + suffix)
		if rerr != nil {
			continue
		}
		if werr := os.WriteFile(dst+suffix, data, 0o600); werr == nil && suffix == "" {
			copied = true
		}
	}
	if !copied {
		_ = os.RemoveAll(tmp)
		return nil, func() {}, fmt.Errorf("无法读取数据库文件 %s", dbPath)
	}
	dsn2 := "file:" + filepath.ToSlash(dst) + "?_pragma=busy_timeout(4000)"
	db, err := sql.Open("sqlite", dsn2)
	if err != nil {
		_ = os.RemoveAll(tmp)
		return nil, func() {}, err
	}
	if err := ping(db); err != nil {
		_ = db.Close()
		_ = os.RemoveAll(tmp)
		return nil, func() {}, err
	}
	return db, func() {
		_ = db.Close()
		_ = os.RemoveAll(tmp)
	}, nil
}

func tableColumns(db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var (
			cid     int
			name    string
			ctype   string
			notnull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols[strings.ToLower(name)] = true
	}
	return cols, rows.Err()
}

func queryThreads(db *sql.DB) ([]model.Session, error) {
	cols, err := tableColumns(db, "threads")
	if err != nil {
		return nil, err
	}
	if !cols["id"] || !cols["cwd"] {
		return nil, fmt.Errorf("threads 表缺少 id/cwd 列")
	}

	str := func(name string) string {
		if cols[name] {
			return "COALESCE(" + name + ",'')"
		}
		return "''"
	}
	num := func(name string) string {
		if cols[name] {
			return "COALESCE(" + name + ",0)"
		}
		return "0"
	}
	tsExpr := func(base string) string {
		ms := base + "_ms"
		hasBase := cols[base]
		hasMs := cols[ms]
		switch {
		case hasBase && hasMs:
			return "COALESCE(" + ms + ", COALESCE(" + base + ",0)*1000)"
		case hasMs:
			return "COALESCE(" + ms + ",0)"
		case hasBase:
			return "COALESCE(" + base + ",0)*1000"
		default:
			return "0"
		}
	}

	recencyExpr := "0"
	if cols["recency_at_ms"] && cols["recency_at"] {
		recencyExpr = "COALESCE(recency_at_ms, COALESCE(recency_at,0)*1000)"
	} else if cols["recency_at_ms"] {
		recencyExpr = "COALESCE(recency_at_ms,0)"
	} else if cols["recency_at"] {
		recencyExpr = "COALESCE(recency_at,0)*1000"
	}

	query := fmt.Sprintf(`SELECT CAST(id AS TEXT), %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s FROM threads`,
		str("cwd"),
		str("title"),
		str("name"),
		str("source"),
		str("model_provider"),
		str("model"),
		str("originator"),
		str("cli_version"),
		str("first_user_message"),
		str("preview"),
		str("git_branch"),
		str("thread_source"),
		str("attached_thread_parent_id"),
		tsExpr("updated_at"),
		tsExpr("created_at"),
		num("archived"),
		recencyExpr,
	)

	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Session
	for rows.Next() {
		var (
			id, cwd, title, name, source, provider, modelName, originator string
			cliVersion, firstUser, preview, branch, threadSource, attached string
			updatedMS, createdMS, archivedInt, recencyMS                  int64
		)
		if err := rows.Scan(&id, &cwd, &title, &name, &source, &provider, &modelName, &originator,
			&cliVersion, &firstUser, &preview, &branch, &threadSource, &attached,
			&updatedMS, &createdMS, &archivedInt, &recencyMS); err != nil {
			return nil, err
		}
		// threads.updated_at is bumped by metadata changes/app startup; prefer
		// recency_at when present. The service layer further overrides this with
		// the true last event time from thread_history when available.
		if recencyMS > 0 {
			updatedMS = recencyMS
		} else {
			updatedMS = normalizeMS(updatedMS)
		}

		isSub, subKind := subagentInfo(source, threadSource)
		parent := strings.TrimSpace(attached)
		if parent == "" {
			parent = parentFromSource(source)
		}

		// Codex stores the generated / user-renamed title in `name`; `title` is
		// only a fallback (typically the first user message or "Guardian review").
		displayTitle := strings.TrimSpace(name)
		if displayTitle == "" {
			displayTitle = strings.TrimSpace(title)
		}
		summary := strings.TrimSpace(firstUser)
		if summary == "" {
			summary = strings.TrimSpace(preview)
		}
		summary = truncate(collapse(summary), 240)
		if displayTitle == "" {
			displayTitle = truncate(summary, 60)
		}
		if displayTitle == "" {
			displayTitle = "(未命名会话)"
		}

		out = append(out, model.Session{
			ID:           id,
			Tool:         model.ToolCodex,
			DataSource:   model.DataSourceWindows,
			CwdRaw:       cwd,
			Title:        displayTitle,
			Summary:      summary,
			CreatedAt:    normalizeMS(createdMS),
			UpdatedAt:    updatedMS,
			Archived:     archivedInt != 0,
			IsSubagent:   isSub,
			SubagentKind: subKind,
			ParentID:     parent,
			Provider:     provider,
			Model:        modelName,
			Originator:   originator,
			SourceLabel:  codexSourceLabel(originator, source),
			Branch:       branch,
			CliVersion:   cliVersion,
		})
	}
	return out, rows.Err()
}

func subagentInfo(source, threadSource string) (bool, string) {
	if threadSource == "subagent" || strings.Contains(source, `"subagent"`) {
		switch {
		case strings.Contains(source, "guardian"):
			return true, "guardian"
		case strings.Contains(source, "thread_spawn"):
			return true, "thread_spawn"
		default:
			return true, "subagent"
		}
	}
	return false, ""
}

func parentFromSource(source string) string {
	var v struct {
		Subagent struct {
			ThreadSpawn struct {
				ParentThreadID string `json:"parent_thread_id"`
			} `json:"thread_spawn"`
		} `json:"subagent"`
	}
	if json.Unmarshal([]byte(source), &v) == nil {
		return v.Subagent.ThreadSpawn.ParentThreadID
	}
	return ""
}

func codexSourceLabel(originator, source string) string {
	o := strings.ToLower(originator)
	switch {
	case strings.Contains(o, "desktop"):
		return "Codex Desktop"
	case strings.Contains(o, "vscode"):
		return "VS Code"
	case strings.Contains(strings.ToLower(source), "vscode"):
		return "VS Code"
	default:
		return "Codex"
	}
}

func normalizeMS(ms int64) int64 {
	if ms <= 0 {
		return 0
	}
	if ms < 1_000_000_000_000 {
		return ms * 1000
	}
	return ms
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func collapse(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
