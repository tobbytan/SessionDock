// Package claude reads Claude Code session history from ~/.claude/projects.
package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"sessiondock/internal/model"
)

func HomeDir() string {
	if v := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); v != "" {
		return v
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ".claude"
	}
	return filepath.Join(h, ".claude")
}

type liveSession struct {
	SessionID string `json:"sessionId"`
	Cwd       string `json:"cwd"`
	Name      string `json:"name"`
	UpdatedAt int64  `json:"updatedAt"`
	StartedAt int64  `json:"startedAt"`
	Status    string `json:"status"`
}

type rawLine struct {
	Type        string `json:"type"`
	Cwd         string `json:"cwd"`
	SessionID   string `json:"sessionId"`
	Timestamp   string `json:"timestamp"`
	IsSidechain bool   `json:"isSidechain"`
	IsMeta      bool   `json:"isMeta"`
	GitBranch   string `json:"gitBranch"`
	Version     string `json:"version"`
	Entrypoint  string `json:"entrypoint"`
	AiTitle     string `json:"aiTitle"`
	CustomTitle string `json:"customTitle"`
	Message     *struct {
		Content json.RawMessage `json:"content"`
		Model   string          `json:"model"`
	} `json:"message"`
}

// Scan reads all Claude Code sessions under home/projects.
func Scan(home string) ([]model.Session, error) {
	live := readLiveSessions(filepath.Join(home, "sessions"))
	projectsDir := filepath.Join(home, "projects")
	dirs, err := os.ReadDir(projectsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []model.Session
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		dirPath := filepath.Join(projectsDir, d.Name())
		files, err := os.ReadDir(dirPath)
		if err != nil {
			continue
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".jsonl") {
				continue
			}
			if s, ok := parseFile(filepath.Join(dirPath, f.Name()), live); ok {
				out = append(out, s)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt > out[j].UpdatedAt })
	return out, nil
}

func readLiveSessions(dir string) map[string]liveSession {
	result := map[string]liveSession{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return result
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var ls liveSession
		if json.Unmarshal(data, &ls) == nil && ls.SessionID != "" {
			result[ls.SessionID] = ls
		}
	}
	return result
}

func parseFile(filePath string, live map[string]liveSession) (model.Session, bool) {
	f, err := os.Open(filePath)
	if err != nil {
		return model.Session{}, false
	}
	defer f.Close()

	r := bufio.NewReaderSize(f, 256*1024)
	var (
		cwd, sessionID, title, firstText, modelName string
		branch, version, entrypoint                 string
		minT, maxT, lastEventMS                     int64
	)

	for {
		line, rerr := r.ReadBytes('\n')
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 && trimmed[0] == '{' {
			var o rawLine
			if json.Unmarshal(trimmed, &o) == nil {
				if cwd == "" && o.Cwd != "" {
					cwd = o.Cwd
				}
				if sessionID == "" && o.SessionID != "" {
					sessionID = o.SessionID
				}
				if o.GitBranch != "" {
					branch = o.GitBranch
				}
				if o.Version != "" {
					version = o.Version
				}
				if o.Entrypoint != "" {
					entrypoint = o.Entrypoint
				}
				if o.Type == "ai-title" && o.AiTitle != "" {
					title = o.AiTitle
				}
				if o.Type == "custom-title" && o.CustomTitle != "" {
					title = o.CustomTitle
				}
				if o.Timestamp != "" {
					if t, perr := time.Parse(time.RFC3339Nano, o.Timestamp); perr == nil {
						ms := t.UnixMilli()
						if minT == 0 || ms < minT {
							minT = ms
						}
						if ms > maxT {
							maxT = ms
						}
						// Last real conversation event: user/assistant messages
						// (tool results are recorded as user records too).
						if (o.Type == "user" || o.Type == "assistant") && ms > lastEventMS {
							lastEventMS = ms
						}
					}
				}
				if o.Message != nil {
					if o.Message.Model != "" && o.Type == "assistant" {
						modelName = o.Message.Model
					}
					if firstText == "" && o.Type == "user" && !o.IsSidechain && !o.IsMeta {
						if txt := extractUserText(o.Message.Content); txt != "" {
							firstText = txt
						}
					}
				}
			}
		}
		if rerr != nil {
			break
		}
	}

	if cwd == "" {
		return model.Session{}, false
	}

	id := sessionID
	if id == "" {
		id = strings.TrimSuffix(filepath.Base(filePath), ".jsonl")
	}
	if li, ok := live[id]; ok {
		if li.Name != "" {
			title = li.Name
		}
		if li.Cwd != "" && cwd == "" {
			cwd = li.Cwd
		}
		if li.UpdatedAt > maxT {
			maxT = li.UpdatedAt
		}
		if li.StartedAt > 0 && (minT == 0 || li.StartedAt < minT) {
			minT = li.StartedAt
		}
	}

	summary := truncate(collapse(firstText), 240)
	if title == "" {
		title = truncate(collapse(firstText), 60)
	}
	if title == "" {
		title = "(未命名会话)"
	}
	if minT == 0 || maxT == 0 {
		if fi, serr := os.Stat(filePath); serr == nil {
			mod := fi.ModTime().UnixMilli()
			if minT == 0 {
				minT = mod
			}
			if maxT == 0 {
				maxT = mod
			}
		}
	}
	updatedAt := lastEventMS
	if updatedAt == 0 {
		updatedAt = maxT
	}

	return model.Session{
		ID:          id,
		Tool:        model.ToolClaude,
		DataSource:  model.DataSourceWindows,
		CwdRaw:      cwd,
		Title:       title,
		Summary:     summary,
		CreatedAt:   minT,
		UpdatedAt:   updatedAt,
		Model:       modelName,
		Originator:  entrypoint,
		SourceLabel: sourceLabel(entrypoint),
		Branch:      branch,
		CliVersion:  version,
		SourcePath:  filePath,
	}, true
}

func extractUserText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return cleanUserText(s)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		for _, b := range blocks {
			if b.Type == "text" {
				if t := cleanUserText(b.Text); t != "" {
					return t
				}
			}
		}
	}
	return ""
}

func cleanUserText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, prefix := range []string{"<command-", "<local-command", "[Request interrupted", "<system-reminder>", "Caveat:"} {
		if strings.HasPrefix(s, prefix) {
			return ""
		}
	}
	return s
}

func sourceLabel(entrypoint string) string {
	switch strings.ToLower(entrypoint) {
	case "claude-vscode", "vscode":
		return "VS Code"
	case "cli", "":
		return "Claude Code"
	default:
		return entrypoint
	}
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
