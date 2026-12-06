package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"unicode"

	"github.com/Lensi-zhang/Akey-CLI/internal/apperr"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type consolePage int

const (
	consolePageDashboard consolePage = iota
	consolePageProfiles
	consolePageAgents
	consolePageRun
	consolePageAuth
	consolePageConfirm
)

type consoleModel struct {
	application *application
	view        dashboardView
	styles      dashboardStyles
	page        consolePage
	returnPage  consolePage
	cursor      int
	profiles    []dashboardProfileItem
	agents      []dashboardAgentItem
	input       helperInput
	profileName string
	pending     []string
	prompt      string
	notice      string
	errText     string
	selected    []string
	done        bool
}

func newConsoleModel(application *application, view dashboardView) consoleModel {
	return consoleModel{
		application: application,
		view:        view,
		styles:      newDashboardStyles(!application.noColor),
		profiles:    view.Profiles,
		agents:      installedDashboardAgents(view.Agents),
	}
}

func installedDashboardAgents(items []dashboardAgentItem) []dashboardAgentItem {
	installed := make([]dashboardAgentItem, 0, len(items))
	for _, item := range items {
		if item.Installed {
			installed = append(installed, item)
		}
	}
	return installed
}

func (model consoleModel) Init() tea.Cmd { return nil }

func (model consoleModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	if mouse, ok := message.(tea.MouseMsg); ok {
		return model.updateMouse(mouse)
	}
	key, ok := message.(tea.KeyMsg)
	if !ok {
		return model, nil
	}
	if key.Type == tea.KeyCtrlC {
		model.done = true
		return model, tea.Quit
	}
	if model.page != consolePageRun && model.page != consolePageAuth &&
		key.Type == tea.KeyRunes && key.String() == "q" {
		model.done = true
		return model, tea.Quit
	}
	switch model.page {
	case consolePageProfiles:
		return model.updateProfiles(key)
	case consolePageAgents:
		return model.updateAgents(key)
	case consolePageRun:
		return model.updateRun(key)
	case consolePageAuth:
		return model.updateAuth(key)
	case consolePageConfirm:
		return model.updateConfirm(key)
	default:
		return model.updateDashboard(key)
	}
}

type consoleClickKind int

const (
	consoleClickMenu consoleClickKind = iota
	consoleClickProfile
	consoleClickAgent
	consoleClickConfirm
	consoleClickCancel
)

type consoleClickTarget struct {
	line  int
	index int
	kind  consoleClickKind
}

func (model consoleModel) updateMouse(message tea.MouseMsg) (tea.Model, tea.Cmd) {
	if message.Action == tea.MouseActionPress && message.Button == tea.MouseButtonWheelUp {
		return model.moveCurrentPage(-1), nil
	}
	if message.Action == tea.MouseActionPress && message.Button == tea.MouseButtonWheelDown {
		return model.moveCurrentPage(1), nil
	}
	if message.Action != tea.MouseActionPress || message.Button != tea.MouseButtonLeft {
		return model, nil
	}
	for _, target := range model.clickTargets() {
		if target.line != message.Y {
			continue
		}
		return model.activateClick(target)
	}
	return model, nil
}

func (model consoleModel) moveCurrentPage(delta int) consoleModel {
	switch model.page {
	case consolePageProfiles:
		return model.moveProfile(delta)
	case consolePageAgents:
		return model.moveAgent(delta)
	case consolePageDashboard:
		return model.moveDashboard(delta)
	}
	return model
}

func (model consoleModel) activateClick(target consoleClickTarget) (tea.Model, tea.Cmd) {
	switch target.kind {
	case consoleClickMenu:
		model.cursor = target.index
		return model.updateDashboard(tea.KeyMsg{Type: tea.KeyEnter})
	case consoleClickProfile:
		if model.cursor == target.index {
			return model.updateProfiles(tea.KeyMsg{Type: tea.KeyEnter})
		}
		model.cursor = target.index
		model.notice = ""
		model.errText = ""
		return model, nil
	case consoleClickAgent:
		if model.cursor == target.index {
			return model.updateAgents(tea.KeyMsg{Type: tea.KeyEnter})
		}
		model.cursor = target.index
		model.notice = ""
		model.errText = ""
		return model, nil
	case consoleClickConfirm:
		return model.updateConfirm(tea.KeyMsg{Type: tea.KeyEnter})
	case consoleClickCancel:
		return model.updateConfirm(tea.KeyMsg{Type: tea.KeyEsc})
	}
	return model, nil
}

func (model consoleModel) clickTargets() []consoleClickTarget {
	lines := strings.Split(model.View(), "\n")
	find := func(needle string, start int) int {
		for index := start; index < len(lines); index++ {
			if strings.Contains(lines[index], needle) {
				return index
			}
		}
		return -1
	}
	targets := make([]consoleClickTarget, 0, 8)
	switch model.page {
	case consolePageDashboard:
		labels := []string{"Profile 管理", "Agent 管理", "运行命令", "刷新状态", "退出"}
		start := 0
		for index, label := range labels {
			line := find(label, start)
			if line < 0 {
				continue
			}
			targets = append(targets, consoleClickTarget{line: line, index: index, kind: consoleClickMenu})
			start = line + 1
		}
	case consolePageProfiles:
		start := 0
		for index, item := range model.profiles {
			line := find(item.Name, start)
			if line < 0 {
				continue
			}
			targets = append(targets, consoleClickTarget{line: line, index: index, kind: consoleClickProfile})
			start = line + 1
		}
	case consolePageAgents:
		start := 0
		for index, item := range model.agents {
			line := find(item.Name, start)
			if line < 0 {
				continue
			}
			targets = append(targets, consoleClickTarget{line: line, index: index, kind: consoleClickAgent})
			start = line + 1
		}
	case consolePageConfirm:
		if line := find("[确认]", 0); line >= 0 {
			targets = append(targets, consoleClickTarget{line: line, kind: consoleClickConfirm})
		}
		if line := find("[取消]", 0); line >= 0 {
			targets = append(targets, consoleClickTarget{line: line, kind: consoleClickCancel})
		}
	}
	return targets
}

func (model consoleModel) updateDashboard(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.Type {
	case tea.KeyUp:
		return model.moveDashboard(-1), nil
	case tea.KeyDown:
		return model.moveDashboard(1), nil
	case tea.KeyEsc:
		model.done = true
		return model, tea.Quit
	case tea.KeyEnter:
		switch model.cursor {
		case 0:
			model.page = consolePageProfiles
			model.cursor = 0
			model.notice = ""
			model.errText = ""
		case 1:
			model.page = consolePageAgents
			model.cursor = 0
			model.notice = ""
			model.errText = ""
		case 2:
			model.page = consolePageRun
			model.input = helperInput{}
			model.notice = ""
			model.errText = ""
		case 3:
			model.reload()
			model.notice = "已刷新本地状态"
			model.errText = ""
		case 4:
			model.done = true
			return model, tea.Quit
		}
	case tea.KeyRunes:
		switch key.String() {
		case "k":
			return model.moveDashboard(-1), nil
		case "j":
			return model.moveDashboard(1), nil
		}
	}
	return model, nil
}

func (model consoleModel) moveDashboard(delta int) consoleModel {
	const count = 5
	model.cursor = (model.cursor + delta + count) % count
	return model
}

func (model consoleModel) updateProfiles(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.Type {
	case tea.KeyEsc:
		model.page = consolePageDashboard
		model.cursor = 0
		model.errText = ""
		return model, nil
	case tea.KeyUp:
		return model.moveProfile(-1), nil
	case tea.KeyDown:
		return model.moveProfile(1), nil
	case tea.KeyEnter:
		if len(model.profiles) == 0 {
			model.errText = "没有可用的 Profile"
			return model, nil
		}
		item := model.profiles[model.cursor]
		if item.Current {
			model.notice = "已是当前 Profile"
			return model, nil
		}
		if err := model.application.config.Use(item.Name); err != nil {
			model.errText = err.Error()
			return model, nil
		}
		model.reload()
		model.notice = "已切换到 " + item.Name
		model.errText = ""
		return model, nil
	case tea.KeyRunes:
		switch key.String() {
		case "k":
			return model.moveProfile(-1), nil
		case "j":
			return model.moveProfile(1), nil
		case "n":
			model.selected = []string{"helper"}
			model.done = true
			return model, tea.Quit
		case "t":
			if len(model.profiles) == 0 {
				return model, nil
			}
			model.page = consolePageAuth
			model.profileName = model.profiles[model.cursor].Name
			model.input = helperInput{masked: true}
			model.notice = ""
			model.errText = ""
			return model, nil
		case "d":
			if len(model.profiles) == 0 {
				return model, nil
			}
			item := model.profiles[model.cursor]
			model.page = consolePageConfirm
			model.returnPage = consolePageProfiles
			model.pending = []string{"profile", "delete", item.Name, "--yes"}
			model.prompt = fmt.Sprintf("删除 Profile %s？该操作会同时删除密钥环中的 Key。", item.Name)
			model.errText = ""
			return model, nil
		}
	}
	return model, nil
}

func (model consoleModel) moveProfile(delta int) consoleModel {
	if len(model.profiles) == 0 {
		return model
	}
	model.cursor = (model.cursor + delta + len(model.profiles)) % len(model.profiles)
	return model
}

func (model consoleModel) updateAgents(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.Type {
	case tea.KeyEsc:
		model.page = consolePageDashboard
		model.cursor = 0
		model.errText = ""
		return model, nil
	case tea.KeyUp:
		return model.moveAgent(-1), nil
	case tea.KeyDown:
		return model.moveAgent(1), nil
	case tea.KeyEnter:
		if model.cursor < len(model.agents) {
			item := model.agents[model.cursor]
			model.notice = item.Name
			if item.ConfigPath != "" {
				model.notice += " · " + item.ConfigPath
			}
		}
		return model, nil
	case tea.KeyRunes:
		switch key.String() {
		case "k":
			return model.moveAgent(-1), nil
		case "j":
			return model.moveAgent(1), nil
		case "c":
			if len(model.agents) == 0 {
				return model, nil
			}
			model.selected = []string{"agent", "configure", model.agents[model.cursor].Name}
			model.done = true
			return model, tea.Quit
		case "b":
			if len(model.agents) == 0 {
				return model, nil
			}
			model.selected = []string{"build", model.agents[model.cursor].Name}
			model.done = true
			return model, tea.Quit
		case "r":
			if len(model.agents) == 0 {
				return model, nil
			}
			name := model.agents[model.cursor].Name
			model.page = consolePageConfirm
			model.returnPage = consolePageAgents
			model.pending = []string{"agent", "reset", name, "--yes"}
			model.prompt = fmt.Sprintf("重置 Agent %s 的 Akey 配置？仅删除未修改的托管条目。", name)
			model.errText = ""
			return model, nil
		}
	}
	return model, nil
}

func (model consoleModel) moveAgent(delta int) consoleModel {
	if len(model.agents) == 0 {
		return model
	}
	model.cursor = (model.cursor + delta + len(model.agents)) % len(model.agents)
	return model
}

func (model consoleModel) updateRun(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.Type {
	case tea.KeyEsc:
		model.page = consolePageDashboard
		model.cursor = 2
		model.input = helperInput{}
		model.errText = ""
		return model, nil
	case tea.KeyEnter:
		text := strings.TrimSpace(model.input.String())
		if text == "" {
			model.errText = "请输入要运行的命令"
			return model, nil
		}
		if model.view.Current == nil {
			model.errText = "未设置当前 Profile，请先在 Profile 管理中选择"
			return model, nil
		}
		parts, err := splitConsoleCommand(text)
		if err != nil {
			model.errText = err.Error()
			return model, nil
		}
		args := []string{"run", "--profile", model.view.Current.Name, "--"}
		args = append(args, parts...)
		model.selected = args
		model.done = true
		return model, tea.Quit
	}
	model.input = updateHelperInput(model.input, key)
	return model, nil
}

func (model consoleModel) updateAuth(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.Type {
	case tea.KeyEsc:
		model.page = consolePageProfiles
		model.input = helperInput{}
		model.errText = ""
		return model, nil
	case tea.KeyEnter:
		secret := model.input.String()
		if strings.TrimSpace(secret) == "" {
			model.errText = "Key 不能为空"
			return model, nil
		}
		profile, err := model.application.config.Get(model.profileName)
		if err != nil {
			model.errText = err.Error()
			return model, nil
		}
		store, err := model.application.secretStore()
		if err != nil {
			model.errText = err.Error()
			return model, nil
		}
		if err := store.Set(profile, secret); err != nil {
			model.errText = err.Error()
			return model, nil
		}
		model.input = helperInput{}
		model.page = consolePageProfiles
		model.reload()
		model.notice = "Key 已更新"
		model.errText = ""
		return model, nil
	}
	model.input.masked = true
	model.input = updateHelperInput(model.input, key)
	return model, nil
}

func (model consoleModel) updateConfirm(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.Type {
	case tea.KeyEnter:
		model.selected = model.pending
		model.done = true
		return model, tea.Quit
	case tea.KeyEsc:
		model.page = model.returnPage
		model.pending = nil
		model.prompt = ""
		model.errText = ""
		return model, nil
	case tea.KeyRunes:
		switch key.String() {
		case "y":
			model.selected = model.pending
			model.done = true
			return model, tea.Quit
		case "n":
			model.page = model.returnPage
			model.pending = nil
			model.prompt = ""
			model.errText = ""
			return model, nil
		}
	}
	return model, nil
}

func (model *consoleModel) reload() {
	state, err := model.application.config.Load()
	if err != nil {
		model.errText = "刷新失败：" + err.Error()
		return
	}
	model.view = collectDashboard(model.application, state)
	model.profiles = model.view.Profiles
	model.agents = installedDashboardAgents(model.view.Agents)
	if model.cursor >= len(model.profiles) && len(model.profiles) > 0 {
		model.cursor = len(model.profiles) - 1
	}
	if model.cursor >= len(model.agents) && len(model.agents) > 0 {
		model.cursor = len(model.agents) - 1
	}
}

func updateHelperInput(input helperInput, key tea.KeyMsg) helperInput {
	switch key.Type {
	case tea.KeyRunes:
		input.insert(key.Runes)
	case tea.KeySpace:
		input.insert([]rune{' '})
	case tea.KeyBackspace:
		input.backspace()
	case tea.KeyDelete:
		input.delete()
	case tea.KeyLeft:
		if input.cursor > 0 {
			input.cursor--
		}
	case tea.KeyRight:
		if input.cursor < len(input.value) {
			input.cursor++
		}
	case tea.KeyHome:
		input.cursor = 0
	case tea.KeyEnd:
		input.cursor = len(input.value)
	}
	return input
}

func (model consoleModel) View() string {
	var builder strings.Builder
	switch model.page {
	case consolePageProfiles:
		builder.WriteString(model.viewProfiles())
	case consolePageAgents:
		builder.WriteString(model.viewAgents())
	case consolePageRun:
		builder.WriteString(model.viewRun())
	case consolePageAuth:
		builder.WriteString(model.viewAuth())
	case consolePageConfirm:
		builder.WriteString(model.viewConfirm())
	default:
		builder.WriteString(renderDashboardBody(model.view, model.styles))
		builder.WriteString(model.viewDashboardMenu())
	}
	if model.errText != "" {
		builder.WriteString("\n" + model.styles.warning.Render("! "+model.errText) + "\n")
	} else if model.notice != "" {
		builder.WriteString("\n" + model.styles.muted.Render(model.notice) + "\n")
	}
	return builder.String()
}

func (model consoleModel) viewDashboardMenu() string {
	items := []string{"Profile 管理", "Agent 管理", "运行命令", "刷新状态", "退出"}
	hints := []string{"查看、切换、新建、删除", "查看、配置、重置、建入口", "在纯净环境中执行命令", "重新读取本地配置", "返回终端"}
	var builder strings.Builder
	builder.WriteString("\n" + model.styles.heading.Render("操作") + "\n")
	width := 0
	for _, item := range items {
		if value := lipgloss.Width(item); value > width {
			width = value
		}
	}
	for index, item := range items {
		marker := "  "
		label := item
		if index == model.cursor {
			marker = "▸ "
			label = model.styles.selected.Render(item)
		}
		padding := width - lipgloss.Width(item) + 2
		builder.WriteString("  " + marker + label + strings.Repeat(" ", padding) + model.styles.muted.Render(hints[index]) + "\n")
	}
	builder.WriteString("\n" + model.styles.muted.Render("↑/↓ 或 j/k 选择   Enter 进入   q 退出") + "\n")
	return builder.String()
}

func (model consoleModel) viewProfiles() string {
	var builder strings.Builder
	builder.WriteString(model.styles.title.Render("Profile 管理") + "\n\n")
	if len(model.profiles) == 0 {
		builder.WriteString(model.styles.muted.Render("  没有 Profile，按 n 新建。") + "\n")
	} else {
		width := 0
		for _, item := range model.profiles {
			if value := lipgloss.Width(item.Name); value > width {
				width = value
			}
		}
		for index, item := range model.profiles {
			marker := "  "
			name := item.Name
			if index == model.cursor {
				marker = "▸ "
				name = model.styles.selected.Render(item.Name)
			}
			suffix := ""
			if item.Current {
				suffix = "  [当前]"
			}
			padding := width - lipgloss.Width(item.Name) + 2
			builder.WriteString("  " + marker + name + strings.Repeat(" ", padding) +
				item.Provider + " · " + credentialTypeLabel(item.CredentialType) + suffix + "\n")
		}
	}
	builder.WriteString("\n" + model.styles.muted.Render("Enter 设为当前   n 新建   t 轮换 Key   d 删除   Esc 返回") + "\n")
	return builder.String()
}

func (model consoleModel) viewAgents() string {
	var builder strings.Builder
	builder.WriteString(model.styles.title.Render("Agent 管理") + "\n\n")
	if len(model.agents) == 0 {
		builder.WriteString(model.styles.muted.Render("  未检测到已安装的 Agent。") + "\n")
	} else {
		width := 0
		for _, item := range model.agents {
			if value := lipgloss.Width(item.Name); value > width {
				width = value
			}
		}
		for index, item := range model.agents {
			marker := "  "
			name := item.Name
			if index == model.cursor {
				marker = "▸ "
				name = model.styles.selected.Render(item.Name)
			}
			detail := "已安装"
			if item.MCPCount > 0 {
				detail = fmt.Sprintf("已安装 · MCP %d", item.MCPCount)
			}
			padding := width - lipgloss.Width(item.Name) + 2
			builder.WriteString("  " + marker + name + strings.Repeat(" ", padding) + detail + "\n")
		}
	}
	builder.WriteString("\n" + model.styles.muted.Render("Enter 详情   c 配置   r 重置   b 创建桌面入口   Esc 返回") + "\n")
	return builder.String()
}

func (model consoleModel) viewRun() string {
	current := "未设置"
	if model.view.Current != nil {
		current = model.view.Current.Name
	}
	var builder strings.Builder
	builder.WriteString(model.styles.title.Render("运行命令") + "\n\n")
	builder.WriteString("  当前 Profile: " + current + "\n")
	builder.WriteString("  命令以参数形式执行，不经过 Shell。\n\n")
	builder.WriteString("  > " + model.input.View() + "\n")
	builder.WriteString("\n" + model.styles.muted.Render("Enter 执行   Esc 返回") + "\n")
	return builder.String()
}

func (model consoleModel) viewAuth() string {
	var builder strings.Builder
	builder.WriteString(model.styles.title.Render("轮换 Key") + "\n\n")
	builder.WriteString("  Profile: " + model.profileName + "\n")
	builder.WriteString("  Key:     " + model.input.View() + "\n")
	builder.WriteString("\n" + model.styles.muted.Render("Enter 保存   Esc 返回") + "\n")
	return builder.String()
}

func (model consoleModel) viewConfirm() string {
	var builder strings.Builder
	builder.WriteString(model.styles.title.Render("确认操作") + "\n\n")
	builder.WriteString("  " + model.prompt + "\n")
	builder.WriteString("\n  [确认]        [取消]\n")
	builder.WriteString("\n" + model.styles.muted.Render("Enter / y 确认    Esc / n 取消") + "\n")
	return builder.String()
}

func splitConsoleCommand(input string) ([]string, error) {
	var args []string
	var current strings.Builder
	var quote rune
	for _, value := range input {
		if quote != 0 {
			if value == quote {
				quote = 0
			} else {
				current.WriteRune(value)
			}
			continue
		}
		if value == '\'' || value == '"' {
			quote = value
			continue
		}
		if unicode.IsSpace(value) {
			if current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
			}
			continue
		}
		current.WriteRune(value)
	}
	if quote != 0 {
		return nil, fmt.Errorf("命令引号未闭合")
	}
	if current.Len() > 0 {
		args = append(args, current.String())
	}
	if len(args) == 0 {
		return nil, fmt.Errorf("命令不能为空")
	}
	return args, nil
}

func isTerminalInput(reader io.Reader) bool {
	file, ok := reader.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func runDashboardTUI(application *application, view dashboardView) error {
	model := newConsoleModel(application, view)
	program := tea.NewProgram(model,
		tea.WithInput(application.stdin),
		tea.WithOutput(application.stderr),
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
	)
	final, err := program.Run()
	if err != nil {
		return apperr.NewRuntime("dashboard_failed", "启动状态面板失败", "请重试", err)
	}
	result, ok := final.(consoleModel)
	if !ok || len(result.selected) == 0 {
		return nil
	}
	return runDashboardCommand(application, result.selected)
}

func runDashboardCommand(application *application, args []string) error {
	executable, err := os.Executable()
	if err != nil {
		return apperr.NewRuntime("dashboard_command_failed", "无法定位 akey 可执行文件", "请检查安装路径", err)
	}
	command := exec.Command(executable, args...)
	command.Stdin = application.stdin
	command.Stdout = application.stdout
	command.Stderr = application.stderr
	if err := command.Run(); err != nil {
		// 子命令已经向 stderr 输出错误，这里不再重复渲染。
		return nil
	}
	return nil
}
