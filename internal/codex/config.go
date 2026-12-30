package codex

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config is the subset of ~/.codex/config.toml the launcher cares about.
type Config struct {
	Home            string   `json:"home"`
	Path            string   `json:"path"`
	Exists          bool     `json:"exists"`
	Model           string   `json:"model"`
	Provider        string   `json:"provider"`
	ProviderBaseURL string   `json:"providerBaseUrl"`
	ReasoningEffort string   `json:"-"`
	Providers       []string `json:"providers"`
	ParseErr        string   `json:"parseErr,omitempty"`
}

func HomeDir() string {
	if v := strings.TrimSpace(os.Getenv("CODEX_HOME")); v != "" {
		return v
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ".codex"
	}
	return filepath.Join(h, ".codex")
}

func LoadConfig(home string) Config {
	cfg := Config{
		Home:      home,
		Path:      filepath.Join(home, "config.toml"),
		Provider:  "openai",
		Providers: []string{"openai"},
	}
	data, err := os.ReadFile(cfg.Path)
	if err != nil {
		return cfg
	}
	cfg.Exists = true

	var raw struct {
		Model                string                    `toml:"model"`
		ModelProvider        string                    `toml:"model_provider"`
		ModelReasoningEffort string                    `toml:"model_reasoning_effort"`
		ModelProviders       map[string]toml.Primitive `toml:"model_providers"`
	}
	if _, err := toml.Decode(string(data), &raw); err != nil {
		cfg.ParseErr = err.Error()
		return cfg
	}
	cfg.Model = strings.TrimSpace(raw.Model)
	cfg.ReasoningEffort = strings.TrimSpace(raw.ModelReasoningEffort)
	if p := strings.TrimSpace(raw.ModelProvider); p != "" {
		cfg.Provider = p
	}
	seen := map[string]bool{"openai": true}
	extra := make([]string, 0, len(raw.ModelProviders))
	for name := range raw.ModelProviders {
		if !seen[name] {
			seen[name] = true
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	cfg.Providers = append(cfg.Providers, extra...)
	for name, prim := range raw.ModelProviders {
		if name != cfg.Provider {
			continue
		}
		var pc struct {
			BaseURL string `toml:"base_url"`
		}
		if toml.PrimitiveDecode(prim, &pc) == nil {
			cfg.ProviderBaseURL = strings.TrimSpace(pc.BaseURL)
		}
	}
	return cfg
}

func (c Config) HasProvider(name string) bool {
	for _, p := range c.Providers {
		if p == name {
			return true
		}
	}
	return false
}
