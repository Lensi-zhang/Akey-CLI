package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lensi-zhang/Akey-CLI/internal/config"
	"github.com/Lensi-zhang/Akey-CLI/internal/mcp"
)

// TestMain 将默认托管状态隔离到临时目录，避免测试写入真实用户目录。
func TestMain(m *testing.M) {
	directory, err := os.MkdirTemp("", "akey-agent-state-*")
	if err != nil {
		panic(err)
	}
	ownershipPathResolver = func() (string, error) {
		return filepath.Join(directory, "agent-state.json"), nil
	}
	code := m.Run()
	_ = os.RemoveAll(directory)
	os.Exit(code)
}

func newTestOwnership(t *testing.T) *Ownership {
	t.Helper()
	return NewOwnership(filepath.Join(t.TempDir(), "agent-state.json"))
}

func TestConfigureCreatesContainerAndResetRemovesIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	adapter := NewTrae(path, newTestOwnership(t))
	if _, err := adapter.Configure(config.Profile{Name: "dev"}); err != nil {
		t.Fatalf("Configure() error = %v", err)
	}
	result, err := adapter.Reset()
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if !result.Changed || len(result.Removed) != 0 {
		t.Fatalf("Reset() = %#v", result)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(mustReadFile(t, path), &root); err != nil {
		t.Fatal(err)
	}
	if _, exists := root["mcpServers"]; exists {
		t.Fatalf("akey 创建的 mcpServers 容器未清理: %s", mustReadFile(t, path))
	}
}

func TestResetRemovesUnmodifiedManagedEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	adapter := NewTrae(path, newTestOwnership(t))
	server, err := mcp.Custom("custom", "custom-mcp", []string{"--safe"}, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.AddMCP(config.Profile{Name: "dev"}, server); err != nil {
		t.Fatalf("AddMCP() error = %v", err)
	}
	result, err := adapter.Reset()
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if !result.Changed || len(result.Removed) != 1 || result.Removed[0] != "custom" {
		t.Fatalf("Reset() = %#v", result)
	}
	document, err := adapter.ListMCP()
	if err != nil {
		t.Fatal(err)
	}
	if len(document.MCPServers) != 0 {
		t.Fatalf("mcpServers = %#v", document.MCPServers)
	}
}

func TestResetKeepsEntryModifiedByUser(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	adapter := NewTrae(path, newTestOwnership(t))
	server, err := mcp.Custom("custom", "custom-mcp", nil, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.AddMCP(config.Profile{Name: "dev"}, server); err != nil {
		t.Fatalf("AddMCP() error = %v", err)
	}
	rewriteManagedEntry(t, path, "custom", func(entry map[string]json.RawMessage) {
		entry["args"] = json.RawMessage(`["run","--profile","dev","--","custom-mcp","--user-flag"]`)
	})
	result, err := adapter.Reset()
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if result.Changed || len(result.Removed) != 0 {
		t.Fatalf("Reset() = %#v", result)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].Name != "custom" || result.Skipped[0].Reason != "modified" {
		t.Fatalf("skipped = %#v", result.Skipped)
	}
	document, err := adapter.ListMCP()
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := document.MCPServers["custom"]; !exists {
		t.Fatal("用户修改过的条目被误删")
	}
}

func TestResetKeepsEntryWithExtraFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	adapter := NewTrae(path, newTestOwnership(t))
	server, err := mcp.Custom("custom", "custom-mcp", nil, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.AddMCP(config.Profile{Name: "dev"}, server); err != nil {
		t.Fatalf("AddMCP() error = %v", err)
	}
	rewriteManagedEntry(t, path, "custom", func(entry map[string]json.RawMessage) {
		entry["env"] = json.RawMessage(`{"USER_SETTING":"keep"}`)
	})
	result, err := adapter.Reset()
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if result.Changed || len(result.Skipped) != 1 {
		t.Fatalf("Reset() = %#v", result)
	}
}

func TestResetRemovesLegacyManagedEntryWithoutRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	mustWriteFile(t, path, []byte(`{"mcpServers":{"legacy":{"command":"akey","args":["run","--profile","dev","--","memory-mcp"]}}}`))
	adapter := NewTrae(path, newTestOwnership(t))
	result, err := adapter.Reset()
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if !result.Changed || len(result.Removed) != 1 || result.Removed[0] != "legacy" {
		t.Fatalf("Reset() = %#v", result)
	}
	document, err := adapter.ListMCP()
	if err != nil {
		t.Fatal(err)
	}
	if len(document.MCPServers) != 0 {
		t.Fatalf("mcpServers = %#v", document.MCPServers)
	}
}

func TestResetKeepsPreexistingContainer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	mustWriteFile(t, path, []byte(`{"mcpServers":{}}`))
	adapter := NewTrae(path, newTestOwnership(t))
	server, err := mcp.Custom("custom", "custom-mcp", nil, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.AddMCP(config.Profile{Name: "dev"}, server); err != nil {
		t.Fatalf("AddMCP() error = %v", err)
	}
	result, err := adapter.Reset()
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if !result.Changed {
		t.Fatalf("Reset() = %#v", result)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(mustReadFile(t, path), &root); err != nil {
		t.Fatal(err)
	}
	if _, exists := root["mcpServers"]; !exists {
		t.Fatal("用户原有的 mcpServers 容器被误删")
	}
}

func TestCodexResetRemovesUnmodifiedAndKeepsModified(t *testing.T) {
	listOutput := []byte(`[
  {"name":"managed","command":"akey","args":["run","--profile","dev","--","custom-mcp"]},
  {"name":"edited","command":"akey","args":["run","--profile","dev","--","other-mcp"]}
]`)
	managedGet := []byte(`{"name":"managed","config":{"command":"akey","args":["run","--profile","dev","--","custom-mcp"]}}`)
	editedGet := []byte(`{"name":"edited","config":{"command":"akey","args":["run","--profile","dev","--","other-mcp"]}}`)
	runner := &fakeCommandRunner{path: "/fake/codex", responses: map[string]runnerResponse{
		codexKey("mcp", "list", "--json"):           {output: listOutput},
		codexKey("mcp", "get", "managed", "--json"): {output: managedGet},
		codexKey("mcp", "get", "edited", "--json"):  {output: editedGet},
		codexKey("mcp", "remove", "managed"):        {output: []byte(`{}`)},
	}}
	store := newTestOwnership(t)
	managedEntry := mcp.Entry{Command: "akey", Args: []string{"run", "--profile", "dev", "--", "custom-mcp"}}
	managedFingerprint, err := entryFingerprint(managedEntry)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.recordServer("codex", "", "managed", managedFingerprint, "dev"); err != nil {
		t.Fatal(err)
	}
	editedFingerprint, err := entryFingerprint(mcp.Entry{Command: "akey", Args: []string{"run", "--profile", "dev", "--", "other-mcp", "--old"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.recordServer("codex", "", "edited", editedFingerprint, "dev"); err != nil {
		t.Fatal(err)
	}
	result, err := NewCodex(runner, store).Reset()
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if len(result.Removed) != 1 || result.Removed[0] != "managed" {
		t.Fatalf("removed = %#v", result.Removed)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].Name != "edited" {
		t.Fatalf("skipped = %#v", result.Skipped)
	}
	removedEdited := false
	for _, call := range runner.calls {
		if len(call.args) == 3 && call.args[0] == "mcp" && call.args[1] == "remove" && call.args[2] == "edited" {
			removedEdited = true
		}
	}
	if removedEdited {
		t.Fatal("用户修改过的 Codex 条目被误删")
	}
}

func TestTraeToleratesHTTPEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	content := `{"mcpServers":{"GitHub":{"type":"http","url":"https://example.invalid/mcp"}}}`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	adapter := NewTrae(path, newTestOwnership(t))
	document, err := adapter.ListMCP()
	if err != nil {
		t.Fatalf("ListMCP() error = %v", err)
	}
	if len(document.MCPServers) != 0 {
		t.Fatalf("HTTP entry should be skipped: %+v", document.MCPServers)
	}
	status, err := adapter.Status()
	if err != nil {
		t.Fatalf("Status() error = %v", err)
	}
	if !status.Installed {
		t.Fatal("Trae with an existing config should be detected")
	}
	if status.MCPCount != 0 {
		t.Fatalf("HTTP-only config must not report managed MCP entries: %+v", status)
	}
}

func TestCodexStatusSupportsTransportShape(t *testing.T) {
	listOutput := []byte(`[{"name":"managed","enabled":true,"transport":{"type":"stdio","command":"akey","args":["run","--profile","dev","--","custom-mcp"]}}]`)
	runner := &fakeCommandRunner{path: "/fake/codex", responses: map[string]runnerResponse{
		codexKey("mcp", "list", "--json"): {output: listOutput},
	}}
	status, err := NewCodex(runner, newTestOwnership(t)).Status()
	if err != nil {
		t.Fatalf("Status() error = %v", err)
	}
	if !status.Configured || status.MCPCount != 1 {
		t.Fatalf("status = %+v", status)
	}
	if len(status.Profiles) != 1 || status.Profiles[0] != "dev" {
		t.Fatalf("profiles = %#v", status.Profiles)
	}
}

func TestCodexResetSupportsTransportShape(t *testing.T) {
	listOutput := []byte(`[
  {"name":"managed","transport":{"type":"stdio","command":"akey","args":["run","--profile","dev","--","custom-mcp"]}},
  {"name":"with-env","transport":{"type":"stdio","command":"akey","args":["run","--profile","dev","--","other-mcp"],"env":{"KEEP":"1"}}}
]`)
	managedGet := []byte(`{"name":"managed","transport":{"type":"stdio","command":"akey","args":["run","--profile","dev","--","custom-mcp"]}}`)
	envGet := []byte(`{"name":"with-env","transport":{"type":"stdio","command":"akey","args":["run","--profile","dev","--","other-mcp"],"env":{"KEEP":"1"}}}`)
	runner := &fakeCommandRunner{path: "/fake/codex", responses: map[string]runnerResponse{
		codexKey("mcp", "list", "--json"):            {output: listOutput},
		codexKey("mcp", "get", "managed", "--json"):  {output: managedGet},
		codexKey("mcp", "get", "with-env", "--json"): {output: envGet},
		codexKey("mcp", "remove", "managed"):         {output: []byte(`{}`)},
	}}
	store := newTestOwnership(t)
	for _, name := range []string{"managed", "with-env"} {
		fingerprint, err := entryFingerprint(mcp.Entry{Command: "akey", Args: []string{"run", "--profile", "dev", "--", map[string]string{"managed": "custom-mcp", "with-env": "other-mcp"}[name]}})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.recordServer("codex", "", name, fingerprint, "dev"); err != nil {
			t.Fatal(err)
		}
	}
	result, err := NewCodex(runner, store).Reset()
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if len(result.Removed) != 1 || result.Removed[0] != "managed" {
		t.Fatalf("removed = %#v", result.Removed)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].Name != "with-env" {
		t.Fatalf("skipped = %#v", result.Skipped)
	}
}

func TestTraeConfigCandidates(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	appData := filepath.Join(t.TempDir(), "appdata")
	candidates := traeConfigCandidates(home, appData)
	want := []string{
		filepath.Join(appData, "Trae CN", "User", "mcp.json"),
		filepath.Join(appData, "Trae", "User", "mcp.json"),
		filepath.Join(home, ".trae", "mcp.json"),
	}
	if len(candidates) != len(want) {
		t.Fatalf("candidates = %#v", candidates)
	}
	for index := range want {
		if candidates[index] != want[index] {
			t.Fatalf("candidates = %#v", candidates)
		}
	}
	if fallback := traeConfigCandidates(home, ""); len(fallback) != 1 || fallback[0] != want[2] {
		t.Fatalf("fallback = %#v", fallback)
	}
}

func codexKey(args ...string) string {
	return strings.Join(args, "\x00")
}

func rewriteManagedEntry(t *testing.T, path, name string, mutate func(map[string]json.RawMessage)) {
	t.Helper()
	var root map[string]json.RawMessage
	if err := json.Unmarshal(mustReadFile(t, path), &root); err != nil {
		t.Fatal(err)
	}
	var servers map[string]json.RawMessage
	if err := json.Unmarshal(root["mcpServers"], &servers); err != nil {
		t.Fatal(err)
	}
	var entry map[string]json.RawMessage
	if err := json.Unmarshal(servers[name], &entry); err != nil {
		t.Fatal(err)
	}
	mutate(entry)
	rawEntry, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	servers[name] = rawEntry
	rawServers, err := json.Marshal(servers)
	if err != nil {
		t.Fatal(err)
	}
	root["mcpServers"] = rawServers
	output, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, path, output)
}
