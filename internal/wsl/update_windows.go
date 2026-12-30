//go:build windows

package wsl

import (
	"context"
	_ "embed"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

//go:embed update_thread_model.py
var updateThreadModelScript string

// UpdateThreadModel rewrites a WSL Codex thread's saved provider/model inside
// WSL (state_*.sqlite threads row + rollout session_meta/turn_context). The
// Python helper writes a backup first into ~/.config/SessionDock/backups.
func UpdateThreadModel(distro, threadID, provider, model, reasoningEffort string) error {
	if distro == "" {
		return fmt.Errorf("缺少 WSL 发行版")
	}
	if strings.TrimSpace(threadID) == "" {
		return fmt.Errorf("无效的会话 ID")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "wsl.exe", "-d", distro, "--", "python3", "-c",
		updateThreadModelScript, threadID, provider, model, reasoningEffort)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%v: %s", err, msg)
		}
		return err
	}
	return nil
}
