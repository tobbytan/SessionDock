//go:build windows

package launcher

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"sessiondock/internal/codex"
	"sessiondock/internal/pathnorm"
)

// OpenTerminal opens a new Windows Terminal tab running PowerShell with the plan.
func (l *Launcher) OpenTerminal(p Plan) error {
	wt, err := exec.LookPath("wt.exe")
	if err != nil {
		cand := filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WindowsApps", "wt.exe")
		if _, serr := os.Stat(cand); serr == nil {
			wt = cand
		} else {
			return fmt.Errorf("未找到 Windows Terminal (wt.exe)")
		}
	}
	title := strings.TrimSpace(p.Title)
	if title == "" {
		title = "SessionDock"
	}
	var args []string
	if p.IsWSL() {
		if p.WSLDistro == "" || p.LinuxDir == "" {
			return fmt.Errorf("缺少 WSL 会话信息")
		}
		// No ';' here: wt.exe would treat it as its own command separator.
		args = []string{
			"-w", "0", "new-tab",
			"--title", title,
			"wsl.exe", "-d", p.WSLDistro, "--cd", p.LinuxDir, "--",
			"bash", "-lc", p.WSLBashScript(true),
		}
	} else {
		// Pass the script via -EncodedCommand: wt.exe treats ';' in its own
		// command line as a subcommand separator, which breaks a plain -Command.
		args = []string{
			"-w", "0", "new-tab",
			"--title", title,
			"powershell.exe", "-NoLogo", "-NoExit", "-EncodedCommand", p.EncodedPowerShell(),
		}
	}
	cmd := exec.Command(wt, args...)
	return cmd.Start()
}

// OpenInVSCode opens the project folder in VS Code. WSL paths are opened via
// the Remote-WSL extension so the WSL toolchain is available.
func (l *Launcher) OpenInVSCode(info pathnorm.Info) error {
	var args []string
	if info.Kind == pathnorm.KindWSL && info.Distro != "" && info.LinuxPath != "" {
		args = []string{"/c", "code", "--remote", "wsl+" + info.Distro, info.LinuxPath}
	} else {
		if info.WinPath == "" {
			return fmt.Errorf("项目路径为空")
		}
		args = []string{"/c", "code", info.WinPath}
	}
	cmd := exec.Command("cmd.exe", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("打开 VS Code 失败: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// OpenCodexDesktop opens the Codex Desktop app at the given workspace path.
func (l *Launcher) OpenCodexDesktop(codexExe, dir string) error {
	if codexExe == "" {
		return fmt.Errorf("未找到 Codex CLI")
	}
	cmd := exec.Command(codexExe, "app", dir)
	detach(cmd)
	return cmd.Start()
}

// OpenDeepLink opens a registered URI scheme (e.g. codex://threads/<id>).
func (l *Launcher) OpenDeepLink(url string) error {
	cmd := exec.Command("cmd.exe", "/c", "start", "", url)
	detach(cmd)
	return cmd.Start()
}

func detach(cmd *exec.Cmd) {
	// CREATE_NO_WINDOW hides the console window of console-subsystem children.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// RunCodexDelete permanently deletes a Codex thread via the official CLI.
// `--force` skips the interactive confirmation (the UI confirms first).
func (l *Launcher) RunCodexDelete(home, exe, sessionID string) (string, error) {
	if exe == "" {
		return "", fmt.Errorf("未找到 Codex CLI")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "delete", sessionID, "--force")
	cmd.Env = append(os.Environ(), "CODEX_HOME="+home)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// validShellID accepts only UUID-like ids so they can be embedded in a script.
func validShellID(id string) bool {
	if id == "" || len(id) > 80 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func runWSLBash(distro, script string, timeout time.Duration) (string, error) {
	if distro == "" {
		return "", fmt.Errorf("缺少 WSL 发行版")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "wsl.exe", "-d", distro, "--", "bash", "-lc", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// RunWSLCodexDelete deletes a Codex session inside WSL via the official CLI.
func (l *Launcher) RunWSLCodexDelete(distro, sessionID string) (string, error) {
	if !validShellID(sessionID) {
		return "", fmt.Errorf("无效的会话 ID")
	}
	return runWSLBash(distro, "codex delete '"+sessionID+"' --force", 60*time.Second)
}

// RunWSLClaudeDelete removes a Claude Code session's files inside WSL.
func (l *Launcher) RunWSLClaudeDelete(distro, sessionID string) (string, error) {
	if !validShellID(sessionID) {
		return "", fmt.Errorf("无效的会话 ID")
	}
	script := `d="${CLAUDE_CONFIG_DIR:-$HOME/.claude}"; ` +
		`for f in "$d"/projects/*/` + sessionID + `.jsonl; do [ -e "$f" ] && rm -f "$f"; done; ` +
		`for d2 in "$d"/projects/*/` + sessionID + `; do [ -d "$d2" ] && rm -rf "$d2"; done; ` +
		`rm -rf "$d/file-history/` + sessionID + `" "$d/session-env/` + sessionID + `"`
	return runWSLBash(distro, script, 60*time.Second)
}

var (
	desktopExeOnce sync.Once
	desktopExePath string
	pkgDirRe       = regexp.MustCompile(`OpenAI\.Codex_[A-Za-z0-9._-]+?__[A-Za-z0-9]+`)
)

// FindCodexExe locates a Codex CLI executable:
//  1. the user override path (if valid)
//  2. codex on PATH
//  3. the CLI bundled with the Codex Desktop MSIX package
//
// Listing C:\Program Files\WindowsApps is denied even to the owning user, so
// the Desktop package is located either from the package path mentioned in
// ~/.codex/config.toml (notify hook) or via Get-AppxPackage.
func FindCodexExe(override string) (string, string) {
	override = strings.TrimSpace(strings.Trim(override, `"`))
	if override != "" {
		if st, err := os.Stat(override); err == nil && !st.IsDir() {
			return override, "override"
		}
		if p, err := exec.LookPath(override); err == nil {
			return p, "override"
		}
	}
	if p, err := exec.LookPath("codex"); err == nil {
		return p, "path"
	}
	desktopExeOnce.Do(func() {
		desktopExePath = detectDesktopCodex()
	})
	if desktopExePath != "" {
		return desktopExePath, "desktop"
	}
	return "", ""
}

func windowsAppsRoots() []string {
	var roots []string
	pf := os.Getenv("ProgramFiles")
	if pw := os.Getenv("ProgramW6432"); pw != "" && pw != pf {
		roots = append(roots, filepath.Join(pw, "WindowsApps"))
	}
	if pf == "" {
		pf = `C:\Program Files`
	}
	roots = append(roots, filepath.Join(pf, "WindowsApps"))
	return roots
}

func detectDesktopCodex() string {
	// 1. Extract the installed package directory from config.toml if present.
	if data, err := os.ReadFile(filepath.Join(codex.HomeDir(), "config.toml")); err == nil {
		seen := map[string]bool{}
		best := ""
		var bestVer []int
		for _, pkg := range pkgDirRe.FindAllString(string(data), -1) {
			if seen[pkg] {
				continue
			}
			seen[pkg] = true
			for _, root := range windowsAppsRoots() {
				cand := filepath.Join(root, pkg, "app", "resources", "codex.exe")
				if st, serr := os.Stat(cand); serr == nil && !st.IsDir() {
					ver := parsePkgVersion(pkg)
					if best == "" || compareVer(ver, bestVer) > 0 {
						best, bestVer = cand, ver
					}
				}
			}
		}
		if best != "" {
			return best
		}
	}

	// 2. Ask the AppX package manager for the install location.
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"(Get-AppxPackage -Name OpenAI.Codex | Sort-Object Version -Descending | Select-Object -First 1).InstallLocation")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	loc := strings.TrimSpace(strings.TrimPrefix(string(out), "\ufeff"))
	if loc == "" {
		return ""
	}
	cand := filepath.Join(loc, "app", "resources", "codex.exe")
	if st, serr := os.Stat(cand); serr == nil && !st.IsDir() {
		return cand
	}
	return ""
}

// parsePkgVersion extracts [26,1212,5370,0] from
// "OpenAI.Codex_26.1212.5370.0_x64__2p2nqsd0c76g0".
func parsePkgVersion(dirName string) []int {
	rest := strings.TrimPrefix(dirName, "OpenAI.Codex_")
	if i := strings.Index(rest, "_"); i >= 0 {
		rest = rest[:i]
	}
	var out []int
	for _, part := range strings.Split(rest, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			n = 0
		}
		out = append(out, n)
	}
	return out
}

func compareVer(a, b []int) int {
	n := len(a)
	if len(b) > n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		av, bv := 0, 0
		if i < len(a) {
			av = a[i]
		}
		if i < len(b) {
			bv = b[i]
		}
		if av != bv {
			if av > bv {
				return 1
			}
			return -1
		}
	}
	return 0
}
