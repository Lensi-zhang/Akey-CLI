package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func consoleTestModel(t *testing.T) (consoleModel, *application) {
	t.Helper()
	application, _, _ := newTestApplication(t)
	createTestProfile(t, application, "first")
	createTestProfile(t, application, "second")
	if err := application.config.Use("first"); err != nil {
		t.Fatalf("use first: %v", err)
	}
	state, err := application.config.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	return newConsoleModel(application, collectDashboard(application, state)), application
}

func sendConsoleKey(t *testing.T, model consoleModel, key tea.KeyMsg) consoleModel {
	t.Helper()
	updated, _ := model.Update(key)
	result, ok := updated.(consoleModel)
	if !ok {
		t.Fatalf("unexpected model type %T", updated)
	}
	return result
}

func TestSplitConsoleCommand(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{`echo hi`, "echo|hi"},
		{`python "my app.py" --flag`, "python|my app.py|--flag"},
		{`cmd 'a b'`, "cmd|a b"},
		{`C:\Tools\app.exe --flag`, `C:\Tools\app.exe|--flag`},
	}
	for _, item := range cases {
		parts, err := splitConsoleCommand(item.input)
		if err != nil {
			t.Fatalf("%q: %v", item.input, err)
		}
		if strings.Join(parts, "|") != item.want {
			t.Fatalf("%q = %v", item.input, parts)
		}
	}
	if _, err := splitConsoleCommand(`echo "unclosed`); err == nil {
		t.Fatal("unclosed quote should fail")
	}
	if _, err := splitConsoleCommand("   "); err == nil {
		t.Fatal("empty command should fail")
	}
}

func TestConsoleDashboardNavigation(t *testing.T) {
	model, _ := consoleTestModel(t)
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.page != consolePageProfiles {
		t.Fatalf("page = %d", model.page)
	}
	if len(model.profiles) != 2 {
		t.Fatalf("profiles = %d", len(model.profiles))
	}
}

func TestConsoleProfileUse(t *testing.T) {
	model, application := consoleTestModel(t)
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyDown})
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	current, err := application.config.Current()
	if err != nil {
		t.Fatalf("current: %v", err)
	}
	if current.Name != "second" {
		t.Fatalf("current = %s", current.Name)
	}
}

func TestConsoleRunCommand(t *testing.T) {
	model, _ := consoleTestModel(t)
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyDown})
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyDown})
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.page != consolePageRun {
		t.Fatalf("page = %d", model.page)
	}
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("echo hi")})
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	want := "run --profile first -- echo hi"
	if strings.Join(model.selected, " ") != want {
		t.Fatalf("selected = %v", model.selected)
	}
	if !model.done {
		t.Fatal("run should quit the console")
	}
}

func TestConsoleMaskedKey(t *testing.T) {
	model, _ := consoleTestModel(t)
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	if model.page != consolePageAuth {
		t.Fatalf("page = %d", model.page)
	}
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("sk-secret-value")})
	output := model.View()
	if strings.Contains(output, "sk-secret-value") {
		t.Fatalf("secret leaked in view:\n%s", output)
	}
	if !strings.Contains(output, "****") {
		t.Fatalf("mask missing:\n%s", output)
	}
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyEsc})
	if model.page != consolePageProfiles {
		t.Fatalf("page = %d", model.page)
	}
	if model.input.String() != "" {
		t.Fatal("input should be cleared")
	}
}

func TestConsoleConfirmDelete(t *testing.T) {
	model, _ := consoleTestModel(t)
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	if model.page != consolePageConfirm {
		t.Fatalf("page = %d", model.page)
	}
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	want := "profile delete first --yes"
	if strings.Join(model.selected, " ") != want {
		t.Fatalf("selected = %v", model.selected)
	}
}

func TestConsoleQuit(t *testing.T) {
	model, _ := consoleTestModel(t)
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if !model.done {
		t.Fatal("q should quit")
	}
}

func findConsoleClickTarget(t *testing.T, model consoleModel, kind consoleClickKind, index int) consoleClickTarget {
	t.Helper()
	for _, target := range model.clickTargets() {
		if target.kind == kind && (kind == consoleClickConfirm || kind == consoleClickCancel || target.index == index) {
			return target
		}
	}
	t.Fatalf("click target not found: kind=%d index=%d", kind, index)
	return consoleClickTarget{}
}

func plainConsoleModel(t *testing.T) (consoleModel, *application) {
	model, application := consoleTestModel(t)
	application.noColor = true
	model.styles = newDashboardStyles(false)
	return model, application
}

func TestConsoleMouseMenu(t *testing.T) {
	model, _ := plainConsoleModel(t)
	target := findConsoleClickTarget(t, model, consoleClickMenu, 1)
	updated, _ := model.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 3, Y: target.line})
	model = updated.(consoleModel)
	if model.page != consolePageAgents {
		t.Fatalf("page = %d", model.page)
	}
}

func TestConsoleMouseWheel(t *testing.T) {
	model, _ := plainConsoleModel(t)
	updated, _ := model.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	model = updated.(consoleModel)
	if model.cursor != 1 {
		t.Fatalf("cursor = %d", model.cursor)
	}
}

func TestConsoleMouseProfileActivate(t *testing.T) {
	model, application := plainConsoleModel(t)
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	target := findConsoleClickTarget(t, model, consoleClickProfile, 1)
	updated, _ := model.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 3, Y: target.line})
	model = updated.(consoleModel)
	if model.cursor != 1 {
		t.Fatalf("cursor = %d", model.cursor)
	}
	updated, _ = model.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 3, Y: target.line})
	model = updated.(consoleModel)
	current, err := application.config.Current()
	if err != nil {
		t.Fatalf("current: %v", err)
	}
	if current.Name != "second" {
		t.Fatalf("current = %s", current.Name)
	}
}

func TestConsoleMouseConfirm(t *testing.T) {
	model, _ := plainConsoleModel(t)
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	model = sendConsoleKey(t, model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	target := findConsoleClickTarget(t, model, consoleClickConfirm, 0)
	updated, _ := model.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 3, Y: target.line})
	model = updated.(consoleModel)
	if strings.Join(model.selected, " ") != "profile delete first --yes" {
		t.Fatalf("selected = %v", model.selected)
	}
}

func TestConsolePlainViewHasNoANSI(t *testing.T) {
	model, application := consoleTestModel(t)
	application.noColor = true
	model.styles = newDashboardStyles(false)
	if strings.Contains(model.View(), "\x1b[") {
		t.Fatal("plain view contains ANSI")
	}
}
