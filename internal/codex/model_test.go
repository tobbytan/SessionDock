package codex

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdateThreadModel(t *testing.T) {
	home := t.TempDir()
	rollout := filepath.Join(home, "rollout.jsonl")
	lines := []string{
		`{"type":"session_meta","payload":{"id":"t1","cwd":"/home/u/p","model_provider":"openai","other":1}}`,
		`{"type":"response_item","payload":{"type":"message","text":"keep me"}}`,
		`{"type":"turn_context","payload":{"model":"old-model","reasoning_effort":"medium","collaboration_mode":{"mode":"default","settings":{"model":"old-model","reasoning_effort":"medium","developer_instructions":"x"}}}}`,
	}
	if err := os.WriteFile(rollout, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(home, "state_9.sqlite")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`CREATE TABLE threads (id TEXT PRIMARY KEY, rollout_path TEXT, model_provider TEXT, model TEXT, reasoning_effort TEXT)`,
		`INSERT INTO threads VALUES ('t1', '` + strings.ReplaceAll(rollout, `'`, `''`) + `', 'openai', 'old-model', 'medium')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	backup := filepath.Join(t.TempDir(), "backups")
	if err := UpdateThreadModel(home, backup, "t1", ModelSettings{Provider: "nsing", Model: "new-model", ReasoningEffort: "none"}); err != nil {
		t.Fatalf("UpdateThreadModel: %v", err)
	}

	db, _ = sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	defer db.Close()
	var prov, model, effort string
	if err := db.QueryRow("SELECT model_provider, COALESCE(model,''), COALESCE(reasoning_effort,'') FROM threads WHERE id='t1'").Scan(&prov, &model, &effort); err != nil {
		t.Fatal(err)
	}
	if prov != "nsing" || model != "new-model" || effort != "none" {
		t.Errorf("threads row = %s/%s/%s", prov, model, effort)
	}

	data, err := os.ReadFile(rollout)
	if err != nil {
		t.Fatal(err)
	}
	outLines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(outLines) != 3 {
		t.Fatalf("expected 3 rollout lines, got %d", len(outLines))
	}
	var meta struct {
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal([]byte(outLines[0]), &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Payload["model_provider"] != "nsing" {
		t.Errorf("meta model_provider = %v", meta.Payload["model_provider"])
	}
	if outLines[1] != lines[1] {
		t.Errorf("unrelated rollout line was changed: %s", outLines[1])
	}
	var tc struct {
		Payload struct {
			Model           string `json:"model"`
			ReasoningEffort string `json:"reasoning_effort"`
			Collaboration   struct {
				Settings struct {
					Model           string `json:"model"`
					ReasoningEffort string `json:"reasoning_effort"`
				} `json:"settings"`
			} `json:"collaboration_mode"`
		} `json:"payload"`
	}
	if err := json.Unmarshal([]byte(outLines[2]), &tc); err != nil {
		t.Fatal(err)
	}
	if tc.Payload.Model != "new-model" || tc.Payload.Collaboration.Settings.Model != "new-model" ||
		tc.Payload.ReasoningEffort != "none" || tc.Payload.Collaboration.Settings.ReasoningEffort != "none" {
		t.Errorf("turn_context not updated: %+v", tc.Payload)
	}
	entries, _ := os.ReadDir(backup)
	if len(entries) == 0 {
		t.Errorf("expected DB backup in %s", backup)
	}
}
