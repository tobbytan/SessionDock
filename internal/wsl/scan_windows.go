//go:build windows

package wsl

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"sessiondock/internal/claude"
	"sessiondock/internal/codex"
)

func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd
}

func decodeWSLList(b []byte) string {
	hasNul := false
	for _, c := range b {
		if c == 0 {
			hasNul = true
			break
		}
	}
	if !hasNul {
		return string(b)
	}
	if len(b)%2 == 1 {
		b = b[:len(b)-1]
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, binary.LittleEndian.Uint16(b[i:i+2]))
	}
	return string(utf16.Decode(u))
}

// parseFirstDistro extracts the first usable distribution name from
// `wsl.exe -l -q` output, ignoring utility distros and the human-readable
// messages printed by the wsl.exe stub when WSL (or any distro) is missing.
func parseFirstDistro(b []byte) string {
	s := decodeWSLList(b)
	for _, line := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' || r == 0 }) {
		line = strings.TrimSpace(strings.TrimPrefix(line, "\uFEFF"))
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "docker-desktop") {
			continue
		}
		// Distribution names are single tokens; sentences like
		// "Windows Subsystem for Linux has no installed distributions." contain
		// spaces/punctuation and must not be mistaken for a distro name.
		if len([]rune(line)) > 48 || strings.ContainsAny(line, " \t\u3002\uFF1A:\uFF0C,;") {
			continue
		}
		return line
	}
	return ""
}

// DetectDistro returns the first non-utility WSL distribution name, or "" when
// WSL is not installed / has no distributions.
func DetectDistro() string {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "wsl.exe", "-l", "-q")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return parseFirstDistro(out)
}

// Available reports whether WSL is usable on this machine.
func Available() bool { return DetectDistro() != "" }

var wslStateRe = regexp.MustCompile(`^state_(\d+)\.sqlite$`)

func uncPath(distro, linuxPath string) string {
	lp := strings.TrimPrefix(filepath.ToSlash(linuxPath), "/")
	return `\\wsl.localhost\` + distro + `\` + strings.ReplaceAll(lp, "/", `\`)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, cerr := io.Copy(out, in)
	clErr := out.Close()
	if cerr != nil {
		return cerr
	}
	return clErr
}

// Scan reads Codex and Claude Code session metadata from the WSL distribution.
// The Codex state database (plus its WAL files) is snapshotted to a temp dir
// over \\wsl.localhost and opened there; thread_history (can be >1 GB) is not
// copied, so WSL sessions sort by recency_at stored in threads.
func Scan() (Result, error) {
	res := Result{Warnings: []string{}}
	distro := DetectDistro()
	if distro == "" {
		return res, fmt.Errorf("未检测到可用的 WSL 发行版")
	}
	res.Distro = distro

	probeScript := `printf '%s\n' "$HOME" "${CODEX_HOME:-$HOME/.codex}" "${CLAUDE_CONFIG_DIR:-$HOME/.claude}"; if command -v codex >/dev/null 2>&1; then echo codex=1; else echo codex=0; fi; if command -v claude >/dev/null 2>&1; then echo claude=1; else echo claude=0; fi`
	out, err := hiddenCmd("wsl.exe", "-d", distro, "--", "bash", "-lc", probeScript).CombinedOutput()
	if err != nil {
		return res, fmt.Errorf("无法访问 WSL 发行版 %s: %v (%s)", distro, err, strings.TrimSpace(string(out)))
	}
	var home, codexHome, claudeHome string
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "codex="):
			res.CodexAvailable = strings.HasSuffix(line, "=1")
		case strings.HasPrefix(line, "claude="):
			res.ClaudeAvailable = strings.HasSuffix(line, "=1")
		case line == "":
			continue
		case home == "":
			home = line
		case codexHome == "":
			codexHome = line
		case claudeHome == "":
			claudeHome = line
		}
	}
	if home == "" || !strings.HasPrefix(home, "/") {
		return res, fmt.Errorf("无法获取 WSL 用户目录")
	}

	// ---- Codex ----
	if codexHome == "" {
		codexHome = home + "/.codex"
	}
	codexUNC := uncPath(distro, codexHome)
	tmp, terr := os.MkdirTemp("", "sessiondock-wsl-codex-*")
	if terr != nil {
		res.Warnings = append(res.Warnings, "创建临时目录失败: "+terr.Error())
	} else {
		defer os.RemoveAll(tmp)
		entries, rerr := os.ReadDir(codexUNC)
		if rerr != nil {
			res.Warnings = append(res.Warnings, "读取 WSL Codex 目录失败: "+rerr.Error())
		} else {
			bestName, bestN := "", -1
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				m := wslStateRe.FindStringSubmatch(e.Name())
				if m == nil {
					continue
				}
				n, _ := strconv.Atoi(m[1])
				if n > bestN {
					bestN = n
					bestName = e.Name()
				}
			}
			if bestName == "" {
				res.Warnings = append(res.Warnings, "WSL 中未找到 Codex 状态数据库")
			} else {
				// Retry once in case Codex is actively writing while we copy.
				var copyErr error
				for attempt := 0; attempt < 2; attempt++ {
					if copyErr = copyFile(filepath.Join(codexUNC, bestName), filepath.Join(tmp, bestName)); copyErr == nil {
						break
					}
				}
				if copyErr != nil {
					res.Warnings = append(res.Warnings, "复制 WSL Codex 状态数据库失败: "+copyErr.Error())
				} else {
					for _, suffix := range []string{"-wal", "-shm"} {
						_ = copyFile(filepath.Join(codexUNC, bestName+suffix), filepath.Join(tmp, bestName+suffix))
					}
					_ = copyFile(filepath.Join(codexUNC, "config.toml"), filepath.Join(tmp, "config.toml"))
					cfg := codex.LoadConfig(tmp)
					res.CodexProvider, res.CodexModel = cfg.Provider, cfg.Model
					res.CodexBaseURL, res.CodexReasoningEffort = cfg.ProviderBaseURL, cfg.ReasoningEffort
					if sessions, serr := codex.Scan(tmp); serr != nil {
						res.Warnings = append(res.Warnings, "读取 WSL Codex 会话失败: "+serr.Error())
					} else {
						for i := range sessions {
							// Keep only WSL-native sessions. Codex mirrors Windows
							// threads (cwd like C:\... / D:\...) into the WSL state
							// DB; those belong to the local list, not the WSL tab.
							raw := strings.TrimSpace(sessions[i].CwdRaw)
							if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.Contains(raw, `:\`) {
								continue
							}
							sessions[i].DataSource = "wsl"
							res.Sessions = append(res.Sessions, sessions[i])
						}
					}
				}
			}
		}
	}

	// ---- Claude Code ----
	if claudeHome == "" {
		claudeHome = home + "/.claude"
	}
	claudeUNC := uncPath(distro, claudeHome)
	if sessions, cerr := claude.Scan(claudeUNC); cerr != nil {
		res.Warnings = append(res.Warnings, "读取 WSL Claude 会话失败: "+cerr.Error())
	} else {
		for i := range sessions {
			raw := strings.TrimSpace(sessions[i].CwdRaw)
			if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.Contains(raw, `:\`) {
				continue
			}
			sessions[i].DataSource = "wsl"
			sessions[i].SourcePath = ""
			res.Sessions = append(res.Sessions, sessions[i])
		}
	}

	return res, nil
}
