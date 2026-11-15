package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Lensi-zhang/Akey-CLI/internal/agent"
	"github.com/Lensi-zhang/Akey-CLI/internal/apperr"
	"github.com/Lensi-zhang/Akey-CLI/internal/config"
	"github.com/Lensi-zhang/Akey-CLI/internal/format"

	"github.com/spf13/cobra"
)

type helperView struct {
	Profile        string                `json:"profile"`
	CredentialType config.CredentialType `json:"credential_type"`
	Current        bool                  `json:"current"`
	Agent          string                `json:"agent,omitempty"`
	Configured     bool                  `json:"configured"`
	AgentStatus    string                `json:"agent_status"`
}

func newHelperCommand(application *application) *cobra.Command {
	return &cobra.Command{
		Use:   "helper",
		Short: "交互式创建 Profile、保存 Key 并初始化 Agent",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, args []string) error {
			return runDefaultHelper(application)
		},
	}
}

func runDefaultHelper(application *application) error {
	if err := application.requireInteractive(); err != nil {
		return err
	}
	return runHelper(application)
}

func runHelper(application *application) error {
	model, err := runHelperTUI(application)
	if err != nil {
		return err
	}
	if !isTerminal(application.stderr) {
		_, _ = fmt.Fprintln(application.stderr, model.View())
	}
	for _, warning := range model.warnings {
		_, _ = fmt.Fprintln(application.stderr, warning)
	}
	for _, notice := range model.notices {
		if notice.success {
			application.printer.success(notice.text)
		} else {
			application.printer.info(notice.text)
		}
	}
	if model.err != nil {
		return model.err
	}
	return application.emit(model.view, helperTable(model.view))
}

type helperProfileInput struct {
	Name    string
	Preset  config.ProviderPreset
	BaseURL string
	Model   string
	Secret  string
}

func saveHelperProfile(application *application, input helperProfileInput) (config.Profile, error) {
	created, err := application.config.Create(config.Profile{
		Name:           input.Name,
		Provider:       input.Preset.Provider,
		CredentialType: input.Preset.CredentialType,
		BaseURL:        input.BaseURL,
		Model:          input.Model,
		EnvPrefix:      config.DefaultEnvPrefix,
	})
	if err != nil {
		return config.Profile{}, err
	}
	store, err := application.secretStore()
	if err == nil {
		err = store.Set(created, input.Secret)
	}
	if err != nil {
		if rollbackErr := application.config.Delete(created.Name); rollbackErr != nil {
			return config.Profile{}, apperr.NewAuth("helper_rollback_failed", "Key 保存失败，且新建 Profile 回滚失败", "请检查配置文件与系统密钥环", errors.Join(err, rollbackErr))
		}
		return config.Profile{}, apperr.NewAuth("helper_key_save_failed", "Key 保存失败，已回滚新建 Profile", "未修改 Agent 配置，请检查系统密钥环后重试", err)
	}
	if err := application.config.Use(created.Name); err != nil {
		return created, apperr.NewConfig("helper_use_failed", "Profile 与 Key 已创建，但默认环境切换失败", fmt.Sprintf("请执行 akey profile use %s", created.Name), err)
	}
	return created, nil
}

func helperTable(view helperView) string {
	return format.Table([]string{"PROFILE", "TYPE", "CURRENT", "AGENT", "AGENT_STATUS"}, [][]string{{
		view.Profile,
		string(view.CredentialType),
		yesNo(view.Current),
		view.Agent,
		view.AgentStatus,
	}})
}

func helperAgentCandidates(detected []agent.InstallInfo) []agent.InstallInfo {
	candidates := make([]agent.InstallInfo, 0, len(detected))
	for _, info := range detected {
		if info.Installed || info.ConfigExists {
			candidates = append(candidates, info)
		}
	}
	return candidates
}

func nextHelperProfileName(application *application, presetID string) (string, error) {
	profiles, err := application.config.List()
	if err != nil {
		return "", err
	}
	used := make(map[string]bool, len(profiles))
	for _, profile := range profiles {
		used[profile.Name] = true
	}
	if !used[presetID] {
		return presetID, nil
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s-%d", presetID, suffix)
		if !used[candidate] {
			return candidate, nil
		}
	}
}

func helperPartialError(step string, cause error) error {
	message := strings.TrimSpace(step)
	return apperr.NewRuntime("helper_partial", "基础配置已完成，但"+message, "已完成的 Profile、Key 和默认环境不会自动删除；请根据提示继续配置 Agent 或 MCP", cause)
}
