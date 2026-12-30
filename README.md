# SessionDock

按工程路径归类 Codex 与 Claude Code 会话，并一键恢复/打开对应工具的桌面小工具。

- 技术栈：Go 1.26+、Wails 3（v3.1.0）、Vue 3 + TypeScript + Vite、纯 Go SQLite（`modernc.org/sqlite`）
- 当前阶段：v1（仅读取本机 Windows 数据；WSL 数据源为二期）

## 功能

- 自动扫描：
  - Codex：`~/.codex/state_<N>.sqlite` 的 `threads` 表（取最大版本号，动态适配列）
  - Claude Code：`~/.claude/projects/*/*.jsonl`（提取 `cwd`、`ai-title`、首条用户消息、模型等）
- 路径归一化：
  - Windows 路径剥离 `\\?\` 前缀、统一盘符大小写
  - WSL UNC 路径（`\\?\UNC\wsl.localhost\Ubuntu\...`）解析为 `WSL:Ubuntu` + Linux 路径，归为独立工程组
  - 预留 `/mnt/<盘>` ↔ Windows 盘符合并、WSL 数据源（`defaultDistro`）
- 界面：
  - 顶部来源切换：**本地会话**（当前 Windows 的 `~/.codex`、`~/.claude`，每次启动实时扫描）与 **WSL**（同步/导入的 WSL 原生会话，缓存在 `%APPDATA%\SessionDock\wsl_cache.json`）
  - WSL 入口按平台/环境隐藏：非 Windows 系统，或 Windows 上未安装 WSL / 没有任何可用发行版（`supportWsl` 由 `runtime.GOOS == "windows" && wsl.Available()` 探测，解析 `wsl.exe -l -q` 时过滤掉「未安装/无发行版」提示文本）时，不显示 WSL 页签与同步栏，也不执行后台同步
  - **同步 WSL 会话**：读取默认 WSL 发行版的 Codex 状态库（复制到临时目录快照后读取，不复制 1.2GB 的 thread_history）与 Claude 会话；只保留 WSL 原生 POSIX 路径会话（过滤 Codex 镜像过来的 Windows 路径重复项）；**每次启动会在后台自动同步刷新**，WSL 页也有手动「同步 WSL 会话」按钮
  - WSL 会话的「继续」通过 Windows Terminal 新标签页运行 `wsl.exe -d <distro> --cd <linux路径> -- bash -lc 'codex resume <id>'`（Claude 同理，未安装时禁用）；WSL 会话不支持 Desktop 打开；WSL 路径的「VS Code」用 `code --remote wsl+<distro> <linux路径>`
  - 左侧树形工程列表：按精确 cwd 分组；父子路径自动嵌套，可手动折叠（状态记在 localStorage）；显示 Codex / Claude 计数与 `WSL:Ubuntu` 标记
  - 路径不存在的工程仍会列出（按记录中的 cwd 归组，不丢历史），并标记「路径不存在」；此时禁用继续 / Desktop / 新建 / VS Code（仍可复制命令、删除会话、重新定位路径）。本地 Windows 路径在每次扫描时检查，UNC/WSL 路径不检查以避免 WSL 未启动时阻塞
- 重新定位路径：任意本地工程都可指定新的本机目录（工程重命名/移动后使用），同时处理该路径及子目录下的 Codex 和 Claude Code 会话：
  - Codex：改写 `threads.cwd`（保留 `\\?\` 前缀风格）和 `project_roots.path` 前缀，修改前用 `VACUUM INTO` 备份状态库到 `%APPDATA%\SessionDock\backups`（Linux/WSL：`~/.config/SessionDock/backups`）
  - Claude Code：把 `~/.claude/projects/<编码路径>` 目录（含 `memory/`、`<session-id>/tool-results/`）移动到新路径对应的编码目录，改写其下 `.jsonl` 顶层的 `cwd` 字段和 `~/.claude/history.jsonl` 的 `project` 字段；被占用的会话文件会跳过并在结果中提示
  - Linux/WSL 版按 POSIX 路径处理；当前活动会话文件若被锁可能提示重试，建议先关闭正在运行的会话再重定位
  - 右侧会话列表：标题、摘要、来源标签（Codex Desktop / VS Code / CLI）、模型、分支、相对时间；默认隐藏 Guardian 等子代理会话与已归档会话（顶部开关可显示）
  - 排序/时间口径为「最后一次对话事件」：Codex 取 `thread_history_*.sqlite` 中该线程最新的 `thread_items`/`thread_turns` 时间（无历史记录时回退 `recency_at` / `updated_at`），Claude Code 取最后一条 user/assistant 消息时间；不使用易被启动/元数据更新刷新的 `threads.updated_at`
  - 搜索：过滤工程路径、标题、摘要、模型、分支等
- 替换会话模型 / provider（Codex 会话行的「换模型」按钮）：
  - 把该会话记录的旧 `provider`（决定 API base_url）和模型替换为当前 `config.toml` 的 `model_provider` / `model` / `model_reasoning_effort`
  - 本地会话更新 `state_*.sqlite` 的 `threads.model_provider/model/reasoning_effort`，并同步改写 rollout `.jsonl` 的 `session_meta.model_provider` 与 `turn_context` 里的 `model` / `collaboration_mode.settings.model`；WSL 会话通过 WSL 内嵌 Python 脚本执行同样更新
  - 修改前自动备份状态库（Windows: `%APPDATA%\SessionDock\backups`，Linux/WSL: `~/.config/SessionDock/backups`）
- 删除会话（带二次确认，不可恢复）：
  - 本地 Codex：调用官方 `codex delete <id> --force`，一并清理 threads / thread_history / session_index 及子代理线程
  - 本地 Claude Code：删除 `projects/<dir>/<id>.jsonl`、同名产物目录以及 `file-history/<id>`、`session-env/<id>`
  - WSL 会话：通过 `wsl.exe -d <distro> -- bash -lc ...` 在 WSL 内执行同样的 `codex delete --force` 或删除 Claude 会话文件，然后从 WSL 缓存列表移除（下次同步自动校准）
- 启动器（全部通过 Windows Terminal 新标签页 + PowerShell）：
  - Codex 会话「继续」：`codex resume <id> --no-daemon`（`--no-daemon` 是必需的：Desktop 安装包内置的 `resources/codex.exe` 不加它无法独立运行）。CLI 优先级：设置中的手动路径 → PATH 中的 `codex` → 自动解析 Codex Desktop 内置 `resources/codex.exe`（从 `config.toml` 提取包目录，兜底 `Get-AppxPackage`，因 WindowsApps 目录不可枚举）
  - Codex 会话「Desktop」：`codex://threads/<id>` 深链（待视觉确认是否精确落到线程）
  - Claude 会话「继续」：`claude --resume <id>`
  - 项目级：新建 Codex / 新建 Claude / 用 VS Code 打开（WSL 路径用 `code --remote wsl+<distro> <linuxPath>`）
  - 「复制」按钮：复制完整 PowerShell 恢复命令
- Provider 处理：
  - 所有 provider 的会话统一按目录展示，不做 provider 过滤
  - resume 时**不覆盖** provider/model，直接使用线程保存的 provider 和 model。Codex 会硬性拒绝在 resume 时更换线程的 provider（`Cannot change this thread's model provider from X to Y on resume`）；如果线程的 provider 已从 `config.toml` 移除，会报 `no longer configured`，需要把对应 `[model_providers.<name>]` 配置补回或以原 provider 配置恢复

## 开发与构建

前置：Go 1.26+、Node.js LTS（本机已装于 `%LOCALAPPDATA%\Programs\nodejs` 并加入用户 PATH）、Wails 3 CLI：

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
```

构建：

```bash
wails3 build
# 产物：bin/sessiondock.exe

# Linux（amd64，CGO-free/purego 后端；Linux 上不显示 WSL 菜单/同步）
GOOS=linux CGO_ENABLED=0 go build -tags purego -trimpath -ldflags="-s -w" -o bin/sessiondock-linux-amd64 .
```

Linux 版启动时如果检测到未设置 `WEBKIT_DISABLE_DMABUF_RENDERER` / `LIBGL_ALWAYS_SOFTWARE`，会带默认值 `1` 重新 `exec` 自身，避免 WSLg 下 WebKitGTK 报 `Could not create surfaceless EGL display: EGL_NOT_INITIALIZED`；手动设置同名环境变量可覆盖默认值。

单独跑前端类型检查与构建：

```bash
cd frontend
npm run build
```

测试：

```bash
go test ./internal/pathnorm -v
# 对真实本机数据做扫描探测（只读）
SM_LIVE=1 go test ./internal/app -run TestLiveScan -v
```

## 发布（GitHub Release）

推送 `v*` 标签会自动触发 [.github/workflows/release.yml](.github/workflows/release.yml)：

1. 运行后端单元测试
2. Windows：`wails3 build`，打包 `SessionDock-<tag>-windows-amd64.zip`（内为 `SessionDock.exe`）
3. Linux：构建前端 + purego 交叉编译，打包 `SessionDock-<tag>-linux-amd64.tar.gz`（内为 `sessiondock` 启动脚本和 `sessiondock-linux-amd64`）
4. 自动创建 GitHub Release 并附上产物及自动生成的 Release Notes

也可以在该 workflow 页面手动 `Run workflow` 仅验证构建（不会创建 Release）。

```bash
git tag v0.1.0
git push origin v0.1.0
```

## 目录结构

- `main.go`：Wails 应用入口
- `platform_linux.go` / `platform_other.go`：Linux/WSLg 默认环境变量（WebKit/Mesa）处理
- `internal/app/service.go`：绑定给前端的服务层（扫描、分组、恢复计划、启动、设置）
- `internal/codex/`：Codex `config.toml` 解析、`state_*.sqlite` 扫描、路径/模型更新
- `internal/claude/`：Claude Code JSONL 扫描、删除与路径重定位
- `internal/wsl/`：WSL 会话同步（Windows 侧）与 WSL 内模型更新脚本
- `internal/pathnorm/`：路径归一化与工程 key
- `internal/launcher/`：命令构造与平台启动（wt / PowerShell / WSL / VS Code / 深链）
- `internal/model/`：统一会话模型
- `frontend/`：Vue 3 + TS 界面；`frontend/bindings/` 为 `wails3 generate bindings` 生成
- `scripts/sessiondock-wsl.sh`：WSLg 启动脚本（自动设置软件渲染环境变量并后台启动）
- `design/`：Logo SVG 草稿与预览
- `.github/workflows/`：CI 与 Release 工作流

## 已知限制 / 待验证

- 已实测：Codex 会话「继续」可在 Windows Terminal 新标签页成功恢复（含 WSL UNC 路径工程）
- 未实测：Claude Code 的「继续」实际恢复、VS Code Remote-WSL 打开按钮
- Codex Desktop 深链 `codex://threads/<id>` 会唤起 Codex Desktop 到前台，是否精确打开对应线程待确认；不行则回退 `codex app <工程路径>`
- 设置文件位于 `%APPDATA%\SessionDock\settings.json`
