//go:build !windows

package launcher

import (
	"fmt"

	"sessiondock/internal/pathnorm"
)

func (l *Launcher) OpenTerminal(p Plan) error {
	return fmt.Errorf("当前平台尚未实现终端启动")
}

func (l *Launcher) OpenInVSCode(info pathnorm.Info) error {
	return fmt.Errorf("当前平台尚未实现 VS Code 启动")
}

func (l *Launcher) OpenCodexDesktop(codexExe, dir string) error {
	return fmt.Errorf("当前平台尚未实现 Codex Desktop 启动")
}

func (l *Launcher) OpenDeepLink(url string) error {
	return fmt.Errorf("当前平台尚未实现深链启动")
}

func FindCodexExe(override string) (string, string) {
	if override != "" {
		return override, "override"
	}
	return "", ""
}

func (l *Launcher) RunCodexDelete(home, exe, sessionID string) (string, error) {
	return "", fmt.Errorf("当前平台尚未实现 Codex 会话删除")
}

func (l *Launcher) RunWSLCodexDelete(distro, sessionID string) (string, error) {
	return "", fmt.Errorf("当前平台尚未实现 WSL 会话删除")
}

func (l *Launcher) RunWSLClaudeDelete(distro, sessionID string) (string, error) {
	return "", fmt.Errorf("当前平台尚未实现 WSL 会话删除")
}
