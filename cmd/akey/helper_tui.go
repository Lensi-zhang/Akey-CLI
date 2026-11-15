package main

import (
	"fmt"
	"strings"

	"github.com/Lensi-zhang/Akey-CLI/internal/agent"
	"github.com/Lensi-zhang/Akey-CLI/internal/apperr"
	"github.com/Lensi-zhang/Akey-CLI/internal/config"
	"github.com/Lensi-zhang/Akey-CLI/internal/validate"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type helperStep int

const (
	helperStepProvider helperStep = iota
	helperStepConsole
	helperStepCustomURL
	helperStepModel
	helperStepKey
	helperStepSaving
	helperStepDetecting
	helperStepAgentSelect
	helperStepAgentConfirm
	helperStepConfiguring
	helperStepResult
)

type helperOperation int

const (
	helperOperationNone helperOperation = iota
	helperOperationOpenConsole
	helperOperationResolveName
	helperOperationSaveProfile
	helperOperationDetectAgents
	helperOperationConfigureAgent
)

type helperInput struct {
	value  []rune
	cursor int
	masked bool
}

func (input helperInput) String() string { return string(input.value) }

func (input *helperInput) reset() {
	input.value = nil
	input.cursor = 0
}

func (input *helperInput) insert(runes []rune) {
	updated := make([]rune, 0, len(input.value)+len(runes))
	updated = append(updated, input.value[:input.cursor]...)
	updated = append(updated, runes...)
	updated = append(updated, input.value[input.cursor:]...)
	input.value = updated
	input.cursor += len(runes)
}

func (input *helperInput) backspace() {
	if input.cursor == 0 {
		return
	}
	input.value = append(input.value[:input.cursor-1], input.value[input.cursor:]...)
	input.cursor--
}

func (input *helperInput) delete() {
	if input.cursor >= len(input.value) {
		return
	}
	input.value = append(input.value[:input.cursor], input.value[input.cursor+1:]...)
}

func (input helperInput) View() string {
	visible := input.value
	if input.masked {
		visible = []rune(strings.Repeat("*", len(input.value)))
	}
	cursor := input.cursor
	if cursor > len(visible) {
		cursor = len(visible)
	}
	return string(visible[:cursor]) + "▏" + string(visible[cursor:])
}

type helperActions struct {
	openConsole    func(string) error
	resolveProfile func(string) (string, error)
	saveProfile    func(helperProfileInput) (config.Profile, error)
	detectAgents   func() ([]agent.InstallInfo, error)
	configureAgent func(config.Profile, string) (agent.ChangeSet, error)
}

type helperQueuedKeyMsg struct{ key tea.KeyMsg }
type consoleOpenedMsg struct{ err error }
type profileNameResolvedMsg struct {
	name string
	err  error
}
type profileSavedMsg struct {
	profile config.Profile
	err     error
}
type agentsDetectedMsg struct {
	items []agent.InstallInfo
	err   error
}
type agentConfiguredMsg struct {
	changes agent.ChangeSet
	err     error
}

type helperNotice struct {
	success bool
	text    string
}

type helperTUIModel struct {
	step       helperStep
	pending    helperOperation
	actions    helperActions
	styles     helperTUIStyles
	presets    []config.ProviderPreset
	preset     config.ProviderPreset
	cursor     int
	input      helperInput
	baseURL    string
	profile    config.Profile
	view       helperView
	agents     []agent.InstallInfo
	selected   agent.InstallInfo
	confirm    int
	queued     []tea.KeyMsg
	resuming   bool
	interrupt  bool
	done       bool
	err        error
	validation string
	warnings   []string
	notices    []helperNotice
}

type helperTUIStyles struct {
	title    lipgloss.Style
	selected lipgloss.Style
	hint     lipgloss.Style
	failure  lipgloss.Style
}

func newHelperTUIStyles(color bool) helperTUIStyles {
	styles := helperTUIStyles{
		title:    lipgloss.NewStyle(),
		selected: lipgloss.NewStyle(),
		hint:     lipgloss.NewStyle(),
		failure:  lipgloss.NewStyle(),
	}
	if color {
		styles.title = styles.title.Bold(true).Foreground(lipgloss.Color("6"))
		styles.selected = styles.selected.Foreground(lipgloss.Color("2"))
		styles.hint = styles.hint.Foreground(lipgloss.Color("8"))
		styles.failure = styles.failure.Foreground(lipgloss.Color("1"))
	}
	return styles
}

func newHelperTUIModel(actions helperActions, color bool) helperTUIModel {
	return helperTUIModel{
		step:    helperStepProvider,
		actions: actions,
		styles:  newHelperTUIStyles(color),
		presets: config.ProviderPresets(),
	}
}

func defaultHelperActions(application *application) helperActions {
	return helperActions{
		openConsole:    application.openURL,
		resolveProfile: func(presetID string) (string, error) { return nextHelperProfileName(application, presetID) },
		saveProfile:    func(input helperProfileInput) (config.Profile, error) { return saveHelperProfile(application, input) },
		detectAgents:   func() ([]agent.InstallInfo, error) { return detectAgents(application) },
		configureAgent: func(profile config.Profile, name string) (agent.ChangeSet, error) {
			adapter, err := getAdapter(application, name)
			if err != nil {
				return agent.ChangeSet{}, err
			}
			return adapter.Configure(profile)
		},
	}
}

func (model helperTUIModel) Init() tea.Cmd { return nil }

func (model helperTUIModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case helperQueuedKeyMsg:
		model.resuming = false
		if model.pending != helperOperationNone {
			model.queued = append([]tea.KeyMsg{message.key}, model.queued...)
			return model, nil
		}
		return model.updateKey(message.key)
	case tea.KeyMsg:
		if message.Type == tea.KeyCtrlC {
			return model.handleInterrupt()
		}
		if model.pending != helperOperationNone || model.resuming || len(model.queued) > 0 {
			if message.Type == tea.KeyEsc && (model.step == helperStepSaving || model.step == helperStepConfiguring) {
				return model, nil
			}
			model.queued = append(model.queued, message)
			return model, nil
		}
		return model.updateKey(message)
	case consoleOpenedMsg:
		if model.pending != helperOperationOpenConsole {
			return model, nil
		}
		model.pending = helperOperationNone
		if message.err != nil {
			model.warnings = append(model.warnings, fmt.Sprintf("无法自动打开浏览器，请手动访问上述地址：%v", message.err))
		}
		if model.interrupt {
			return model.fail(helperCanceledError())
		}
		model.step = helperStepModel
		return model.resume(nil)
	case profileNameResolvedMsg:
		if model.pending != helperOperationResolveName {
			return model, nil
		}
		model.pending = helperOperationNone
		if message.err != nil {
			return model.fail(message.err)
		}
		if model.interrupt {
			return model.fail(helperCanceledError())
		}
		secret := model.input.String()
		input := helperProfileInput{
			Name:    message.name,
			Preset:  model.preset,
			BaseURL: model.baseURL,
			Model:   model.profile.Model,
			Secret:  secret,
		}
		model.input.reset()
		model.pending = helperOperationSaveProfile
		return model, func() tea.Msg {
			profile, err := model.actions.saveProfile(input)
			return profileSavedMsg{profile: profile, err: err}
		}
	case profileSavedMsg:
		if model.pending != helperOperationSaveProfile {
			return model, nil
		}
		model.pending = helperOperationNone
		if message.err != nil {
			return model.fail(message.err)
		}
		model.profile = message.profile
		model.view = helperView{Profile: message.profile.Name, CredentialType: message.profile.CredentialType, Current: true}
		model.notices = append(model.notices, helperNotice{success: true, text: fmt.Sprintf("Profile %s（%s）与 Key 已创建，并设为默认环境", message.profile.Name, message.profile.CredentialType)})
		if model.interrupt {
			return model.fail(helperPartialError("Agent 初始化已中断", errInputCanceled))
		}
		model.step = helperStepDetecting
		model.pending = helperOperationDetectAgents
		return model, func() tea.Msg {
			items, err := model.actions.detectAgents()
			return agentsDetectedMsg{items: items, err: err}
		}
	case agentsDetectedMsg:
		if model.pending != helperOperationDetectAgents {
			return model, nil
		}
		model.pending = helperOperationNone
		if message.err != nil {
			return model.fail(helperPartialError("Agent 检测失败", message.err))
		}
		if model.interrupt {
			return model.fail(helperPartialError("Agent 初始化已中断", errInputCanceled))
		}
		model.agents = helperAgentCandidates(message.items)
		switch len(model.agents) {
		case 0:
			model.view.AgentStatus = "not_detected"
			model.notices = append(model.notices, helperNotice{text: "未检测到支持的 Agent；可稍后执行 akey agent detect，或使用 akey run -- <command>"})
			model.step = helperStepResult
			return model.resume(nil)
		case 1:
			model.selected = model.agents[0]
			model.view.Agent = model.selected.Name
			return model.selectAgent()
		default:
			model.step = helperStepAgentSelect
			model.cursor = 0
			return model.resume(nil)
		}
	case agentConfiguredMsg:
		if model.pending != helperOperationConfigureAgent {
			return model, nil
		}
		model.pending = helperOperationNone
		if message.err != nil {
			return model.fail(helperPartialError("Agent 基础初始化失败", message.err))
		}
		model.view.Configured = true
		if message.changes.Changed {
			model.view.AgentStatus = "configured"
			model.notices = append(model.notices, helperNotice{success: true, text: fmt.Sprintf("Agent %s 基础配置已初始化", model.selected.Name)})
		} else {
			model.view.AgentStatus = "unchanged"
			model.notices = append(model.notices, helperNotice{text: fmt.Sprintf("Agent %s 现有配置无需变更", model.selected.Name)})
		}
		model.step = helperStepResult
		if model.interrupt {
			model.done = true
			return model, tea.Quit
		}
		return model.resume(nil)
	}
	return model, nil
}

func (model helperTUIModel) updateKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch model.step {
	case helperStepProvider:
		switch key.Type {
		case tea.KeyUp:
			model.moveCursor(-1, len(model.presets))
		case tea.KeyDown:
			model.moveCursor(1, len(model.presets))
		case tea.KeyRunes:
			switch key.String() {
			case "k":
				model.moveCursor(-1, len(model.presets))
			case "j":
				model.moveCursor(1, len(model.presets))
			}
		case tea.KeyEnter, tea.KeyTab:
			model.preset = model.presets[model.cursor]
			model.baseURL = model.preset.BaseURL
			model.validation = ""
			if model.preset.ID == "custom" {
				model.warnings = append(model.warnings, "Custom 无预设控制台，请手动打开你的服务商控制台。")
				model.step = helperStepCustomURL
				model.input.reset()
				return model.resume(nil)
			}
			model.warnings = append(model.warnings, "正在打开官方控制台："+model.preset.ConsoleURL)
			model.step = helperStepConsole
			model.pending = helperOperationOpenConsole
			return model, func() tea.Msg {
				return consoleOpenedMsg{err: model.actions.openConsole(model.preset.ConsoleURL)}
			}
		case tea.KeyEsc:
			return model.fail(helperCanceledError())
		}
	case helperStepCustomURL, helperStepModel, helperStepKey:
		switch key.Type {
		case tea.KeyEnter:
			value := model.input.String()
			switch model.step {
			case helperStepCustomURL:
				value = strings.TrimSpace(value)
				if err := validate.BaseURL(value); err != nil {
					model.validation = err.Error()
					return model.resume(nil)
				}
				model.baseURL = value
				model.step = helperStepModel
			case helperStepModel:
				value = strings.TrimSpace(value)
				if value == "" {
					model.validation = "Model 或 Endpoint ID 不能为空"
					return model.resume(nil)
				}
				model.profile.Model = value
				model.step = helperStepKey
			case helperStepKey:
				if value == "" {
					model.validation = "Key 不能为空"
					return model.resume(nil)
				}
				model.step = helperStepSaving
				model.pending = helperOperationResolveName
				model.validation = ""
				return model, func() tea.Msg {
					name, err := model.actions.resolveProfile(model.preset.ID)
					return profileNameResolvedMsg{name: name, err: err}
				}
			}
			model.input.reset()
			model.input.masked = model.step == helperStepKey
			model.validation = ""
			return model.resume(nil)
		case tea.KeyEsc:
			return model.fail(helperCanceledError())
		default:
			model.updateInput(key)
		}
	case helperStepAgentSelect:
		switch key.Type {
		case tea.KeyUp:
			model.moveCursor(-1, len(model.agents))
		case tea.KeyDown:
			model.moveCursor(1, len(model.agents))
		case tea.KeyRunes:
			switch key.String() {
			case "k":
				model.moveCursor(-1, len(model.agents))
			case "j":
				model.moveCursor(1, len(model.agents))
			}
		case tea.KeyEnter, tea.KeyTab:
			model.selected = model.agents[model.cursor]
			model.view.Agent = model.selected.Name
			return model.selectAgent()
		case tea.KeyEsc:
			model.skipAgent()
			return model.resume(nil)
		}
	case helperStepAgentConfirm:
		switch key.Type {
		case tea.KeyUp, tea.KeyDown, tea.KeyTab:
			model.confirm = 1 - model.confirm
		case tea.KeyRunes:
			if key.String() == "k" || key.String() == "j" {
				model.confirm = 1 - model.confirm
			}
		case tea.KeyEnter:
			if model.confirm == 1 {
				model.skipAgent()
				return model.resume(nil)
			}
			model.step = helperStepConfiguring
			model.pending = helperOperationConfigureAgent
			return model, func() tea.Msg {
				changes, err := model.actions.configureAgent(model.profile, model.selected.Name)
				return agentConfiguredMsg{changes: changes, err: err}
			}
		case tea.KeyEsc:
			model.skipAgent()
			return model.resume(nil)
		}
	case helperStepResult:
		if key.Type == tea.KeyEnter || key.Type == tea.KeyEsc {
			model.done = true
			return model, tea.Quit
		}
	}
	return model.resume(nil)
}

func (model *helperTUIModel) updateInput(key tea.KeyMsg) {
	switch key.Type {
	case tea.KeyLeft:
		if model.input.cursor > 0 {
			model.input.cursor--
		}
	case tea.KeyRight:
		if model.input.cursor < len(model.input.value) {
			model.input.cursor++
		}
	case tea.KeyHome:
		model.input.cursor = 0
	case tea.KeyEnd:
		model.input.cursor = len(model.input.value)
	case tea.KeyBackspace:
		model.input.backspace()
	case tea.KeyDelete:
		model.input.delete()
	case tea.KeyRunes:
		model.input.insert(key.Runes)
	}
	model.validation = ""
}

func (model *helperTUIModel) moveCursor(delta, length int) {
	if length == 0 {
		return
	}
	model.cursor = (model.cursor + delta + length) % length
}

func (model helperTUIModel) selectAgent() (tea.Model, tea.Cmd) {
	if model.selected.Name == "codex" {
		model.view.AgentStatus = "not_required"
		model.notices = append(model.notices, helperNotice{text: "Codex 无需独立全局配置，未修改任何文件；MCP 可通过 akey agent mcp 管理"})
		model.step = helperStepResult
		return model.resume(nil)
	}
	model.step = helperStepAgentConfirm
	model.confirm = 1
	return model.resume(nil)
}

func (model *helperTUIModel) skipAgent() {
	model.view.AgentStatus = "skipped"
	model.notices = append(model.notices, helperNotice{text: "已跳过 Agent 基础初始化；Profile 与 Key 保持不变"})
	model.step = helperStepResult
}

func (model helperTUIModel) handleInterrupt() (tea.Model, tea.Cmd) {
	if model.done || model.step == helperStepResult {
		model.done = true
		return model, tea.Quit
	}
	if model.pending != helperOperationNone {
		model.interrupt = true
		return model, nil
	}
	if model.profile.ID != "" {
		return model.fail(helperPartialError("Agent 初始化已中断", errInputCanceled))
	}
	return model.fail(helperCanceledError())
}

func (model helperTUIModel) fail(err error) (tea.Model, tea.Cmd) {
	model.err = err
	model.done = true
	model.input.reset()
	return model, tea.Quit
}

func (model helperTUIModel) resume(command tea.Cmd) (tea.Model, tea.Cmd) {
	if model.done || model.pending != helperOperationNone || model.resuming || len(model.queued) == 0 {
		return model, command
	}
	key := model.queued[0]
	model.queued = model.queued[1:]
	model.resuming = true
	queued := func() tea.Msg { return helperQueuedKeyMsg{key: key} }
	if command == nil {
		return model, queued
	}
	return model, tea.Batch(command, queued)
}

func helperCanceledError() error {
	return apperr.NewCanceled("helper_canceled", "向导已取消", "未创建 Profile、Key 或 Agent 配置")
}

func (model helperTUIModel) View() string {
	var lines []string
	lines = append(lines, model.styles.title.Render("Akey 初始化向导"))
	switch model.step {
	case helperStepProvider:
		lines = append(lines, "", "请选择服务商与 Key 类型：")
		for index, preset := range model.presets {
			prefix := "  "
			if index == model.cursor {
				prefix = "› "
			}
			line := prefix + preset.Name
			if index == model.cursor {
				line = model.styles.selected.Render(line)
			}
			lines = append(lines, line)
		}
		lines = append(lines, "", model.styles.hint.Render("↑/↓ 选择 · Enter 确认 · Esc 取消"))
	case helperStepConsole:
		lines = append(lines, "", "正在打开官方控制台：", model.preset.ConsoleURL)
	case helperStepCustomURL:
		lines = append(lines, "", "Base URL（OpenAI 兼容接口）", model.input.View())
	case helperStepModel:
		lines = append(lines, "", "Model 或 Endpoint ID（从服务商控制台复制）", model.input.View())
	case helperStepKey:
		lines = append(lines, "", helperSecretLabel(model.preset.CredentialType), model.input.View())
	case helperStepSaving:
		lines = append(lines, "", "正在创建 Profile、保存 Key 并设置默认环境…")
	case helperStepDetecting:
		lines = append(lines, "", "正在检测本机 Agent…")
	case helperStepAgentSelect:
		lines = append(lines, "", "检测到多个 Agent，请选择要初始化的目标：")
		for index, info := range model.agents {
			prefix := "  "
			if index == model.cursor {
				prefix = "› "
			}
			line := prefix + info.Name
			if index == model.cursor {
				line = model.styles.selected.Render(line)
			}
			lines = append(lines, line)
		}
		lines = append(lines, "", model.styles.hint.Render("↑/↓ 选择 · Enter 确认 · Esc 跳过"))
	case helperStepAgentConfirm:
		lines = append(lines, "", fmt.Sprintf("将为 %s 执行 Agent 基础初始化：%s", model.selected.Name, model.selected.ConfigPath), "该操作只初始化 mcpServers，不会绑定模型或写入 API Key。", "")
		for index, label := range []string{"初始化", "跳过"} {
			prefix := "  "
			if index == model.confirm {
				prefix = "› "
			}
			line := prefix + label
			if index == model.confirm {
				line = model.styles.selected.Render(line)
			}
			lines = append(lines, line)
		}
		lines = append(lines, "", model.styles.hint.Render("↑/↓ 选择 · Enter 确认 · Esc 跳过"))
	case helperStepConfiguring:
		lines = append(lines, "", fmt.Sprintf("正在初始化 Agent %s 的 mcpServers…", model.selected.Name))
	case helperStepResult:
		lines = append(lines, "", "基础配置结果：", "Profile: "+model.view.Profile, "Credential Type: "+string(model.view.CredentialType), "Current: "+yesNo(model.view.Current))
		if model.view.Agent != "" {
			lines = append(lines, "Agent: "+model.view.Agent)
		}
		lines = append(lines, "Agent Status: "+model.view.AgentStatus, "", model.styles.hint.Render("按 Enter 退出"))
	}
	if model.validation != "" {
		lines = append(lines, "", model.styles.failure.Render(model.validation))
	}
	if model.err != nil && model.step != helperStepResult {
		lines = append(lines, "", model.styles.failure.Render("向导已停止，详细错误将在退出后显示。"))
	}
	return strings.Join(lines, "\n")
}

func helperSecretLabel(credential config.CredentialType) string {
	switch credential {
	case config.CredentialAgentPlan:
		return "Agent Plan Key（隐藏输入）"
	case config.CredentialCodingPlan:
		return "Coding Plan Key（隐藏输入）"
	default:
		return "API Key（隐藏输入）"
	}
}

func runHelperTUI(application *application) (helperTUIModel, error) {
	terminal := isTerminal(application.stderr)
	model := newHelperTUIModel(defaultHelperActions(application), terminal && !application.noColor)
	options := []tea.ProgramOption{
		tea.WithInput(application.stdin),
		tea.WithOutput(application.stderr),
	}
	if !terminal {
		options = append(options, tea.WithoutRenderer())
	}
	result, err := tea.NewProgram(model, options...).Run()
	if err != nil {
		return model, apperr.NewRuntime("helper_tui_failed", "无法运行交互式向导", "请检查终端后重试，并通过 akey profile list 核对已有配置", err)
	}
	final, ok := result.(helperTUIModel)
	if !ok {
		return model, apperr.NewRuntime("helper_tui_failed", "交互式向导返回了无效状态", "请重试", nil)
	}
	return final, nil
}
