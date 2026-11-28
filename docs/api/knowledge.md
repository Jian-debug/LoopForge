# 知识库 API

本册覆盖**知识库接入配置**（上游 MCP 地址与 Token）、**试用检索与原文读取**、**来源授权范围**、**使用情况统计**、**沉淀审核队列**（人工审核后写回上游），以及给 Agent 用的**只读 MCP 代理**。

事实来源：`internal/httpapi/server.go` 的 `/api/knowledge/*` 与 `/runners/knowledge/mcp` 路由，`internal/httpapi/knowledge.go`、`knowledge_proxy.go`，`internal/knowledge/`（`service.go`、`client.go`、`rules.go`、`token.go`），以及 `internal/domain/knowledge.go`。通用 HTTP 约定见 [README](README.md#基础约定)。

## 设计要点

1. **Token 不出服务端。** 上游 MCP 的 Bearer Token 只存在服务端；任何响应都经 `Public()` 脱敏——`token` 字段恒为空串，只保留 `tokenConfigured: true|false`。
2. **Agent 只读。** 平台为 Agent 生成一个保留 id 的只读 MCP（`agentflow-knowledge`），只暴露 `kb_search` / `kb_fetch` / `kb_list_sources` / `kb_get_source`。写回只走人工审核队列。
3. **项目级来源范围。** 每个项目可以配置可读来源；未配置的项目回落 `defaultSources`，两者都为空表示不限制（Token 能看到的所有来源）。
4. **新知识靠产物沉淀。** Run 在工作区写 `knowledge.md`，平台解析 front matter 后进入待审队列，人工确认后写回上游。

## 路由总表

| 方法 | 路径 | 说明 | 权限 |
|---|---|---|---|
| `GET` | `/api/knowledge/settings` | 读取接入配置（已脱敏） | 登录用户 |
| `PUT` | `/api/knowledge/settings` | 保存接入配置 | 平台管理员 |
| `POST` | `/api/knowledge/check` | 用（可覆盖的）URL/Token 探测连通性 | 平台管理员 |
| `GET` | `/api/knowledge/sources` | 上游来源列表，并标记本项目是否可读 | 登录用户 |
| `POST` | `/api/knowledge/search` | 试用检索（限定项目可读来源） | 登录用户 |
| `GET` | `/api/knowledge/document` | 读取来源原文（可指定行范围） | 登录用户 |
| `GET` | `/api/knowledge/usage` | 启用知识库的角色、被哪些工作流引用、最近调用 | 登录用户 |
| `GET` | `/api/knowledge/candidates` | 近期看起来值得沉淀的运行产物 | 登录用户 |
| `GET` | `/api/knowledge/submissions` | 沉淀队列（`?projectId=&status=`） | 登录用户 |
| `POST` | `/api/knowledge/submissions` | 提交沉淀（产物或原文） | 登录用户 |
| `GET` | `/api/knowledge/submissions/:id` | 沉淀条目详情 | 登录用户 |
| `PUT` | `/api/knowledge/submissions/:id` | 修改条目（回到 `pending`） | 登录用户 |
| `DELETE` | `/api/knowledge/submissions/:id` | 删除条目 | 登录用户 |
| `POST` | `/api/knowledge/submissions/:id/publish` | 审核通过并写回上游 | 登录用户 |
| `POST` | `/api/knowledge/submissions/:id/reject` | 驳回（可带审核备注） | 登录用户 |
| `POST` | `/runners/knowledge/mcp` | Agent 只读 MCP 代理（JSON-RPC） | 代理令牌 |

> `/api/knowledge/submissions/:id` 的其它 HTTP 方法返回 `405` `{"error":"method not allowed"}`。

### 权限判定

`canManage(r) = !authRequired() || 调用者是平台管理员`。即：未启用鉴权的本地部署人人可管理；启用鉴权后只有平台管理员能改配置、跑连通性检查。

| 场景 | 状态码 | 错误 |
|---|---|---|
| 非管理员改配置 | `403` | `{"error":"只有平台管理员可以修改知识库接入配置"}` |
| 非管理员做连通性检查 | `403` | `{"error":"只有平台管理员可以检查知识库连接"}` |

## 接入配置

### 读取

`GET /api/knowledge/settings` → `200`

```json
{
  "enabled": true,
  "url": "https://kb.example.com/mcp",
  "tokenConfigured": true,
  "writeEnabled": true,
  "defaultSources": ["guides", "runbooks"],
  "projectSources": {"proj-a": ["runbooks"]},
  "updatedBy": "zhangsan",
  "updatedAt": "2026-11-20T02:10:00Z",
  "ready": true,
  "canManage": true,
  "proxyPath": "/runners/knowledge/mcp",
  "usageRule": "# 知识库使用规范\n…"
}
```

| 字段 | 说明 |
|---|---|
| `enabled` | 接入开关 |
| `url` | 上游 MCP 地址，必须是 `http(s)://host/mcp` 形式 |
| `token` | **恒为空串**（脱敏） |
| `tokenConfigured` | 服务端是否已保存 Token |
| `writeEnabled` | 是否允许「审核后写回」 |
| `defaultSources` | 未单独配置的项目默认可读来源 |
| `projectSources` | 项目 → 来源列表；**即使配置成空数组也视为覆盖**（该项目无来源） |
| `ready` | `enabled && url != "" && token != ""` |
| `canManage` | 当前调用者能否修改 |
| `proxyPath` | Agent 只读 MCP 的挂载路径 |
| `usageRule` | 内置「知识库使用规范」规则正文 |

`updatedAt` 为空时零值（`0001-01-01T00:00:00Z` 会被省略，因为带 `omitempty`）。

### 保存

`PUT /api/knowledge/settings`

```json
{
  "enabled": true,
  "url": "https://kb.example.com/mcp",
  "token": "Bearer kb_xxx",
  "clearToken": false,
  "writeEnabled": false,
  "defaultSources": ["guides"],
  "projectSources": {"proj-a": []}
}
```

Token 处理（`resolveSettingsToken`）：

| 输入 | 结果 |
|---|---|
| `token` 非空 | 保存该值（自动去掉 `Bearer ` 前缀） |
| `token` 为空且 `clearToken != true` | 保留已保存的 Token |
| `token` 为空且 `clearToken == true` | 清空 Token |

`defaultSources` / `projectSources` 会做清洗（去空白、去空项目键），保证 Agent 侧的来源列表稳定。

| 状态码 | 错误 |
|---|---|
| `400` | `{"error":"知识库地址必须是 http(s)://host/mcp 形式"}` |
| `400` | `{"error":"启用前需要填写知识库地址和 Token"}` |
| `403` | `{"error":"只有平台管理员可以修改知识库接入配置"}` |

保存成功返回与 `GET` 相同的视图（`200`）。

### 连通性检查

`POST /api/knowledge/check`

```json
{"url": "https://kb.example.com/mcp", "token": "kb_xxx"}
```

- 两个字段都可选：非空的 `url` / `token` **临时覆盖**已保存配置，便于在启用前验证 Token。
- 请求体可以为空。
- 上游调用超时 `30s`（`knowledge.CallTimeout`），写回时放宽到 `60s`。

响应 `200`（`CheckResult`）：

```json
{
  "ok": true,
  "latencyMs": 42,
  "sources": [{"id":"guides","name":"指南","status":"active","index_status":"ready","doc_count":128}],
  "tools": ["kb_search", "kb_fetch", "kb_list_sources", "kb_get_source"]
}
```

失败时 `ok: false` 且带 `error`：

```json
{"ok": false, "latencyMs": 3001, "sources": null, "error": "dial tcp: connect: connection refused"}
```

未配置（`url` 或 `token` 为空）时 `error` 为：

```
知识库未接入：请在「知识库 → 接入配置」填写地址和 Token 并启用
```

## 来源

`GET /api/knowledge/sources?projectId=proj-a` → `200`

```json
[
  {"id":"guides","name":"指南","status":"active","index_status":"ready","doc_count":128,"allowed":true},
  {"id":"archive","name":"归档","status":"active","doc_count":9001,"allowed":false}
]
```

- `allowed` 表示 `projectId` 是否可读该来源（由 `SourcesForProject` 决定）。
- 上游不可达：`503` `{"error":"知识库不可达：<原因>"}`。
- 未配置：`503`（`ErrNotConfigured` 的文案）。

## 检索

`POST /api/knowledge/search`

```json
{"query": "如何回滚数据库迁移", "projectId": "proj-a", "sources": ["guides"]}
```

- `query` 必填：`400` `{"error":"请输入要检索的问题或关键词"}`。
- `sources` 是**请求侧收窄**，必须落在项目可读范围内；越界的来源返回 `400`，文案来自 `ScopeSources`。
- 未传 `sources` 时检索全部已授权来源。

响应 `200`（`SearchOutput`）：

```json
{
  "result": {
    "query": "如何回滚数据库迁移",
    "mode": "semantic",
    "degraded": false,
    "results": [
      {
        "source": "guides",
        "commit": "9f2c1ab",
        "path": "runbooks/db-migration.md",
        "title": "数据库迁移",
        "heading": "回滚",
        "start_line": 40,
        "end_line": 58,
        "snippet": "…",
        "score": 0.83,
        "citation": "guides@9f2c1ab:runbooks/db-migration.md#L40-L58"
      }
    ]
  },
  "sources": ["guides"],
  "latencyMs": 87
}
```

- `degraded: true` 表示语义检索降级为词法检索，`degrade_reason` 给出原因；建议换更短的关键词重试。
- 上游失败：`503` `{"error":"检索失败：<原因>"}`。

## 原文

`GET /api/knowledge/document?projectId=proj-a&source=guides&path=runbooks/db-migration.md&start=40&end=58`

| 参数 | 必填 | 说明 |
|---|---|---|
| `projectId` | 是（可为空串，表示只按 `defaultSources` 判定） | 用于来源授权校验 |
| `source` | 是 | 来源 id |
| `path` | 是 | 来源内的文档路径 |
| `start` / `end` | 否 | 1 基行号，`end` 含端点；省略表示整篇 |

响应 `200`（`Document`）：

```json
{
  "source": "guides",
  "commit": "9f2c1ab",
  "path": "runbooks/db-migration.md",
  "start_line": 40,
  "end_line": 58,
  "line_count": 19,
  "lines": [{"number": 40, "text": "## 回滚"}],
  "citation": "guides@9f2c1ab:runbooks/db-migration.md#L40-L58"
}
```

| 状态码 | 错误 |
|---|---|
| `400` | `{"error":"source 和 path 必填"}` |
| `403` | `{"error":"该知识库来源不在当前项目的授权范围"}` |
| `503` | `{"error":"读取原文失败：<原因>"}` |

## 使用情况

`GET /api/knowledge/usage?projectId=proj-a` → `200`

```json
{
  "agents": [
    {"id":"agent-reviewer","name":"代码评审","projectId":"proj-a","shared":false,"workflows":["发布流程","热修复"]}
  ],
  "totalAgents": 12,
  "activity": [
    {"at":"2026-11-23T02:00:00Z","tool":"kb_search","projectId":"proj-a","agentId":"agent-reviewer","userId":7,"query":"回滚迁移","hits":3,"ok":true,"latencyMs":88}
  ]
}
```

| 字段 | 说明 |
|---|---|
| `agents` | 该项目可见、且 `knowledgeBase: true` 的角色；`workflows` 是引用该角色的工作流名（去重、按名称排序） |
| `totalAgents` | 该项目可见的角色总数（**包含未启用知识库的**） |
| `activity` | 最近经代理发生的工具调用（内存环形缓冲，最新在前；`?projectId=` 可过滤） |

`activity[].error` 只在失败时出现（最多 200 字符），`query` 最多 120 字符。

## 沉淀队列

### 候选产物

`GET /api/knowledge/candidates?projectId=proj-a` → `200`

返回最近 100 个「看起来是沉淀文档」的运行产物（`KnowledgeCandidate`）：

```json
[
  {
    "artifact": {"id":"art-1","runId":"run-9","nodeId":"n3","name":"knowledge.md","content":"…"},
    "projectId": "proj-a",
    "issueId": "issue-12",
    "workflowId": "wf-delivery",
    "runStatus": "succeeded",
    "submissionId": "kbs-abc123"
  }
]
```

`submissionId` 非空表示该产物已在队列中（前端据此禁用「加入沉淀」）。

### 列举

`GET /api/knowledge/submissions?projectId=&status=` → `200`，返回 `KnowledgeSubmission[]`（最多 200 条）。

`status ∈ pending | published | rejected`；空串表示不过滤。

### 提交

`POST /api/knowledge/submissions`

两种来源：

**从运行产物**（推荐，内容自动取产物正文）：

```json
{"runId": "run-9", "artifactId": "art-1", "title": "可选覆盖标题", "source": "guides", "path": "runbooks/db-migration.md"}
```

**从原始内容**：

```json
{"projectId": "proj-a", "title": "回滚迁移", "content": "---\ntitle: 回滚迁移\n---\n正文…"}
```

规则：

- 产物来源会继承 `runId` / `nodeId` / `projectId` / `issueId` / `workflowId`。
- 个人工作区产物不可提交：`403` `{"error":"个人工作区产物不能提交到共享知识库"}`。
- 产物已在队列：`409` `{"error":"该产物已加入沉淀队列","id":"kbs-abc123"}`。
- 产物不存在：`404` `{"error":"运行产物不存在"}`。
- 正文解析（`ParseDistilled`）：`---` front matter 里的 `title` / `source` / `path` 作为默认值，正文去掉 front matter；没有 `title` 时取正文第一个 `#` 标题；仍为空则 `未命名知识`。
- 正文为空：`400` `{"error":"沉淀内容不能为空"}`。

成功 `200` 返回保存后的条目（`status: "pending"`）。

### 详情 / 修改 / 删除

| 方法 | 路径 | 行为 |
|---|---|---|
| `GET` | `/api/knowledge/submissions/:id` | `404` `{"error":"沉淀条目不存在"}` |
| `PUT` | `/api/knowledge/submissions/:id` | 修改 `title/source/path/content/reviewNote`，状态回到 `pending` 并清空 `error` |
| `DELETE` | `/api/knowledge/submissions/:id` | 删除条目，成功 `200` |

已写回的条目不可再改：`PUT` → `409` `{"error":"已写回知识库的条目不能再编辑"}`，`DELETE` → `409` `{"error":"已写回知识库的条目不能删除"}`，`reject` → `409` `{"error":"已写回知识库的条目不能驳回"}`。

`PUT` 的字段是部分更新：`title` / `content` 为空则保留原值；`source` / `path` / `reviewNote` 以传入值为准（空串即清空）。

### 审核通过并写回

`POST /api/knowledge/submissions/:id/publish` → `200`

写回前依次校验：

| 状态码 | 错误 |
|---|---|
| `503` | `知识库未接入：请在「知识库 → 接入配置」填写地址和 Token 并启用` |
| `403` | `{"error":"平台未开启知识写回：请管理员在「接入配置」中打开「允许审核后写回」"}` |
| `400` | `{"error":"请先选择写入的知识库来源"}` |
| `403` | `{"error":"该知识库来源不在项目授权范围内"}` |
| `400` | `{"error":"写入路径必须是仓库内的 .md 相对路径，例如 guides/xxx.md"}` |
| `409` | `{"error":"该条目已写回知识库"}` |

路径归一化（`NormalizeDocPath`）：`\` 换 `/`，非法字符替换为 `-`，`path.Clean` 去掉 `./` 与越界段，必须 `.md` 结尾。

写回内容：若正文不是以 `#` 开头且 `title` 非空，会自动补 `# <title>\n\n` 前缀。

成功：

```json
{
  "id": "kbs-abc123",
  "status": "published",
  "commit": "3ac91d0",
  "path": "runbooks/db-migration.md",
  "publishedAt": "2026-11-23T03:00:00Z",
  "reviewedBy": "zhangsan"
}
```

上游失败：条目仍保存（`error` 记录原因），接口返回 `503` `{"error":"写回知识库失败：<原因>"}`。

### 驳回

`POST /api/knowledge/submissions/:id/reject`

```json
{"reviewNote": "与现有手册重复"}
```

请求体可空。成功 `200`，条目 `status: "rejected"`、`reviewedBy` 为当前操作者。条目不存在 `404`。

## 沉淀条目模型

`KnowledgeSubmission`：

| 字段 | 说明 |
|---|---|
| `id` | `kbs-<随机串>` |
| `projectId` / `runId` / `nodeId` / `artifactId` / `issueId` / `workflowId` | 来源上下文 |
| `title` | 标题 |
| `source` / `path` | 目标来源与路径 |
| `content` | 正文（已去 front matter） |
| `status` | `pending \| published \| rejected` |
| `commit` | 写回后的上游 commit |
| `error` | 最近一次写回失败原因 |
| `reviewNote` | 审核备注 |
| `createdBy` / `reviewedBy` | 操作者登录名（本地验收环境为 `local`） |
| `createdAt` / `updatedAt` / `publishedAt` | 时间戳 |

## Agent 只读 MCP 代理

### 挂载

```
POST /runners/knowledge/mcp
Authorization: Bearer afkb1.<base64url>.<hmac>
```

为什么放在 `/runners` 下：网关只豁免该前缀的交互式登录，远端执行机器不需要浏览器会话也能访问；同时上游 Token 永不离开服务端。

### 鉴权

| 状态码 | 错误 |
|---|---|
| `503` | `{"error":"知识库未接入：请在「知识库 → 接入配置」填写地址和 Token 并启用"}` |
| `401` | `{"error":"invalid knowledge token"}` |
| `405` | `{"error":"stateless Streamable HTTP accepts JSON-RPC POST requests"}` |
| `400` | JSON-RPC `-32700` `{"code":-32700,"message":"parse error","data":"…"}` |
| `202` | 通知类消息（无 `id`）被接受 |

### 代理令牌

无状态 HMAC 令牌，前缀 `afkb1.`：

```
afkb1.<base64url(claims)>.<hex(hmac-sha256)>
```

| 声明 | 说明 |
|---|---|
| `p` | 项目 id |
| `u` | 用户 id |
| `a` | 角色 id |
| `e` | 过期时间（Unix 秒），默认签发后 `48h` |

签名密钥由**上游 Token + `AGENTFLOW_SESSION_SECRET`（或 `SESSION_SECRET`）** 派生：轮换上游 Token 会同时吊销所有已签发代理令牌。令牌过期返回 `401`。

### 支持的方法

| JSON-RPC 方法 | 行为 |
|---|---|
| `initialize` | 返回 `protocolVersion`、`capabilities.tools.listChanged=false`、`serverInfo {name:"agentflow-knowledge",version:"1.0.0"}` 与使用说明 |
| `ping` | 空结果 |
| `tools/list` | 转发上游工具列表 |
| `tools/call` | 只允许只读工具，并按项目来源范围收窄 |
| 其它 | `-32601` `method not found` |
| `notifications/*` | 直接忽略（返回 `202`） |

### 只读工具

| 工具 | 说明 |
|---|---|
| `kb_search` | 语义/词法检索 |
| `kb_fetch` | 按 `source + path + 行号` 读原文 |
| `kb_list_sources` | 列出可用来源 |
| `kb_get_source` | 读取来源元信息 |

工具名允许带 MCP 服务器前缀（`<server>__kb_search`），服务端会取 `__` 之后的部分。

非只读工具返回 `-32602`：

```
{"code":-32602,"message":"知识库工具 kb_write_document 不可用：Agent 只能只读检索，新知识请写入 knowledge.md 等待审核"}
```

上游错误以 `isError: true` 的文本结果返回（不抛 JSON-RPC 错误），成功则为 `isError: false`；两者都会写入使用情况里的 `activity`。

## 内置规则与 MCP 定义

平台为启用知识库的角色注入两项保留定义（不是 `mcp_servers` 表里的行）：

| 常量 | 值 | 说明 |
|---|---|---|
| `domain.KnowledgeMCPServerID` | `agentflow-knowledge` | 只读知识库 MCP 的保留 id |
| `domain.KnowledgeUsageRuleID` | `agentflow-knowledge-usage` | 内置「知识库使用规范」规则 id |
| `domain.KnowledgeArtifactBasename` | `knowledge.md` | 沉淀产物的约定文件名 |

MCP 定义（`MCPServerDefinition`）：`transport: "http"`、`url: <baseURL>/runners/knowledge/mcp`、`timeoutSec: 60`、`scope: "project"`，`Authorization` 头携带**项目级代理令牌**而非上游凭据。

内置规则要求 Agent：先 `kb_search` 再动手、用 `kb_fetch` 读原文、结论附 `citation`、知识库未收录时明确说明、把新知识写到 `knowledge.md`（front matter 支持 `title` / `source` / `path`）。

## 相关源码

| 文件 | 内容 |
|---|---|
| `internal/httpapi/knowledge.go` | `/api/knowledge/*` 全部 handler |
| `internal/httpapi/knowledge_proxy.go` | 只读 MCP 代理、来源收窄、调用活动记录 |
| `internal/knowledge/service.go` | 业务规则：配置校验、来源范围、检索、沉淀队列、写回 |
| `internal/knowledge/client.go` | 上游 MCP 客户端（按 URL+Token 缓存，30s 超时） |
| `internal/knowledge/rules.go` | 内置规则正文、MCP 定义、front matter 解析、路径归一化 |
| `internal/knowledge/token.go` | 无状态代理令牌签发与校验 |
| `internal/domain/knowledge.go` | `KnowledgeSettings` / `KnowledgeSubmission` / `KnowledgeCandidate` |
