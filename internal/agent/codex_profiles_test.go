package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lensi-zhang/Akey-CLI/internal/config"
)

func testCodexProfile() config.Profile {
	return config.Profile{
		Name:      "work",
		Provider:  "deepseek",
		BaseURL:   "https://api.deepseek.com",
		Model:     "deepseek-chat",
		EnvPrefix: "WORK",
	}
}

func TestCodexProfilesEnsureWritesNativeProfile(t *testing.T) {
	root := t.TempDir()
	store := NewCodexProfiles(filepath.Join(root, "codex"), filepath.Join(root, "codex-profiles.json"))
	path, changed, err := store.Ensure(testCodexProfile())
	if err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	if !changed {
		t.Fatal("first Ensure() should report a change")
	}
	if filepath.Base(path) != "akey-work.config.toml" {
		t.Fatalf("path = %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	for _, want := range []string{
		`model = "deepseek-chat"`,
		`model_provider = "akey-work"`,
		`[model_providers.akey-work]`,
		`base_url = "https://api.deepseek.com/v1"`,
		`env_key = "WORK_KEY"`,
		`wire_api = "responses"`,
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("profile missing %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "sk-") {
		t.Fatalf("profile contains a secret-like value:\n%s", content)
	}
	if _, changed, err := store.Ensure(testCodexProfile()); err != nil || changed {
		t.Fatalf("second Ensure() = changed %v, error %v", changed, err)
	}
}

func TestCodexProfilesResetRemovesManagedFile(t *testing.T) {
	root := t.TempDir()
	store := NewCodexProfiles(filepath.Join(root, "codex"), filepath.Join(root, "codex-profiles.json"))
	path, _, err := store.Ensure(testCodexProfile())
	if err != nil {
		t.Fatal(err)
	}
	result, err := store.Reset()
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if !result.Changed || len(result.Removed) != 1 || result.Removed[0] != "akey-work" {
		t.Fatalf("result = %+v", result)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("profile still exists: %v", err)
	}
}

func TestCodexProfilesResetKeepsModifiedFile(t *testing.T) {
	root := t.TempDir()
	store := NewCodexProfiles(filepath.Join(root, "codex"), filepath.Join(root, "codex-profiles.json"))
	path, _, err := store.Ensure(testCodexProfile())
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("# user edit\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	result, err := store.Reset()
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if result.Changed || len(result.Removed) != 0 {
		t.Fatalf("result = %+v", result)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].Name != "akey-work" || result.Skipped[0].Reason != "modified" {
		t.Fatalf("skipped = %+v", result.Skipped)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("modified profile should be kept: %v", err)
	}
}

func TestCodexProfileContentUsesResponses(t *testing.T) {
	profile := testCodexProfile()
	profile.Provider = "openai"
	profile.BaseURL = "https://api.openai.com/v1"
	content := codexProfileContent(profile)
	if !strings.Contains(content, `wire_api = "responses"`) {
		t.Fatalf("content = %s", content)
	}
	if strings.Contains(content, "https://api.openai.com/v1/v1") {
		t.Fatalf("base URL duplicated: %s", content)
	}
}
