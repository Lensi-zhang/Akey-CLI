package agent

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Lensi-zhang/Akey-CLI/internal/config"
)

const codexProfileVersion = 1

type codexProfileRecord struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type codexProfileState struct {
	Version  int                           `json:"version"`
	Profiles map[string]codexProfileRecord `json:"profiles"`
}

// CodexProfiles 管理 akey 生成的 Codex 原生 profile 文件。
// 文件只包含 Base URL、Model 和 env_key，不包含任何凭证。
type CodexProfiles struct {
	home  string
	state string
}

// CodexHome 返回 Codex 配置目录，优先使用 CODEX_HOME。
func CodexHome() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("CODEX_HOME")); custom != "" {
		return custom, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory for Codex: %w", err)
	}
	return filepath.Join(home, ".codex"), nil
}

// CodexProfileName 返回 akey 对应的 Codex profile 名。
func CodexProfileName(profile string) string {
	return "akey-" + profile
}

func NewCodexProfiles(home, statePath string) *CodexProfiles {
	return &CodexProfiles{home: filepath.Clean(home), state: filepath.Clean(statePath)}
}

// Ensure 写入或刷新 Codex 原生 profile，返回文件路径和是否发生变化。
func (store *CodexProfiles) Ensure(profile config.Profile) (string, bool, error) {
	if store == nil || store.home == "" || store.state == "" {
		return "", false, errors.New("codex profile store is not initialized")
	}
	if strings.TrimSpace(profile.Name) == "" {
		return "", false, errors.New("profile name is required")
	}
	if strings.TrimSpace(profile.BaseURL) == "" {
		return "", false, errors.New("profile base URL is required")
	}
	if strings.TrimSpace(profile.Model) == "" {
		return "", false, errors.New("profile model is required")
	}
	content := []byte(codexProfileContent(profile))
	path := filepath.Join(store.home, CodexProfileName(profile.Name)+".config.toml")
	if err := os.MkdirAll(store.home, 0700); err != nil {
		return "", false, fmt.Errorf("create Codex config directory: %w", err)
	}
	changed := true
	existing, err := os.ReadFile(path)
	switch {
	case err == nil && bytes.Equal(existing, content):
		changed = false
	case err == nil || errors.Is(err, os.ErrNotExist):
	default:
		return "", false, fmt.Errorf("read Codex profile: %w", err)
	}
	if changed {
		if err := writeAtomicFile(path, content, 0600); err != nil {
			return "", false, err
		}
	}
	state, err := store.load()
	if err != nil {
		return "", false, err
	}
	state.Profiles[profile.Name] = codexProfileRecord{Path: path, SHA256: hashBytes(content)}
	if err := store.save(state); err != nil {
		return "", false, err
	}
	return path, changed, nil
}

// Reset 删除 akey 生成且未被修改的 Codex profile 文件。
func (store *CodexProfiles) Reset() (ResetResult, error) {
	result := ResetResult{Agent: "codex", ConfigPath: store.home, Removed: []string{}, Skipped: []ResetSkip{}}
	if store == nil || store.state == "" || store.home == "" {
		return result, nil
	}
	state, err := store.load()
	if err != nil {
		return result, err
	}
	for name, record := range state.Profiles {
		content, readErr := os.ReadFile(record.Path)
		if errors.Is(readErr, os.ErrNotExist) {
			delete(state.Profiles, name)
			continue
		}
		if readErr != nil {
			return result, fmt.Errorf("read Codex profile: %w", readErr)
		}
		if hashBytes(content) != record.SHA256 {
			result.Skipped = append(result.Skipped, ResetSkip{Name: CodexProfileName(name), Reason: "modified"})
			continue
		}
		if err := os.Remove(record.Path); err != nil {
			return result, fmt.Errorf("remove Codex profile: %w", err)
		}
		result.Removed = append(result.Removed, CodexProfileName(name))
		delete(state.Profiles, name)
	}
	sort.Strings(result.Removed)
	sort.Slice(result.Skipped, func(left, right int) bool {
		return result.Skipped[left].Name < result.Skipped[right].Name
	})
	if err := store.save(state); err != nil {
		return result, err
	}
	result.Changed = len(result.Removed) > 0
	return result, nil
}

func (store *CodexProfiles) load() (codexProfileState, error) {
	empty := codexProfileState{Version: codexProfileVersion, Profiles: make(map[string]codexProfileRecord)}
	data, err := os.ReadFile(store.state)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, fmt.Errorf("read Codex profile state: %w", err)
	}
	state := empty
	if err := json.Unmarshal(data, &state); err != nil {
		return empty, fmt.Errorf("parse Codex profile state: %w", err)
	}
	if state.Version == 0 {
		state.Version = codexProfileVersion
	}
	if state.Profiles == nil {
		state.Profiles = make(map[string]codexProfileRecord)
	}
	return state, nil
}

func (store *CodexProfiles) save(state codexProfileState) error {
	state.Version = codexProfileVersion
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode Codex profile state: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(store.state), 0700); err != nil {
		return fmt.Errorf("create Codex profile state directory: %w", err)
	}
	return writeAtomicFile(store.state, append(data, '\n'), 0600)
}

func codexProfileContent(profile config.Profile) string {
	envPrefix := strings.TrimSpace(profile.EnvPrefix)
	if envPrefix == "" {
		envPrefix = config.DefaultEnvPrefix
	}
	// Codex 0.167+ 已移除 chat/completions 支持，只接受 Responses API。
	wireAPI := "responses"
	name := CodexProfileName(profile.Name)
	var builder strings.Builder
	builder.WriteString("# Managed by akey. Regenerate with `akey codex`; never store secrets here.\n")
	fmt.Fprintf(&builder, "model = %s\n", tomlString(profile.Model))
	fmt.Fprintf(&builder, "model_provider = %s\n\n", tomlString(name))
	fmt.Fprintf(&builder, "[model_providers.%s]\n", name)
	fmt.Fprintf(&builder, "name = %s\n", tomlString("Akey "+profile.Name))
	fmt.Fprintf(&builder, "base_url = %s\n", tomlString(codexBaseURL(profile)))
	fmt.Fprintf(&builder, "env_key = %s\n", tomlString(envPrefix+"_KEY"))
	fmt.Fprintf(&builder, "wire_api = %s\n", tomlString(wireAPI))
	return builder.String()
}

func codexBaseURL(profile config.Profile) string {
	value := strings.TrimRight(strings.TrimSpace(profile.BaseURL), "/")
	if profile.Provider == "deepseek" && !strings.HasSuffix(value, "/v1") {
		value += "/v1"
	}
	return value
}

func tomlString(value string) string {
	replacer := strings.NewReplacer(
		"\\", "\\\\",
		"\"", "\\\"",
		"\n", "\\n",
		"\r", "\\r",
		"\t", "\\t",
	)
	return "\"" + replacer.Replace(value) + "\""
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeAtomicFile(path string, data []byte, mode os.FileMode) error {
	directory := filepath.Dir(path)
	temp, err := os.CreateTemp(directory, ".akey-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	tempPath := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempPath)
	}
	if err := temp.Chmod(mode); err != nil {
		cleanup()
		return fmt.Errorf("set temporary file mode: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write temporary file: %w", err)
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("flush temporary file: %w", err)
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("close temporary file: %w", err)
	}
	if err := replaceFile(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
