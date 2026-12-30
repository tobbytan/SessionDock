//go:build linux

package main

import (
	"os"
	"strings"
	"syscall"
)

func isWSL() bool {
	if os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != "" {
		return true
	}
	if b, err := os.ReadFile("/proc/version"); err == nil {
		s := strings.ToLower(string(b))
		return strings.Contains(s, "microsoft") || strings.Contains(s, "wsl")
	}
	return false
}

// applyPlatformEnv ensures WebKitGTK gets safe defaults under WSLg.
//
// Two common WSLg failure modes are handled:
//   - WebKit's DMA-BUF / accelerated compositing path aborting with
//     "Could not create surfaceless EGL display: EGL_NOT_INITIALIZED".
//   - ~/.bashrc exporting GALLIUM_DRIVER=d3d12 while the user cannot open
//     /dev/dri/card0 (not in the video/render group), which makes Mesa abort
//     the same way. On WSL we switch GALLIUM_DRIVER to llvmpipe (software).
//
// Setting variables with os.Setenv after start does not reliably reach
// dlopened C libraries (purego build), so when anything needs changing we
// re-exec ourselves with the updated environment.
func applyPlatformEnv() {
	env := os.Environ()
	changed := false

	get := func(key string) (string, bool) {
		for _, e := range env {
			if k, v, ok := strings.Cut(e, "="); ok && k == key {
				return v, true
			}
		}
		return "", false
	}
	set := func(key, val string) {
		want := key + "=" + val
		for i, e := range env {
			if k, _, ok := strings.Cut(e, "="); ok && k == key {
				if env[i] != want {
					env[i] = want
					changed = true
				}
				return
			}
		}
		env = append(env, want)
		changed = true
	}

	defaults := []string{
		"WEBKIT_DISABLE_DMABUF_RENDERER=1",
		"LIBGL_ALWAYS_SOFTWARE=1",
		"WEBKIT_DISABLE_COMPOSITING_MODE=1",
	}
	for _, kv := range defaults {
		key, val, _ := strings.Cut(kv, "=")
		if _, ok := get(key); !ok {
			set(key, val)
		}
	}
	if isWSL() {
		if v, ok := get("GALLIUM_DRIVER"); !ok || v == "" || strings.EqualFold(v, "d3d12") || strings.EqualFold(v, "zink") {
			set("GALLIUM_DRIVER", "llvmpipe")
		}
	}

	if !changed {
		return
	}
	if exe, err := os.Executable(); err == nil {
		if err := syscall.Exec(exe, os.Args, env); err == nil {
			return // unreachable on success
		}
	}
	// Fallback (best effort) if re-exec failed.
	for _, kv := range env {
		key, val, _ := strings.Cut(kv, "=")
		_ = os.Setenv(key, val)
	}
}
