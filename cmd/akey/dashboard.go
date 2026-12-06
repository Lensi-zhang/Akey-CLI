package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/Lensi-zhang/Akey-CLI/internal/config"

	"github.com/charmbracelet/lipgloss"
)

type dashboardKeyring struct {
	Available bool   `json:"available"`
	Backend   string `json:"backend,omitempty"`
}

type dashboardProfile struct {
	Name           string `json:"name"`
	Provider       string `json:"provider"`
	CredentialType string `json:"credential_type,omitempty"`
	BaseURL        string `json:"base_url"`
	Model          string `json:"model"`
	EnvPrefix      string `json:"env_prefix"`
	KeyConfigured  bool   `json:"key_configured"`
}

type dashboardProfileItem struct {
	Name           string `json:"name"`
	Provider       string `json:"provider"`
	CredentialType string `json:"credential_type,omitempty"`
	Current        bool   `json:"current"`
}

type dashboardAgentItem struct {
	Name       string `json:"name"`
	Installed  bool   `json:"installed"`
	ConfigPath string `json:"config_path,omitempty"`
	MCPCount   int    `json:"mcp_count"`
}

type dashboardView struct {
	Version  string                 `json:"version"`
	Keyring  dashboardKeyring       `json:"keyring"`
	Current  *dashboardProfile      `json:"current,omitempty"`
	Profiles []dashboardProfileItem `json:"profiles"`
	Agents   []dashboardAgentItem   `json:"agents"`
	Warnings []string               `json:"warnings"`
}

func runDashboard(application *application, state config.State) error {
	view := collectDashboard(application, state)
	if application.output == "json" || application.nonInteractive ||
		!isTerminal(application.stdout) || !isTerminal(application.stderr) ||
		!isTerminalInput(application.stdin) {
		return application.emit(view, renderDashboard(view, application))
	}
	return runDashboardTUI(application, view)
}

func collectDashboard(application *application, state config.State) dashboardView {
	view := dashboardView{
		Version:  version,
		Profiles: make([]dashboardProfileItem, 0, len(state.Profiles)),
		Agents:   []dashboardAgentItem{},
		Warnings: []string{},
	}
	for _, item := range state.Profiles {
		view.Profiles = append(view.Profiles, dashboardProfileItem{
			Name:           item.Name,
			Provider:       item.Provider,
			CredentialType: string(item.CredentialType),
			Current:        item.Name == state.CurrentProfile,
		})
	}
	secrets, secretErr := application.secretStore()
	if secretErr != nil {
		view.Warnings = append(view.Warnings, "系统密钥环不可用，无法读取或保存 Key")
	} else {
		view.Keyring.Available = true
	}
	profile, profileErr := application.config.Current()
	if profileErr != nil {
		if state.CurrentProfile == "" {
			view.Warnings = append(view.Warnings, "未设置当前 Profile，可执行 akey profile use <name> 或 akey helper")
		} else {
			view.Warnings = append(view.Warnings, fmt.Sprintf("当前 Profile %s 不可用，请检查 profiles.json", state.CurrentProfile))
		}
	} else {
		model, modelRedacted := safeMetadataValue(profile.Model)
		baseURL, baseURLRedacted := safeMetadataValue(profile.BaseURL)
		current := &dashboardProfile{
			Name:           profile.Name,
			Provider:       profile.Provider,
			CredentialType: string(profile.CredentialType),
			BaseURL:        baseURL,
			Model:          model,
			EnvPrefix:      profile.EnvPrefix,
		}
		if modelRedacted {
			view.Warnings = append(view.Warnings, fmt.Sprintf("Profile %s 的 Model 字段疑似包含密钥，请运行 akey profile update %s --model <model> 修正并轮换该密钥", profile.Name, profile.Name))
		}
		if baseURLRedacted {
			view.Warnings = append(view.Warnings, fmt.Sprintf("Profile %s 的 Base URL 字段疑似包含密钥，请运行 akey profile update %s --base-url <url> 修正并轮换该密钥", profile.Name, profile.Name))
		}
		if secrets != nil {
			status, statusErr := secrets.Status(profile)
			if statusErr != nil {
				view.Warnings = append(view.Warnings, fmt.Sprintf("无法读取 Profile %s 的密钥状态", profile.Name))
			} else {
				current.KeyConfigured = status.Configured
				view.Keyring.Backend = status.Backend
				view.Keyring.Available = true
			}
		}
		if !current.KeyConfigured {
			view.Warnings = append(view.Warnings, fmt.Sprintf("Profile %s 的 Key 未配置，可执行 akey auth login", profile.Name))
		}
		view.Current = current
	}
	for _, adapter := range application.agents.List() {
		status, err := adapter.Status()
		if err != nil {
			item := dashboardAgentItem{Name: adapter.Name()}
			if info, detectErr := adapter.Detect(); detectErr == nil {
				item.Installed = info.Installed
				item.ConfigPath = info.ConfigPath
			}
			view.Agents = append(view.Agents, item)
			view.Warnings = append(view.Warnings, fmt.Sprintf("无法读取 Agent %s 的配置，请检查配置文件", adapter.Name()))
			continue
		}
		view.Agents = append(view.Agents, dashboardAgentItem{
			Name:       status.Name,
			Installed:  status.Installed,
			ConfigPath: status.ConfigPath,
			MCPCount:   status.MCPCount,
		})
	}
	sort.Slice(view.Agents, func(left, right int) bool {
		return view.Agents[left].Name < view.Agents[right].Name
	})
	return view
}

type dashboardStyles struct {
	title    lipgloss.Style
	heading  lipgloss.Style
	muted    lipgloss.Style
	warning  lipgloss.Style
	selected lipgloss.Style
}

func newDashboardStyles(color bool) dashboardStyles {
	styles := dashboardStyles{
		title:    lipgloss.NewStyle(),
		heading:  lipgloss.NewStyle(),
		muted:    lipgloss.NewStyle(),
		warning:  lipgloss.NewStyle(),
		selected: lipgloss.NewStyle(),
	}
	if color {
		styles.title = styles.title.Bold(true).Foreground(lipgloss.Color("6"))
		styles.heading = styles.heading.Bold(true).Foreground(lipgloss.Color("6"))
		styles.muted = styles.muted.Foreground(lipgloss.Color("8"))
		styles.warning = styles.warning.Foreground(lipgloss.Color("3"))
		styles.selected = styles.selected.Bold(true).Foreground(lipgloss.Color("2"))
	}
	return styles
}

func renderDashboard(view dashboardView, application *application) string {
	styles := newDashboardStyles(!application.noColor && isTerminal(application.stdout))
	return renderDashboardBody(view, styles) + renderDashboardFooter(styles)
}

func renderDashboardBody(view dashboardView, styles dashboardStyles) string {
	var builder strings.Builder
	builder.WriteString(styles.title.Render("akey " + view.Version + " · 本地密钥管理"))
	builder.WriteString("\n\n")

	readiness := make([]string, 0, 3)
	if view.Keyring.Available {
		readiness = append(readiness, "✓ 密钥环可用")
	} else {
		readiness = append(readiness, "✗ 密钥环不可用")
	}
	if view.Current != nil {
		readiness = append(readiness, "✓ 当前环境已设置")
	} else {
		readiness = append(readiness, "! 未设置当前环境")
	}
	if len(view.Warnings) == 0 {
		readiness = append(readiness, "✓ 配置正常")
	}
	builder.WriteString(strings.Join(readiness, "   "))
	builder.WriteString("\n")

	builder.WriteString("\n" + styles.heading.Render("当前环境") + "\n")
	if view.Current == nil {
		builder.WriteString(styles.muted.Render("  未设置。运行 akey profile use <name> 或 akey helper。") + "\n")
	} else {
		writeDashboardField(&builder, "Profile", view.Current.Name)
		writeDashboardField(&builder, "Provider", view.Current.Provider+" · "+credentialTypeLabel(view.Current.CredentialType))
		writeDashboardField(&builder, "Model", view.Current.Model)
		writeDashboardField(&builder, "Base URL", view.Current.BaseURL)
		writeDashboardField(&builder, "Key", keyStatusLabel(view.Current.KeyConfigured))
		writeDashboardField(&builder, "环境前缀", view.Current.EnvPrefix)
	}

	profiles := view.Profiles
	heading := "Profile"
	if view.Current != nil {
		heading = "其他 Profile"
		profiles = make([]dashboardProfileItem, 0, len(view.Profiles))
		for _, item := range view.Profiles {
			if !item.Current {
				profiles = append(profiles, item)
			}
		}
	}
	if len(view.Profiles) == 0 {
		builder.WriteString("\n" + styles.heading.Render(heading) + "\n")
		builder.WriteString(styles.muted.Render("  没有 Profile") + "\n")
	} else if len(profiles) > 0 {
		builder.WriteString("\n" + styles.heading.Render(heading) + "\n")
		nameWidth := 0
		for _, item := range profiles {
			if width := lipgloss.Width(item.Name); width > nameWidth {
				nameWidth = width
			}
		}
		for _, item := range profiles {
			padding := nameWidth - lipgloss.Width(item.Name) + 2
			builder.WriteString("  " + item.Name + strings.Repeat(" ", padding) +
				item.Provider + " · " + credentialTypeLabel(item.CredentialType) + "\n")
		}
	}

	builder.WriteString("\n" + styles.heading.Render("Agent") + "\n")
	installed := make([]dashboardAgentItem, 0, len(view.Agents))
	nameWidth := 0
	for _, item := range view.Agents {
		if !item.Installed {
			continue
		}
		installed = append(installed, item)
		if width := lipgloss.Width(item.Name); width > nameWidth {
			nameWidth = width
		}
	}
	if len(installed) == 0 {
		builder.WriteString(styles.muted.Render("  未检测到已安装的 Agent") + "\n")
	} else {
		for _, item := range installed {
			detail := "已安装"
			if item.MCPCount > 0 {
				detail = fmt.Sprintf("已安装 · MCP %d", item.MCPCount)
			}
			padding := nameWidth - lipgloss.Width(item.Name) + 2
			builder.WriteString("  " + item.Name + strings.Repeat(" ", padding) + detail + "\n")
		}
	}

	if len(view.Warnings) > 0 {
		builder.WriteString("\n" + styles.heading.Render("提示") + "\n")
		for _, warning := range view.Warnings {
			builder.WriteString("  " + styles.warning.Render("! "+warning) + "\n")
		}
	}

	return builder.String()
}

func renderDashboardFooter(styles dashboardStyles) string {
	var builder strings.Builder
	builder.WriteString("\n" + styles.heading.Render("下一步") + "\n")
	commands := []struct {
		command     string
		description string
	}{
		{"akey run -- <command>", "在纯净环境中运行"},
		{"akey <agent>", "启动 Agent"},
		{"akey build <agent>", "在桌面创建 Agent 入口"},
		{"akey helper", "新建或更新 Profile"},
		{"akey profile list", "查看全部 Profile"},
		{"akey profile use <name>", "切换默认 Profile"},
		{"akey profile delete <name>", "删除 Profile 与 Key"},
		{"akey auth status", "查看当前 Key 状态"},
		{"akey auth login --profile <name>", "轮换 Profile 的 Key"},
		{"akey agent status", "查看 Agent 配置"},
		{"akey agent reset <agent>", "清理 akey 写入的配置"},
	}
	width := 0
	for _, item := range commands {
		if value := lipgloss.Width(item.command); value > width {
			width = value
		}
	}
	for _, item := range commands {
		padding := width - lipgloss.Width(item.command) + 2
		builder.WriteString("  " + item.command + strings.Repeat(" ", padding) + item.description + "\n")
	}
	builder.WriteString(styles.muted.Render("  AKEY_NO_DASHBOARD=1 或 akey --no-dashboard 可跳过此面板") + "\n")
	return builder.String()
}

// safeMetadataValue 防止误填到元数据字段的密钥被面板回显。
func safeMetadataValue(value string) (string, bool) {
	if looksLikeSecret(value) {
		return "[已隐藏：疑似密钥]", true
	}
	return value, false
}

func looksLikeSecret(value string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(trimmed, "bearer ") || strings.HasPrefix(trimmed, "eyj") {
		return true
	}
	for _, prefix := range []string{"sk-", "sk_", "ak-", "ak_"} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	if len(trimmed) < 32 || strings.ContainsAny(trimmed, " /.:@") {
		return false
	}
	for _, char := range trimmed {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

func dashboardDisabledByEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("AKEY_NO_DASHBOARD"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func writeDashboardField(builder *strings.Builder, label, value string) {
	if value == "" {
		value = "-"
	}
	label += ":"
	padding := 12 - lipgloss.Width(label)
	if padding < 1 {
		padding = 1
	}
	builder.WriteString("  " + label + strings.Repeat(" ", padding) + value + "\n")
}

func credentialTypeLabel(value string) string {
	switch value {
	case "", "api":
		return "API"
	case "agent-plan":
		return "Agent Plan"
	case "coding-plan":
		return "Coding Plan"
	default:
		return value
	}
}

func keyStatusLabel(configured bool) string {
	if configured {
		return "已配置"
	}
	return "未配置"
}
