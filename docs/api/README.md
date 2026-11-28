# LoopForge HTTP API

本目录是 LoopForge（`internal/httpapi/server.go` 为唯一路由事实源）的完整 HTTP 接口文档。接口按领域拆册，本文是总索引与跨领域约定。

## 文档地图

| 分册 | 覆盖范围 |
|---|---|
| [auth.md](auth.md) | 登录与会话、个人 Token、用户与平台管理、Git 凭据、通知 Bot、Bot 绑定 |
| [assistant.md](assistant.md) | Studio 助手会话、生成与 SSE 流、附件、引用、建议、定时 prompt、待确认审批 |
| [collaboration.md](collaboration.md) | 业务域、项目、仓库、Issue、评论、房间、空间、产物、泳道、澄清、任务 |
| [registry.md](registry.md) | Agent、规则、Skill、MCP、执行器、Dockerfile、环境、沙箱、SOP 定义、MCP 市场、SkillHub |
| [orchestration.md](orchestration.md) | SOP 运行、SSE 与日志、制品、人工动作、评测、工作区、预览、Agent 浏览器、指标与分析、定时任务 |
| [shared-schedules.md](shared-schedules.md) | 共享 AI 定时任务的发布版本、业务参数与订阅 |
| [evolution.md](evolution.md) | 资产进化：问题诊断、候选回放、项目内灰度、版本与回滚 |
| [sync.md](sync.md) | 工蜂 / TAPD 同步 |
| [runners.md](runners.md) | CLI 执行器注册、任务租约、控制通道、维护与二进制分发 |
| [knowledge.md](knowledge.md) | 知识库接入、检索、沉淀队列、Agent 只读 MCP 代理 |
| [page-feedback.md](page-feedback.md) | 页面反馈提交、列表、详情与图片 |
| [insights.md](insights.md) | 运营上报数据源与执行汇总接入 |

机器可读的完整 OpenAPI 定义在 [openapi.yaml](openapi.yaml)，运行时可从 `GET /api/openapi.yaml` 取回；它由测试保证覆盖 `application.PublicOperations()` 的全部公共操作。

## 基础约定

- 基础 URL 示例：`http://127.0.0.1:8090`。
- 除下载和 SSE 外，请求与响应均为 UTF-8 JSON。写请求使用 `Content-Type: application/json`。
- 时间使用 RFC 3339，例如 `2026-09-02T12:00:00Z`。
- 服务可能对普通响应启用 gzip；客户端可发送 `Accept-Encoding: gzip`。SSE、OTLP 和显式请求 `text/event-stream` 的响应不压缩。
- 列表接口除运行日志/遥测外均为完整数组，没有通用分页（例外：页面反馈、需求（Issue，传 `limit` 才分页）、助手引用、Git 凭据类接口带 `limit`/`offset`）。
- **尾斜杠不重定向**（`RedirectTrailingSlash=false`）。`/api/<entity>/` 这类边缘路径由 `masterTrailingSlashCompat` 复刻旧 master 网关（net/http 前缀挂载）的行为：
  - `users`、`repositories`、`projects`、`tasks`、`auth/tokens`、`otel` 这些子树，若方法在 `apiTrailingSlash405` 白名单里（例如 `POST /api/projects/`）返回 `405 {"error":"method not allowed"}`；`DELETE /api/auth/tokens/` 未登录 `401`、登录后 `400 {"error":"Token ID 不能为空"}`。
  - 其余情况（方法被支持但 id 为空/含多段，或实体没有 405 语义）返回 `404 text/plain`。
  - 客户端应始终使用带 id 的精确路径，不要依赖尾斜杠兼容。
- 浏览器跨域仅允许与 API 相同的 host；异源请求返回 `403`。预检 `OPTIONS` 返回 `204`。
- 全局中间件顺序为 `previewHost → devServerHost → logging → securityHeaders → cors → gzipMaybe → userAccessAuth → basicAuth → runWriteGuard / assetWriteGuard`；中间的 write guard 会在运行工作区终端被占用时拦截同类写入。

### 请求体上限

| 接口 | 上限 |
|---|---|
| 常规 JSON 写接口 | 2 MiB |
| `POST /mcp` | 4 MiB（JSON-RPC 请求体） |
| `POST /api/assistant/*` | 32 MiB |
| `POST /api/assistant/sessions/{id}/fork`、`/edit` | 128 KiB（消息内容 ≤ 64 KiB） |
| `POST /api/assistant/attachments` | 10 MiB 文件 + 1 MiB 余量 |
| `POST /api/page-feedback` | 27 MiB（图片单张 ≤ 5 MiB，最多 5 张） |
| `POST /api/insights/v1/ingest` | 1 MiB |
| `POST /api/runs/{id}/browser` | 256 KiB |
| `PUT /api/runs/{id}/workspace/file` | 2 MiB |
| `POST /api/runs/{id}/workspace/terminal` | 64 KiB |
| `POST /api/skills/{id}/files`、`POST /api/mcp-servers/{id}/files` | 单文件 1 MiB，单 Skill/MCP 总量 64 MiB、最多 500 个文件 |
| `PUT /api/users/{id}/credentials` | 2 MiB |
| `PUT /api/users/{id}/git-ssh-keys` | 32 KiB |
| `POST /api/runners/tasks/{id}/events` | 单批 ≤ 500 条事件 |
| `POST /api/runners/tasks/{id}/complete` | 单次 ≤ 64 个产物文件（单个 ≤ 1 MiB）、≤ 64 个仓库变更清单（单个 ≤ 1 MiB） |

### 认证

生产环境设置 `AGENTFLOW_AUTH_REQUIRED=true` 后：

- Studio 使用 `/login.html` 密码登录后签发的 HttpOnly Cookie；`POST /api/auth/password` 需要同源 Origin 和 JSON `{login,password}`。
- 登录用户在「接入方式 → 我的 Token」申请个人 Token；REST API 与 MCP 使用 `Authorization: Bearer afp_<token>`。
- Token 明文只展示一次，支持有效期（1–365 天，默认 90 天）、最近使用时间和即时撤销。
- `GET/POST /api/auth/tokens`、`DELETE /api/auth/tokens/{id}` 只接受登录 Cookie，不允许 Bearer Token 自行创建更多 Token。
- 缺失、过期或已撤销的凭据返回 `401`，并带 `WWW-Authenticate: Bearer realm="AgentFlow"`。
- `-basic-user` / `-basic-pass` 是兼容旧部署的外围 Basic Auth。
- 文档示例统一使用环境变量，避免把凭据写入历史：

```bash
export AGENTFLOW_URL=http://127.0.0.1:8090
export AGENTFLOW_TOKEN='afp_xxx'
curl -H "Authorization: Bearer $AGENTFLOW_TOKEN" "$AGENTFLOW_URL/api/health"
```

除个人 Token 外还有两类专用凭据：

| 前缀 | 用途 | 签发入口 | 有效期 |
|---|---|---|---|
| `afp_` | 个人 API Token | `POST /api/auth/tokens` | 1–365 天 |
| `afr_` | CLI 执行器会话 Token | `POST /api/runners/register` | 30 天 |
| `afi_` | 运营上报数据源 Token | `POST /api/insights/v1/sources` | 1–365 天 |
| `afkb1.` | 知识库 Agent 代理 Token | 知识库设置里的上游 Token 派生 | 48 小时 |

### 通用响应和状态码

错误通常为：

```json
{"error":"错误说明"}
```

- `200 OK`：读取、更新、动作成功；部分写接口返回 `{"ok":true}`。注意**项目、仓库、需求（Issue）的保存恒为 200**，即使本次是新建。
- `201 Created`：创建房间与房间消息、空间及空间内的需求/消息/产物/派发、Token、账户、运行、执行器任务、助手附件与会话分支、市场安装、页面反馈、运营数据源。
- `202 Accepted`：异步受理（生成、评测、工作区恢复、预览、定时任务立即运行）。
- `204 No Content`：删除 SOP、CORS 预检、执行器无任务可取时成功。
- `400 Bad Request`：JSON 无效、字段缺失、引用无效或业务参数错误。
- `401 Unauthorized`：未登录、Basic Auth 失败或凭据失效。
- `403 Forbidden`：异源请求、越权访问项目/会话/执行机器被拒绝。
- `404 Not Found`：资源或子路径不存在。
- `405 Method Not Allowed`：路径存在但方法不支持。
- `409 Conflict`：版本冲突、状态不允许、重复派发、运行中资源阻止删除或调度器关闭。
- `410 Gone`：运行工作区已回收且不可恢复。
- `413 Payload Too Large`：超过该接口的请求体上限。
- `429 Too Many Requests`：同一会话/任务已有进行中的生成。
- `500 Internal Server Error`：流式输出不受支持或澄清执行器失败。
- `502 Bad Gateway`：上游（GitHub、模型服务、执行机器）返回错误。
- `503 Service Unavailable`：功能未配置或执行器未连接。
- `504 Gateway Timeout`：AI 澄清超过 10 分钟。

注意：底层存储/引擎的大多数错误当前映射为 `400`，不是 `500`。部分 `PUT` 注册接口要求 `id`，缺失时当前实现可能返回空的 `200`；调用方仍应将 `id` 视为必填。

### 部署开关

| 环境变量 | 作用 |
|---|---|
| `AGENTFLOW_AUTH_REQUIRED` | 开启登录与会话校验 |
| `AGENTFLOW_PREVIEW` / `AGENTFLOW_PREVIEW_PORT` | 启用预览服务与独立预览端口 |
| `AGENTFLOW_RUNNER_BOOTSTRAP_TOKEN` | 允许无个人 Token 的执行器注册 |
| `AGENTFLOW_RUNNER_BINARY` / `AGENTFLOW_SOURCE_ROOT` | 执行器二进制分发来源 |
| `AGENTFLOW_ASSISTANT_TASKS=0` | 关闭助手定时任务调度 |
| `AGENTFLOW_ASSISTANT_SESSION_DIR` | 助手会话落盘根目录 |
| `AGENTFLOW_SESSION_SECRET` / `SESSION_SECRET` | 会话与知识库代理令牌签名密钥 |
| `SKILLHUB_BASE_URL` / `SKILLHUB_API_KEY` | SkillHub 上游地址与凭据（仅服务端） |
| `AGENTFLOW_OTEL_*` | OTLP 接收与导出配置 |

## 接口索引

### 服务与发现

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/health` | 健康检查，返回 `{"status":"ok","role":"api"}` |
| `GET` | `/api/capabilities` | 列出公共 HTTP/MCP 操作清单 |
| `GET` | `/api/executor-models` | 内置执行器型号目录 |
| `GET` | `/api/openapi.yaml` | 返回本文档同源的 OpenAPI 定义 |
| `GET` | `/api/bootstrap` | 一次获取 Studio 初始化目录与存储信息 |
| `GET` | `/api/observability/spec` | 观测面板规范（面板、指标、日志字段） |
| `POST` | `/api/otel/*path` | 内部 OTLP 接收入口（见「不属于公共 API」） |
| `POST`, `DELETE` | `/mcp` | 无状态 MCP Streamable HTTP 入口 |

### 认证、用户与平台

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/auth/current` | 当前会话用户（含访客兜底与 `loginUrl`） |
| `POST` | `/api/auth/password` | 密码登录（同源，签发 Cookie） |
| `GET` | `/api/auth/setup` | 是否需要初始化管理员 |
| `POST` | `/api/auth/register` | 用户名密码注册 |
| `GET`, `POST` | `/api/auth/local` | 本地账号登录态 |
| `GET` | `/api/auth/gongfeng` | 工蜂授权状态 |
| `GET` | `/api/auth/gongfeng/start` | 开始工蜂 OAuth（302） |
| `GET` | `/api/auth/gongfeng/callback` | 工蜂 OAuth 回调（302） |
| `GET` | `/api/auth/github` | GitHub 连接状态 |
| `PUT` | `/api/auth/github/config` | 配置 GitHub OAuth App（平台管理员） |
| `POST` | `/api/auth/github/device` | 发起 Device Flow 授权 |
| `POST` | `/api/auth/github/poll` | 轮询 Device Flow 结果 |
| `GET` | `/api/auth/github/repositories` | GitHub 仓库列表（分页） |
| `GET`, `POST` | `/api/auth/exchange` | 一次性码换会话 |
| `POST` | `/api/auth/logout` | 退出登录 |
| `GET` | `/api/auth/photo` | 当前用户头像 |
| `GET` | `/api/auth/photo/{spec}/{username}` | 指定用户头像 |
| `GET`, `POST` | `/api/auth/tokens` | 个人 API Token 列表 / 创建 |
| `DELETE` | `/api/auth/tokens/{id}` | 撤销个人 API Token |
| `GET` | `/api/users` | 公共用户目录 |
| `PUT` | `/api/users/{id}/credentials` | 本人 CLI 凭据（CodeBuddy / Codex / ClaudeCode） |
| `GET`, `POST` | `/api/users/{id}/git-token/verify` | 校验 Git Token |
| `GET`, `PUT` | `/api/users/{id}/git-ssh-keys` | 本人 Git SSH 密钥 |
| `DELETE` | `/api/users/{id}/git-ssh-keys/{keyId}` | 删除 SSH 密钥 |
| `GET`, `PUT` | `/api/users/{id}/git-http-credentials` | 本人 Git 访问令牌 |
| `DELETE` | `/api/users/{id}/git-http-credentials/{credId}` | 删除访问令牌 |
| `POST` | `/api/users/{id}/git-http-credentials/{credId}/verify` | 校验访问令牌 |
| `POST` | `/api/users/{id}/cli-models/probe` | 用本人凭据探测可用模型 |
| `GET`, `PUT` | `/api/platform/admins` | 平台管理员名单 |
| `GET`, `POST` | `/api/platform/accounts` | 成员账号列表 / 新建 |
| `PUT` | `/api/platform/accounts/{id}/password` | 重置成员密码 |
| `GET`, `PUT`, `DELETE` | `/api/platform/codebuddy-key` | 平台共享 CodeBuddy Key |

### 通知 Bot 与 Bot 绑定

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET`, `POST` | `/api/notification-bots` | 企业微信 Bot 配置列表 / 新建 |
| `PUT`, `DELETE` | `/api/notification-bots/{id}` | 修改 / 删除配置 |
| `GET` | `/api/notification-bots/{id}/sessions` | 可接收的实时会话 |
| `POST` | `/api/notification-bots/{id}/test` | 发送测试消息 |
| `GET` | `/api/notification-bots/{id}/interactions` | 对话记录（连接/会话/消息） |
| `POST` | `/api/notification-preview` | 预览报告内容（不发送） |
| `GET` | `/api/notification-deliveries` | 发送记录 |
| `POST` | `/api/notification-deliveries/{deliveryId}/retry` | 重发 |
| `POST` | `/api/bot-bindings/claim` | 认领绑定码 |
| `POST` | `/api/bot-bindings/status` | 查询绑定状态 |
| `GET` | `/api/bot-bindings` | 我的绑定 |
| `DELETE` | `/api/bot-bindings/{id}` | 解绑 |

### 助手（Main Bot）

| 方法 | 路径 | 说明 |
|---|---|---|
| `POST` | `/api/assistant/chat` | 同步对话（支持 `text/event-stream`） |
| `POST` | `/api/assistant/generations` | 异步生成（202） |
| `GET` | `/api/assistant/sessions/{id}/generation` | 生成快照（`stream=1` 走 SSE） |
| `GET` | `/api/assistant/sessions/{id}/generations/{generationId}/diagnostics` | 诊断报告 |
| `POST` | `/api/assistant/sessions/{id}/generation/cancel` | 取消生成 |
| `POST` | `/api/assistant/sessions/{id}/generation/steer` | 生成中插话 |
| `POST` | `/api/assistant/sessions/{id}/proposals` | 处理派发建议 |
| `GET`, `PUT` | `/api/assistant/preferences` | 助手偏好 |
| `GET` | `/api/assistant/models` | 模型与执行引擎目录 |
| `GET`, `POST` | `/api/assistant/cli-install` | 查询 / 安装 CLI |
| `POST` | `/api/assistant/attachments` | 上传附件（10 MiB） |
| `GET` | `/api/assistant/attachments/{id}` | 下载附件 |
| `GET` | `/api/assistant/references` | 可引用实体（agent/sop/skill/issue/run/repository） |
| `GET` | `/api/assistant/sessions` | 会话列表 |
| `GET`, `PUT`, `DELETE` | `/api/assistant/sessions/{id}` | 会话详情 / 保存 / 删除 |
| `POST` | `/api/assistant/sessions/{id}/archive` | 归档 |
| `POST` | `/api/assistant/sessions/{id}/read` | 标记已读 |
| `POST` | `/api/assistant/sessions/{id}/fork` | 从消息创建分支 |
| `POST` | `/api/assistant/sessions/{id}/edit` | 改写某条用户消息 |
| `PUT` | `/api/assistant/sessions/{id}/issue` | 关联需求 |
| `PUT` | `/api/assistant/sessions/{id}/sandbox` | 选择运行环境 |
| `PUT` | `/api/assistant/sessions/{id}/mode` | 切换 platform / workspace 模式 |
| `GET`, `POST` | `/api/assistant/sessions/{id}/native-approvals` | 原生工具待确认列表 / 决策 |
| `GET`, `PUT` | `/api/assistant/tasks` | 助手定时任务列表 / 保存 |
| `DELETE` | `/api/assistant/tasks/{id}` | 删除定时任务 |
| `POST` | `/api/assistant/tasks/{id}/run` | 立即运行（202） |
| `GET` | `/api/runs/{runId}/conversation` | 打开运行的共享会话 |
| `GET` | `/api/runs/{runId}/control` | run 控制面（模式、等待原因、允许动作） |
| `GET` | `/api/issues/{issueId}/conversations` | 需求下的会话列表 |

### 业务域、项目与仓库

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET`, `PUT` | `/api/business-domains` | 业务域列表（含 `canManage`/`canView`）/ 保存（含管理员与查看者） |
| `GET` | `/api/business-domain-report` | 业务域聚合报表 |
| `PUT` | `/api/projects/{id}/business-domain` | 设置项目业务域 |
| `GET` | `/api/projects/{id}/business-domain/history` | 业务域变更历史 |
| `GET`, `POST`, `PUT` | `/api/projects` | 项目列表 / 创建 / 更新 |
| `GET`, `DELETE` | `/api/projects/{id}` | 项目详情 / 删除 |
| `POST` | `/api/projects/{id}/restore` | 恢复已删除项目 |
| `GET`, `POST`, `PUT`, `DELETE` | `/api/repositories` | 仓库列表 / 创建 / 更新 / 删除 |
| `GET` | `/api/repositories/{id}` | 仓库详情 |

### 需求（Issue）

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET`, `POST`, `PUT` | `/api/issues` | 列表（不带 `limit` 返回完整数组）/ 创建 / 更新（成功恒 200） |
| `POST` | `/api/issues/import-tapd` | 从 TAPD 导入 |
| `GET`, `DELETE` | `/api/issues/{id}` | 详情（含评论）/ 删除（`?force=true` 级联；成功 204） |
| `POST` | `/api/issues/{id}/comments` | 新增评论（成功 `{"ok":true}`） |
| `GET` | `/api/issues/{id}/runs` | 该需求的运行 |
| `POST` | `/api/issues/{id}/clarification` | 保存澄清结论（写回外部跟踪单） |
| `GET`, `POST` | `/api/issues/{id}/chat-clarify` | 发起 AI 澄清（SSE）/ 重放 |
| `POST` | `/api/issues/{id}/chat-clarify/cancel` | 取消澄清（恒 200） |
| `POST` | `/api/issues/{id}/reopen` | 重新打开 |
| `POST` | `/api/issues/{id}/close` | 关闭 |
| `POST` | `/api/issues/{id}/resync-tapd` | 重新同步 TAPD |
| `GET` | `/api/issues/{id}/requirement` | 需求文档快照 |
| `GET`, `PUT` | `/api/issues/{id}/sops` | 需求套餐绑定 |
| `POST` | `/api/issues/{id}/dispatch` | 派发运行（201） |

### 房间与空间

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET`, `POST` | `/api/rooms` | 房间列表 / 新建 |
| `GET`, `PATCH` | `/api/rooms/{id}` | 房间详情 / 更新 |
| `GET`, `POST` | `/api/rooms/{id}/messages` | 房间消息 |
| `POST` | `/api/rooms/{id}/issues` | 从房间建需求 |
| `POST` | `/api/rooms/{id}/decisions` | 记录决策 |
| `GET`, `POST` | `/api/spaces` | 空间列表 / 新建 |
| `GET`, `PATCH` | `/api/spaces/{id}` | 空间详情 / 更新 |
| `POST` | `/api/spaces/{id}/requirement` | 生成需求草稿 |
| `GET`, `POST` | `/api/spaces/{id}/messages` | 空间消息 |
| `GET`, `POST`, `DELETE` | `/api/spaces/{id}/members` | 成员列表 / 新增（200）/ 移除（`?userId=`） |
| `GET`, `POST` | `/api/spaces/{id}/threads` | 讨论线程 |
| `GET`, `POST` | `/api/spaces/{id}/artifacts` | 产物列表 / 新建（版本 1 返回 201） |
| `GET`, `PUT`, `DELETE` | `/api/spaces/{id}/artifacts/{artifactId}` | 产物读写（追加版本返回 200） |
| `GET` | `/api/spaces/{id}/artifacts/{artifactId}/raw` | 产物原文（`?version=`） |
| `GET` | `/api/spaces/{id}/artifacts/{artifactId}/revisions` | 产物版本 |
| `GET` | `/api/spaces/{id}/artifacts/{artifactId}/revisions/{version}` | 指定版本 |
| `GET` | `/api/spaces/{id}/catalog` | 空间可引用目录 |
| `GET` | `/api/spaces/{id}/attachments/{attachmentId}` | 附件下载 |
| `GET` | `/api/spaces/{id}/lanes` | 泳道概览 |
| `GET` | `/api/spaces/{id}/lanes/{runId}` | 单条泳道 |
| `POST` | `/api/spaces/{id}/sops` | 在空间内发起 SOP（201） |
| `POST` | `/api/spaces/{id}/decisions` | 记录决策 |
| `POST` | `/api/spaces/{id}/flows` | 保存流程图 |
| `GET` | `/api/spaces/{id}/usage` | 空间用量 |

### 澄清与任务

| 方法 | 路径 | 说明 |
|---|---|---|
| `POST` | `/api/chat-clarify` | 独立澄清入口（无需求时，SSE） |
| `GET` | `/api/chat-clarify?jobId=` | 按 job 重连进行中的澄清 |
| `POST` | `/api/chat-clarify/cancel` | 取消澄清 |
| `GET` | `/api/tasks` | 跨实例任务列表 |
| `GET` | `/api/tasks/{id}` | 任务详情 |

### 能力注册表

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET`, `PUT` | `/api/agents` | Agent 列表 / 保存 |
| `GET`, `DELETE` | `/api/agents/{id}` | Agent 详情 / 删除 |
| `GET` | `/api/agents/{id}/revisions` | 版本列表 |
| `GET` | `/api/agents/{id}/revisions/{revision}` | 指定版本 |
| `POST` | `/api/agents/{id}/revisions/{revision}/restore` | 回滚到版本 |
| `POST` | `/api/agents/{id}/clone` | 克隆 Agent |
| `GET`, `PUT`, `DELETE` | `/api/rules` | 规则 |
| `GET`, `PUT`, `DELETE` | `/api/skills` | Skill |
| `POST` | `/api/skills/{id}/files` | 上传 Skill 文件 |
| `GET`, `DELETE` | `/api/skills/{id}/files/*path` | 读取 / 删除 Skill 文件 |
| `GET`, `PUT`, `DELETE` | `/api/mcp-servers` | MCP Server |
| `POST` | `/api/mcp-servers/import` | 导入 MCP 配置 |
| `POST` | `/api/mcp-servers/{id}/files` | 上传 MCP 文件 |
| `GET`, `DELETE` | `/api/mcp-servers/{id}/files/*path` | 读取 / 删除 MCP 文件 |
| `POST` | `/api/mcp-servers/custom` | 自定义 MCP 安装 |
| `GET` | `/api/mcp-market` | MCP 市场目录 |
| `POST` | `/api/mcp-market/install` | 安装市场 MCP（201） |
| `GET` | `/api/skillhub/skills` | SkillHub 列表 |
| `GET` | `/api/skillhub/categories` | SkillHub 分类 |
| `GET` | `/api/skillhub/skills/{slug}` | SkillHub 详情 |
| `GET` | `/api/skillhub/skills/{slug}/versions` | SkillHub 版本 |
| `GET` | `/api/skillhub/skills/{slug}/files` | SkillHub 文件清单 |
| `GET` | `/api/skillhub/skills/{slug}/file` | SkillHub 单文件预览 |
| `GET` | `/api/skillhub/skills/{slug}/evaluation` | SkillHub 评测信息 |
| `POST` | `/api/skillhub/install` | 安装 Skill |
| `POST` | `/api/skillhub/update` | 更新 Skill |
| `GET` | `/api/executors` | 内置执行器目录（只读） |
| `GET`, `PUT`, `DELETE` | `/api/dockerfiles` | Dockerfile 模板 |
| `GET`, `PUT`, `DELETE` | `/api/environments` | 环境模板 |
| `GET`, `PUT`, `DELETE` | `/api/sandboxes` | 沙箱配置模板 |

### SOP 定义

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET`, `PUT` | `/api/workflows` | SOP 列表 / 保存 |
| `GET`, `DELETE` | `/api/workflows/{id}` | SOP 详情 / 删除 |
| `GET` | `/api/workflows/{id}/revisions` | 版本列表 |
| `GET` | `/api/workflows/{id}/revisions/{revision}` | 指定版本 |
| `POST` | `/api/workflows/{id}/revisions/{revision}/restore` | 回滚版本 |
| `POST` | `/api/workflows/{id}/publish` | 发布（版本 +1） |
| `GET`, `PUT` | `/api/workflows/{id}/agents` | 节点角色绑定 |
| `POST` | `/api/workflows/{id}/clone` | 克隆（含通用模板到项目） |

### 运行与观测

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET`, `POST` | `/api/runs` | 运行列表（`responsible=me`）/ 创建（201） |
| `GET`, `DELETE` | `/api/runs/{runId}` | 运行详情 / 删除 |
| `GET` | `/api/runs/{runId}/stream` | 运行 SSE（`after`、`logsAfter`） |
| `GET` | `/api/runs/{runId}/logs` | 结构化日志（游标分页） |
| `GET` | `/api/runs/{runId}/logs.txt` | 纯文本日志（最多 20000 行） |
| `GET` | `/api/runs/{runId}/telemetry` | 遥测（游标分页） |
| `GET` | `/api/runs/{runId}/artifacts/{name}` | 制品原文（带 ETag） |
| `POST` | `/api/runs/{runId}/approve` | 批准节点 |
| `POST` | `/api/runs/{runId}/pass` | 通过并继续 |
| `POST` | `/api/runs/{runId}/reject` | 拒绝节点 |
| `POST` | `/api/runs/{runId}/retry` | 重试节点 |
| `POST` | `/api/runs/{runId}/decline-retry` | 放弃重试 |
| `POST` | `/api/runs/{runId}/cancel` | 取消运行 |
| `POST` | `/api/runs/{runId}/pause` | 暂停 |
| `POST` | `/api/runs/{runId}/resume` | 继续 |
| `POST` | `/api/runs/{runId}/refresh-sop` | 按最新 SOP 刷新 |
| `GET` | `/api/workflow-metrics` | 节点级指标 |
| `GET` | `/api/analytics` | 运营分析（`scope`、`grain`、`from`/`to`） |

### 运行工作区

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/runs/{runId}/workspace` | 工作区概览（可用性、变更、仓库） |
| `GET` | `/api/runs/{runId}/workspace/tree` | 文件树（≤ 50000 项） |
| `GET` | `/api/runs/{runId}/workspace/file` | 文件内容（≤ 1 MiB，支持 `ref`） |
| `GET` | `/api/runs/{runId}/workspace/log` | 最近提交（≤ 80 条） |
| `GET` | `/api/runs/{runId}/workspace/commit` | 提交详情 |
| `GET` | `/api/runs/{runId}/workspace/diff` | 差异（整体或单文件） |
| `GET` | `/api/runs/{runId}/workspace/search` | 内容搜索（`q` ≥ 2 字符） |
| `POST` | `/api/runs/{runId}/workspace/takeover` | 接管编辑（15 分钟） |
| `POST` | `/api/runs/{runId}/workspace/release` | 释放编辑权 |
| `PUT` | `/api/runs/{runId}/workspace/file` | 写文件（`expectedSha256` 乐观锁） |
| `POST` | `/api/runs/{runId}/workspace/terminal` | 终端操作 |
| `GET`, `POST` | `/api/runs/{runId}/workspace/restore` | 恢复快照（异步 202） |
| `GET`, `POST` | `/api/runs/{runId}/workspace/preparation` | 工作区准备状态 / 触发 |
| `POST` | `/api/runs/{runId}/workspace/use` | 保活（刷新空闲计时） |

### 预览与 Agent 浏览器

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/runs/{runId}/preview` | 预览元数据 |
| `GET` | `/api/runs/{runId}/preview/download` | 下载预览包（zip） |
| `PUT` | `/api/runs/{runId}/preview/backend` | 设置后端地址 |
| `POST` | `/api/runs/{runId}/preview/session` | 创建预览会话 |
| `DELETE` | `/api/runs/{runId}/preview/session/{sid}` | 撤销预览会话 |
| `DELETE` | `/api/runs/{runId}/preview` | 删除预览 |
| `POST` | `/api/runs/{runId}/browser` | 浏览器操作（读/写、截图、导航） |
| `GET` | `/api/runs/{runId}/browser/stream` | 浏览器画面 WebSocket（JPEG 帧 + 状态） |

### 评测

| 方法 | 路径 | 说明 |
|---|---|---|
| `POST` | `/api/runs/{runId}/eval` | 发起评测（202） |
| `GET` | `/api/runs/{runId}/eval` | 最新评测 |
| `GET` | `/api/runs/{runId}/evals` | 评测历史（最多 10 次） |
| `GET` | `/api/runs/{runId}/eval/stream` | 评测 SSE |
| `POST` | `/api/runs/{runId}/eval/apply` | 应用评测结论 |

### 定时任务

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET`, `PUT`, `POST` | `/api/schedule-jobs` | 列表 / 保存 / 订阅共享任务 |
| `GET`, `DELETE` | `/api/schedule-jobs/{id}` | 详情 / 删除 |
| `POST` | `/api/schedule-jobs/{id}/run` | 立即运行（202） |
| `POST` | `/api/schedule-jobs/{id}/enabled` | 启停 |
| `POST` | `/api/schedule-jobs/{id}/publish` | 发布共享版本 |
| `GET` | `/api/shared-schedule-tasks` | 共享任务目录 |
| `GET` | `/api/shared-schedule-tasks/{id}/versions` | 共享版本列表 |
| `GET` | `/api/schedule-job-executions` | 执行记录 |
| `GET` | `/api/schedule-job-executions/dashboard` | 执行看板 |

### 外部同步

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET`, `POST`, `PUT` | `/api/sync/config` | 读取 / 更新同步配置 |
| `POST` | `/api/sync/now` | 立即同步 |
| `GET` | `/api/sync/logs` | 同步日志（最近 100 条） |
| `GET` | `/api/sync/status` | 同步状态 |
| `POST` | `/api/sync/create` | 把需求推送到工蜂 / TAPD |

### 执行器（管理面）

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/runners` | 执行器列表（`?mine=1` 只看自己的） |
| `POST` | `/api/runners/register` | 注册（签发 `afr_` 会话） |
| `POST` | `/api/runners/deregister` | 注销 |
| `POST` | `/api/runners/disconnect` | 断开 |
| `POST` | `/api/runners/bind-codes` | 生成一次性绑定码 |
| `GET`, `PUT` | `/api/runners/default` | 我的默认执行机器 |
| `DELETE` | `/api/runners/{id}` | 移除 |
| `PUT` | `/api/runners/{id}/run-limit` | 并发上限（0 = 不限） |
| `GET`, `POST` | `/api/runners/{id}/maintenance` | 维护模式（查询 / 触发更新） |
| `POST` | `/api/runners/{id}/models/probe` | 探测账号模型 |
| `POST` | `/api/runners/heartbeat` | 管理面心跳 |
| `GET`, `POST` | `/api/runners/tasks` | 任务列表 / 创建 |
| `POST` | `/api/runners/tasks/claim` | 领取任务（长轮询，204 = 无任务） |
| `GET` | `/api/runners/tasks/{id}` | 任务详情 |
| `POST` | `/api/runners/tasks/{id}/start` | 开始 |
| `POST` | `/api/runners/tasks/{id}/lease/renew` | 续租 |
| `GET`, `POST` | `/api/runners/tasks/{id}/events` | 拉取 / 上报事件 |
| `POST` | `/api/runners/tasks/{id}/complete` | 完成并上报产物 |
| `POST` | `/api/runners/tasks/{id}/cancel` | 取消 |
| `GET` | `/api/runners/tasks/{id}/control` | 期望状态 |
| `PUT`, `POST` | `/api/runners/runtimes` | 运行时状态 |
| `POST` | `/api/runners/runtimes/test` | 测试 CLI |

### 执行器（机器面，`/runners/*` 豁免登录校验）

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/runners/install.sh` | 安装脚本 |
| `GET` | `/runners/agentflow-runner` | 二进制（`?os=`、`?arch=`） |
| `GET` | `/runners/agentflow-gate-mcp` | 网关 MCP 二进制 |
| `GET` | `/runners/health` | 健康检查 |
| `GET` | `/runners/connect` | 控制通道 WebSocket |
| `POST` | `/runners/register` | 注册 |
| `POST` | `/runners/deregister` | 注销 |
| `POST` | `/runners/disconnect` | 断开 |
| `POST` | `/runners/heartbeat` | 心跳 |
| `POST` | `/runners/tasks/claim` | 领取任务 |
| `POST` | `/runners/tasks/{id}/start` | 开始 |
| `POST` | `/runners/tasks/{id}/lease/renew` | 续租 |
| `POST` | `/runners/tasks/{id}/events` | 上报事件 |
| `POST` | `/runners/tasks/{id}/complete` | 完成 |
| `GET` | `/runners/tasks/{id}/control` | 期望状态 |
| `POST` | `/runners/knowledge/mcp` | 知识库 Agent 只读 MCP 代理 |
| `PUT` | `/runners/previews/{previewId}/content` | 上传预览产物 |
| `POST` | `/runners/previews/{previewId}/complete` | 预览产物完成 |
| `GET` | `/deploy/bind-cli.sh` | 绑定 CLI 脚本 |
| `GET` | `/deploy/agentflow-runner` | 二进制（部署别名） |
| `GET` | `/deploy/agentflow-gate-mcp` | 网关 MCP 二进制（部署别名） |

### 知识库、页面反馈与运营上报

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET`, `PUT` | `/api/knowledge/settings` | 接入配置 |
| `POST` | `/api/knowledge/check` | 连通性检查 |
| `GET` | `/api/knowledge/sources` | 可用来源 |
| `POST` | `/api/knowledge/search` | 检索 |
| `GET` | `/api/knowledge/document` | 读取原文 |
| `GET` | `/api/knowledge/usage` | 使用情况 |
| `GET` | `/api/knowledge/candidates` | 待沉淀候选 |
| `GET`, `POST` | `/api/knowledge/submissions` | 沉淀队列 |
| `GET`, `PUT`, `DELETE` | `/api/knowledge/submissions/{id}` | 条目读写 |
| `POST` | `/api/knowledge/submissions/{id}/publish` | 发布 |
| `POST` | `/api/knowledge/submissions/{id}/reject` | 驳回 |
| `POST`, `GET` | `/api/page-feedback` | 提交 / 列表 |
| `GET` | `/api/page-feedback/{id}` | 详情 |
| `GET` | `/api/page-feedback/{id}/images/{imageId}` | 图片 |
| `POST` | `/api/insights/v1/ingest` | 上报执行汇总 |
| `GET`, `POST` | `/api/insights/v1/sources` | 数据源列表 / 新建 |
| `DELETE` | `/api/insights/v1/sources/{id}` | 撤销数据源 |

## 公共能力发现与 MCP

### `GET /api/capabilities`

返回 `200`：

```json
{
  "operations":[
    {"name":"projects_list","description":"List projects with secrets redacted","method":"GET","path":"/api/projects","readOnly":true}
  ],
  "mcp":{"streamableHttp":"/mcp","stdioCommand":"agentflow-mcp"}
}
```

`operations` 是同时供 HTTP 和 MCP 使用的能力清单，由 `internal/application/operations.go` 的 `PublicOperations()` 生成，`docs/api/openapi_test.go` 保证它与 `openapi.yaml` 完全一致。它明确排除了 signals、OTLP、lease、页面反馈、运营上报和沙箱维护。

```bash
curl -u "$AGENTFLOW_USER:$AGENTFLOW_PASS" \
  "$AGENTFLOW_URL/api/capabilities"
```

### `POST /mcp`

无状态 JSON-RPC 2.0 MCP 入口，请求体最大 4 MiB，支持协议版本 `2024-11-05`、`2025-03-26`、`2025-06-18`，其他版本回落到 `2025-06-18`。支持：

- `initialize`、`ping`
- `tools/list`、`tools/call`
- `resources/list`、`resources/templates/list`、`resources/read`
- `notifications/*`（返回 HTTP `202`，无 JSON-RPC 响应）

`tools/list` 由 `/api/capabilities` 的 operation manifest 生成。`tools/call` 参数格式为：

```json
{"name":"issues_dispatch","arguments":{"path":{"id":"issue-1"},"query":{},"body":{"rerun":true}}}
```

底层 HTTP 2xx/非 2xx 分别映射为 tool result 的 `isError:false/true`；JSON 响应还放在 `structuredContent.data`，原 HTTP 状态在 `structuredContent.status`。制品和日志还可通过 `agentflow://runs/{runId}/artifacts/{artifactId}`、`agentflow://runs/{runId}/logs` 资源模板读取。

```bash
curl -u "$AGENTFLOW_USER:$AGENTFLOW_PASS" -X POST \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}' \
  "$AGENTFLOW_URL/mcp"
```

JSON-RPC 有响应时 HTTP 为 `200`，JSON 解析失败为 `400`；`GET /mcp` 和其他不支持的方法为 `405`。`DELETE /mcp` 返回 `204`，由于服务无状态，仅用于协议兼容，不会销毁会话。MCP 与公共 API 使用相同的部署级 Basic Auth。

## 明确不属于公共 API 的接口

以下实现细节不应被外部客户端当作稳定能力：

- `POST /api/runs/{runId}/signals`：Worker 向控制面上报 envelope 的内部入口。
- `POST /api/otel/v1/traces`：仅 loopback 可用的内部 OTLP 接收入口；即使启用了 Basic Auth，本机调用也可绕过 Basic Auth。
- `POST /internal/workspace-checkpoint`、`POST /internal/runner-workspace`、`POST|DELETE /internal/agent-tools/{token}/mcp`：执行机器与引擎之间的内部通道。
- run 中的 `ownerInstanceId`、`leaseUntil`、`executionGeneration`、`workspaceHost`、`workspaceRoot` 以及节点/运行的 `sandboxId`：实例 lease 和执行定位元数据，仅作不透明诊断字段。
- 沙箱回收、清理和生命周期操作：当前没有公共 HTTP 接口。`/api/sandboxes` 只管理沙箱配置模板，不执行回收。
- 引擎实例（`EngineInstance{InstanceID,Role,WorkspaceHost,ControlURL}`）没有公开端点，只服务内部 worker 心跳与控制转发。

因此，本套文档不提供 Worker signals、OTLP、lease 管理或沙箱回收的调用示例。
