package wsl

import "sessiondock/internal/model"

// Result is the outcome of one WSL session scan.
type Result struct {
	Distro               string
	Sessions             []model.Session
	CodexProvider        string
	CodexModel           string
	CodexBaseURL         string
	CodexReasoningEffort string
	CodexAvailable       bool
	ClaudeAvailable      bool
	Warnings             []string
}
