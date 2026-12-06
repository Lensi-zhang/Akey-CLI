package main

import (
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"

	"github.com/Lensi-zhang/Akey-CLI/internal/apperr"

	"github.com/spf13/cobra"
)

//go:embed assets/codex.ico
var codexShortcutIcon []byte

func newBuildCommand(application *application) *cobra.Command {
	var name string
	var directory string
	var force bool
	command := &cobra.Command{
		Use:   "build <agent>",
		Short: "在桌面创建 Agent 启动入口",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			agentName := strings.ToLower(strings.TrimSpace(args[0]))
			var profileName string
			var labelDefault string
			var iconPath string
			switch agentName {
			case "codex":
				profile, err := application.selectedProfile()
				if err != nil {
					return err
				}
				profileName = profile.Name
				labelDefault = "Akey Codex (" + profile.Name + ")"
				iconPath, err = installCodexIcon(application)
				if err != nil {
					return err
				}
			case "trae":
				labelDefault = "Akey Trae"
				executable, err := findTraeExecutable()
				if err != nil {
					return apperr.NewRuntime("trae_not_installed", "未找到 Trae", "请先安装 Trae CN 或 Trae", err)
				}
				if runtime.GOOS == "windows" {
					iconPath = executable
				}
			default:
				return apperr.NewUsage("agent_unsupported", "不支持的 Agent", "可用：codex、trae")
			}

			desktop, err := desktopDirectory()
			if err != nil {
				return err
			}
			label := strings.TrimSpace(name)
			if label == "" {
				label = labelDefault
			}
			workdir := strings.TrimSpace(directory)
			if workdir == "" {
				workdir, err = os.Getwd()
				if err != nil {
					return apperr.NewRuntime("shortcut_directory_failed", "无法确定当前目录", "请使用 --dir 指定项目目录", err)
				}
			}
			info, statErr := os.Stat(workdir)
			if statErr != nil || !info.IsDir() {
				return apperr.NewUsage("shortcut_directory_invalid", "指定的目录不存在", "请检查 --dir 路径")
			}
			path := filepath.Join(desktop, sanitizeShortcutName(label)+shortcutExtension())
			if _, statErr := os.Stat(path); statErr == nil && !force {
				return apperr.NewUsage("shortcut_exists", "桌面入口已存在", "如需覆盖请加 --force")
			}
			if runtime.GOOS == "windows" {
				launcher, err := writeShortcutLauncher(application, agentName, profileName, workdir)
				if err != nil {
					return err
				}
				if err := createWindowsShortcut(path, launcher, workdir, iconPath, label); err != nil {
					return apperr.NewRuntime("shortcut_create_failed", "创建桌面快捷方式失败", "请检查 PowerShell 是否可用", err)
				}
			} else {
				content := agentLauncherContent(agentName, profileName, workdir, iconPath)
				if err := os.WriteFile(path, []byte(content), 0700); err != nil {
					return apperr.NewRuntime("shortcut_write_failed", "写入桌面入口失败", "请检查桌面目录权限", err)
				}
			}
			fmt.Fprintf(application.stdout, "已创建桌面入口：%s\n", path)
			if agentName == "trae" {
				fmt.Fprintln(application.stderr, "Trae 的模型由应用自身管理；该入口只启动 Trae，MCP 配置由 akey agent 管理。")
			}
			return nil
		},
	}
	command.Flags().StringVar(&name, "name", "", "入口显示名称")
	command.Flags().StringVar(&directory, "dir", "", "启动时的工作目录，默认当前目录")
	command.Flags().BoolVar(&force, "force", false, "覆盖已存在的入口")
	return command
}

func desktopDirectory() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", apperr.NewRuntime("shortcut_home_failed", "无法确定用户目录", "请检查 HOME 或 USERPROFILE", err)
	}
	desktop := filepath.Join(home, "Desktop")
	if info, err := os.Stat(desktop); err == nil && info.IsDir() {
		return desktop, nil
	}
	return home, nil
}

func shortcutExtension() string {
	switch runtime.GOOS {
	case "windows":
		return ".lnk"
	case "darwin":
		return ".command"
	default:
		return ".desktop"
	}
}

func installCodexIcon(application *application) (string, error) {
	configPath := application.config.Path()
	if configPath == "" {
		return "", apperr.NewConfig("config_path_failed", "配置路径为空", "请检查 akey 配置目录", nil)
	}
	path := filepath.Join(filepath.Dir(configPath), "codex.ico")
	existing, err := os.ReadFile(path)
	if err == nil && string(existing) == string(codexShortcutIcon) {
		return path, nil
	}
	if err != nil && !os.IsNotExist(err) {
		return "", apperr.NewRuntime("shortcut_icon_failed", "读取图标失败", "请检查配置目录权限", err)
	}
	if err := os.WriteFile(path, codexShortcutIcon, 0600); err != nil {
		return "", apperr.NewRuntime("shortcut_icon_failed", "写入图标失败", "请检查配置目录权限", err)
	}
	return path, nil
}

func writeShortcutLauncher(application *application, agentName, profile, workdir string) (string, error) {
	directory := filepath.Join(filepath.Dir(application.config.Path()), "shortcuts")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", apperr.NewRuntime("shortcut_launcher_failed", "创建启动脚本目录失败", "请检查配置目录权限", err)
	}
	name := "akey-" + agentName
	if agentName == "codex" {
		name += "-" + profile
	}
	path := filepath.Join(directory, name+".cmd")
	if err := os.WriteFile(path, []byte(agentLauncherContent(agentName, profile, workdir, "")), 0600); err != nil {
		return "", apperr.NewRuntime("shortcut_launcher_failed", "写入启动脚本失败", "请检查配置目录权限", err)
	}
	return path, nil
}

func createWindowsShortcut(linkPath, targetPath, workdir, iconPath, description string) error {
	script := "$ws = New-Object -ComObject WScript.Shell\n" +
		"$s = $ws.CreateShortcut(" + powershellQuote(linkPath) + ")\n" +
		"$s.TargetPath = " + powershellQuote(targetPath) + "\n" +
		"$s.WorkingDirectory = " + powershellQuote(workdir) + "\n" +
		"$s.IconLocation = " + powershellQuote(iconPath+",0") + "\n" +
		"$s.Description = " + powershellQuote(description) + "\n" +
		"$s.Save()\n"
	output, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-EncodedCommand", encodePowerShell(script)).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func encodePowerShell(script string) string {
	encoded := utf16.Encode([]rune(script))
	buffer := make([]byte, len(encoded)*2)
	for index, value := range encoded {
		binary.LittleEndian.PutUint16(buffer[index*2:], value)
	}
	return base64.StdEncoding.EncodeToString(buffer)
}

func powershellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func agentLauncherContent(agentName, profile, workdir, iconPath string) string {
	if agentName == "trae" {
		switch runtime.GOOS {
		case "windows":
			return "@echo off\r\n" +
				"chcp 65001 >nul\r\n" +
				"title Akey Trae\r\n" +
				"cd /d \"" + workdir + "\"\r\n" +
				"akey trae \"" + workdir + "\"\r\n" +
				"if errorlevel 1 pause\r\n"
		case "darwin":
			return "#!/bin/sh\n" +
				"cd \"" + workdir + "\" || exit 1\n" +
				"akey trae \"" + workdir + "\"\n"
		default:
			icon := ""
			if iconPath != "" {
				icon = "Icon=" + iconPath + "\n"
			}
			return "[Desktop Entry]\n" +
				"Type=Application\n" +
				"Name=Akey Trae\n" +
				"Terminal=true\n" +
				"Path=" + workdir + "\n" +
				icon +
				"Exec=akey trae \"" + workdir + "\"\n"
		}
	}
	switch runtime.GOOS {
	case "windows":
		return "@echo off\r\n" +
			"chcp 65001 >nul\r\n" +
			"title Akey Codex - " + profile + "\r\n" +
			"cd /d \"" + workdir + "\"\r\n" +
			"akey codex --profile " + profile + "\r\n" +
			"if errorlevel 1 pause\r\n"
	case "darwin":
		return "#!/bin/sh\n" +
			"cd \"" + workdir + "\" || exit 1\n" +
			"akey codex --profile " + profile + "\n"
	default:
		icon := ""
		if iconPath != "" {
			icon = "Icon=" + iconPath + "\n"
		}
		return "[Desktop Entry]\n" +
			"Type=Application\n" +
			"Name=Akey Codex (" + profile + ")\n" +
			"Terminal=true\n" +
			"Path=" + workdir + "\n" +
			icon +
			"Exec=akey codex --profile " + profile + "\n"
	}
}

func sanitizeShortcutName(value string) string {
	replacer := strings.NewReplacer(
		"\\", "-",
		"/", "-",
		":", "-",
		"*", "-",
		"?", "-",
		"\"", "-",
		"<", "-",
		">", "-",
		"|", "-",
	)
	cleaned := strings.TrimSpace(replacer.Replace(value))
	if cleaned == "" {
		return "Akey"
	}
	return cleaned
}
