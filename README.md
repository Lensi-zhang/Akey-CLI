# Akey-CLI

Akey-CLI（命令名 `akey`）是一个安全的 API Key 与本地 AI Agent 管理工具。它将 Profile 元数据与 API Key 严格分离，通过操作系统密钥环保存密钥，并仅在子进程的独立环境中注入所需变量。

支持火山方舟、OpenAI、DeepSeek、Moonshot AI、OpenRouter及自定义 OpenAI 兼容服务，并可初始化 Trae、Claude Code 和管理 Agent MCP。

当前版本：`1.3.0`

## 核心特性

- **无需 Go 环境**：Windows、macOS、Linux 均可使用一条命令安装。
- **服务商预设**：自动填写 Base URL，普通 API Key、Agent Plan 和 Coding Plan 分开管理。
- **一次向导完成**：选择服务商后打开官方控制台，填写 Model、隐藏输入 Key；Profile 和默认环境自动处理。
- **系统密钥环**：Windows 使用 WinCred，macOS 使用 Keychain，Linux 使用 Secret Service。
- **密钥零明文落盘**：不提供文件后端，不在密钥环不可用时降级保存明文。
- **纯净环境注入**：`akey run` 不经过 Shell，不修改父进程或当前终端环境。
- **Agent 适配器**：安全合并 Trae 和 Claude Code JSON 配置；通过官方 Codex CLI 管理 Codex MCP。
- **交互式控制台**：裸 `akey` 提供多页面 TUI，管理 Profile、Agent 并运行命令。
- **Agent 配置可回滚**：`akey agent reset` 只清理 Akey 写入且未被修改的条目。
- **原生 Codex Profile**：`akey codex` 直接使用当前 Profile，不把 Key 写入配置文件。
- **桌面入口**：`akey build codex|trae` 生成带图标的启动快捷方式。

## v1.3.0 更新

- 初始化向导重构为步骤式 TUI。
- 新增多页面启动控制台：仪表盘、Profile 管理、Agent 管理、运行命令。
- 新增 `akey agent reset` 和托管字段指纹。
- 新增 `akey codex` 原生 Profile 与 `akey trae` 启动入口。
- 新增 `akey build <agent>` 桌面快捷方式。
- 完善 Trae CN、Codex 新版 MCP 配置检测。

## 一键安装

### Windows

在 PowerShell 中执行：

```powershell
irm https://github.com/Lensi-zhang/Akey-CLI/releases/latest/download/install.ps1 | iex
```

安装到 `%LOCALAPPDATA%\Programs\Akey\bin`，并加入当前用户 PATH。安装后重新打开终端。

### macOS / Linux

```bash
curl -fsSL https://github.com/Lensi-zhang/Akey-CLI/releases/latest/download/install.sh | sh
```

安装到 `$HOME/.local/bin`。如果安装器提示该目录不在 PATH，请先按提示将其加入 PATH，再重新打开终端。

也可以从 [GitHub Releases](https://github.com/Lensi-zhang/Akey-CLI/releases/latest) 手动下载对应平台的压缩包和 SHA256 校验文件。OpenWrt/MIPS 请使用手动安装。

## 卸载

### Windows

```powershell
irm https://github.com/Lensi-zhang/Akey-CLI/releases/latest/download/install.ps1 -OutFile install.ps1
.\install.ps1 -Uninstall
```

只删除可执行文件和 PATH 条目，保留 Profile 数据与密钥环中的 Key。确认不再需要这些数据后，可一并清理：

```powershell
.\install.ps1 -Uninstall -Purge
```

### macOS / Linux

```bash
curl -fsSL https://github.com/Lensi-zhang/Akey-CLI/releases/latest/download/install.sh | sh -s -- --uninstall
```

`--purge` 会同时删除 `~/.akey` 中的数据，并调用 `akey profile delete` 清理密钥环条目：

```bash
curl -fsSL https://github.com/Lensi-zhang/Akey-CLI/releases/latest/download/install.sh | sh -s -- --uninstall --purge
```

OpenWrt/MIPS 手动安装的用户，直接删除 `akey` 二进制即可；如需彻底清理，先执行 `akey profile delete <name> --yes`，再删除 `~/.akey`。

## 快速开始

直接运行：

```bash
akey
```

首次运行会进入步骤式 TUI 向导；已有 Profile 时则进入多页面 TUI 控制台，可用 `↑`/`↓` 或 `j`/`k` 选择，Enter 进入，`Esc` 返回，`q` 退出。需要新建或更新 Profile 时运行 `akey helper`。

控制台页面：

- **仪表盘**：当前环境、Key 状态、Profile 和 Agent 概览。
- **Profile 管理**：Enter 设为当前，`n` 新建，`t` 轮换 Key，`d` 删除。
- **Agent 管理**：`c` 配置，`r` 重置，`b` 创建桌面入口。
- **运行命令**：输入命令后按 Enter，通过 `akey run` 在纯净环境中执行。

删除 Profile、重置 Agent 等操作会先进入确认页。Key 输入以等长 `*` 掩码显示，保存后立即清空。

不想显示状态面板时，可使用 `akey --no-dashboard`，或设置环境变量 `AKEY_NO_DASHBOARD=1`；此时无参数 `akey` 直接显示帮助。

向导流程：

1. 使用 `↑`/`↓`（或 `j`/`k`）选择服务商和 Key 类型，按 `Enter` 确认；向导会尝试打开对应的官方控制台，Custom 还需填写 Base URL。
2. 从控制台复制并填写 Model 或 Endpoint ID，再输入 API Key 或 Plan Key。Key 以等长 `*` 掩码显示；输入步骤支持 `←`/`→`、`Home`/`End`、`Backspace`/`Delete` 编辑。
3. 保存后按提示选择是否执行 Agent 基础初始化；多个 Agent 时使用方向键选择，Agent 阶段可按 `Esc` 跳过。结果页按 `Enter` 退出。

这里只会打开官方网页，不会读取浏览器登录状态或自动获取 Key，也不是 OAuth 授权。浏览器打开失败时，可按终端显示的 URL 手动访问；Custom 没有预设控制台地址，需要手动打开所用服务的控制台。

向导会自动创建 Profile、将 Key 保存到系统密钥环并设为当前默认环境。检测到 Trae 或 Claude Code 时，会在确认后初始化基础配置；该操作只准备 `mcpServers`，不会绑定模型或写入 Key。Codex 无需独立全局配置。

### 普通 Key 与 Plan Key 分开

火山方舟提供三个独立预设：

| 预设 | Key 类型 | Base URL |
| --- | --- | --- |
| 火山方舟（普通 API Key） | `api` | `https://ark.cn-beijing.volces.com/api/v3` |
| 火山方舟 Agent Plan | `agent-plan` | `https://ark.cn-beijing.volces.com/api/plan/v3` |
| 火山方舟 Coding Plan | `coding-plan` | `https://ark.cn-beijing.volces.com/api/coding/v3` |

每种类型使用不同 Profile、Endpoint 和密钥环项。即使录入的 Key 字符串相同，也不会自动共用凭证或切换计费通道。需要更换类型时请新建 Profile，不要在原 Profile 上混用。

其他预设包括 OpenAI、DeepSeek、Moonshot AI、OpenRouter 和 Custom。Custom 需要额外填写 Base URL。

### 安全运行程序

```bash
akey run --profile volcengine -- python app.py
```

默认注入 `API_KEY`、`API_BASE_URL`、`API_MODEL`，不修改当前终端环境。省略 `--profile` 时使用向导设置的默认 Profile。

## 高级用法

### Profile 与 Key

```bash
akey profile list
akey profile show volcengine
akey profile current
akey profile use volcengine

# 高级创建方式；Credential Type 创建后不可修改
akey profile create volc-plan \
  --provider volcengine \
  --credential-type agent-plan \
  --base-url https://ark.cn-beijing.volces.com/api/plan/v3 \
  --model your-model-or-endpoint-id \
  --non-interactive

# Key 只能通过隐藏输入录入，不支持 --api-key 或 --key
akey auth login --profile volc-plan
akey auth status --profile volc-plan
akey profile use volc-plan
```

支持的 `--credential-type` 为 `api`、`agent-plan`、`coding-plan`，缺省为 `api`。其他高级操作：

```bash
akey profile update volcengine --model new-model
akey profile rename volcengine volc-prod
akey profile delete volc-prod --yes
akey auth logout --profile volc-plan --yes
```

### Agent 与 MCP

```bash
akey agent list
akey agent detect
akey agent status
akey agent configure trae --profile volcengine

# 只清理 akey 写入且未被修改的配置；非交互场景必须带 --yes
akey agent reset trae --yes

akey agent mcp add trae my-server \
  --profile volcengine \
  --command your-mcp-server \
  --arg=--stdio

akey agent mcp list trae
akey agent mcp remove trae my-server --yes
```

Agent 中保存的 MCP 启动形式为 `akey run --profile <name> -- <server-command> [args...]`。API Key 不会写入 Agent 配置，只在 MCP Server 启动时从系统密钥环读取并注入子进程。

`akey agent reset` 只清理 akey 写入且未被修改的 MCP 条目，并移除由 akey 创建的 `mcpServers` 容器；用户改过的条目会保留并在结果中标记为 `skipped`。

### Codex 原生 Profile

`akey codex` 使用当前 Profile 生成 Codex 原生 profile，并在注入后的环境中启动 Codex：

```bash
akey codex
akey codex --profile volcengine
akey codex exec "review this repo"
```

生成的配置文件位于 `$CODEX_HOME/akey-<profile>.config.toml`（默认 `~/.codex`），只包含 Base URL、Model 和 `env_key`，不包含任何 Key。启动时由 `akey run` 注入 `<PREFIX>_KEY`。

Codex 0.167 起只支持 Responses API，因此 Akey 统一写入 `wire_api = "responses"`；Provider 需要支持 `/responses` 端点。

```bash
akey agent reset codex --yes
```

会删除未被修改的 akey 原生 profile。Trae 桌面版的模型配置由应用自身管理，Akey 只配置其 MCP。

在桌面创建启动入口：

```bash
akey build codex --dir C:\path\to\project
akey build trae --dir C:\path\to\project
```

Windows 生成 `.lnk`：Codex 使用 OpenAI 标志，Trae 使用其自身图标；macOS 生成 `.command`，Linux 生成 `.desktop`。入口只保存 Agent、Profile 名称和工作目录，不包含 Key。

### Trae

```bash
akey trae
akey trae C:\path\to\project
akey build trae --dir C:\path\to\project
```

`akey trae` 启动 Trae，并显式提示模型由 Trae 自身管理。Akey 只负责 Trae 的 MCP 配置，不会把 Profile 的 Key 写入 Trae。

机器可读输出：

```bash
akey agent detect --output json
akey agent status trae --output json
akey agent reset trae --yes --output json
```

`akey helper` 始终进入精简向导；无参数 `akey` 在已有 Profile 时进入交互式状态面板，非 TTY、`--non-interactive` 或 `--output json` 时输出静态面板/JSON。机器可读输出可使用 `--output json`，自动化可使用 `--non-interactive`。

### 手动 Shell 会话

优先使用 `akey run`。确需在当前 Shell 中设置变量时，可以显式导出：

```bash
eval "$(akey env export --profile volcengine --shell bash)"
eval "$(akey env unset --profile volcengine --shell bash)"
```

`env export` 的输出包含真实 Key。导出后变量会存在于当前 Shell，并可能被子进程读取；使用完毕应执行 `env unset` 生成的脚本进行清理。为避免被结构化日志收集，`env export/unset` 不支持 JSON 输出。

### 使用 Go 安装（开发者）

需要 Go 1.24 或更高版本：

```bash
go install github.com/Lensi-zhang/Akey-CLI/cmd/akey@latest
```

`go install` 默认安装到 `go env GOPATH` 下的 `bin` 目录，请确保该目录已加入 PATH。

### 从源码构建

```bash
git clone https://github.com/Lensi-zhang/Akey-CLI.git
cd Akey-CLI
go build -o akey ./cmd/akey
```

Windows 可将输出文件设为 `akey.exe`。运行测试：

```bash
go test ./...
go vet ./...
go test -race ./...
```

竞态检测需要启用 CGO 和可用的 C 编译器。

## 平台要求

| 平台 | 密钥存储 | 构建目标 |
| --- | --- | --- |
| Windows | Windows 凭据管理器（WinCred） | AMD64、ARM64 |
| macOS | Keychain | AMD64、ARM64 |
| Linux | Secret Service | AMD64、ARM64、ARMv7 |
| OpenWrt | Secret Service 兼容后端 | MIPS、MIPSLE |

Linux 和 OpenWrt 需要可用的 Secret Service（例如 GNOME Keyring 及 D-Bus 会话）。密钥服务不可用时，相关命令会安全失败，不会写入明文文件。

## 安全说明

- Profile 元数据保存在 `~/.akey/profiles.json`，不包含 API Key 或 Plan Key。
- 密钥以不可变 Profile ID 关联到系统密钥环；普通、Agent Plan、Coding Plan Profile 的密钥环项彼此独立。
- 除用户显式调用 `env export` 外，任何命令都不会输出真实 Key。
- 不提供通过命令行参数传递 Key 的方式，避免 Shell 历史和进程列表泄露。
- Agent 配置只包含非敏感启动信息，不接收 Key。

详细设计和安全约束见 [正式开发文档](docs/DEVELOPMENT.md)。

## 问题反馈

请在 [GitHub Issues](https://github.com/Lensi-zhang/Akey-CLI/issues) 提交问题。不要附上真实 API Key、Plan Key、密钥环内容或包含凭据的 Shell 导出结果。
