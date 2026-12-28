# 外部 agent（MCP）

桌面版（macOS、Windows、Linux）可以让这台电脑上的 agent（Claude Code、Codex、Cursor……）读写任务：应用里带一个 [MCP](https://modelcontextprotocol.io/) 服务，地址是 `http://127.0.0.1:47610/mcp`。默认关着，打开后也只能读，“允许修改”是另一个开关。应用开着时才能连（窗口关了、缩在菜单栏或托盘里也算开着）。手机版没有。

两个客户端各写了一份，行为一样：工具的说明、参数和使用说明逐字节相同，改一边要改另一边。

| | Swift 版（`apple/OpenTodoKit/Sources/`） | MyGo 版（`mygo/internal/`） |
|---|---|---|
| 工具和规则 | `OpenTodoAssistant/ExternalTools.swift` | `assistant/external_tools.go` |
| 协议、鉴权 | `OpenTodoSystem/MCPHandler.swift` | `mcp/server.go` |
| HTTP 监听 | `OpenTodoSystem/MCPServer.swift`（Network.framework） | `mcp/server.go`（net/http） |
| 开关、端口、令牌 | `OpenTodoUI/System/MCPService.swift` | `app/mcp.go` |
| 设置界面 | `OpenTodoUI/System/MCPSettings.swift` | `ui/settings_mcp.go` |

## 怎么连

1. 打开“设置 › AI 助手 › 外部 agent（MCP）”里的“允许外部 agent 连接”。要让它改东西，再打开“允许修改”。
2. 点“复制配置”，得到这样一段（令牌是真的，不要发给别人，也不要提交进仓库）：

```json
{
  "mcpServers": {
    "opentodo": {
      "type": "http",
      "url": "http://127.0.0.1:47610/mcp",
      "headers": {
        "Authorization": "Bearer <令牌>"
      }
    }
  }
}
```

3. 放进 agent 的配置：

- **Claude Code**：把上面的 `opentodo` 一项放进 `~/.claude.json` 的 `mcpServers`，或者运行

  ```sh
  claude mcp add --scope user --transport http opentodo http://127.0.0.1:47610/mcp --header "Authorization: Bearer <令牌>"
  ```

- **Cursor**：放进 `~/.cursor/mcp.json`。
- **Codex**：`~/.codex/config.toml` 里写

  ```toml
  [mcp_servers.opentodo]
  url = "http://127.0.0.1:47610/mcp"
  http_headers = { "Authorization" = "Bearer <令牌>" }
  ```

- 别的 agent 要支持 Streamable HTTP 和自定义请求头。只支持 stdio 的连不上，在云端跑的（网页版的聊天应用）也连不到本机。

连不上时：应用开着吗，开关开着吗，设置里有没有写端口被占用（点“换一个端口”后要重新复制配置），令牌是不是重新生成过。

## 工具

| 工具 | 做什么 | 要“允许修改” |
|---|---|---|
| `find_tasks`、`get_task` | 查找任务（`limit`、`offset` 翻页）；一个任务的全部内容 | |
| `list_lists` | 清单（带分组）、标签、过滤器，现在的时间和时区 | |
| `get_stats`、`get_schedule`、`plan_day` | 完成统计；某几天的日程；排今天要用的素材 | |
| `list_habits_countdowns` | 习惯和倒数日（模块开着时） | |
| `create_tasks`、`update_tasks`、`complete_tasks` | 新建、修改、完成任务 | ✓ |
| `trash_tasks`、`restore_tasks` | 放进垃圾桶、从垃圾桶恢复 | ✓ |
| `edit_subtasks` | 加、改、删子任务 | ✓ |
| `manage_lists` | 新建清单、分组、过滤器，或给它们改名、改条件 | ✓ |

它们就是 AI 助手的工具（同一个 `ToolExecutor`），不经过 OpenTodo 的模型，不占次数，也不要登录。和在应用里用时不一样的地方：

- **没有的工具**：要动界面或要人回答的（`navigate`、`ask_user`、`suggest_changes`）、`focus`、`change_settings`、`habit_checkin`、`manage_habits_countdowns`；`plan_day` 不给建议卡片（`propose`）。
- **ID 是数据库里的 ID**，不是对话里的短号 `t1`，重启以后还有效；键名是 `id`。
- **没有人确认，所以该先问的都不做**：删除清单、分组、过滤器、习惯、倒数日一律拒绝，任务只能进垃圾桶，一次调用最多改 20 项。被拒的调用一处都不改。放行的写操作是一张白名单（`mayRun` / `externalMayWrite`），以后加了新的写操作，不写进去就到不了外面。
- 每次调用都重新读时间、数据和模块开关；几个调用同时来时一个一个做。开始做了就做完，agent 中途断开也一样。
- 备注完整返回，不截断：agent 会把读到的改一改写回来，截断了就丢内容。
- 工具带 `readOnlyHint` / `destructiveHint`，agent 可以据此决定要不要先问用户。
- 从外面改的没有应用内的撤销。改完界面马上更新，也照常同步。删掉的子任务找不回来。

## 谁能连

- 只监听 `127.0.0.1`。
- 每个请求都要带 `Authorization: Bearer <令牌>`。令牌是 256 位随机数，第一次打开时生成，存在系统的钥匙串 / 凭据库里（Swift 版是 `<包名>.mcp`，MyGo 版是 `mcp.token`），不进数据库、不进日志、不同步。钥匙串或凭据库用不了时这个功能就用不了，不会改存别处；没有凭据库的 Linux（没有 GNOME Keyring 或 KWallet）开关是灰的，写着原因。
- `Host` 只认 `127.0.0.1:<端口>` 和 `localhost:<端口>`，`Origin` 有的话要是本机的：网页（包括把自己的域名解析到 127.0.0.1 的）进不来。
- 请求体最大 1 MB，JSON 嵌套最多 100 层。先看请求头再读请求体，没有令牌的连不到 JSON 那一步。
- “重新生成令牌”后旧的马上失效。
- 开关和端口存在本机（Swift 版在 UserDefaults，MyGo 版在 `key_values`，退出登录时跟着清掉），不同步。

agent 读到的任务会进它的上下文，也就可能发给它所用的模型服务；设置里写明了这一点。

## 协议

Streamable HTTP，只有工具，每个 POST 回一个 JSON，不开 SSE 流（GET 回 405），没有会话。两种客户端都认：

- **2026-07-28 起的**（没有握手）：每个请求在 `_meta` 里带版本和能力，`MCP-Protocol-Version`、`Mcp-Method`、`Mcp-Name` 要和请求体一致（不一致是 -32020）；有 `server/discover`；结果带 `resultType`，`tools/list` 带 `ttlMs` / `cacheScope`。
- **以前的**（`2025-11-25`、`2025-06-18`、`2025-03-26`）：先 `initialize`；通知回 202。

自己的错误码是 -32000（令牌、Host、Origin 等不对），HTTP 状态照常。工具出错（只读、找不到任务、参数不对）不是协议错误，是 `isError: true` 的结果，写明原因给模型看。

## 调试

调试版带 `-OTDatabasePath` 时，令牌和开关只在内存里（MyGo 版的开关写进那个临时库），不碰钥匙串和存着的设置：

```sh
# Swift（App 在沙盒里时数据库写相对路径，见 docs/apple.md）；MyGo 版的参数同名
apple/.derived/Build/Products/Debug/OpenTodo.app/Contents/MacOS/OpenTodo \
  -OTDatabasePath /tmp/ot-mcp.sqlite -OTSeed demo -OTHiddenWindows yes \
  -OTMCPToken dev-token -OTMCPPort 47699 -OTMCPWrite yes

curl -s http://127.0.0.1:47699/mcp -H 'Authorization: Bearer dev-token' -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_lists","arguments":{}}}'
```

也可以用 `npx @modelcontextprotocol/inspector` 连上去点着试。

测试：Swift 的 `ExternalToolsTests`、`MCPServerTests`（`MCPHandlerTests`）、`MCPServiceTests`，Go 的 `internal/assistant/external_tools_test.go`、`internal/mcp/server_test.go`、`internal/app/mcp_test.go`。

macOS 版在沙盒里监听要 `com.apple.security.network.server`（`apple/App/OpenTodo.entitlements`），没有时报 “Operation not permitted”。不签名的调试版没有沙盒，这一条在它上面看不出来。
