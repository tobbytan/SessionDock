package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// RelocateStats reports how many Claude Code session files were relocated.
type RelocateStats struct {
	Sessions int
	Warnings []string
}

// Relocate moves Claude Code sessions stored under oldBase (or a subdirectory
// of it) to the project directory encoded from newBase, rewriting the top-level
// "cwd" field in every affected .jsonl and the "project" field in
// ~/.claude/history.jsonl. Per-project data such as memory/ and tool-results/
// moves with the project directory. oldBase/newBase may be Windows paths or
// POSIX paths (branch selected by oldBase starting with "/").
func Relocate(home, backupDir, oldBase, newBase string) (RelocateStats, error) {
	var stats RelocateStats
	projectsDir := filepath.Join(home, "projects")
	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return stats, nil
		}
		return stats, err
	}
	posix := strings.HasPrefix(strings.TrimSpace(oldBase), "/")
	backupStamp := time.Now().Format("20060102-150405")

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		oldDir := filepath.Join(projectsDir, e.Name())
		names := listJSONL(oldDir)
		if len(names) == 0 {
			continue
		}
		oldCwd := ""
		for _, name := range names {
			if c := readFirstCwd(filepath.Join(oldDir, name)); c != "" {
				oldCwd = c
				break
			}
		}
		if oldCwd == "" {
			continue
		}
		newCwd, ok := rewriteClaudeCwd(oldCwd, oldBase, newBase, posix)
		if !ok {
			continue
		}
		newDir := filepath.Join(projectsDir, encodeProjectDir(newCwd))
		sameDir := oldDir == newDir || (runtime.GOOS == "windows" && strings.EqualFold(oldDir, newDir))
		if !sameDir {
			if _, serr := os.Stat(newDir); os.IsNotExist(serr) {
				if err := os.Rename(oldDir, newDir); err != nil {
					stats.Warnings = append(stats.Warnings, fmt.Sprintf("移动 %s 失败: %v", filepath.Base(oldDir), err))
					continue
				}
			} else if serr == nil {
				if err := mergeDir(oldDir, newDir); err != nil {
					stats.Warnings = append(stats.Warnings, fmt.Sprintf("合并 %s 失败: %v", filepath.Base(oldDir), err))
					continue
				}
			} else {
				stats.Warnings = append(stats.Warnings, fmt.Sprintf("检查目标目录失败: %v", serr))
				continue
			}
		}

		for _, name := range listJSONL(newDir) {
			p := filepath.Join(newDir, name)
			if backupDir != "" {
				_ = backupFile(p, filepath.Join(backupDir, "claude-"+backupStamp, filepath.Base(newDir), name))
			}
			if _, rerr := rewriteCwdJSONL(p, oldBase, newBase, posix); rerr != nil {
				stats.Warnings = append(stats.Warnings, fmt.Sprintf("会话 %s 的 cwd 未更新（可能被占用，请关闭后重试）: %v", name, rerr))
				continue
			}
			stats.Sessions++
		}
	}

	rewriteHistoryFile(filepath.Join(home, "history.jsonl"), oldBase, newBase, posix)
	return stats, nil
}

func listJSONL(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".jsonl") {
			out = append(out, e.Name())
		}
	}
	return out
}

func readFirstCwd(filePath string) string {
	f, err := os.Open(filePath)
	if err != nil {
		return ""
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 256*1024)
	for {
		line, rerr := r.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"cwd"`)) {
			var o struct {
				Cwd string `json:"cwd"`
			}
			if json.Unmarshal(bytes.TrimSpace(line), &o) == nil && o.Cwd != "" {
				return o.Cwd
			}
		}
		if rerr != nil {
			return ""
		}
	}
}

func rewriteClaudeCwd(cwd, oldBase, newBase string, posix bool) (string, bool) {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return "", false
	}
	if posix {
		if !strings.HasPrefix(cwd, "/") || strings.HasPrefix(cwd, "//") {
			return "", false
		}
		c := path.Clean(cwd)
		o := path.Clean(oldBase)
		n := path.Clean(newBase)
		if c == o {
			return n, true
		}
		prefix := o
		if prefix != "/" {
			prefix += "/"
		}
		if strings.HasPrefix(c, prefix) {
			rest := c[len(prefix):]
			if n == "/" {
				return "/" + rest, true
			}
			return n + "/" + rest, true
		}
		return "", false
	}
	// Windows paths (case-insensitive, backslash boundary).
	c := strings.TrimRight(strings.ReplaceAll(cwd, "/", `\`), `\`)
	o := strings.TrimRight(strings.ReplaceAll(oldBase, "/", `\`), `\`)
	n := strings.TrimRight(strings.ReplaceAll(newBase, "/", `\`), `\`)
	if strings.EqualFold(c, o) {
		return n, true
	}
	if len(c) > len(o) && strings.EqualFold(c[:len(o)], o) && c[len(o)] == '\\' {
		return n + c[len(o):], true
	}
	return "", false
}

func encodeProjectDir(p string) string {
	var b strings.Builder
	for _, r := range p {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	if b.Len() == 0 {
		return "-"
	}
	return b.String()
}

func mergeDir(src, dst string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		s := filepath.Join(src, e.Name())
		d := filepath.Join(dst, e.Name())
		if e.IsDir() {
			if st, serr := os.Stat(d); serr == nil && st.IsDir() {
				if err := mergeDir(s, d); err != nil {
					return err
				}
				_ = os.Remove(s)
				continue
			}
			if err := os.Rename(s, d); err != nil {
				return err
			}
			continue
		}
		if _, serr := os.Stat(d); serr == nil {
			// Destination already has a file with the same name; keep it.
			continue
		}
		if err := os.Rename(s, d); err != nil {
			return err
		}
	}
	if rem, _ := os.ReadDir(src); len(rem) == 0 {
		_ = os.Remove(src)
	}
	return nil
}

func rewriteCwdJSONL(filePath, oldBase, newBase string, posix bool) (bool, error) {
	in, err := os.Open(filePath)
	if err != nil {
		return false, err
	}
	st, _ := in.Stat()
	tmp, err := os.CreateTemp(filepath.Dir(filePath), ".sm-claude-*")
	if err != nil {
		_ = in.Close()
		return false, err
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
	changed := false
	for {
		line, rerr := r.ReadBytes('\n')
		if len(line) > 0 {
			out := line
			if bytes.Contains(line, []byte(`"cwd"`)) {
				if nl, ok := transformClaudeLine(line, oldBase, newBase, posix); ok {
					out = nl
					changed = true
				}
			}
			if _, werr := w.Write(out); werr != nil {
				_ = in.Close()
				return false, werr
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				break
			}
			_ = in.Close()
			return false, rerr
		}
	}
	if err := w.Flush(); err != nil {
		_ = in.Close()
		return false, err
	}
	if err := tmp.Close(); err != nil {
		_ = in.Close()
		return false, err
	}
	_ = in.Close()
	if !changed {
		_ = os.Remove(tmpName)
		cleanup = false
		return false, nil
	}
	if st != nil {
		_ = os.Chmod(tmpName, st.Mode().Perm())
	}
	if err := os.Rename(tmpName, filePath); err != nil {
		return false, err
	}
	cleanup = false
	return true, nil
}

func transformClaudeLine(line []byte, oldBase, newBase string, posix bool) ([]byte, bool) {
	trim := strings.TrimSpace(string(line))
	if !strings.HasPrefix(trim, "{") {
		return line, false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trim), &obj); err != nil {
		return line, false
	}
	rawCwd, ok := obj["cwd"]
	if !ok {
		return line, false
	}
	var cwd string
	if err := json.Unmarshal(rawCwd, &cwd); err != nil {
		return line, false
	}
	newCwd, ok := rewriteClaudeCwd(cwd, oldBase, newBase, posix)
	if !ok {
		return line, false
	}
	b, _ := json.Marshal(newCwd)
	obj["cwd"] = b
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

func rewriteHistoryFile(filePath, oldBase, newBase string, posix bool) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return
	}
	lines := strings.Split(string(data), "\n")
	changed := false
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if !strings.HasPrefix(trim, "{") || !strings.Contains(trim, `"project"`) {
			continue
		}
		var obj map[string]json.RawMessage
		if json.Unmarshal([]byte(trim), &obj) != nil {
			continue
		}
		raw, ok := obj["project"]
		if !ok {
			continue
		}
		var project string
		if json.Unmarshal(raw, &project) != nil {
			continue
		}
		np, ok := rewriteClaudeCwd(project, oldBase, newBase, posix)
		if !ok {
			continue
		}
		nb, _ := json.Marshal(np)
		obj["project"] = nb
		if out, err := json.Marshal(obj); err == nil {
			lines[i] = string(out)
			changed = true
		}
	}
	if !changed {
		return
	}
	tmp := filePath + ".sm-tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(lines, "\n")), 0o600); err == nil {
		_ = os.Rename(tmp, filePath)
	}
}

func backupFile(src, dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
