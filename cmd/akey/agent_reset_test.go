package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Lensi-zhang/Akey-CLI/internal/agent"
)

func TestAgentResetRemovesManagedEntry(t *testing.T) {
	application, _, _ := newTestApplication(t)
	configPath := filepath.Join(t.TempDir(), "mcp.json")
	if err := os.WriteFile(configPath, []byte(`{"mcpServers":{"managed":{"command":"akey","args":["run","--profile","dev","--","memory-mcp"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ownership := agent.NewOwnership(filepath.Join(t.TempDir(), "agent-state.json"))
	if err := application.agents.Register(agent.NewTrae(configPath, ownership)); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runTestCommand(application, "", "agent", "reset", "trae", "--yes", "--output", "json")
	if code != 0 {
		t.Fatalf("退出码 = %d, stderr = %s", code, stderr)
	}
	var result agent.ResetResult
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("JSON 无效: %v\n%s", err, stdout)
	}
	if !result.Changed || len(result.Removed) != 1 || result.Removed[0] != "managed" {
		t.Fatalf("result = %#v", result)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	var servers map[string]json.RawMessage
	if err := json.Unmarshal(root["mcpServers"], &servers); err != nil {
		t.Fatal(err)
	}
	if len(servers) != 0 {
		t.Fatalf("mcpServers = %#v", servers)
	}
}

func TestAgentResetRequiresConfirmationInNonInteractiveMode(t *testing.T) {
	application, _, _ := newTestApplication(t)
	configPath := filepath.Join(t.TempDir(), "mcp.json")
	if err := os.WriteFile(configPath, []byte(`{"mcpServers":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ownership := agent.NewOwnership(filepath.Join(t.TempDir(), "agent-state.json"))
	if err := application.agents.Register(agent.NewTrae(configPath, ownership)); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runTestCommand(application, "", "agent", "reset", "trae", "--non-interactive", "--output", "json")
	if code != 2 {
		t.Fatalf("退出码 = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	var response errorResponse
	if err := json.Unmarshal([]byte(stdout), &response); err != nil {
		t.Fatalf("错误输出不是 JSON: %v\n%s", err, stdout)
	}
	if response.Error.Code != "confirmation_required" {
		t.Fatalf("错误信息 = %+v", response.Error)
	}
}
