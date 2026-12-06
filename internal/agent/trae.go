package agent

// Trae 管理 Trae 顶层 mcpServers 配置。
type Trae struct {
	jsonAdapter
}

// NewTrae 创建 Trae 适配器；configPath 为空时使用 ~/.trae/mcp.json。
// ownership 为空时使用默认托管状态文件。
func NewTrae(configPath string, ownership ...*Ownership) *Trae {
	return &Trae{jsonAdapter: newJSONAdapter("trae", "trae", false, configPath, ownership)}
}
