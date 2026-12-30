# SessionDock

**English** | [简体中文](#简体中文)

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

---

## 简体中文

按工程路径归类 Codex 与 Claude Code 会话，并一键恢复/打开对应工具的桌面小工具，支持 Windows、WSL 和 Linux。

- 技术栈：Go 1.26+、Wails 3（v3.1.0）、Vue 3 + TypeScript + Vite、纯 Go SQLite（`modernc.org/sqlite`）
- 支持平台：Windows（主平台）、Linux（含 WSLg，CGO-free `purego` 构建）；暂不支持 macOS

### 功能

#### 会话扫描
- **Codex**：读取 `~/.codex/state_<N>.sqlite`（取最大版本号、动态适配列）。标题优先取 `threads.name`（生成/重命名后的标题），为空时回退 `threads.title` 和首条用户消息；排序按 `thread_history_*.sqlite` 中最新对话事件（`thread_items` / `thread_turns`），无历史时回退 `recency_at` / `updated_at`。
- **Claude Code**：扫描 `~/.claude/projects/*/*.jsonl`，提取 `cwd`、`ai-title`、首条用户消息、模型、分支、时间等；按最后一条 user/assistant 消息时间排序。
- **路径归一化**：剥离 `\\?\` 前缀、统一盘符大小写；解析 WSL UNC 路径（`\\?\UNC\wsl.localhost\Ubuntu\...`）为 `WSL:Ubuntu` + Linux 路径；同时支持 Windows 与 POSIX 路径。

#### 数据源与界面
- 顶部来源切换：**本地会话**（当前环境 `~/.codex`、`~/.claude`，每次启动实时扫描）与 **WSL**（同步的 WSL 原生会话，缓存于 `%APPDATA%\SessionDock\wsl_cache.json`）。
- 只有一个来源时隐藏来源切换栏（Linux，或 Windows 未安装 WSL / 没有可用发行版）。`supportWsl` 由 `runtime.GOOS == "windows" && wsl.Available()` 动态探测，并过滤 `wsl.exe -l -q` 在无发行版时的提示文本。
- **同步 WSL 会话**：只复制 WSL Codex 状态库（db + WAL 快照到临时目录，不复制数 GB 的 `thread_history`）并通过 `\\wsl.localhost` 扫描 WSL Claude 会话；只保留 WSL 原生 POSIX 路径会话，过滤 Codex 镜像过来的 Windows 路径重复项。每次启动后台自动同步，WSL 页也有手动「同步 WSL 会话」按钮。
- 左侧树形工程列表：按精确 cwd 分组，父子路径自动嵌套、可手动折叠（localStorage 持久化），显示 Codex / Claude 计数与 `WSL:Ubuntu` 标记。
- 路径不存在的工程仍会列出并标记「路径不存在」，禁用继续 / Desktop / 新建 / VS Code，仍可复制命令、删除会话、重新定位路径。本地 Windows/Linux 路径每次扫描检查；UNC/WSL 路径不检查以避免 WSL 未启动时阻塞。
- 右侧会话列表：标题、摘要、来源（Codex Desktop / VS Code / CLI）、模型、分支、相对时间；支持按路径/标题/摘要/模型/分支搜索；默认隐藏 Guardian/子代理与已归档会话，可开关显示。

#### 恢复与启动
- 全部通过 Windows Terminal 新标签页拉起：
  - 本地 Codex：`codex resume <id> --no-daemon`（Desktop MSIX 内置 `resources/codex.exe` 必须加 `--no-daemon` 才能独立运行）。CLI 解析顺序：设置中手动路径 → PATH 中的 `codex` → 自动定位 Codex Desktop 内置 `resources/codex.exe`（从 `config.toml` 提取包目录，兜底 `Get-AppxPackage`）。
  - WSL Codex：`wsl.exe -d <distro> --cd <linux路径> -- bash -lc 'codex resume <id>'`。
  - Claude Code：`claude --resume <id>`（本地或 WSL 内已安装时）。
  - 项目级：新建 Codex / 新建 Claude / VS Code（WSL 路径用 `code --remote wsl+<distro> <linux路径>`）。
  - 「复制」按钮复制完整恢复命令（本地为 PowerShell `-EncodedCommand` 脚本，WSL 为 `wsl.exe ...` 命令）。
- resume 时**不覆盖**线程保存的 provider/model（Codex 会拒绝 `Cannot change this thread's model provider from X to Y on resume`）；若 provider 已从 `config.toml` 移除，需补回 `[model_providers.<name>]` 配置或用下面的「换模型」。
- Codex Desktop 按钮使用 `codex://threads/<id>` 深链（是否精确跳转到对应线程仍待确认，兜底为 `codex app <路径>`）。

#### 重新定位路径
本地工程标题栏提供「重新定位…」：
- 改写 Codex `threads.cwd`（保留 `\\?\` 前缀风格）和 `project_roots.path` 的路径及子目录前缀；修改前通过 `VACUUM INTO` 备份状态库。
- 移动 Claude Code `~/.claude/projects/<编码路径>` 目录（含 `memory/`、`<session-id>/tool-results/`），改写其下 `.jsonl` 顶层 `cwd` 字段以及 `~/.claude/history.jsonl` 的 `project` 字段。
- Linux/WSL 版按 POSIX 路径处理（如 `/mnt/c/...` → `/mnt/d/...`）；被占用的会话文件会跳过并提示，建议先关闭正在运行的会话。
- 备份目录：Windows 为 `%APPDATA%\SessionDock\backups`，Linux/WSL 为 `~/.config/SessionDock/backups`。

#### 替换会话模型 / provider
每条 **Codex** 会话提供「换模型」按钮，把会话记录的旧配置替换为当前 `config.toml`：
- 更新 `threads.model_provider`、`threads.model`、`threads.reasoning_effort`。
- 改写 rollout `.jsonl`（若存在）中的 `session_meta.model_provider`、`turn_context.model`、`collaboration_mode.settings.model` 及 reasoning effort 字段。
- WSL 会话通过内嵌 Python 脚本（`internal/wsl/update_thread_model.py`）在 WSL 内更新，并刷新缓存。
- 修改前自动备份状态库；正在运行的会话请先关闭，Codex Desktop 可能需要重启。

#### 删除会话（二次确认，不可恢复）
- 本地 Codex：调用官方 `codex delete <id> --force`，清理 threads、thread_history、session_index 及子代理线程。
- 本地 Claude Code：删除 `projects/<dir>/<id>.jsonl`、同名产物目录以及 `file-history/<id>`、`session-env/<id>`。
- WSL 会话：通过 `wsl.exe -d <distro> -- bash -lc ...` 在 WSL 内执行同样操作，随后从 WSL 缓存列表移除。

### 开发与构建

前置：Go 1.26+、Node.js LTS、Wails 3 CLI：

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
```

构建：

```bash
# Windows（bin/sessiondock.exe）
wails3 build

# Linux amd64（CGO-free purego 构建；Linux 上不显示 WSL 菜单）
GOOS=linux CGO_ENABLED=0 go build -tags purego -trimpath -ldflags="-s -w" -o bin/sessiondock-linux-amd64 .
```

Linux 版启动时若未设置 `WEBKIT_DISABLE_DMABUF_RENDERER` / `LIBGL_ALWAYS_SOFTWARE` / `WEBKIT_DISABLE_COMPOSITING_MODE` / `GALLIUM_DRIVER`，会带默认值重新 `exec` 自身（WSL 下 `GALLIUM_DRIVER=llvmpipe`），避免 WSLg 下 WebKitGTK 报 `EGL_NOT_INITIALIZED`；手动设置同名环境变量可覆盖默认值。

前端单独构建：

```bash
cd frontend
npm run build
```

测试：

```bash
go test ./internal/...
# 对真实本机数据做只读扫描探测
SM_LIVE=1 go test ./internal/app -run TestLiveScan -v
```

### 发布（GitHub Release）

推送 `v*` 标签会自动触发 [.github/workflows/release.yml](.github/workflows/release.yml)：

1. 运行后端测试（`CGO_ENABLED=0 go test -tags purego ./internal/...`）
2. Windows：`wails3 build` → `SessionDock-<tag>-windows-amd64.zip`（内含 `SessionDock.exe`）
3. Linux：前端构建 + purego 交叉编译 → `SessionDock-<tag>-linux-amd64.tar.gz`（内含 `sessiondock` 启动脚本和 `sessiondock-linux-amd64`）
4. 自动创建 GitHub Release，附上产物和自动生成的 Release Notes

也可以在 workflow 页面手动 `Run workflow` 仅验证构建（不创建 Release）。[.github/workflows/ci.yml](.github/workflows/ci.yml) 在 push main / PR 时运行测试与前端构建。

```bash
git tag v0.1.0
git push origin v0.1.0
```

### 目录结构

- `main.go`：Wails 应用入口
- `platform_linux.go` / `platform_other.go`：Linux/WSLg 默认环境变量处理
- `internal/app/service.go`：前端绑定的服务层（扫描、分组、恢复计划、重定位、换模型、删除、设置）
- `internal/codex/`：Codex `config.toml` 解析、`state_*.sqlite` 扫描、路径/模型更新
- `internal/claude/`：Claude Code JSONL 扫描、删除与路径重定位
- `internal/wsl/`：WSL 会话同步与 WSL 内模型更新脚本
- `internal/pathnorm/`：路径归一化与工程 key
- `internal/launcher/`：命令构造与平台启动（wt / PowerShell / WSL / VS Code / 深链）
- `internal/model/`：统一会话模型
- `frontend/`：Vue 3 + TS 界面；`frontend/bindings/` 由 `wails3 generate bindings` 生成
- `scripts/sessiondock-wsl.sh`：WSLg 启动脚本（设置软件渲染环境变量并后台启动）
- `design/`：Logo SVG 草稿与预览
- `.github/workflows/`：CI 与 Release 工作流

### 已知限制

- 已实测：Codex「继续」可在 Windows Terminal 新标签页成功恢复（含 WSL UNC 路径工程）
- 未实测：Claude Code「继续」与 VS Code Remote-WSL 按钮
- Codex Desktop 深链 `codex://threads/<id>` 会唤起 Codex Desktop 到前台，是否精确打开对应线程待确认
- 设置文件：Windows 为 `%APPDATA%\SessionDock\settings.json`，Linux/WSL 为 `~/.config/SessionDock/settings.json`
