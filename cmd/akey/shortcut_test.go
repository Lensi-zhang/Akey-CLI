package main

import (
	"strings"
	"testing"
)

func TestAgentLauncherContentCodex(t *testing.T) {
	content := agentLauncherContent("codex", "deepseek", `C:\Users\xiaozhang\Project`, "")
	if !strings.Contains(content, "akey codex --profile deepseek") {
		t.Fatalf("codex launcher missing command:\n%s", content)
	}
	if !strings.Contains(content, `C:\Users\xiaozhang\Project`) {
		t.Fatalf("codex launcher missing workdir:\n%s", content)
	}
	if strings.Contains(content, "sk-") {
		t.Fatalf("codex launcher contains a secret-like value:\n%s", content)
	}
}

func TestAgentLauncherContentTrae(t *testing.T) {
	content := agentLauncherContent("trae", "", `C:\Users\xiaozhang\Project`, "")
	if !strings.Contains(content, "akey trae") {
		t.Fatalf("trae launcher missing command:\n%s", content)
	}
	if strings.Contains(content, "--profile") {
		t.Fatalf("trae launcher must not bind a profile:\n%s", content)
	}
	if strings.Contains(content, "sk-") {
		t.Fatalf("trae launcher contains a secret-like value:\n%s", content)
	}
}

func TestCodexIconEmbedded(t *testing.T) {
	if len(codexShortcutIcon) == 0 {
		t.Fatal("embedded codex icon is empty")
	}
}

func TestSanitizeShortcutName(t *testing.T) {
	got := sanitizeShortcutName(`Akey: Codex / deepseek?`)
	if strings.ContainsAny(got, `\/:*?"<>|`) {
		t.Fatalf("name still contains invalid characters: %s", got)
	}
	if sanitizeShortcutName("   ") != "Akey" {
		t.Fatalf("empty name fallback = %s", sanitizeShortcutName("   "))
	}
}
