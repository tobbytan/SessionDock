package codex

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

var historyRe = regexp.MustCompile(`^thread_history_(\d+)\.sqlite$`)

// HistoryDBPath returns the highest-versioned thread_history_<N>.sqlite in home.
func HistoryDBPath(home string) string {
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
		m := historyRe.FindStringSubmatch(e.Name())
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

// LastEventTimes returns thread_id -> timestamp (ms) of the last real
// conversation event (message / turn item / turn) stored in thread_history_*.sqlite.
// It is used for sorting instead of threads.updated_at, which Codex bumps on
// metadata changes and app startup even for long-dormant conversations.
func LastEventTimes(home string) map[string]int64 {
	out := map[string]int64{}
	dbPath := HistoryDBPath(home)
	if dbPath == "" {
		return out
	}
	db, cleanup, err := openReadOnly(dbPath, "")
	if err != nil {
		return out
	}
	defer cleanup()

	if ok, err := tableColumns(db, "thread_items"); err == nil && ok != nil {
		exprs := make([]string, 0, 3)
		for _, c := range []string{"created_at_ms", "started_at_ms", "completed_at_ms"} {
			if ok[c] {
				exprs = append(exprs, "COALESCE(MAX("+c+"),0)")
			}
		}
		if len(exprs) > 0 {
			q := "SELECT thread_id, " + joinComma(exprs) + " FROM thread_items GROUP BY thread_id"
			if rows, qerr := db.Query(q); qerr == nil {
				for rows.Next() {
					var id string
					vals := make([]int64, len(exprs))
					dest := make([]any, 0, len(exprs)+1)
					dest = append(dest, &id)
					for i := range vals {
						dest = append(dest, &vals[i])
					}
					if serr := rows.Scan(dest...); serr == nil {
						for _, v := range vals {
							mergeMax(out, id, normalizeMS(v))
						}
					}
				}
				_ = rows.Close()
			}
		}
	}

	if ok, err := tableColumns(db, "thread_turns"); err == nil && ok != nil {
		exprs := make([]string, 0, 2)
		for _, c := range []string{"started_at", "completed_at"} {
			if ok[c] {
				exprs = append(exprs, "COALESCE(MAX("+c+"),0)")
			}
		}
		if len(exprs) > 0 {
			q := "SELECT thread_id, " + joinComma(exprs) + " FROM thread_turns GROUP BY thread_id"
			if rows, qerr := db.Query(q); qerr == nil {
				for rows.Next() {
					var id string
					vals := make([]int64, len(exprs))
					dest := make([]any, 0, len(exprs)+1)
					dest = append(dest, &id)
					for i := range vals {
						dest = append(dest, &vals[i])
					}
					if serr := rows.Scan(dest...); serr == nil {
						for _, v := range vals {
							mergeMax(out, id, normalizeMS(v))
						}
					}
				}
				_ = rows.Close()
			}
		}
	}
	return out
}

func mergeMax(m map[string]int64, id string, ts int64) {
	if ts > m[id] {
		m[id] = ts
	}
}

func joinComma(parts []string) string {
	s := ""
	for i, p := range parts {
		if i > 0 {
			s += ", "
		}
		s += p
	}
	return s
}
