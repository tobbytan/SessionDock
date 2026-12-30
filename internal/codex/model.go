package codex

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ModelSettings is the target provider/model configuration to write into a
// thread. Provider decides the API base URL (via config.toml).
type ModelSettings struct {
	Provider        string
	Model           string
	ReasoningEffort string
}

// UpdateThreadModel rewrites a thread's saved provider/model in state_*.sqlite
// (threads.model_provider, threads.model, threads.reasoning_effort) and, when
// the thread still has a rollout .jsonl file, updates session_meta's
// model_provider and turn_context model entries as well. A consistent backup of
// the state DB is written to backupDir first (best effort).
func UpdateThreadModel(home, backupDir, threadID string, ms ModelSettings) error {
	ms.Provider = strings.TrimSpace(ms.Provider)
	ms.Model = strings.TrimSpace(ms.Model)
	ms.ReasoningEffort = strings.TrimSpace(ms.ReasoningEffort)
	if ms.Provider == "" {
		return fmt.Errorf("目标 provider 为空")
	}
	dbPath := StateDBPath(home)
	if dbPath == "" {
		return fmt.Errorf("未找到 Codex 状态数据库（state_*.sqlite）")
	}
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		abs = dbPath
	}
	dsn := "file:" + filepath.ToSlash(abs) + "?_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return err
	}

	if backupDir != "" {
		if mkErr := os.MkdirAll(backupDir, 0o755); mkErr == nil {
			bak := filepath.Join(backupDir, fmt.Sprintf("codex-model-%s-%s.sqlite", filepath.Base(dbPath), time.Now().Format("20060102-150405-000")))
			q := "VACUUM INTO '" + strings.ReplaceAll(filepath.ToSlash(bak), "'", "''") + "'"
			_, _ = db.Exec(q)
		}
	}

	var rolloutPath string
	if err := db.QueryRow("SELECT COALESCE(rollout_path,'') FROM threads WHERE id=?", threadID).Scan(&rolloutPath); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("会话不存在")
		}
		return err
	}

	if _, err := db.Exec(
		`UPDATE threads SET model_provider = ?, model = NULLIF(?, ''), reasoning_effort = CASE WHEN ? <> '' THEN ? ELSE reasoning_effort END WHERE id = ?`,
		ms.Provider, ms.Model, ms.ReasoningEffort, ms.ReasoningEffort, threadID,
	); err != nil {
		return err
	}

	if rolloutPath != "" && strings.HasSuffix(strings.ToLower(rolloutPath), ".jsonl") {
		if _, err := os.Stat(rolloutPath); err == nil {
			if err := updateRolloutFile(rolloutPath, ms); err != nil {
				return fmt.Errorf("会话数据库已更新，但 rollout 文件更新失败: %w", err)
			}
		}
	}
	return nil
}

func updateRolloutFile(path string, ms ModelSettings) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".sm-rollout-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	r := bufio.NewReaderSize(in, 1<<20)
	w := bufio.NewWriterSize(tmp, 1<<20)
	anyChanged := false
	for {
		line, rerr := r.ReadBytes('\n')
		if len(line) > 0 {
			out := line
			if bytes.Contains(line, []byte(`"session_meta"`)) || bytes.Contains(line, []byte(`"turn_context"`)) {
				if nl, changed := transformRolloutLine(line, ms); changed {
					out = nl
					anyChanged = true
				}
			}
			if _, werr := w.Write(out); werr != nil {
				return werr
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				break
			}
			return rerr
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Close the source before replacing it (required on Windows).
	_ = in.Close()
	if !anyChanged {
		_ = os.Remove(tmpName)
		cleanup = false
		return nil
	}
	_ = os.Chmod(tmpName, st.Mode().Perm())
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func transformRolloutLine(line []byte, ms ModelSettings) ([]byte, bool) {
	trim := strings.TrimSpace(string(line))
	if !strings.HasPrefix(trim, "{") {
		return line, false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trim), &obj); err != nil {
		return line, false
	}
	var typ string
	_ = json.Unmarshal(obj["type"], &typ)
	if typ != "session_meta" && typ != "turn_context" {
		return line, false
	}
	var p map[string]json.RawMessage
	if err := json.Unmarshal(obj["payload"], &p); err != nil {
		return line, false
	}
	changed := false
	if typ == "session_meta" {
		if ms.Provider != "" {
			p["model_provider"] = rawJSON(ms.Provider)
			changed = true
		}
	} else {
		if ms.Model != "" {
			p["model"] = rawJSON(ms.Model)
			changed = true
		}
		if ms.ReasoningEffort != "" {
			if _, ok := p["reasoning_effort"]; ok {
				p["reasoning_effort"] = rawJSON(ms.ReasoningEffort)
				changed = true
			}
		}
		if rawCM, ok := p["collaboration_mode"]; ok {
			var cm map[string]json.RawMessage
			if json.Unmarshal(rawCM, &cm) == nil {
				if rawS, ok := cm["settings"]; ok {
					var settings map[string]json.RawMessage
					if json.Unmarshal(rawS, &settings) == nil {
						if ms.Model != "" {
							settings["model"] = rawJSON(ms.Model)
							changed = true
						}
						if ms.ReasoningEffort != "" {
							if _, ok := settings["reasoning_effort"]; ok {
								settings["reasoning_effort"] = rawJSON(ms.ReasoningEffort)
								changed = true
							}
						}
						cm["settings"] = rawJSON(settings)
						p["collaboration_mode"] = rawJSON(cm)
					}
				}
			}
		}
	}
	if !changed {
		return line, false
	}
	obj["payload"] = rawJSON(p)
	out, err := json.Marshal(obj)
	if err != nil {
		return line, false
	}
	if strings.HasSuffix(string(line), "\r\n") {
		out = append(out, '\r', '\n')
	} else if strings.HasSuffix(string(line), "\n") {
		out = append(out, '\n')
	}
	return out, true
}

func rawJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
