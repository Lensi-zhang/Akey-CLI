package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Lensi-zhang/Akey-CLI/internal/apperr"

	"github.com/spf13/cobra"
)

func newTraeCommand(application *application) *cobra.Command {
	return &cobra.Command{
		Use:   "trae [path]",
		Short: "启动 Trae（模型由 Trae 管理，Akey 仅配置 MCP）",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			executable, err := findTraeExecutable()
			if err != nil {
				return apperr.NewRuntime("trae_not_installed", "未找到 Trae", "请先安装 Trae CN 或 Trae", err)
			}
			target := ""
			if len(args) == 1 {
				target = args[0]
				info, statErr := os.Stat(target)
				if statErr != nil || !info.IsDir() {
					return apperr.NewUsage("trae_path_invalid", "指定的目录不存在", "请检查路径")
				}
			}
			fmt.Fprintln(application.stderr, "Trae 的模型由应用自身管理；Akey 只配置 MCP。")
			if err := launchTrae(executable, target); err != nil {
				return apperr.NewRuntime("trae_launch_failed", "启动 Trae 失败", "请检查 Trae 安装路径", err)
			}
			return nil
		},
	}
}

func findTraeExecutable() (string, error) {
	candidates := make([]string, 0, 4)
	switch runtime.GOOS {
	case "windows":
		local := os.Getenv("LOCALAPPDATA")
		candidates = append(candidates,
			filepath.Join(local, "Programs", "Trae CN", "Trae CN.exe"),
			filepath.Join(local, "Programs", "Trae", "Trae.exe"),
		)
	case "darwin":
		candidates = append(candidates,
			"/Applications/Trae CN.app",
			"/Applications/Trae.app",
		)
	default:
		if path, err := exec.LookPath("trae"); err == nil {
			return path, nil
		}
	}
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err != nil {
			continue
		}
		if runtime.GOOS == "darwin" && strings.HasSuffix(candidate, ".app") {
			return candidate, nil
		}
		if !info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("no Trae executable found")
}

func launchTrae(executable, target string) error {
	var command *exec.Cmd
	if runtime.GOOS == "darwin" {
		args := []string{"-a", executable}
		if target != "" {
			args = append(args, target)
		}
		command = exec.Command("open", args...)
	} else {
		args := make([]string, 0, 1)
		if target != "" {
			args = append(args, target)
		}
		command = exec.Command(executable, args...)
	}
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}
