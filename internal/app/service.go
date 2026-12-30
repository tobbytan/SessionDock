// Package app contains the Wails-bound service layer.
package app

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"sessiondock/internal/claude"
	"sessiondock/internal/codex"
	"sessiondock/internal/launcher"
	"sessiondock/internal/model"
	"sessiondock/internal/pathnorm"
	"sessiondock/internal/wsl"
)

type Settings struct {
	CodexExePath string `json:"codexExePath"`
}

type Project struct {
	Key         string          `json:"key"`
	Path        string          `json:"path"`
	Kind        string          `json:"kind"`
	Distro      string          `json:"distro,omitempty"`
	LinuxPath   string          `json:"linuxPath,omitempty"`
	WinPath     string          `json:"winPath"`
	PathMissing bool            `json:"pathMissing"`
	Sessions    []model.Session `json:"sessions"`
}

type ToolsInfo struct {
	CodexExe       string   `json:"codexExe"`
	CodexExeSource string   `json:"codexExeSource"`
	CodexHome      string   `json:"codexHome"`
	CodexStateDB   string   `json:"codexStateDb"`
	CodexProvider  string   `json:"codexProvider"`
	CodexModel     string   `json:"codexModel"`
	CodexBaseURL   string   `json:"codexBaseUrl"`
	CodexConfigErr string   `json:"codexConfigErr,omitempty"`
	CodexProviders []string `json:"codexProviders"`
	ClaudeExe      string   `json:"claudeExe"`
	ClaudeHome     string   `json:"claudeHome"`
	// SupportWSL is true only on Windows hosts; the UI hides WSL entries elsewhere.
	SupportWSL bool `json:"supportWsl"`
	// Platform is runtime.GOOS ("windows", "linux", "darwin", ...).
	Platform string `json:"platform"`
}

type Overview struct {
	Projects  []Project `json:"projects"`
	Tools     ToolsInfo `json:"tools"`
	ScannedAt int64     `json:"scannedAt"`
	Warnings  []string  `json:"warnings"`
}

type RelocateResult struct {
	Overview *Overview `json:"overview"`
	NewKey   string    `json:"newKey"`
	Updated  int       `json:"updated"`
	Warning  string    `json:"warning,omitempty"`
}

// WSLState holds the imported (synced) WSL sessions plus the WSL tool config
// captured at sync time. It is persisted to disk so the WSL list is available
// on startup before the background refresh finishes (and while WSL is off).
type WSLState struct {
	Overview             *Overview `json:"overview"`
	Distro               string    `json:"distro"`
	SyncedAt             int64     `json:"syncedAt"`
	CodexAvailable       bool      `json:"codexAvailable"`
	ClaudeAvailable      bool      `json:"claudeAvailable"`
	CodexProvider        string    `json:"codexProvider"`
	CodexModel           string    `json:"codexModel"`
	CodexBaseURL         string    `json:"codexBaseUrl"`
	CodexReasoningEffort string    `json:"codexReasoningEffort"`
	Warnings             []string  `json:"warnings"`
}

type Service struct {
	mu       sync.Mutex
	settings Settings
	sessions map[string]*model.Session
	infos    map[string]pathnorm.Info
	missing  map[string]bool
	overview *Overview
	wsl      *WSLState
}

func NewService() *Service {
	s := &Service{
		settings: loadSettings(),
		sessions: map[string]*model.Session{},
		infos:    map[string]pathnorm.Info{},
		missing:  map[string]bool{},
	}
	s.wsl = loadWSLCache()
	return s
}

// GetOverview scans both session stores and returns projects with sessions.
func (s *Service) GetOverview() (*Overview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanLocked()
}

// Refresh is an alias for GetOverview (kept separate for clarity in the UI).
func (s *Service) Refresh() (*Overview, error) {
	return s.GetOverview()
}

func (s *Service) GetSettings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

// UpdateCodexExePath persists the Codex executable override. Call Refresh
// afterwards to rescan with the new path.
func (s *Service) UpdateCodexExePath(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings.CodexExePath = strings.TrimSpace(strings.Trim(path, `"`))
	return saveSettings(s.settings)
}

func (s *Service) scanLocked() (*Overview, error) {
	ov := &Overview{ScannedAt: time.Now().UnixMilli(), Warnings: []string{}}

	codexHome := codex.HomeDir()
	cfg := codex.LoadConfig(codexHome)
	dbPath := codex.StateDBPath(codexHome)
	exe, exeSrc := launcher.FindCodexExe(s.settings.CodexExePath)
	claudeHome := claude.HomeDir()
	claudeExe, _ := exec.LookPath("claude")

	ov.Tools = ToolsInfo{
		CodexExe:       exe,
		CodexExeSource: exeSrc,
		CodexHome:      codexHome,
		CodexStateDB:   dbPath,
		CodexProvider:  cfg.Provider,
		CodexModel:     cfg.Model,
		CodexBaseURL:   cfg.ProviderBaseURL,
		CodexConfigErr: cfg.ParseErr,
		CodexProviders: cfg.Providers,
		ClaudeExe:      claudeExe,
		ClaudeHome:     claudeHome,
		SupportWSL:     runtime.GOOS == "windows" && wsl.Available(),
		Platform:       runtime.GOOS,
	}

	var all []model.Session
	codexSessions, err := codex.Scan(codexHome)
	if err != nil {
		ov.Warnings = append(ov.Warnings, err.Error())
	} else {
		// Sort by the last real conversation event: threads.updated_at gets
		// bumped by metadata changes/app startup, so prefer the newest
		// thread_items/thread_turns timestamp from thread_history.
		lastEvents := codex.LastEventTimes(codexHome)
		for i := range codexSessions {
			if ts := lastEvents[codexSessions[i].ID]; ts > 0 {
				codexSessions[i].UpdatedAt = ts
			}
		}
		all = append(all, codexSessions...)
	}
	claudeSessions, err := claude.Scan(claudeHome)
	if err != nil {
		ov.Warnings = append(ov.Warnings, "读取 Claude Code 会话失败: "+err.Error())
	} else {
		all = append(all, claudeSessions...)
	}

	s.sessions = map[string]*model.Session{}
	s.infos = map[string]pathnorm.Info{}
	s.missing = map[string]bool{}
	projects, infos, missing := buildProjects(all, "", true)
	s.infos = infos
	s.missing = missing
	for pi := range projects {
		for si := range projects[pi].Sessions {
			sess := &projects[pi].Sessions[si]
			s.sessions[sess.ID] = sess
		}
	}

	ov.Projects = projects
	s.overview = ov
	return ov, nil
}

// buildProjects normalizes cwds and groups sessions by exact path. defaultDistro
// is used for Linux paths that do not carry a distro name (WSL data source).
func buildProjects(all []model.Session, defaultDistro string, checkMissing bool) ([]Project, map[string]pathnorm.Info, map[string]bool) {
	byKey := map[string]*Project{}
	infos := map[string]pathnorm.Info{}
	missing := map[string]bool{}
	for i := range all {
		sess := all[i]
		var info pathnorm.Info
		rawTrim := strings.TrimSpace(sess.CwdRaw)
		if strings.HasPrefix(rawTrim, "/") && !strings.HasPrefix(rawTrim, "//") && (sess.DataSource == "wsl" || runtime.GOOS != "windows") {
			info = pathnorm.NormalizePOSIX(sess.CwdRaw, defaultDistro)
		} else {
			info = pathnorm.Normalize(sess.CwdRaw, defaultDistro)
		}
		sess.ProjectKey = info.Key
		sess.Cwd = info.Display
		sess.WinPath = info.WinPath
		sess.PathKind = string(info.Kind)
		sess.WSLDistro = info.Distro
		sess.LinuxPath = info.LinuxPath

		p := byKey[info.Key]
		if p == nil {
			ms := false
			if checkMissing {
				ms = localPathMissing(info)
			}
			p = &Project{
				Key:         info.Key,
				Path:        info.Display,
				Kind:        string(info.Kind),
				Distro:      info.Distro,
				LinuxPath:   info.LinuxPath,
				WinPath:     info.WinPath,
				PathMissing: ms,
			}
			byKey[info.Key] = p
			infos[info.Key] = info
			missing[info.Key] = ms
		}
		p.Sessions = append(p.Sessions, sess)
	}
	projects := make([]Project, 0, len(byKey))
	for _, p := range byKey {
		sort.SliceStable(p.Sessions, func(i, j int) bool { return p.Sessions[i].UpdatedAt > p.Sessions[j].UpdatedAt })
		projects = append(projects, *p)
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].Key < projects[j].Key })
	return projects, infos, missing
}

// GetWSLState returns the last synced WSL state (empty overview if never synced).
func (s *Service) GetWSLState() (*WSLState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wslStateLocked(), nil
}

func (s *Service) wslStateLocked() *WSLState {
	if s.wsl != nil {
		if s.wsl.Overview == nil {
			s.wsl.Overview = &Overview{Projects: []Project{}, Warnings: []string{}}
		}
		if s.wsl.Warnings == nil {
			s.wsl.Warnings = []string{}
		}
		return s.wsl
	}
	return &WSLState{
		Overview: &Overview{Projects: []Project{}, Warnings: []string{}},
		Warnings: []string{},
	}
}

// SyncWSL scans the WSL distribution's Codex/Claude stores and replaces the
// imported WSL list. The result is cached on disk.
func (s *Service) SyncWSL() (*WSLState, error) {
	res, err := wsl.Scan()
	if err != nil {
		return nil, err
	}
	for i := range res.Sessions {
		res.Sessions[i].DataSource = "wsl"
	}
	projects, _, _ := buildProjects(res.Sessions, res.Distro, false)
	warnings := res.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	st := &WSLState{
		Overview: &Overview{
			Projects:  projects,
			ScannedAt: time.Now().UnixMilli(),
			Warnings:  append([]string{}, warnings...),
			Tools: ToolsInfo{
				CodexProvider: res.CodexProvider,
				CodexModel:    res.CodexModel,
			},
		},
		Distro:               res.Distro,
		SyncedAt:             time.Now().UnixMilli(),
		CodexAvailable:       res.CodexAvailable,
		ClaudeAvailable:      res.ClaudeAvailable,
		CodexProvider:        res.CodexProvider,
		CodexModel:           res.CodexModel,
		CodexBaseURL:         res.CodexBaseURL,
		CodexReasoningEffort: res.CodexReasoningEffort,
		Warnings:             warnings,
	}
	s.mu.Lock()
	s.wsl = st
	s.mu.Unlock()
	_ = saveWSLCache(st)
	return st, nil
}

// appDataDir returns the per-user config/data directory for SessionDock. If an
// older SessionMaster directory exists and SessionDock does not, it is moved
// over once so settings, WSL cache and backups are preserved after the rename.
func appDataDir() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = "."
	}
	newDir := filepath.Join(dir, "SessionDock")
	legacy := filepath.Join(dir, "SessionMaster")
	if _, err := os.Stat(newDir); os.IsNotExist(err) {
		if _, lerr := os.Stat(legacy); lerr == nil {
			_ = os.Rename(legacy, newDir)
		}
	}
	return newDir
}

func wslCachePath() string {
	return filepath.Join(appDataDir(), "wsl_cache.json")
}

func loadWSLCache() *WSLState {
	data, err := os.ReadFile(wslCachePath())
	if err != nil {
		return nil
	}
	var st WSLState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil
	}
	if st.Overview == nil {
		st.Overview = &Overview{Projects: []Project{}, Warnings: []string{}}
	}
	return &st
}

func saveWSLCache(st *WSLState) error {
	p := wslCachePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o600)
}

func (s *Service) findWSLSessionLocked(id string) *model.Session {
	if s.wsl == nil || s.wsl.Overview == nil {
		return nil
	}
	for pi := range s.wsl.Overview.Projects {
		for si := range s.wsl.Overview.Projects[pi].Sessions {
			if s.wsl.Overview.Projects[pi].Sessions[si].ID == id {
				return &s.wsl.Overview.Projects[pi].Sessions[si]
			}
		}
	}
	return nil
}

func (s *Service) findWSLProjectLocked(key string) *Project {
	if s.wsl == nil || s.wsl.Overview == nil {
		return nil
	}
	for pi := range s.wsl.Overview.Projects {
		if s.wsl.Overview.Projects[pi].Key == key {
			return &s.wsl.Overview.Projects[pi]
		}
	}
	return nil
}

// localPathMissing reports whether a local Windows directory no longer exists.
// UNC paths (e.g. \\wsl.localhost\...) are not checked: stat on a stopped WSL
// distro can block, and the path lives outside the Windows filesystem anyway.
func localPathMissing(info pathnorm.Info) bool {
	if info.Kind == pathnorm.KindLinux {
		if runtime.GOOS == "windows" || info.Display == "" {
			return false
		}
		st, err := os.Stat(info.Display)
		if err != nil {
			return os.IsNotExist(err)
		}
		return !st.IsDir()
	}
	if info.Kind != pathnorm.KindWindows || info.IsUNC || info.WinPath == "" {
		return false
	}
	st, err := os.Stat(info.WinPath)
	if err != nil {
		return os.IsNotExist(err)
	}
	return !st.IsDir()
}

// Resume opens the session in a new Windows Terminal tab using the official CLI.
func (s *Service) Resume(id string) error {
	plan, _, err := s.buildResumePlan(id, false)
	if err != nil {
		return err
	}
	return launcher.Default().OpenTerminal(plan)
}

// CopyCommand returns the PowerShell command that would resume the session.
// It is also available for sessions whose project directory no longer exists.
func (s *Service) CopyCommand(id string) (string, error) {
	plan, _, err := s.buildResumePlan(id, true)
	if err != nil {
		return "", err
	}
	return plan.CommandString(), nil
}

// OpenDesktop opens a Codex session in the Codex Desktop app.
func (s *Service) OpenDesktop(id string) error {
	s.mu.Lock()
	sess := s.sessions[id]
	if sess == nil && s.findWSLSessionLocked(id) != nil {
		s.mu.Unlock()
		return fmt.Errorf("WSL 会话请在 WSL 中继续，暂不支持在 Codex Desktop 中打开")
	}
	exe, _ := launcher.FindCodexExe(s.settings.CodexExePath)
	s.mu.Unlock()
	if sess == nil {
		return fmt.Errorf("会话不存在（可能已过期，请刷新）")
	}
	if sess.Tool != model.ToolCodex {
		return fmt.Errorf("仅 Codex 会话支持在 Desktop 中打开")
	}
	if sess.IsSubagent {
		return fmt.Errorf("子代理会话不支持打开")
	}
	// Prefer the Desktop deep link to the exact thread; if no thread route is
	// registered the app simply opens. Fallback: open app at workspace.
	if err := launcher.Default().OpenDeepLink("codex://threads/" + sess.ID); err == nil {
		return nil
	}
	if exe != "" {
		return launcher.Default().OpenCodexDesktop(exe, sess.WinPath)
	}
	return fmt.Errorf("未找到 Codex Desktop / CLI")
}

// PickFolder opens the native folder picker and returns the selected directory
// (empty string if the user cancelled). initialDir is used as the starting
// folder when it exists; otherwise its parent or the user home is used.
func (s *Service) PickFolder(initialDir string) (string, error) {
	app := application.Get()
	if app == nil {
		return "", fmt.Errorf("应用尚未启动")
	}
	dir := strings.TrimSpace(strings.Trim(initialDir, `"`))
	if dir != "" {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			parent := filepath.Dir(dir)
			if pst, perr := os.Stat(parent); perr == nil && pst.IsDir() {
				dir = parent
			} else {
				dir = ""
			}
		}
	}
	if dir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			dir = home
		}
	}
	dialog := app.Dialog.OpenFile().
		CanChooseDirectories(true).
		CanChooseFiles(false).
		CanCreateDirectories(true).
		SetTitle("选择新的工程目录")
	if dir != "" {
		dialog.SetDirectory(dir)
	}
	return dialog.PromptForSingleSelection()
}

// RelocateProject rewrites the stored working directory of every Codex session
// under the project's path (including subdirectories) to a new existing local
// path. A backup of the Codex state database is written before modifying it.
func (s *Service) RelocateProject(projectKey, newPath string) (*RelocateResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, ok := s.infos[projectKey]
	if !ok {
		return nil, fmt.Errorf("项目不存在（请刷新）")
	}
	newPath = strings.TrimSpace(strings.Trim(newPath, `"`))
	if newPath == "" {
		return nil, fmt.Errorf("请输入新路径")
	}
	if runtime.GOOS != "windows" {
		return s.relocatePOSIXLocked(info, newPath)
	}
	if info.Kind != pathnorm.KindWindows || info.IsUNC || info.WinPath == "" {
		return nil, fmt.Errorf("暂只支持本机 Windows 路径的会话重定位")
	}
	oldWin := filepath.Clean(info.WinPath)
	newInfo := pathnorm.Normalize(newPath, "")
	if newInfo.Kind != pathnorm.KindWindows || newInfo.IsUNC || newInfo.WinPath == "" {
		return nil, fmt.Errorf("新路径必须是本机 Windows 路径")
	}
	st, statErr := os.Stat(newInfo.WinPath)
	if statErr != nil || !st.IsDir() {
		return nil, fmt.Errorf("新路径不存在或不是文件夹：%s", newInfo.WinPath)
	}
	newWin := filepath.Clean(newInfo.WinPath)
	if strings.EqualFold(oldWin, newWin) {
		return nil, fmt.Errorf("新路径与原路径相同")
	}
	codexUpdated, err := codex.Relocate(codex.HomeDir(), backupDir(), oldWin, newWin)
	if err != nil {
		return nil, fmt.Errorf("更新 Codex 会话路径失败: %w", err)
	}
	claudeStats, err := claude.Relocate(claude.HomeDir(), backupDir(), oldWin, newWin)
	if err != nil {
		return nil, fmt.Errorf("更新 Claude 会话路径失败: %w", err)
	}
	updated := codexUpdated + claudeStats.Sessions
	if updated == 0 {
		return nil, fmt.Errorf("没有找到该路径下的 Codex / Claude 会话记录")
	}
	ov, err := s.scanLocked()
	if err != nil {
		return nil, err
	}
	return &RelocateResult{
		Overview: ov,
		NewKey:   newInfo.Key,
		Updated:  updated,
		Warning:  strings.Join(claudeStats.Warnings, "；"),
	}, nil
}

func isSameOrUnder(child, base string) bool {
	c := strings.TrimRight(strings.ToLower(child), `\`)
	b := strings.TrimRight(strings.ToLower(base), `\`)
	return c == b || strings.HasPrefix(c, b+`\`)
}

// relocatePOSIXLocked handles relocation on Linux hosts (including WSL's
// Linux build), where local Codex sessions store POSIX cwds such as
// /mnt/c/users/... or /home/....
func (s *Service) relocatePOSIXLocked(info pathnorm.Info, newPath string) (*RelocateResult, error) {
	if info.Kind != pathnorm.KindLinux || !strings.HasPrefix(info.Display, "/") {
		return nil, fmt.Errorf("当前只支持 Linux/POSIX 路径的会话重定位（%s 不是 POSIX 路径）", info.Display)
	}
	if !strings.HasPrefix(newPath, "/") {
		return nil, fmt.Errorf("新路径必须是绝对路径（以 / 开头）")
	}
	newClean := path.Clean(newPath)
	st, err := os.Stat(newClean)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("新路径不存在或不是文件夹：%s", newClean)
	}
	oldClean := path.Clean(info.Display)
	if oldClean == newClean {
		return nil, fmt.Errorf("新路径与原路径相同")
	}
	codexUpdated, err := codex.Relocate(codex.HomeDir(), backupDir(), oldClean, newClean)
	if err != nil {
		return nil, fmt.Errorf("更新 Codex 会话路径失败: %w", err)
	}
	claudeStats, err := claude.Relocate(claude.HomeDir(), backupDir(), oldClean, newClean)
	if err != nil {
		return nil, fmt.Errorf("更新 Claude 会话路径失败: %w", err)
	}
	updated := codexUpdated + claudeStats.Sessions
	if updated == 0 {
		return nil, fmt.Errorf("没有找到该路径下的 Codex / Claude 会话记录")
	}
	ov, err := s.scanLocked()
	if err != nil {
		return nil, err
	}
	newKey := pathnorm.NormalizePOSIX(newClean, "").Key
	return &RelocateResult{
		Overview: ov,
		NewKey:   newKey,
		Updated:  updated,
		Warning:  strings.Join(claudeStats.Warnings, "；"),
	}, nil
}

func pathIsSameOrUnder(child, base string) bool {
	c := strings.TrimRight(child, "/")
	b := strings.TrimRight(base, "/")
	return c == b || strings.HasPrefix(c, b+"/")
}

func backupDir() string {
	return filepath.Join(appDataDir(), "backups")
}

// DeleteSession permanently deletes a session and returns the refreshed overview.
// Codex sessions are deleted through the official `codex delete <id> --force`
// command; Claude Code sessions by removing their backing files.
func (s *Service) DeleteSession(id string) (*Overview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[id]
	if sess == nil {
		if s.findWSLSessionLocked(id) != nil {
			return nil, fmt.Errorf("WSL 会话删除暂未支持，请在 WSL 中使用 codex delete 或删除会话文件")
		}
		return nil, fmt.Errorf("会话不存在（可能已过期，请刷新）")
	}
	switch sess.Tool {
	case model.ToolCodex:
		exe, _ := launcher.FindCodexExe(s.settings.CodexExePath)
		if exe == "" {
			return nil, fmt.Errorf("未找到 Codex CLI（可在设置中指定 codex.exe 路径）")
		}
		out, err := launcher.Default().RunCodexDelete(codex.HomeDir(), exe, sess.ID)
		if err != nil {
			msg := strings.TrimSpace(out)
			if msg != "" {
				return nil, fmt.Errorf("删除 Codex 会话失败: %v (%s)", err, msg)
			}
			return nil, fmt.Errorf("删除 Codex 会话失败: %w", err)
		}
	case model.ToolClaude:
		if err := claude.Delete(claude.HomeDir(), sess.ID, sess.SourcePath); err != nil {
			return nil, fmt.Errorf("删除 Claude 会话失败: %w", err)
		}
	default:
		return nil, fmt.Errorf("未知工具: %s", sess.Tool)
	}
	return s.scanLocked()
}

// DeleteWSLSession permanently deletes a synced WSL session by running the
// official `codex delete <id> --force` (or removing Claude session files)
// inside WSL, then removes it from the cached WSL list.
func (s *Service) DeleteWSLSession(id string) (*WSLState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.findWSLSessionLocked(id)
	if sess == nil {
		return nil, fmt.Errorf("WSL 会话不存在（可能已过期，请重新同步）")
	}
	st := s.wsl
	distro := sess.WSLDistro
	if distro == "" && st != nil {
		distro = st.Distro
	}
	if distro == "" {
		return nil, fmt.Errorf("缺少 WSL 发行版信息，请重新同步 WSL 会话")
	}
	switch sess.Tool {
	case model.ToolCodex:
		out, err := launcher.Default().RunWSLCodexDelete(distro, sess.ID)
		if err != nil {
			msg := strings.TrimSpace(out)
			if msg != "" {
				return nil, fmt.Errorf("删除 WSL Codex 会话失败: %v (%s)", err, msg)
			}
			return nil, fmt.Errorf("删除 WSL Codex 会话失败: %w", err)
		}
	case model.ToolClaude:
		out, err := launcher.Default().RunWSLClaudeDelete(distro, sess.ID)
		if err != nil {
			msg := strings.TrimSpace(out)
			if msg != "" {
				return nil, fmt.Errorf("删除 WSL Claude 会话失败: %v (%s)", err, msg)
			}
			return nil, fmt.Errorf("删除 WSL Claude 会话失败: %w", err)
		}
	default:
		return nil, fmt.Errorf("未知工具: %s", sess.Tool)
	}
	if st != nil && st.Overview != nil {
		projects := make([]Project, 0, len(st.Overview.Projects))
		for _, p := range st.Overview.Projects {
			kept := make([]model.Session, 0, len(p.Sessions))
			for _, ss := range p.Sessions {
				if ss.ID == id {
					continue
				}
				if sess.Tool == model.ToolCodex && ss.ParentID == id {
					continue
				}
				kept = append(kept, ss)
			}
			if len(kept) == 0 {
				continue
			}
			p.Sessions = kept
			projects = append(projects, p)
		}
		st.Overview.Projects = projects
		_ = saveWSLCache(st)
	}
	return s.wslStateLocked(), nil
}

// UpdateSessionModel replaces a local Codex session's stored provider/model
// (and reasoning effort) with the currently configured ones in config.toml.
func (s *Service) UpdateSessionModel(id string) (*Overview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[id]
	if sess == nil {
		return nil, fmt.Errorf("会话不存在（可能已过期，请刷新）")
	}
	if sess.Tool != model.ToolCodex {
		return nil, fmt.Errorf("仅 Codex 会话支持替换模型 / provider")
	}
	cfg := codex.LoadConfig(codex.HomeDir())
	if strings.TrimSpace(cfg.Provider) == "" {
		return nil, fmt.Errorf("当前 config.toml 未配置 model_provider")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, fmt.Errorf("当前 config.toml 未配置 model，无法替换")
	}
	if err := codex.UpdateThreadModel(codex.HomeDir(), backupDir(), sess.ID, codex.ModelSettings{
		Provider:        cfg.Provider,
		Model:           cfg.Model,
		ReasoningEffort: cfg.ReasoningEffort,
	}); err != nil {
		return nil, fmt.Errorf("替换模型失败: %w", err)
	}
	return s.scanLocked()
}

// UpdateWSLSessionModel replaces a synced WSL Codex session's stored provider
// and model inside WSL with the WSL config values captured at sync time.
func (s *Service) UpdateWSLSessionModel(id string) (*WSLState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.findWSLSessionLocked(id)
	if sess == nil {
		return nil, fmt.Errorf("WSL 会话不存在（可能已过期，请重新同步）")
	}
	if sess.Tool != model.ToolCodex {
		return nil, fmt.Errorf("仅 Codex 会话支持替换模型 / provider")
	}
	st := s.wsl
	if st == nil || strings.TrimSpace(st.CodexProvider) == "" {
		return nil, fmt.Errorf("缺少 WSL 当前配置信息，请先同步 WSL 会话")
	}
	if strings.TrimSpace(st.CodexModel) == "" {
		return nil, fmt.Errorf("WSL 当前 config.toml 未设置 model，无法替换")
	}
	distro := sess.WSLDistro
	if distro == "" {
		distro = st.Distro
	}
	if distro == "" {
		return nil, fmt.Errorf("缺少 WSL 发行版信息，请重新同步 WSL 会话")
	}
	if err := wsl.UpdateThreadModel(distro, sess.ID, st.CodexProvider, st.CodexModel, st.CodexReasoningEffort); err != nil {
		return nil, fmt.Errorf("替换 WSL 会话模型失败: %w", err)
	}
	sess.Provider = st.CodexProvider
	sess.Model = st.CodexModel
	_ = saveWSLCache(st)
	return s.wslStateLocked(), nil
}

// OpenVSCode opens the project folder in VS Code (Remote-WSL for WSL paths).
func (s *Service) OpenVSCode(projectKey string) error {
	s.mu.Lock()
	info, ok := s.infos[projectKey]
	if !ok {
		if p := s.findWSLProjectLocked(projectKey); p != nil {
			info = pathnorm.Info{
				Key:       p.Key,
				Kind:      pathnorm.Kind(p.Kind),
				Display:   p.Path,
				WinPath:   p.WinPath,
				LinuxPath: p.LinuxPath,
				Distro:    p.Distro,
				IsUNC:     p.Kind == string(pathnorm.KindWSL),
			}
			ok = true
		}
	}
	missing := s.missing[projectKey]
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("项目不存在（请刷新）")
	}
	if missing {
		return fmt.Errorf("原工程路径不存在，无法用 VS Code 打开")
	}
	return launcher.Default().OpenInVSCode(info)
}

// NewSession starts a brand-new Codex or Claude Code session in the project dir.
func (s *Service) NewSession(tool string, projectKey string) error {
	s.mu.Lock()
	info, ok := s.infos[projectKey]
	if ok {
		exe, _ := launcher.FindCodexExe(s.settings.CodexExePath)
		missing := s.missing[projectKey]
		s.mu.Unlock()
		if missing {
			return fmt.Errorf("原工程路径不存在，无法新建会话")
		}
		name := shorten(filepath.Base(info.Display), 24)
		switch tool {
		case model.ToolCodex:
			if exe == "" {
				return fmt.Errorf("未找到 Codex CLI（可在设置中指定 codex.exe 路径）")
			}
			return launcher.Default().OpenTerminal(launcher.Plan{
				Tool:  tool,
				Dir:   info.WinPath,
				Exe:   exe,
				Args:  []string{"--no-daemon"},
				Title: "Codex · " + name,
			})
		case model.ToolClaude:
			claudeExe, err := exec.LookPath("claude")
			if err != nil {
				return fmt.Errorf("未找到 claude 命令")
			}
			return launcher.Default().OpenTerminal(launcher.Plan{
				Tool:  tool,
				Dir:   info.WinPath,
				Exe:   claudeExe,
				Title: "Claude · " + name,
			})
		default:
			return fmt.Errorf("未知工具: %s", tool)
		}
	}

	// WSL project (from synced WSL sessions).
	p := s.findWSLProjectLocked(projectKey)
	if p == nil {
		s.mu.Unlock()
		return fmt.Errorf("项目不存在（请刷新）")
	}
	st := s.wsl
	distro := p.Distro
	if distro == "" && st != nil {
		distro = st.Distro
	}
	linuxDir := p.LinuxPath
	codexAvail := st == nil || st.CodexAvailable
	claudeAvail := st != nil && st.ClaudeAvailable
	name := shorten(filepath.Base(p.Path), 24)
	s.mu.Unlock()
	if distro == "" || linuxDir == "" {
		return fmt.Errorf("缺少 WSL 路径信息，请重新同步 WSL 会话")
	}
	switch tool {
	case model.ToolCodex:
		if !codexAvail {
			return fmt.Errorf("WSL 中未找到 codex 命令")
		}
		return launcher.Default().OpenTerminal(launcher.Plan{
			Tool:      tool,
			WSLDistro: distro,
			LinuxDir:  linuxDir,
			Exe:       "codex",
			Title:     "Codex · " + name,
		})
	case model.ToolClaude:
		if !claudeAvail {
			return fmt.Errorf("WSL 中未找到 claude 命令")
		}
		return launcher.Default().OpenTerminal(launcher.Plan{
			Tool:      tool,
			WSLDistro: distro,
			LinuxDir:  linuxDir,
			Exe:       "claude",
			Title:     "Claude · " + name,
		})
	default:
		return fmt.Errorf("未知工具: %s", tool)
	}
}

func (s *Service) buildResumePlan(id string, allowMissing bool) (launcher.Plan, *model.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[id]
	if sess == nil {
		if wsess := s.findWSLSessionLocked(id); wsess != nil {
			if wsess.IsSubagent {
				return launcher.Plan{}, nil, fmt.Errorf("子代理会话不支持恢复")
			}
			return s.buildWSLResumePlanLocked(wsess)
		}
		return launcher.Plan{}, nil, fmt.Errorf("会话不存在（可能已过期，请刷新）")
	}
	if sess.IsSubagent {
		return launcher.Plan{}, nil, fmt.Errorf("子代理会话不支持恢复")
	}
	if !allowMissing && s.missing[sess.ProjectKey] {
		return launcher.Plan{}, nil, fmt.Errorf("原工程路径不存在，无法恢复会话（可删除会话或复制命令）")
	}
	switch sess.Tool {
	case model.ToolCodex:
		exe, _ := launcher.FindCodexExe(s.settings.CodexExePath)
		if exe == "" {
			return launcher.Plan{}, nil, fmt.Errorf("未找到 Codex CLI（可在设置中指定 codex.exe 路径）")
		}
		// --no-daemon lets the CLI bundled inside the Codex Desktop MSIX package
		// run standalone; without it the package build exits with "this CLI has
		// no complete local package". It is harmless for standalone CLIs too.
		// Codex refuses to change a thread's saved model provider on resume
		// ("Cannot change this thread's model provider from X to Y on resume"),
		// so do NOT pass -c model_provider / -m here: resume uses the provider
		// and model stored with the thread (which must still be configured).
		args := []string{"resume", sess.ID, "--no-daemon"}
		return launcher.Plan{
			Tool:  sess.Tool,
			Dir:   sess.WinPath,
			Exe:   exe,
			Args:  args,
			Title: "Codex · " + shorten(sess.Title, 28),
		}, sess, nil
	case model.ToolClaude:
		claudeExe, err := exec.LookPath("claude")
		if err != nil {
			return launcher.Plan{}, nil, fmt.Errorf("未找到 claude 命令")
		}
		return launcher.Plan{
			Tool:  sess.Tool,
			Dir:   sess.WinPath,
			Exe:   claudeExe,
			Args:  []string{"--resume", sess.ID},
			Title: "Claude · " + shorten(sess.Title, 28),
		}, sess, nil
	default:
		return launcher.Plan{}, nil, fmt.Errorf("未知工具: %s", sess.Tool)
	}
}

// buildWSLResumePlanLocked builds a resume plan that runs inside WSL via
// `wsl.exe -d <distro> --cd <linux dir> -- bash -lc ...`.
func (s *Service) buildWSLResumePlanLocked(sess *model.Session) (launcher.Plan, *model.Session, error) {
	st := s.wsl
	distro := sess.WSLDistro
	if distro == "" && st != nil {
		distro = st.Distro
	}
	if distro == "" {
		return launcher.Plan{}, nil, fmt.Errorf("缺少 WSL 发行版信息，请重新同步 WSL 会话")
	}
	linuxDir := sess.LinuxPath
	if linuxDir == "" {
		linuxDir = sess.Cwd
	}
	switch sess.Tool {
	case model.ToolCodex:
		if st != nil && !st.CodexAvailable {
			return launcher.Plan{}, nil, fmt.Errorf("WSL 中未找到 codex 命令")
		}
		// Do not override provider/model: Codex rejects changing a thread's
		// saved model provider on resume. It uses the provider stored in the thread.
		args := []string{"resume", sess.ID}
		return launcher.Plan{
			Tool:      sess.Tool,
			WSLDistro: distro,
			LinuxDir:  linuxDir,
			Exe:       "codex",
			Args:      args,
			Title:     "Codex · " + shorten(sess.Title, 28),
		}, sess, nil
	case model.ToolClaude:
		if st != nil && !st.ClaudeAvailable {
			return launcher.Plan{}, nil, fmt.Errorf("WSL 中未找到 claude 命令")
		}
		return launcher.Plan{
			Tool:      sess.Tool,
			WSLDistro: distro,
			LinuxDir:  linuxDir,
			Exe:       "claude",
			Args:      []string{"--resume", sess.ID},
			Title:     "Claude · " + shorten(sess.Title, 28),
		}, sess, nil
	default:
		return launcher.Plan{}, nil, fmt.Errorf("未知工具: %s", sess.Tool)
	}
}

func shorten(s string, max int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func settingsPath() string {
	return filepath.Join(appDataDir(), "settings.json")
}

func loadSettings() Settings {
	var st Settings
	data, err := os.ReadFile(settingsPath())
	if err == nil {
		_ = json.Unmarshal(data, &st)
	}
	return st
}

func saveSettings(st Settings) error {
	p := settingsPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o600)
}
