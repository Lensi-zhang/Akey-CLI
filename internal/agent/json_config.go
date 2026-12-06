package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Lensi-zhang/Akey-CLI/internal/config"
	"github.com/Lensi-zhang/Akey-CLI/internal/mcp"
)

type jsonAdapter struct {
	agentName  string
	executable string
	stdio      bool
	path       string
	ownership  *Ownership
}

type jsonConfig struct {
	root        map[string]json.RawMessage
	servers     map[string]json.RawMessage
	data        []byte
	exists      bool
	dropServers bool
}

func newJSONAdapter(agentName, executable string, stdio bool, path string, ownership []*Ownership) jsonAdapter {
	adapter := jsonAdapter{
		agentName:  agentName,
		executable: executable,
		stdio:      stdio,
		path:       path,
	}
	if len(ownership) > 0 && ownership[0] != nil {
		adapter.ownership = ownership[0]
	} else {
		adapter.ownership = defaultOwnership()
	}
	return adapter
}

func traeConfigCandidates(home, appData string) []string {
	candidates := make([]string, 0, 3)
	if appData != "" {
		candidates = append(candidates,
			filepath.Join(appData, "Trae CN", "User", "mcp.json"),
			filepath.Join(appData, "Trae", "User", "mcp.json"),
		)
	}
	return append(candidates, filepath.Join(home, ".trae", "mcp.json"))
}

// DefaultTraePath 优先使用已存在的 Trae CN / Trae 桌面配置，其次回退到 ~/.trae/mcp.json。
func DefaultTraePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory for Trae: %w", err)
	}
	candidates := traeConfigCandidates(home, os.Getenv("APPDATA"))
	for _, candidate := range candidates {
		if _, statErr := os.Stat(candidate); statErr == nil {
			return candidate, nil
		}
	}
	return candidates[len(candidates)-1], nil
}

func DefaultClaudeCodePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory for Claude Code: %w", err)
	}
	return filepath.Join(home, ".claude.json"), nil
}

func (a *jsonAdapter) Name() string {
	return a.agentName
}

func (a *jsonAdapter) configPath() (string, error) {
	if a.path != "" {
		return a.path, nil
	}
	if a.agentName == "trae" {
		return DefaultTraePath()
	}
	return DefaultClaudeCodePath()
}

// containerMissing 报告当前配置是否缺少 mcpServers 容器。
func (a *jsonAdapter) containerMissing(path string) (bool, error) {
	loaded, err := loadJSONConfig(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	_, exists := loaded.root["mcpServers"]
	return !exists, nil
}

func (a *jsonAdapter) Detect() (InstallInfo, error) {
	path, err := a.configPath()
	if err != nil {
		return InstallInfo{}, err
	}
	info := InstallInfo{Name: a.agentName, ConfigPath: path}
	executable, lookErr := exec.LookPath(a.executable)
	if lookErr == nil {
		info.Installed = true
		info.ExecutablePath = executable
	} else if !errors.Is(lookErr, exec.ErrNotFound) {
		return info, fmt.Errorf("detect %s executable: %w", a.agentName, lookErr)
	}
	if _, statErr := os.Stat(path); statErr == nil {
		info.ConfigExists = true
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return info, fmt.Errorf("inspect %s configuration: %w", a.agentName, statErr)
	}
	// Trae 桌面版不一定把可执行文件放进 PATH；存在可管理配置即可视为已检测到。
	if !info.Installed && a.agentName == "trae" && info.ConfigExists {
		info.Installed = true
	}
	return info, nil
}

func (a *jsonAdapter) Status() (Status, error) {
	detected, err := a.Detect()
	if err != nil {
		return Status{}, err
	}
	status := Status{
		Name:           a.agentName,
		Installed:      detected.Installed,
		ConfigPath:     detected.ConfigPath,
		Profiles:       []string{},
		ExecutablePath: detected.ExecutablePath,
	}
	if !detected.ConfigExists {
		return status, nil
	}
	loaded, err := loadJSONConfig(detected.ConfigPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return status, nil
		}
		return Status{}, err
	}
	status.Configured = loaded.exists
	document, err := documentFromRaw(loaded.servers)
	if err != nil {
		return Status{}, err
	}
	status.MCPCount = len(document.MCPServers)
	status.Profiles = profilesFromDocument(document)
	return status, nil
}

func (a *jsonAdapter) Configure(profile config.Profile) (ChangeSet, error) {
	if err := mcp.ValidateName(profile.Name); err != nil {
		return ChangeSet{}, fmt.Errorf("invalid profile: %w", err)
	}
	path, err := a.configPath()
	if err != nil {
		return ChangeSet{}, err
	}
	created, err := a.containerMissing(path)
	if err != nil {
		return ChangeSet{}, err
	}
	previous, existed, err := a.ownership.snapshot(a.agentName, path)
	if err != nil {
		return ChangeSet{}, err
	}
	if created {
		if err := a.ownership.recordContainer(a.agentName, path); err != nil {
			return ChangeSet{}, err
		}
	}
	change, err := a.update(ActionConfigure, func(loaded *jsonConfig) (bool, error) {
		_, exists := loaded.root["mcpServers"]
		return !loaded.exists || !exists, nil
	})
	if err != nil {
		_ = a.ownership.restore(a.agentName, path, previous, existed)
	}
	return change, err
}

func (a *jsonAdapter) AddMCP(profile config.Profile, server mcp.Server) (ChangeSet, error) {
	if err := mcp.ValidateName(profile.Name); err != nil {
		return ChangeSet{}, fmt.Errorf("invalid profile: %w", err)
	}
	if err := server.Validate(); err != nil {
		return ChangeSet{}, err
	}
	if server.Profile != profile.Name {
		return ChangeSet{}, fmt.Errorf("%w: server profile does not match selected profile", ErrConflict)
	}
	entry, err := server.Entry()
	if err != nil {
		return ChangeSet{}, err
	}
	if a.stdio {
		entry.Type = "stdio"
	}
	rawEntry, err := json.Marshal(entry)
	if err != nil {
		return ChangeSet{}, fmt.Errorf("encode MCP entry: %w", err)
	}
	path, err := a.configPath()
	if err != nil {
		return ChangeSet{}, err
	}
	created, err := a.containerMissing(path)
	if err != nil {
		return ChangeSet{}, err
	}
	fingerprint, err := entryFingerprint(entry)
	if err != nil {
		return ChangeSet{}, err
	}
	previous, existed, err := a.ownership.snapshot(a.agentName, path)
	if err != nil {
		return ChangeSet{}, err
	}
	if created {
		if err := a.ownership.recordContainer(a.agentName, path); err != nil {
			return ChangeSet{}, err
		}
	}
	if err := a.ownership.recordServer(a.agentName, path, server.Name, fingerprint, profile.Name); err != nil {
		_ = a.ownership.restore(a.agentName, path, previous, existed)
		return ChangeSet{}, err
	}
	change, err := a.update(ActionAdd, func(loaded *jsonConfig) (bool, error) {
		if _, exists := loaded.servers[server.Name]; exists {
			return false, fmt.Errorf("%w: MCP server %q already exists", ErrConflict, server.Name)
		}
		loaded.servers[server.Name] = rawEntry
		return true, nil
	})
	if err != nil {
		_ = a.ownership.restore(a.agentName, path, previous, existed)
	}
	return change, err
}

func (a *jsonAdapter) RemoveMCP(serverName string) (ChangeSet, error) {
	if err := mcp.ValidateName(serverName); err != nil {
		return ChangeSet{}, err
	}
	change, err := a.update(ActionRemove, func(loaded *jsonConfig) (bool, error) {
		rawEntry, exists := loaded.servers[serverName]
		if !exists {
			return false, nil
		}
		entry, err := decodeEntry(rawEntry)
		if errors.Is(err, errUnsupportedEntry) {
			return false, fmt.Errorf("%w: refusing to remove external MCP server %q", ErrConflict, serverName)
		}
		if err != nil {
			return false, invalidConfigError(serverName, err)
		}
		if !mcp.IsManaged(entry) {
			return false, fmt.Errorf("%w: refusing to remove external MCP server %q", ErrConflict, serverName)
		}
		delete(loaded.servers, serverName)
		return true, nil
	})
	if err == nil && change.Changed {
		if path, pathErr := a.configPath(); pathErr == nil {
			_ = a.ownership.forgetServer(a.agentName, path, serverName)
		}
	}
	return change, err
}

func (a *jsonAdapter) ListMCP() (mcp.Document, error) {
	path, err := a.configPath()
	if err != nil {
		return mcp.Document{}, err
	}
	loaded, err := loadJSONConfig(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return mcp.EmptyDocument(), nil
		}
		return mcp.Document{}, err
	}
	return documentFromRaw(loaded.servers)
}

// Reset 移除 akey 写入且未被修改的托管条目，并按记录清理由 akey 创建的容器。
func (a *jsonAdapter) Reset() (ResetResult, error) {
	path, err := a.configPath()
	if err != nil {
		return ResetResult{}, err
	}
	result := ResetResult{Agent: a.agentName, ConfigPath: path, Removed: []string{}, Skipped: []ResetSkip{}}
	if _, err := loadJSONConfig(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if err := a.ownership.forgetAgent(a.agentName, path); err != nil {
				return result, err
			}
			return result, nil
		}
		return result, err
	}
	records, err := a.ownership.servers(a.agentName, path)
	if err != nil {
		return result, err
	}
	containerCreated, err := a.ownership.containerCreated(a.agentName, path)
	if err != nil {
		return result, err
	}
	remaining := make(map[string]ownershipServer)
	removed := make([]string, 0)
	change, err := a.update(ActionReset, func(current *jsonConfig) (bool, error) {
		names := make([]string, 0, len(current.servers))
		for name := range current.servers {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			rawEntry := current.servers[name]
			entry, err := decodeEntry(rawEntry)
			if errors.Is(err, errUnsupportedEntry) {
				continue
			}
			if err != nil {
				return false, invalidConfigError(name, err)
			}
			if _, managed := mcp.ManagedProfile(entry); !managed {
				continue
			}
			if !managedEntryFieldsOnly(rawEntry) {
				result.Skipped = append(result.Skipped, ResetSkip{Name: name, Reason: "modified"})
				if record, exists := records[name]; exists {
					remaining[name] = record
				}
				continue
			}
			if record, exists := records[name]; exists {
				fingerprint, err := entryFingerprint(entry)
				if err != nil {
					return false, err
				}
				if fingerprint != record.Fingerprint {
					result.Skipped = append(result.Skipped, ResetSkip{Name: name, Reason: "modified"})
					remaining[name] = record
					continue
				}
			}
			delete(current.servers, name)
			removed = append(removed, name)
		}
		changed := len(removed) > 0
		if containerCreated && len(current.servers) == 0 {
			current.dropServers = true
			changed = true
		}
		return changed, nil
	})
	if err != nil {
		return result, err
	}
	result.Removed = append(result.Removed, removed...)
	result.Changed = change.Changed
	result.BackupPath = change.BackupPath

	record := ownershipAgent{ContainerCreated: containerCreated, Servers: remaining}
	if change.Changed && containerCreated && len(remaining) == 0 {
		record.ContainerCreated = false
	}
	if len(remaining) == 0 && !record.ContainerCreated && len(records) == 0 && !containerCreated {
		return result, nil
	}
	if err := a.ownership.replaceAgent(a.agentName, path, record); err != nil {
		return result, err
	}
	return result, nil
}

// RenameProfile 仅改写严格匹配 oldName 的 akey 参数，其他字段保持原值。
func (a *jsonAdapter) RenameProfile(oldName string, profile config.Profile) ([]ChangeSet, error) {
	if err := mcp.ValidateName(oldName); err != nil {
		return nil, fmt.Errorf("invalid old profile: %w", err)
	}
	if err := mcp.ValidateName(profile.Name); err != nil {
		return nil, fmt.Errorf("invalid new profile: %w", err)
	}
	changes := []ChangeSet{}
	if oldName == profile.Name {
		return changes, nil
	}
	renamedEntries := make(map[string]mcp.Entry)
	change, err := a.update(ActionRenameProfile, func(loaded *jsonConfig) (bool, error) {
		changed := false
		for name, rawEntry := range loaded.servers {
			entry, err := decodeEntry(rawEntry)
			if errors.Is(err, errUnsupportedEntry) {
				continue
			}
			if err != nil {
				return false, invalidConfigError(name, err)
			}
			profileName, managed := mcp.ManagedProfile(entry)
			if !managed || profileName != oldName {
				continue
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(rawEntry, &fields); err != nil || fields == nil {
				return false, invalidConfigError(name, errors.New("entry must be an object"))
			}
			entry.Args = append([]string(nil), entry.Args...)
			entry.Args[2] = profile.Name
			rawArgs, err := json.Marshal(entry.Args)
			if err != nil {
				return false, fmt.Errorf("%w: encode renamed args: %v", ErrInvalidConfig, err)
			}
			fields["args"] = rawArgs
			updatedEntry, err := json.Marshal(fields)
			if err != nil {
				return false, fmt.Errorf("%w: encode renamed entry: %v", ErrInvalidConfig, err)
			}
			loaded.servers[name] = updatedEntry
			renamedEntries[name] = entry
			changed = true
		}
		return changed, nil
	})
	if err != nil {
		return nil, err
	}
	if change.Changed {
		changes = append(changes, change)
		a.refreshFingerprints(profile.Name, renamedEntries)
	}
	return changes, nil
}

// refreshFingerprints 只更新已有托管记录的条目，不接管用户手工创建的配置。
func (a *jsonAdapter) refreshFingerprints(profileName string, entries map[string]mcp.Entry) {
	path, err := a.configPath()
	if err != nil {
		return
	}
	records, err := a.ownership.servers(a.agentName, path)
	if err != nil {
		return
	}
	for name, entry := range entries {
		if _, exists := records[name]; !exists {
			continue
		}
		fingerprint, err := entryFingerprint(entry)
		if err != nil {
			continue
		}
		_ = a.ownership.recordServer(a.agentName, path, name, fingerprint, profileName)
	}
}

func (a *jsonAdapter) update(action string, mutate func(*jsonConfig) (bool, error)) (ChangeSet, error) {
	path, err := a.configPath()
	if err != nil {
		return ChangeSet{}, err
	}
	change := ChangeSet{Agent: a.agentName, Action: action, ConfigPath: path}
	loaded, err := loadJSONConfig(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return change, err
	}
	if errors.Is(err, os.ErrNotExist) {
		loaded = emptyJSONConfig()
	}
	changed, err := mutate(loaded)
	if err != nil || !changed {
		return change, err
	}
	if loaded.dropServers {
		if !loaded.exists {
			return change, nil
		}
		delete(loaded.root, "mcpServers")
	} else {
		rawServers, err := json.Marshal(loaded.servers)
		if err != nil {
			return change, fmt.Errorf("%w: encode mcpServers: %v", ErrInvalidConfig, err)
		}
		loaded.root["mcpServers"] = rawServers
	}
	output, err := json.MarshalIndent(loaded.root, "", "  ")
	if err != nil {
		return change, fmt.Errorf("%w: encode configuration: %v", ErrInvalidConfig, err)
	}
	output = append(output, '\n')
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return change, fmt.Errorf("create agent configuration directory: %w", err)
	}
	if loaded.exists {
		backupPath, err := writeBackup(path, loaded.data)
		if err != nil {
			return change, err
		}
		change.BackupPath = backupPath
	}
	if err := atomicWrite(path, output); err != nil {
		return change, err
	}
	change.Changed = true
	return change, nil
}

func emptyJSONConfig() *jsonConfig {
	return &jsonConfig{
		root:    make(map[string]json.RawMessage),
		servers: make(map[string]json.RawMessage),
	}
}

func loadJSONConfig(path string) (*jsonConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("%w: %s is empty", ErrInvalidConfig, path)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("%w: parse %s: %v", ErrInvalidConfig, path, err)
	}
	if root == nil {
		return nil, fmt.Errorf("%w: %s must contain a JSON object", ErrInvalidConfig, path)
	}
	servers := make(map[string]json.RawMessage)
	if rawServers, exists := root["mcpServers"]; exists {
		if bytes.Equal(bytes.TrimSpace(rawServers), []byte("null")) {
			return nil, fmt.Errorf("%w: mcpServers must be an object", ErrInvalidConfig)
		}
		if err := json.Unmarshal(rawServers, &servers); err != nil {
			return nil, fmt.Errorf("%w: mcpServers must be an object: %v", ErrInvalidConfig, err)
		}
		if servers == nil {
			return nil, fmt.Errorf("%w: mcpServers must be an object", ErrInvalidConfig)
		}
	}
	for name, rawEntry := range servers {
		if err := mcp.ValidateName(name); err != nil {
			// 外部 Agent 允许更宽松的条目名；这类条目不由 akey 管理。
			continue
		}
		if _, err := decodeEntry(rawEntry); err != nil && !errors.Is(err, errUnsupportedEntry) {
			return nil, invalidConfigError(name, err)
		}
	}
	return &jsonConfig{root: root, servers: servers, data: data, exists: true}, nil
}

func invalidConfigError(name string, err error) error {
	return fmt.Errorf("%w: invalid MCP server %q: %v", ErrInvalidConfig, name, err)
}

var errUnsupportedEntry = errors.New("unsupported MCP transport entry")

func decodeEntry(raw json.RawMessage) (mcp.Entry, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return mcp.Entry{}, errors.New("entry must be an object")
	}
	if fields == nil {
		return mcp.Entry{}, errors.New("entry must be an object")
	}
	var entry mcp.Entry
	rawCommand, exists := fields["command"]
	if !exists {
		// HTTP / SSE 等非 stdio 条目不归 akey 管理，调用方应跳过而不是判定整个配置无效。
		if _, hasURL := fields["url"]; hasURL {
			return mcp.Entry{}, errUnsupportedEntry
		}
		if rawType, hasType := fields["type"]; hasType {
			var entryType string
			if json.Unmarshal(rawType, &entryType) == nil && entryType != "" && entryType != "stdio" {
				return mcp.Entry{}, errUnsupportedEntry
			}
		}
		return mcp.Entry{}, errors.New("command must be a non-empty string")
	}
	if json.Unmarshal(rawCommand, &entry.Command) != nil || strings.TrimSpace(entry.Command) == "" {
		return mcp.Entry{}, errors.New("command must be a non-empty string")
	}
	entry.Args = []string{}
	if rawArgs, exists := fields["args"]; exists {
		if err := json.Unmarshal(rawArgs, &entry.Args); err != nil || entry.Args == nil {
			return mcp.Entry{}, errors.New("args must be an array of strings")
		}
	}
	if rawType, exists := fields["type"]; exists {
		if err := json.Unmarshal(rawType, &entry.Type); err != nil {
			return mcp.Entry{}, errors.New("type must be a string")
		}
	}
	return entry, nil
}

func documentFromRaw(servers map[string]json.RawMessage) (mcp.Document, error) {
	document := mcp.EmptyDocument()
	for name, rawEntry := range servers {
		entry, err := decodeEntry(rawEntry)
		if errors.Is(err, errUnsupportedEntry) {
			continue
		}
		if err != nil {
			return mcp.Document{}, invalidConfigError(name, err)
		}
		entry.Args = append([]string(nil), entry.Args...)
		if entry.Args == nil {
			entry.Args = []string{}
		}
		document.MCPServers[name] = entry
	}
	return document, nil
}

func profilesFromDocument(document mcp.Document) []string {
	unique := make(map[string]struct{})
	for _, entry := range document.MCPServers {
		if profile, managed := mcp.ManagedProfile(entry); managed {
			unique[profile] = struct{}{}
		}
	}
	profiles := make([]string, 0, len(unique))
	for profile := range unique {
		profiles = append(profiles, profile)
	}
	sort.Strings(profiles)
	return profiles
}

func writeBackup(path string, data []byte) (string, error) {
	directory := filepath.Dir(path)
	file, err := os.CreateTemp(directory, "."+filepath.Base(path)+".backup-*")
	if err != nil {
		return "", fmt.Errorf("create configuration backup: %w", err)
	}
	backupPath := file.Name()
	ok := false
	defer func() {
		_ = file.Close()
		if !ok {
			_ = os.Remove(backupPath)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		return "", fmt.Errorf("protect configuration backup: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		return "", fmt.Errorf("write configuration backup: %w", err)
	}
	if err := file.Sync(); err != nil {
		return "", fmt.Errorf("flush configuration backup: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("close configuration backup: %w", err)
	}
	ok = true
	return backupPath, nil
}

func atomicWrite(path string, data []byte) error {
	directory := filepath.Dir(path)
	file, err := os.CreateTemp(directory, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary agent configuration: %w", err)
	}
	temporaryPath := file.Name()
	committed := false
	defer func() {
		_ = file.Close()
		if !committed {
			_ = os.Remove(temporaryPath)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		return fmt.Errorf("protect temporary agent configuration: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		return fmt.Errorf("write temporary agent configuration: %w", err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("flush temporary agent configuration: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close temporary agent configuration: %w", err)
	}
	if err := replaceFile(temporaryPath, path); err != nil {
		return fmt.Errorf("atomically replace agent configuration: %w", err)
	}
	committed = true
	return nil
}
