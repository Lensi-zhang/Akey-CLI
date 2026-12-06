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
	"sync"
	"time"

	"github.com/Lensi-zhang/Akey-CLI/internal/mcp"
)

const ownershipVersion = 1

// ResetSkip 描述因被外部修改而保留的托管条目。
type ResetSkip struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// ResetResult 描述一次 Agent 配置重置的结果。
type ResetResult struct {
	Agent      string      `json:"agent"`
	ConfigPath string      `json:"config_path,omitempty"`
	BackupPath string      `json:"backup_path,omitempty"`
	Changed    bool        `json:"changed"`
	Removed    []string    `json:"removed"`
	Skipped    []ResetSkip `json:"skipped"`
}

type ownershipServer struct {
	Fingerprint string `json:"fingerprint"`
	Profile     string `json:"profile,omitempty"`
	UpdatedAt   string `json:"updated_at"`
}

type ownershipAgent struct {
	ConfigPath       string                     `json:"config_path,omitempty"`
	ContainerCreated bool                       `json:"container_created,omitempty"`
	Servers          map[string]ownershipServer `json:"servers,omitempty"`
}

type ownershipState struct {
	Version int                       `json:"version"`
	Agents  map[string]ownershipAgent `json:"agents"`
}

// Ownership 记录 akey 写入 Agent 配置的字段指纹，用于 reset 时只删除未被修改的内容。
type Ownership struct {
	mu      sync.Mutex
	path    string
	initErr error
}

// DefaultOwnershipPath 返回托管状态文件的默认路径。
func DefaultOwnershipPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".akey", "agent-state.json"), nil
}

var ownershipPathResolver = DefaultOwnershipPath

// NewOwnership 在不传路径或传入空路径时使用默认路径，自定义路径仅用于调用方显式隔离存储。
func NewOwnership(paths ...string) *Ownership {
	store := &Ownership{}
	if len(paths) > 1 {
		store.initErr = errors.New("NewOwnership accepts at most one path")
		return store
	}
	var path string
	if len(paths) == 1 {
		path = paths[0]
	}
	if path == "" {
		path, store.initErr = ownershipPathResolver()
	} else {
		path = filepath.Clean(path)
	}
	store.path = path
	return store
}

func defaultOwnership() *Ownership {
	return NewOwnership()
}

func emptyOwnershipState() ownershipState {
	return ownershipState{Version: ownershipVersion, Agents: make(map[string]ownershipAgent)}
}

func (o *Ownership) ready() error {
	if o == nil {
		return errors.New("agent ownership store is not initialized")
	}
	if o.initErr != nil {
		return fmt.Errorf("resolve agent ownership path: %w", o.initErr)
	}
	if o.path == "" {
		return errors.New("agent ownership path is empty")
	}
	return nil
}

func (o *Ownership) load() (ownershipState, error) {
	if err := o.ready(); err != nil {
		return ownershipState{}, err
	}
	data, err := os.ReadFile(o.path)
	if errors.Is(err, os.ErrNotExist) {
		return emptyOwnershipState(), nil
	}
	if err != nil {
		return ownershipState{}, fmt.Errorf("read agent ownership state: %w", err)
	}
	state := emptyOwnershipState()
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&state); err != nil {
		return ownershipState{}, fmt.Errorf("parse agent ownership state: %w", err)
	}
	if state.Version != ownershipVersion {
		return ownershipState{}, fmt.Errorf("unsupported agent ownership version: %d", state.Version)
	}
	if state.Agents == nil {
		state.Agents = make(map[string]ownershipAgent)
	}
	return state, nil
}

func (o *Ownership) save(state ownershipState) error {
	directory := filepath.Dir(o.path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create agent ownership directory: %w", err)
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode agent ownership state: %w", err)
	}
	data = append(data, '\n')
	return atomicWrite(o.path, data)
}

// agentRecord 返回与指定配置路径匹配的记录；路径不一致时视为无记录。
func (o *Ownership) agentRecord(state ownershipState, agentName, configPath string) (ownershipAgent, bool) {
	record, exists := state.Agents[agentName]
	if !exists {
		return ownershipAgent{}, false
	}
	if record.ConfigPath != "" && configPath != "" && record.ConfigPath != configPath {
		return ownershipAgent{}, false
	}
	return record, true
}

func (o *Ownership) snapshot(agentName, configPath string) (ownershipAgent, bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	state, err := o.load()
	if err != nil {
		return ownershipAgent{}, false, err
	}
	record, exists := o.agentRecord(state, agentName, configPath)
	return record, exists, nil
}

func (o *Ownership) restore(agentName, configPath string, previous ownershipAgent, existed bool) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	state, err := o.load()
	if err != nil {
		return err
	}
	if !existed {
		delete(state.Agents, agentName)
		return o.save(state)
	}
	previous.ConfigPath = configPath
	state.Agents[agentName] = previous
	return o.save(state)
}

func (o *Ownership) servers(agentName, configPath string) (map[string]ownershipServer, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	state, err := o.load()
	if err != nil {
		return nil, err
	}
	record, exists := o.agentRecord(state, agentName, configPath)
	if !exists {
		return map[string]ownershipServer{}, nil
	}
	result := make(map[string]ownershipServer, len(record.Servers))
	for name, entry := range record.Servers {
		result[name] = entry
	}
	return result, nil
}

func (o *Ownership) containerCreated(agentName, configPath string) (bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	state, err := o.load()
	if err != nil {
		return false, err
	}
	record, exists := o.agentRecord(state, agentName, configPath)
	if !exists {
		return false, nil
	}
	return record.ContainerCreated, nil
}

func (o *Ownership) recordContainer(agentName, configPath string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	state, err := o.load()
	if err != nil {
		return err
	}
	record, _ := o.agentRecord(state, agentName, configPath)
	record.ConfigPath = configPath
	record.ContainerCreated = true
	state.Agents[agentName] = record
	return o.save(state)
}

func (o *Ownership) recordServer(agentName, configPath, server, fingerprint, profile string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	state, err := o.load()
	if err != nil {
		return err
	}
	record, _ := o.agentRecord(state, agentName, configPath)
	record.ConfigPath = configPath
	if record.Servers == nil {
		record.Servers = make(map[string]ownershipServer)
	}
	record.Servers[server] = ownershipServer{
		Fingerprint: fingerprint,
		Profile:     profile,
		UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
	}
	state.Agents[agentName] = record
	return o.save(state)
}

func (o *Ownership) forgetServer(agentName, configPath, server string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	state, err := o.load()
	if err != nil {
		return err
	}
	record, exists := o.agentRecord(state, agentName, configPath)
	if !exists {
		return nil
	}
	delete(record.Servers, server)
	if len(record.Servers) == 0 && !record.ContainerCreated {
		delete(state.Agents, agentName)
	} else {
		state.Agents[agentName] = record
	}
	return o.save(state)
}

func (o *Ownership) forgetAgent(agentName, configPath string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	state, err := o.load()
	if err != nil {
		return err
	}
	if _, exists := o.agentRecord(state, agentName, configPath); !exists {
		return nil
	}
	delete(state.Agents, agentName)
	return o.save(state)
}

// replaceAgent 用剩余托管内容重建记录；没有剩余内容时删除记录。
func (o *Ownership) replaceAgent(agentName, configPath string, record ownershipAgent) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	state, err := o.load()
	if err != nil {
		return err
	}
	if len(record.Servers) == 0 && !record.ContainerCreated {
		delete(state.Agents, agentName)
		return o.save(state)
	}
	record.ConfigPath = configPath
	if record.Servers == nil {
		record.Servers = make(map[string]ownershipServer)
	}
	state.Agents[agentName] = record
	return o.save(state)
}

// entryFingerprint 对 akey 托管的条目字段做规范化摘要。
func entryFingerprint(entry mcp.Entry) (string, error) {
	args := entry.Args
	if args == nil {
		args = []string{}
	}
	entryType := entry.Type
	if entryType == "" {
		entryType = "stdio"
	}
	canonical := struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
		Type    string   `json:"type"`
	}{Command: entry.Command, Args: args, Type: entryType}
	data, err := json.Marshal(canonical)
	if err != nil {
		return "", fmt.Errorf("encode MCP entry fingerprint: %w", err)
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// managedEntryFieldsOnly 报告条目是否只包含 akey 写入的字段。
func managedEntryFieldsOnly(raw json.RawMessage) bool {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return false
	}
	for key := range fields {
		switch key {
		case "command", "args", "type":
		default:
			return false
		}
	}
	return true
}
