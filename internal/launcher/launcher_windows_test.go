//go:build windows

package launcher

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Verifies that a Plan containing a directory change, a ';' and an executable
// path with spaces round-trips through powershell.exe -EncodedCommand.
func TestEncodedPowerShellRoundTrip(t *testing.T) {
	exe, _ := FindCodexExe("")
	if exe == "" {
		t.Skip("no codex executable found")
	}
	plan := Plan{
		Dir:  `D:\Projects\SessionDock`,
		Exe:  exe,
		Args: []string{"--version"},
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", plan.EncodedPowerShell())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("powershell failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "codex-cli") {
		t.Fatalf("unexpected output: %s", out)
	}
	t.Logf("encoded script output: %s", strings.TrimSpace(string(out)))
	if !strings.Contains(plan.PowerShell(), ";") {
		t.Fatalf("expected human-readable command to contain ';': %s", plan.PowerShell())
	}
	if strings.Contains(plan.EncodedPowerShell(), ";") {
		t.Fatalf("encoded command must not contain ';'")
	}
}

// TestOpenWSLTerminal opens a harmless touch command inside WSL via Windows
// Terminal and verifies it ran. Run with SM_LIVE_WSL=1.
func TestOpenWSLTerminal(t *testing.T) {
	if os.Getenv("SM_LIVE_WSL") == "" {
		t.Skip("set SM_LIVE_WSL=1")
	}
	const marker = "/home/tobby/sm_wt_wsl_ok"
	_ = exec.Command("wsl.exe", "-d", "Ubuntu", "--", "bash", "-lc", "rm -f "+marker).Run()
	plan := Plan{Tool: "codex", WSLDistro: "Ubuntu", LinuxDir: "/home/tobby", Exe: "touch", Args: []string{marker}, Title: "WSLTEST"}
	if err := Default().OpenTerminal(plan); err != nil {
		t.Fatalf("OpenTerminal: %v", err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if err := exec.Command("wsl.exe", "-d", "Ubuntu", "--", "test", "-f", marker).Run(); err == nil {
			t.Log("WSL terminal command executed ok")
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("marker %s was not created", marker)
}

// TestWSLDeleteInvocation checks the WSL delete command path reaches the CLI
// using a non-existent id (must fail cleanly without deleting anything).
func TestWSLDeleteInvocation(t *testing.T) {
	if os.Getenv("SM_LIVE_WSL") == "" {
		t.Skip("set SM_LIVE_WSL=1")
	}
	out, err := Default().RunWSLCodexDelete("Ubuntu", "00000000-0000-0000-0000-000000000000")
	if err == nil {
		t.Fatalf("expected error for nonexistent id, got output %q", out)
	}
	t.Logf("expected failure: err=%v out=%q", err, out)
}
