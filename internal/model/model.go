package model

const (
	ToolCodex  = "codex"
	ToolClaude = "claude"

	DataSourceWindows = "windows"
)

// Session is the unified representation of a Codex or Claude Code conversation.
type Session struct {
	ID         string `json:"id"`
	Tool       string `json:"tool"`
	DataSource string `json:"dataSource"`

	CwdRaw     string `json:"cwdRaw"`
	Cwd        string `json:"cwd"`     // normalized display path
	WinPath    string `json:"winPath"` // path usable as a Windows process working directory
	LinuxPath  string `json:"linuxPath,omitempty"`
	WSLDistro  string `json:"wslDistro,omitempty"`
	PathKind   string `json:"pathKind"`
	ProjectKey string `json:"projectKey"`

	Title   string `json:"title"`
	Summary string `json:"summary"`

	CreatedAt int64 `json:"createdAt"` // milliseconds
	UpdatedAt int64 `json:"updatedAt"` // milliseconds

	Archived     bool   `json:"archived"`
	IsSubagent   bool   `json:"isSubagent"`
	SubagentKind string `json:"subagentKind,omitempty"`
	ParentID     string `json:"parentId,omitempty"`

	Provider    string `json:"provider,omitempty"`
	Model       string `json:"model,omitempty"`
	Originator  string `json:"originator,omitempty"`
	SourceLabel string `json:"sourceLabel,omitempty"`
	Branch      string `json:"branch,omitempty"`
	CliVersion  string `json:"cliVersion,omitempty"`

	// SourcePath is the backing file for stores that keep one file per session
	// (Claude Code). Not sent to the frontend.
	SourcePath string `json:"-"`
}
