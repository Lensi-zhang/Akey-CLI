package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Lensi-zhang/Akey-CLI/internal/agent"
	"github.com/Lensi-zhang/Akey-CLI/internal/apperr"
	"github.com/Lensi-zhang/Akey-CLI/internal/envinject"

	"github.com/spf13/cobra"
)

// newCodexCommand 用当前 Profile 生成 Codex 原生 profile 并启动 Codex。
// Key 只在 akey run 的子进程环境中注入，不写入 Codex 配置文件。
func newCodexCommand(application *application) *cobra.Command {
	return &cobra.Command{
		Use:                "codex [args...]",
		Short:              "使用当前 Profile 启动 Codex",
		DisableFlagParsing: true,
		RunE: func(command *cobra.Command, args []string) error {
			args = takeProfileFlag(application, args)
			if _, err := exec.LookPath("codex"); err != nil {
				return apperr.NewRuntime("codex_not_installed", "未找到 Codex CLI", "请先安装 Codex 并确保 codex 在 PATH 中", err)
			}
			profile, err := application.selectedProfile()
			if err != nil {
				return err
			}
			if looksLikeSecret(profile.Model) || looksLikeSecret(profile.BaseURL) {
				return apperr.NewConfig("profile_secret_in_metadata", "Profile 的 Model 或 Base URL 疑似包含密钥", "请先运行 akey profile update 修正，并轮换该密钥")
			}
			secret, err := application.readSecret(profile)
			if err != nil {
				return err
			}
			profiles, err := codexProfileStore(application)
			if err != nil {
				return err
			}
			if _, _, err := profiles.Ensure(profile); err != nil {
				return apperr.NewRuntime("codex_profile_failed", "写入 Codex 原生配置失败", "请检查 Codex 配置目录权限", err)
			}
			environment := envinject.Build(os.Environ(), profile, secret)
			codexArgs := append([]string{"--profile", agent.CodexProfileName(profile.Name)}, args...)
			return runChildProcess(application, "codex", codexArgs, environment)
		},
	}
}

// takeProfileFlag 允许 akey codex --profile <name> 指定 Profile，
// 同时兼容放在 codex 之前的全局写法。
func takeProfileFlag(application *application, args []string) []string {
	remaining := make([]string, 0, len(args))
	for index := 0; index < len(args); index++ {
		value := args[index]
		switch {
		case value == "--profile" && index+1 < len(args):
			application.profileName = args[index+1]
			index++
		case strings.HasPrefix(value, "--profile="):
			application.profileName = strings.TrimPrefix(value, "--profile=")
		default:
			remaining = append(remaining, value)
		}
	}
	return remaining
}

func codexProfileStore(application *application) (*agent.CodexProfiles, error) {
	home, err := agent.CodexHome()
	if err != nil {
		return nil, apperr.NewConfig("codex_home_failed", "无法确定 Codex 配置目录", "请检查 CODEX_HOME 或用户目录", err)
	}
	configPath := application.config.Path()
	if configPath == "" {
		return nil, apperr.NewConfig("config_path_failed", "配置路径为空", "请检查 akey 配置目录", nil)
	}
	statePath := filepath.Join(filepath.Dir(configPath), "codex-profiles.json")
	return agent.NewCodexProfiles(home, statePath), nil
}
