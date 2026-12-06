package agent

// ClaudeCode 管理 Claude Code 顶层 mcpServers 配置。
type ClaudeCode struct {
	jsonAdapter
}

// NewClaudeCode 创建 Claude Code 适配器；configPath 为空时使用 ~/.claude.json。
// ownership 为空时使用默认托管状态文件。
func NewClaudeCode(configPath string, ownership ...*Ownership) *ClaudeCode {
	return &ClaudeCode{jsonAdapter: newJSONAdapter("claude-code", "claude", true, configPath, ownership)}
}
