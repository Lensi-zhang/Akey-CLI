package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/Lensi-zhang/Akey-CLI/internal/agent"
	"github.com/Lensi-zhang/Akey-CLI/internal/config"

	tea "github.com/charmbracelet/bubbletea"
)

func stubHelperActions() helperActions {
	return helperActions{
		openConsole:    func(string) error { return nil },
		resolveProfile: func(presetID string) (string, error) { return presetID, nil },
		saveProfile: func(input helperProfileInput) (config.Profile, error) {
			return config.Profile{ID: "profile-id", Name: input.Name, Provider: input.Preset.Provider, CredentialType: input.Preset.CredentialType, BaseURL: input.BaseURL, Model: input.Model, EnvPrefix: config.DefaultEnvPrefix}, nil
		},
		detectAgents: func() ([]agent.InstallInfo, error) { return nil, nil },
		configureAgent: func(config.Profile, string) (agent.ChangeSet, error) {
			return agent.ChangeSet{Changed: true}, nil
		},
	}
}

func updateHelperModel(t *testing.T, model helperTUIModel, message tea.Msg) helperTUIModel {
	t.Helper()
	updated, command := model.Update(message)
	return drainHelperCommand(t, updated.(helperTUIModel), command)
}

func helperRuneKey(value string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(value)}
}

func drainHelperCommand(t *testing.T, model helperTUIModel, command tea.Cmd) helperTUIModel {
	t.Helper()
	for command != nil {
		message := command()
		if _, quit := message.(tea.QuitMsg); quit {
			return model
		}
		updated, next := model.Update(message)
		model = updated.(helperTUIModel)
		command = next
	}
	return model
}

func TestHelperTUIProviderKeyboardNavigation(t *testing.T) {
	model := newHelperTUIModel(stubHelperActions(), false)
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyDown})
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.preset.ID != "volcengine-agent-plan" {
		t.Fatalf("选中 preset = %q", model.preset.ID)
	}
	if model.step != helperStepModel {
		t.Fatalf("步骤 = %v，输入队列 = %d，错误 = %v", model.step, len(model.queued), model.err)
	}
}

func TestHelperTUITypeahead(t *testing.T) {
	model := newHelperTUIModel(stubHelperActions(), false)
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyDown})
	updated, command := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated.(helperTUIModel)
	for _, message := range []tea.Msg{
		helperRuneKey("m"), helperRuneKey("o"), helperRuneKey("d"), helperRuneKey("e"), helperRuneKey("l"), tea.KeyMsg{Type: tea.KeyEnter},
		helperRuneKey(testSecret), tea.KeyMsg{Type: tea.KeyEnter}, tea.KeyMsg{Type: tea.KeyEnter},
	} {
		updated, _ = model.Update(message)
		model = updated.(helperTUIModel)
	}
	model = drainHelperCommand(t, model, command)
	if !model.done || model.err != nil || model.view.Profile != "volcengine-agent-plan" {
		t.Fatalf("预读流程状态 = step %v, pending %v, queued %d, done %v, view %+v, err %v", model.step, model.pending, len(model.queued), model.done, model.view, model.err)
	}
}

func TestHelperTUIInputValidationAndEditing(t *testing.T) {
	model := newHelperTUIModel(stubHelperActions(), false)
	model.step = helperStepCustomURL
	model.preset = config.ProviderPreset{ID: "custom", Provider: "custom", CredentialType: config.CredentialAPI}
	model.input.value = []rune("not-a-url")
	model.input.cursor = len(model.input.value)
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.step != helperStepCustomURL || model.validation == "" {
		t.Fatalf("非法 Base URL 未留在当前页: step=%v validation=%q", model.step, model.validation)
	}

	model.input.reset()
	model = updateHelperModel(t, model, helperRuneKey("https://custom.example.com/v1"))
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.step != helperStepModel || model.baseURL != "https://custom.example.com/v1" {
		t.Fatalf("合法 Base URL 未进入 Model 页: %+v", model)
	}
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.step != helperStepModel || model.validation == "" {
		t.Fatal("空 Model 未显示校验错误")
	}

	for _, key := range []tea.KeyMsg{
		helperRuneKey("模型"),
		{Type: tea.KeyLeft},
		{Type: tea.KeyBackspace},
		helperRuneKey("x"),
		{Type: tea.KeyHome},
		{Type: tea.KeyDelete},
		{Type: tea.KeyEnd},
	} {
		model = updateHelperModel(t, model, key)
	}
	if model.input.String() != "型" || model.input.cursor != 1 {
		t.Fatalf("Unicode 编辑结果 = %q，光标 = %d", model.input.String(), model.input.cursor)
	}
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.step != helperStepKey || model.profile.Model != "型" || !model.input.masked {
		t.Fatalf("Model 提交状态不正确: step=%v model=%q masked=%v", model.step, model.profile.Model, model.input.masked)
	}
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.step != helperStepKey || model.validation != "Key 不能为空" {
		t.Fatalf("空 Key 校验不符合预期: step=%v validation=%q", model.step, model.validation)
	}
}

func TestHelperTUISecretMaskedAndCleared(t *testing.T) {
	actions := stubHelperActions()
	save := actions.saveProfile
	secretSeen := ""
	actions.saveProfile = func(input helperProfileInput) (config.Profile, error) {
		secretSeen = input.Secret
		return save(input)
	}
	model := newHelperTUIModel(actions, false)
	model.step = helperStepKey
	model.preset = config.ProviderPresets()[0]
	model.profile.Model = "model"
	model.input.masked = true
	model = updateHelperModel(t, model, helperRuneKey(testSecret))
	view := model.View()
	if strings.Contains(view, testSecret) || !strings.Contains(view, strings.Repeat("*", len([]rune(testSecret)))) {
		t.Fatalf("Key 掩码不正确或泄露原文: %q", view)
	}
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if secretSeen != testSecret {
		t.Fatal("保存动作未收到原 Key")
	}
	if len(model.input.value) != 0 || strings.Contains(model.View(), testSecret) {
		t.Fatal("Key 保存后仍留在输入或 View 中")
	}
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if !model.done || model.err != nil {
		t.Fatalf("结果页退出状态不正确: done=%v err=%v", model.done, model.err)
	}
}

func TestHelperTUIConsoleWarnings(t *testing.T) {
	actions := stubHelperActions()
	actions.openConsole = func(string) error { return errors.New("open failed") }
	model := newHelperTUIModel(actions, false)
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if model.err != nil || model.step != helperStepModel || len(model.warnings) != 2 || !strings.Contains(model.warnings[1], "open failed") {
		t.Fatalf("浏览器失败未降级为 warning: step=%v warnings=%v err=%v", model.step, model.warnings, model.err)
	}

	custom := newHelperTUIModel(actions, false)
	custom.cursor = len(custom.presets) - 1
	custom = updateHelperModel(t, custom, tea.KeyMsg{Type: tea.KeyEnter})
	if custom.step != helperStepCustomURL || len(custom.warnings) != 1 || !strings.Contains(custom.warnings[0], "Custom 无预设控制台") {
		t.Fatalf("Custom 分支不符合预期: step=%v warnings=%v", custom.step, custom.warnings)
	}
}

func TestHelperTUICancelAndAgentSkip(t *testing.T) {
	model := newHelperTUIModel(stubHelperActions(), false)
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyEsc})
	if !model.done || model.err == nil || model.profile.ID != "" {
		t.Fatalf("初始化前取消不符合预期: done=%v profile=%+v err=%v", model.done, model.profile, model.err)
	}

	model = newHelperTUIModel(stubHelperActions(), false)
	model.step = helperStepAgentSelect
	model.profile = config.Profile{ID: "profile-id", Name: "volcengine"}
	model.view = helperView{Profile: model.profile.Name, Current: true}
	model.agents = []agent.InstallInfo{{Name: "alpha"}, {Name: "beta"}}
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyEsc})
	if model.err != nil || model.step != helperStepResult || model.view.AgentStatus != "skipped" || model.profile.ID != "profile-id" {
		t.Fatalf("Agent Esc 跳过不符合预期: step=%v view=%+v err=%v", model.step, model.view, model.err)
	}

	model.step = helperStepAgentConfirm
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyCtrlC})
	if !model.done || model.err == nil || model.profile.ID != "profile-id" {
		t.Fatalf("Agent Ctrl+C 中断不符合预期: done=%v profile=%+v err=%v", model.done, model.profile, model.err)
	}
}

func TestHelperTUIInterruptDuringSaveWaitsForResult(t *testing.T) {
	model := newHelperTUIModel(stubHelperActions(), false)
	model.step = helperStepSaving
	model.pending = helperOperationSaveProfile
	updated, command := model.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	model = updated.(helperTUIModel)
	if command != nil || !model.interrupt || model.done {
		t.Fatalf("保存中 Ctrl+C 不应立即退出: pending=%v interrupt=%v done=%v", model.pending, model.interrupt, model.done)
	}
	updated, command = model.Update(agentsDetectedMsg{})
	model = updated.(helperTUIModel)
	if command != nil || model.pending != helperOperationSaveProfile {
		t.Fatal("迟到或错误类型的消息改变了保存状态")
	}
	updated, command = model.Update(tea.KeyMsg{Type: tea.KeyEsc})
	model = updated.(helperTUIModel)
	if command != nil || len(model.queued) != 0 {
		t.Fatal("保存中 Esc 不应排队或退出")
	}
	updated, command = model.Update(profileSavedMsg{profile: config.Profile{ID: "profile-id", Name: "volcengine", CredentialType: config.CredentialAPI}})
	model = updated.(helperTUIModel)
	if !model.done || model.err == nil || model.view.Profile != "volcengine" || model.view.AgentStatus != "" {
		t.Fatalf("保存后的中断结果不正确: done=%v view=%+v err=%v", model.done, model.view, model.err)
	}
	if command == nil {
		t.Fatal("保存结果处理后应退出")
	}
	if _, ok := command().(tea.QuitMsg); !ok {
		t.Fatal("保存结果处理后返回的不是 Quit")
	}
}

func TestHelperTUIInterruptDuringConfigureKeepsOutcome(t *testing.T) {
	model := newHelperTUIModel(stubHelperActions(), false)
	model.step = helperStepConfiguring
	model.pending = helperOperationConfigureAgent
	model.profile = config.Profile{ID: "profile-id", Name: "volcengine"}
	model.selected = agent.InstallInfo{Name: "solo"}
	model.view = helperView{Profile: "volcengine", Agent: "solo", Current: true}
	model = updateHelperModel(t, model, tea.KeyMsg{Type: tea.KeyCtrlC})
	model = updateHelperModel(t, model, agentConfiguredMsg{changes: agent.ChangeSet{Changed: true}})
	if !model.done || model.err != nil || model.view.AgentStatus != "configured" || !model.view.Configured {
		t.Fatalf("配置完成后的中断结果不正确: done=%v view=%+v err=%v", model.done, model.view, model.err)
	}
}

func TestHelperTUIPlainViewHasNoANSI(t *testing.T) {
	model := newHelperTUIModel(stubHelperActions(), false)
	for _, step := range []helperStep{helperStepProvider, helperStepKey, helperStepAgentSelect, helperStepAgentConfirm, helperStepResult} {
		model.step = step
		model.preset = config.ProviderPresets()[0]
		model.input.masked = true
		model.input.value = []rune(testSecret)
		if view := model.View(); strings.Contains(view, "\x1b[") || strings.Contains(view, testSecret) {
			t.Fatalf("无颜色 View 包含 ANSI 或 Key: step=%v view=%q", step, view)
		}
	}
}
