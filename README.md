# SessionDock

**English** | [简体中文](README.zh-CN.md)

A desktop app that organizes Codex and Claude Code sessions by project path and lets you resume them in one click — across Windows, WSL, and Linux.

- Stack: Go 1.26+, Wails 3 (v3.1.0), Vue 3 + TypeScript + Vite, pure-Go SQLite (`modernc.org/sqlite`)
- Platforms: Windows (primary), Linux including WSLg (CGO-free `purego` build). macOS is not supported yet.

## Features

### Session discovery
- **Codex**: reads `~/.codex/state_<N>.sqlite` (highest version, schema-adaptive). Titles come from `threads.name` (generated/renamed title) with fallbacks to `threads.title` and the first user message. Sort order uses the last real conversation event from `thread_history_*.sqlite` (`thread_items` / `thread_turns`), falling back to `recency_at` / `updated_at`.
- **Claude Code**: scans `~/.claude/projects/*/*.jsonl` and extracts `cwd`, `ai-title`, first user message, model, branch, and timestamps. Sort order uses the last user/assistant message timestamp.
- **Path normalization**: strips `\\?\` prefixes, normalizes drive casing, and parses WSL UNC paths (`\\?\UNC\wsl.localhost\Ubuntu\...`) into `WSL:Ubuntu` + Linux paths. Windows and POSIX path modes are both supported.

### Sources and UI
- Source tabs: **Local sessions** (`~/.codex`, `~/.claude`, scanned on every start) and **WSL** (synced native WSL sessions cached in `%APPDATA%\SessionDock\wsl_cache.json`).
- The source tab bar is hidden when only one source exists (Linux, or Windows without WSL / any installed distro). `supportWsl` is computed dynamically from `runtime.GOOS == "windows" && wsl.Available()`; harmless "no distributions installed" stub messages from `wsl.exe -l -q` are filtered out.
- **Sync WSL sessions**: snapshots the WSL Codex state DB (copying db + WAL to a temp dir; the multi-GB `thread_history` is not copied) and scans WSL Claude sessions over `\\wsl.localhost`. Only WSL-native POSIX sessions are kept (mirrored Windows-path duplicates are filtered out). Synced automatically in the background on startup, with a manual **Sync WSL sessions** button on the WSL tab.
- Left panel: tree of projects grouped by exact `cwd`, with automatic parent/child nesting and manual collapse (persisted in `localStorage`); shows Codex / Claude counts and `WSL:Ubuntu` badges.
- Missing-path projects are still listed and badged **Path not found**; resume / Desktop / new session / VS Code are disabled while copy command, delete, and relocate remain available. Local Windows/Linux paths are checked on each scan; UNC/WSL paths are skipped to avoid blocking when WSL is stopped.
- Right panel: sessions with title, summary, source label (Codex Desktop / VS Code / CLI), model, branch, relative time, and search over path/title/summary/model/branch. Guardian/subagent and archived sessions are hidden by default with toggles.

### Resume and launching
- All launches use a new Windows Terminal tab:
  - Local Codex: `codex resume <id> --no-daemon`. `--no-daemon` is required because the CLI bundled in the Codex Desktop MSIX cannot run standalone without it. CLI resolution order: manual path in Settings → `codex` on `PATH` → Codex Desktop bundled `resources/codex.exe` (located via `config.toml` or `Get-AppxPackage`, since `WindowsApps` is not listable).
  - WSL Codex: `wsl.exe -d <distro> --cd <linux-path> -- bash -lc 'codex resume <id>'`.
  - Claude Code: `claude --resume <id>` (local or inside WSL when installed).
  - New sessions: New Codex / New Claude in the selected project directory.
  - VS Code: `code <path>` locally, or `code --remote wsl+<distro> <linux-path>` for WSL projects.
  - **Copy** button copies the full resume command (PowerShell `-EncodedCommand` script for local sessions, `wsl.exe ...` invocation for WSL).
- **Do not override the provider on resume**: Codex rejects changing a thread's saved provider (`Cannot change this thread's model provider from X to Y on resume`). Sessions keep the provider and model stored on the thread; if that provider was removed from `config.toml`, restore its `[model_providers.<name>]` entry or use **Replace model** below.
- Codex Desktop button uses the `codex://threads/<id>` deep link (exact-thread navigation still needs visual confirmation; fallback is `codex app <path>`).

### Path relocation
Available for local projects from the project header:
- Rewrites Codex `threads.cwd` (preserving the `\\?\` prefix style) and `project_roots.path` for the path and all subdirectories; backs up the state DB via `VACUUM INTO` first.
- Moves Claude Code's `~/.claude/projects/<encoded-path>` directory (including `memory/` and `<session-id>/tool-results/`), rewrites top-level `cwd` fields in its `.jsonl` files, and updates `project` in `~/.claude/history.jsonl`.
- Linux/WSL builds handle POSIX paths (e.g. `/mnt/c/...` → `/mnt/d/...`). Locked/active session files are skipped with a warning; close active sessions before relocating.
- Backups go to `%APPDATA%\SessionDock\backups` on Windows and `~/.config/SessionDock/backups` on Linux/WSL.

### Replace model / provider
Each **Codex** session has a **Replace model** button that switches its recorded configuration to the current `config.toml`:
- Updates `threads.model_provider`, `threads.model`, and `threads.reasoning_effort`.
- Rewrites the rollout `.jsonl` (when present): `session_meta.model_provider`, `turn_context.model`, `collaboration_mode.settings.model`, and reasoning effort fields.
- WSL sessions are updated inside WSL via an embedded Python helper (`internal/wsl/update_thread_model.py`), then refreshed in the cache.
- Backs up the state DB before modifying. Close running sessions first; Codex Desktop may need a restart.

### Delete sessions (with confirmation, irreversible)
- Local Codex: runs the official `codex delete <id> --force` (removes threads, thread_history notes, session_index entries, and attached subagent threads).
- Local Claude Code: removes `projects/<dir>/<id>.jsonl`, the matching artifact directory, and `file-history/<id>` / `session-env/<id>`.
- WSL sessions: runs the equivalent inside WSL via `wsl.exe -d <distro> -- bash -lc ...`, then removes them from the cached WSL list.

## Development & build

Prerequisites: Go 1.26+, Node.js LTS, Wails 3 CLI:

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
```

Build:

```bash
# Windows (bin/sessiondock.exe)
wails3 build

# Linux amd64 (CGO-free purego build; no WSL menu on Linux)
GOOS=linux CGO_ENABLED=0 go build -tags purego -trimpath -ldflags="-s -w" -o bin/sessiondock-linux-amd64 .
```

On Linux/WSLg, if `WEBKIT_DISABLE_DMABUF_RENDERER`, `LIBGL_ALWAYS_SOFTWARE`, `WEBKIT_DISABLE_COMPOSITING_MODE`, or `GALLIUM_DRIVER` are not set, the binary re-execs itself with safe defaults (`WEBKIT_DISABLE_DMABUF_RENDERER=1`, `LIBGL_ALWAYS_SOFTWARE=1`, `WEBKIT_DISABLE_COMPOSITING_MODE=1`, and `GALLIUM_DRIVER=llvmpipe` in WSL) to avoid WebKitGTK `EGL_NOT_INITIALIZED` crashes. Existing environment variables take precedence.

Frontend only:

```bash
cd frontend
npm run build
```

Tests:

```bash
go test ./internal/...
# Read-only probe against live local data
SM_LIVE=1 go test ./internal/app -run TestLiveScan -v
```

## Release (GitHub Actions)

Pushing a `v*` tag triggers [.github/workflows/release.yml](.github/workflows/release.yml):

1. Runs backend tests (`CGO_ENABLED=0 go test -tags purego ./internal/...`).
2. Windows: `wails3 build` → `SessionDock-<tag>-windows-amd64.zip` (contains `SessionDock.exe`).
3. Linux: frontend build + purego cross-build → `SessionDock-<tag>-linux-amd64.tar.gz` (contains `sessiondock` launcher and `sessiondock-linux-amd64`).
4. Creates a GitHub Release with artifacts and auto-generated release notes.

`workflow_dispatch` can be used to verify builds without creating a release. [.github/workflows/ci.yml](.github/workflows/ci.yml) runs tests and frontend build on pushes to `main` and pull requests.

```bash
git tag v0.1.0
git push origin v0.1.0
```

## Project layout

- `main.go`: Wails entry point
- `platform_linux.go` / `platform_other.go`: Linux/WSLg environment defaults
- `internal/app/service.go`: Wails-bound service layer (scanning, grouping, launch plans, relocation, model replacement, deletion, settings)
- `internal/codex/`: Codex `config.toml` parsing, `state_*.sqlite` scanning, path/model updates
- `internal/claude/`: Claude Code JSONL scanning, deletion, path relocation
- `internal/wsl/`: WSL session sync and in-WSL model update helper
- `internal/pathnorm/`: path normalization and project keys
- `internal/launcher/`: command construction and platform launch (wt / PowerShell / WSL / VS Code / deep link)
- `internal/model/`: unified session model
- `frontend/`: Vue 3 + TypeScript UI; `frontend/bindings/` is generated by `wails3 generate bindings`
- `scripts/sessiondock-wsl.sh`: WSLg launcher script (software-rendering env + background start)
- `design/`: logo SVG drafts and preview
- `.github/workflows/`: CI and Release workflows

## Known limitations

- Verified: Codex resume works in a new Windows Terminal tab, including WSL UNC projects.
- Not yet verified end-to-end: Claude Code resume and the VS Code Remote-WSL button.
- Codex Desktop deep link `codex://threads/<id>` foregrounds Codex Desktop; exact-thread navigation is still unconfirmed.
- Settings file: `%APPDATA%\SessionDock\settings.json` (Windows) / `~/.config/SessionDock/settings.json` (Linux/WSL).
