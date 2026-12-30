// Package launcher builds and runs the commands that resume sessions or open
// projects in external tools.
package launcher

import (
	"encoding/base64"
	"strings"
	"unicode/utf16"
)

type Plan struct {
	Tool  string
	Dir   string // Windows working directory (may be a \\wsl.localhost UNC path)
	Exe   string
	Args  []string
	Title string

	// WSL mode: run Exe + Args inside WSLDistro at LinuxDir via bash -lc.
	WSLDistro string
	LinuxDir  string
}

func (p Plan) IsWSL() bool { return p.WSLDistro != "" }

// CommandString returns a copy/paste friendly Windows-side command.
func (p Plan) CommandString() string {
	if p.IsWSL() {
		return p.wslDisplayCommand()
	}
	return p.PowerShell()
}

// WSLBashScript returns the command executed by `bash -lc` inside WSL.
// keepOpen appends a fallback interactive shell so errors stay visible.
func (p Plan) WSLBashScript(keepOpen bool) string {
	parts := []string{shellQuote(p.Exe)}
	for _, a := range p.Args {
		parts = append(parts, shellQuote(a))
	}
	s := strings.Join(parts, " ")
	if keepOpen {
		s += " || exec bash"
	}
	return s
}

// wslDisplayCommand builds a PowerShell-pasteable command. The script passed
// to bash -lc avoids single quotes so the whole thing can sit inside a
// PowerShell single-quoted string.
func (p Plan) wslDisplayCommand() string {
	args := make([]string, 0, len(p.Args)+1)
	args = append(args, p.Exe)
	for _, a := range p.Args {
		args = append(args, bashDisplayArg(a))
	}
	script := strings.Join(args, " ")
	return "wsl.exe -d " + psArg(p.WSLDistro) + " --cd " + psQuote(p.LinuxDir) + " -- bash -lc " + psQuote(script)
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func bashDisplayArg(a string) string {
	if a == "" {
		return `""`
	}
	safe := true
	for _, r := range a {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_-./:+=", r)) {
			safe = false
			break
		}
	}
	if safe {
		return a
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range a {
		if r == '"' || r == '\\' || r == '$' || r == '`' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

// PowerShell returns a PowerShell one-liner that changes to Dir and runs Exe.
func (p Plan) PowerShell() string {
	var b strings.Builder
	if p.Dir != "" {
		b.WriteString("Set-Location -LiteralPath ")
		b.WriteString(psQuote(p.Dir))
		b.WriteString("; ")
	}
	b.WriteString("& ")
	b.WriteString(psQuote(p.Exe))
	for _, a := range p.Args {
		b.WriteString(" ")
		b.WriteString(psArg(a))
	}
	return b.String()
}

// EncodedPowerShell returns the script encoded for `powershell.exe
// -EncodedCommand`. This is what gets passed through Windows Terminal, whose
// own command-line parser treats ';' as a command delimiter and would otherwise
// split our script into separate commands.
func (p Plan) EncodedPowerShell() string {
	return encodePowerShell(p.PowerShell())
}

func encodePowerShell(script string) string {
	u := utf16.Encode([]rune(script))
	buf := make([]byte, 0, len(u)*2)
	for _, c := range u {
		buf = append(buf, byte(c), byte(c>>8))
	}
	return base64.StdEncoding.EncodeToString(buf)
}

// DisplayCommand returns the command without the directory change.
func (p Plan) DisplayCommand() string {
	var b strings.Builder
	b.WriteString("& ")
	b.WriteString(psQuote(p.Exe))
	for _, a := range p.Args {
		b.WriteString(" ")
		b.WriteString(psArg(a))
	}
	return b.String()
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// psArg quotes an argument only when needed.
func psArg(s string) string {
	if s == "" {
		return "''"
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_-./:+@\\", r)) {
			return psQuote(s)
		}
	}
	return s
}

// Default returns the platform launcher.
func Default() *Launcher { return &Launcher{} }

type Launcher struct{}
