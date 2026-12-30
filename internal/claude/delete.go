package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Delete removes a Claude Code session's backing files:
//   - projects/<encoded>/<sessionId>.jsonl
//   - projects/<encoded>/<sessionId>/ (per-session artifacts, e.g. tool-results)
//   - file-history/<sessionId> and session-env/<sessionId> (if present)
//
// sourcePath must be the jsonl file reported by Scan (validated to live under
// home/projects so a bad value can never delete arbitrary files).
func Delete(home, sessionID, sourcePath string) error {
	if sessionID == "" || strings.ContainsAny(sessionID, `/\`) || sessionID == "." || sessionID == ".." {
		return fmt.Errorf("无效的会话 ID")
	}
	projectsDir, err := filepath.Abs(filepath.Join(home, "projects"))
	if err != nil {
		return err
	}
	if sourcePath == "" {
		// Fallback: locate the jsonl by session id under projects/*/.
		matches, _ := filepath.Glob(filepath.Join(projectsDir, "*", sessionID+".jsonl"))
		if len(matches) == 0 {
			return fmt.Errorf("未找到会话文件")
		}
		sourcePath = matches[0]
	}
	absFile, err := filepath.Abs(sourcePath)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(projectsDir, absFile)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("会话文件不在 Claude 项目目录内")
	}
	if filepath.Base(absFile) != sessionID+".jsonl" {
		return fmt.Errorf("会话文件与 ID 不匹配")
	}

	if err := os.Remove(absFile); err != nil && !os.IsNotExist(err) {
		return err
	}
	// Per-session artifact directory next to the jsonl (same stem).
	artifactDir := strings.TrimSuffix(absFile, ".jsonl")
	if rel2, rerr := filepath.Rel(projectsDir, artifactDir); rerr == nil && rel2 != ".." && !strings.HasPrefix(rel2, ".."+string(filepath.Separator)) {
		_ = os.RemoveAll(artifactDir)
	}
	for _, sub := range []string{"file-history", "session-env"} {
		_ = os.RemoveAll(filepath.Join(home, sub, sessionID))
	}
	return nil
}
