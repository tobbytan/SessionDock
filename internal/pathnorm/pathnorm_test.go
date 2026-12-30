package pathnorm

import "testing"

func TestNormalize(t *testing.T) {
	cases := []struct {
		name        string
		raw         string
		distro      string
		wantKind    Kind
		wantKey     string
		wantDisplay string
		wantWin     string
		wantLinux   string
		wantDistro  string
	}{
		{
			name:        "windows extended prefix",
			raw:         `\\?\D:\Projects\N32Studio`,
			wantKind:    KindWindows,
			wantKey:     `win:d:\projects\n32studio`,
			wantDisplay: `D:\Projects\N32Studio`,
			wantWin:     `D:\Projects\N32Studio`,
		},
		{
			name:        "windows lowercase drive canonicalized",
			raw:         `d:\projects\pmsm_foc\pmsm_foc`,
			wantKind:    KindWindows,
			wantKey:     `win:d:\projects\pmsm_foc\pmsm_foc`,
			wantDisplay: `D:\projects\pmsm_foc\pmsm_foc`,
			wantWin:     `D:\projects\pmsm_foc\pmsm_foc`,
		},
		{
			name:        "windows trailing slash and forward slashes",
			raw:         `C:/Users/tobby/N32Projects/H49/`,
			wantKind:    KindWindows,
			wantKey:     `win:c:\users\tobby\n32projects\h49`,
			wantDisplay: `C:\Users\tobby\N32Projects\H49`,
			wantWin:     `C:\Users\tobby\N32Projects\H49`,
		},
		{
			name:        "wsl unc extended prefix",
			raw:         `\\?\UNC\wsl.localhost\Ubuntu\home\tobby\research\n32h7xx_linux`,
			wantKind:    KindWSL,
			wantKey:     `wsl:ubuntu:/home/tobby/research/n32h7xx_linux`,
			wantDisplay: `/home/tobby/research/n32h7xx_linux`,
			wantWin:     `\\wsl.localhost\Ubuntu\home\tobby\research\n32h7xx_linux`,
			wantLinux:   `/home/tobby/research/n32h7xx_linux`,
			wantDistro:  "Ubuntu",
		},
		{
			name:        "wsl unc plain",
			raw:         `\\wsl.localhost\Ubuntu\home\tobby\projects\sub2api`,
			wantKind:    KindWSL,
			wantKey:     `wsl:ubuntu:/home/tobby/projects/sub2api`,
			wantDisplay: `/home/tobby/projects/sub2api`,
			wantWin:     `\\wsl.localhost\Ubuntu\home\tobby\projects\sub2api`,
			wantLinux:   `/home/tobby/projects/sub2api`,
			wantDistro:  "Ubuntu",
		},
		{
			name:        "wsl legacy wsl$ share",
			raw:         `\\wsl$\Ubuntu\home\tobby\x`,
			wantKind:    KindWSL,
			wantKey:     `wsl:ubuntu:/home/tobby/x`,
			wantDisplay: `/home/tobby/x`,
			wantWin:     `\\wsl.localhost\Ubuntu\home\tobby\x`,
			wantLinux:   `/home/tobby/x`,
			wantDistro:  "Ubuntu",
		},
		{
			name:        "wsl linux path with default distro",
			raw:         `/home/tobby/research/emul/`,
			distro:      "Ubuntu",
			wantKind:    KindWSL,
			wantKey:     `wsl:ubuntu:/home/tobby/research/emul`,
			wantDisplay: `/home/tobby/research/emul`,
			wantWin:     `\\wsl.localhost\Ubuntu\home\tobby\research\emul`,
			wantLinux:   `/home/tobby/research/emul`,
			wantDistro:  "Ubuntu",
		},
		{
			name:        "wsl /mnt drive maps to windows key",
			raw:         `/mnt/d/projects/n32studio`,
			distro:      "Ubuntu",
			wantKind:    KindWindows,
			wantKey:     `win:d:\projects\n32studio`,
			wantDisplay: `D:\projects\n32studio`,
			wantWin:     `D:\projects\n32studio`,
			wantLinux:   `/mnt/d/projects/n32studio`,
			wantDistro:  "Ubuntu",
		},
		{
			name:        "windows path with wsl in name is still windows",
			raw:         `\\?\C:\Users\tobby\Documents\Codex\2026-10-19\wsl-git`,
			wantKind:    KindWindows,
			wantKey:     `win:c:\users\tobby\documents\codex\2026-10-19\wsl-git`,
			wantDisplay: `C:\Users\tobby\Documents\Codex\2026-10-19\wsl-git`,
			wantWin:     `C:\Users\tobby\Documents\Codex\2026-10-19\wsl-git`,
		},
		{
			name:        "other unc",
			raw:         `\\server\share\proj\`,
			wantKind:    KindWindows,
			wantKey:     `win:\\server\share\proj`,
			wantDisplay: `\\server\share\proj`,
			wantWin:     `\\server\share\proj`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Normalize(tc.raw, tc.distro)
			if got.Kind != tc.wantKind {
				t.Errorf("Kind = %q, want %q", got.Kind, tc.wantKind)
			}
			if got.Key != tc.wantKey {
				t.Errorf("Key = %q, want %q", got.Key, tc.wantKey)
			}
			if got.Display != tc.wantDisplay {
				t.Errorf("Display = %q, want %q", got.Display, tc.wantDisplay)
			}
			if got.WinPath != tc.wantWin {
				t.Errorf("WinPath = %q, want %q", got.WinPath, tc.wantWin)
			}
			if got.LinuxPath != tc.wantLinux {
				t.Errorf("LinuxPath = %q, want %q", got.LinuxPath, tc.wantLinux)
			}
			if got.Distro != tc.wantDistro {
				t.Errorf("Distro = %q, want %q", got.Distro, tc.wantDistro)
			}
		})
	}
}
