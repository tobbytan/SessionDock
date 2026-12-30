// Package pathnorm normalizes project paths coming from Codex and Claude Code
// session stores so that sessions can be grouped by the project they belong to.
package pathnorm

import (
	"path"
	"regexp"
	"strings"
)

type Kind string

const (
	KindWindows Kind = "windows"
	KindWSL     Kind = "wsl"
	// KindLinux is a POSIX path on a Linux host (no WSL involved).
	KindLinux Kind = "linux"
)

type Info struct {
	Raw       string `json:"raw"`
	Kind      Kind   `json:"kind"`
	Key       string `json:"key"`
	Display   string `json:"display"`
	WinPath   string `json:"winPath"`
	LinuxPath string `json:"linuxPath,omitempty"`
	Distro    string `json:"distro,omitempty"`
	IsUNC     bool   `json:"isUnc"`
}

var driveRe = regexp.MustCompile(`^[A-Za-z]:`)

// Normalize parses a raw cwd value. defaultDistro is used for Linux paths that
// do not carry a distro name themselves (e.g. a plain "/home/user/proj" coming
// from a WSL data source in phase 2).
func Normalize(raw, defaultDistro string) Info {
	orig := raw
	s := strings.TrimSpace(raw)
	if s == "" {
		return Info{Raw: orig, Kind: KindWindows, Key: "raw:", Display: "", WinPath: ""}
	}

	// Strip the Win32 extended-length prefix. \\?\UNC\server\share -> \\server\share
	if strings.HasPrefix(s, `\\?\UNC\`) {
		s = `\\` + s[len(`\\?\UNC\`):]
	} else if strings.HasPrefix(s, `\\?\`) {
		s = s[len(`\\?\`):]
	}

	// WSL UNC paths: \\wsl.localhost\<distro>\<linux path> or \\wsl$\<distro>\<linux path>
	lower := strings.ToLower(s)
	for _, prefix := range []string{`\\wsl.localhost\`, `\\wsl$\`} {
		if strings.HasPrefix(lower, prefix) {
			rest := s[len(prefix):]
			parts := strings.SplitN(rest, `\`, 2)
			distro := parts[0]
			linuxRest := ""
			if len(parts) == 2 {
				linuxRest = parts[1]
			}
			linuxPath := cleanLinux("/" + strings.ReplaceAll(linuxRest, `\`, "/"))
			winPath := `\\wsl.localhost\` + distro + winSuffix(linuxPath)
			return Info{
				Raw:       orig,
				Kind:      KindWSL,
				Key:       wslKey(distro, linuxPath),
				Display:   linuxPath,
				WinPath:   winPath,
				LinuxPath: linuxPath,
				Distro:    distro,
				IsUNC:     true,
			}
		}
	}

	// POSIX paths (normally only present when a WSL data source is enabled).
	if strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") {
		if rest, ok := strings.CutPrefix(s, "/mnt/"); ok && len(rest) >= 1 && isAlpha(rest[0]) && (len(rest) == 1 || rest[1] == '/') {
			drive := strings.ToUpper(rest[:1])
			tail := ""
			if len(rest) > 1 {
				tail = strings.TrimPrefix(rest[1:], "/")
			}
			winPath := cleanWindows(drive + `:\` + strings.ReplaceAll(tail, "/", `\`))
			lin := cleanLinux(s)
			return Info{
				Raw:       orig,
				Kind:      KindWindows,
				Key:       "win:" + strings.ToLower(winPath),
				Display:   winPath,
				WinPath:   winPath,
				LinuxPath: lin,
				Distro:    defaultDistro,
			}
		}
		lin := cleanLinux(s)
		if defaultDistro == "" {
			// Plain POSIX path without a distro: a native Linux local session.
			return Info{
				Raw:       orig,
				Kind:      KindLinux,
				Key:       "linux:" + lin,
				Display:   lin,
				LinuxPath: lin,
			}
		}
		return Info{
			Raw:       orig,
			Kind:      KindWSL,
			Key:       wslKey(defaultDistro, lin),
			Display:   lin,
			WinPath:   `\\wsl.localhost\` + defaultDistro + winSuffix(lin),
			LinuxPath: lin,
			Distro:    defaultDistro,
			IsUNC:     true,
		}
	}

	// Other UNC paths (\\server\share\...)
	if strings.HasPrefix(s, `\\`) {
		winPath := cleanUNC(s)
		return Info{
			Raw:     orig,
			Kind:    KindWindows,
			Key:     "win:" + strings.ToLower(winPath),
			Display: winPath,
			WinPath: winPath,
			IsUNC:   true,
		}
	}

	// Windows drive path (C:\... or C:/...)
	if driveRe.MatchString(s) {
		winPath := cleanWindows(s)
		return Info{
			Raw:     orig,
			Kind:    KindWindows,
			Key:     "win:" + strings.ToLower(winPath),
			Display: winPath,
			WinPath: winPath,
		}
	}

	// Unknown / relative path: keep as-is.
	clean := strings.TrimSpace(strings.ReplaceAll(s, "/", `\`))
	return Info{
		Raw:     orig,
		Kind:    KindWindows,
		Key:     "raw:" + strings.ToLower(clean),
		Display: clean,
		WinPath: clean,
	}
}

// NormalizePOSIX treats a POSIX absolute path as a WSL-native path, even when
// it lives under /mnt/<drive>/... (WSL sessions on Windows-mounted drives stay
// in the WSL list with their Linux path, so VS Code opens them via Remote-WSL).
func NormalizePOSIX(raw, distro string) Info {
	orig := raw
	lin := cleanLinux(strings.TrimSpace(raw))
	if distro == "" {
		return Info{
			Raw:       orig,
			Kind:      KindLinux,
			Key:       "linux:" + lin,
			Display:   lin,
			LinuxPath: lin,
		}
	}
	winPath := `\\wsl.localhost\` + distro + winSuffix(lin)
	return Info{
		Raw:       orig,
		Kind:      KindWSL,
		Key:       wslKey(distro, lin),
		Display:   lin,
		WinPath:   winPath,
		LinuxPath: lin,
		Distro:    distro,
		IsUNC:     true,
	}
}

func wslKey(distro, linuxPath string) string {
	return "wsl:" + strings.ToLower(distro) + ":" + linuxPath
}

func cleanLinux(p string) string {
	c := path.Clean(p)
	if c == "." {
		return "/"
	}
	if !strings.HasPrefix(c, "/") {
		c = "/" + c
	}
	return c
}

// winSuffix converts a cleaned Linux absolute path into the suffix appended to
// \\wsl.localhost\<distro>, using Windows separators.
func winSuffix(linuxPath string) string {
	if linuxPath == "/" {
		return `\`
	}
	return strings.ReplaceAll(linuxPath, "/", `\`)
}

func cleanWindows(p string) string {
	p = strings.ReplaceAll(p, "/", `\`)
	// Collapse duplicate separators while preserving the drive prefix.
	if len(p) >= 2 && p[1] == ':' {
		p = strings.ToUpper(p[:1]) + p[1:]
		rest := p[2:]
		for strings.Contains(rest, `\\`) {
			rest = strings.Replace(rest, `\\`, `\`, 1)
		}
		p = p[:2] + rest
	} else {
		for strings.Contains(p, `\\`) {
			p = strings.Replace(p, `\\`, `\`, 1)
		}
	}
	q := path.Clean(strings.ReplaceAll(p, `\`, "/"))
	// path.Clean turns "C:/" into "C:"
	if len(q) == 2 && q[1] == ':' {
		q += "/"
	}
	return strings.ReplaceAll(q, "/", `\`)
}

func cleanUNC(p string) string {
	rest := strings.TrimPrefix(p, `\\`)
	parts := strings.Split(strings.ReplaceAll(rest, "/", `\`), `\`)
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		out = append(out, part)
	}
	if len(out) == 0 {
		return `\\`
	}
	return `\\` + strings.Join(out, `\`)
}

func isAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
