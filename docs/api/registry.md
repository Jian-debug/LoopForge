# 能力注册表 API

认证和通用状态码见 [README](README.md)。本页所有 `GET` 列表均返回完整 JSON 数组，不分页；所有 `PUT` 都是按 `id` 保存/覆盖。

## 初始化快照

### `GET /api/bootstrap`

返回 Studio 初始化所需的聚合对象，`200`：

```json
{
  "projects":[],
  "repositories":[],
  "agents":[],
  "rules":[],
  "skills":[],
  "mcpServers":[],
  "executors":[],
  "sandboxes":[],
  "workflows":[],
  "syncConfig":{},
  "scheduleJobs":[],
  "schedulerEnabled":true,
  "storage":{"driver":"mysql","database":true,"note":"..."}
}
```

项目和仓库敏感 token 已脱敏。这里的 Agent 是目录摘要：省略 prompt、interventions、artifactOutputs、verification 等大字段，只保留标识、描述摘要、执行器/模型、规则/Skill/MCP 引用和简化 loop；获取完整定义请调用 Agent 详情。

```bash
curl -u "$AGENTFLOW_USER:$AGENTFLOW_PASS" "$AGENTFLOW_URL/api/bootstrap"
```

## Agent

`AgentDefinition` 核心字段包括：

```json
{
  "id":"agent-dev",
  "name":"研发 Agent",
  "version":1,
  "description":"实现研发任务",
  "prompt":"读任务输入 {{input}} 和相关源码，做最小且完整的修改……",
  "rules":["rule-secure"],
  "skills":["skill-go"],
  "mcpServers":["gongfeng"],
  "executorId":"codebuddy",
  "model":"model-name",
  "loop":{"enabled":true,"maxIterations":3,"exitCondition":"all_gates_pass","onExhausted":"human"},
  "interventions":[],
  "artifactOutputs":[],
  "verification":[]
}
```

### `GET /api/agents`

返回完整 `AgentDefinition[]`，`200`。传入 `projectId` 时仅返回该项目角色及其他项目明确共享的角色；无归属的历史角色不会作为全局角色返回。

### `PUT /api/agents`

`id`、`name`、`projectId` 必填（更新已有角色时可沿用其现有 `projectId`），`version` 为 `0` 时改为 `1`。成功 `200` 返回保存后的 Agent；存储/版本错误 `400`。

```bash
curl -u "$AGENTFLOW_USER:$AGENTFLOW_PASS" -X PUT \
  -H 'Content-Type: application/json' \
  -d '{"id":"agent-dev","name":"研发 Agent","projectId":"platform","version":1,"rules":[],"skills":[],"mcpServers":[],"loop":{"enabled":false},"verification":[]}' \
  "$AGENTFLOW_URL/api/agents"
```

### `GET /api/agents/{id}`

返回完整 Agent，`200`；不存在 `404`。

### `GET /api/agents/{id}/revisions`

返回该 Agent 的 `DefinitionRevision[]`，`200`；Agent 不存在 `404`。revision 含 `id`、`kind`、`entityId`、`version`、`revision`、`name`、`summary`、`payload`、`createdAt`。

### `GET /api/agents/{id}/revisions/{revisionId}`

返回一个属于该 Agent 的历史版本；不存在或版本不属于该 Agent 时返回 `404`。

### `POST /api/agents/{id}/revisions/{revisionId}/restore`

无请求体。成功 `200` 返回恢复后的 Agent；Agent 不存在 `404`；revision 无效或恢复失败通常 `400`。

### `DELETE /api/agents/{id}`

删除角色定义。前置条件：角色未被任何流程引用且不处于共享状态，否则返回 `409` 并说明原因；成功返回 `204`；角色不存在 `404`。

## 规则与 Skill

### `GET /api/rules`

返回 `RuleDefinition[]`，字段为 `id`、`name`、`projectId`、`shared`、`description`、`content`、`priority`、`updatedAt`，`200`。可用 `projectId` 查询参数只返回指定项目资产。

### `PUT /api/rules`

`id`、`name`、`projectId` 必填。`shared=true` 后其他项目可只读使用；仍被共享角色引用时不能取消共享。成功 `200 {"ok":true}`；失败 `400/404/409`。

### `DELETE /api/rules?id={id}`

删除规则。前置条件：未共享且未被任何角色引用，否则 `409`；成功 `204`；缺少 id `400`；不存在 `404`。

### `GET /api/skills`

返回 `SkillDefinition[]`，`200`。可用 `projectId` 查询参数只返回指定项目资产。文件清单由 `fileRefs` 提供，正文通过 `GET /api/skills/:id/files/SKILL.md` 下载。

### `PUT /api/skills`

`id`、`name`、`projectId` 必填。创建时兼容旧客户端提交 `content`，服务端将其保存为 `SKILL.md` 文件，单文件上限为 10 MiB。更新现有技能时只保存元数据。`files` 映射会被忽略，文件上传使用 `POST /api/skills/:id/files`。

`shared=true` 后其他项目可只读使用，仍被共享角色引用时不能取消共享。成功 `200 {"ok":true}`，失败 `400/404/409`。

### `DELETE /api/skills?id={id}`

删除技能及其 `skill_files` 二进制文件。前置条件：未共享且未被任何角色引用，否则 `409`；成功 `204`；缺少 id `400`；不存在 `404`。

```bash
curl -u "$AGENTFLOW_USER:$AGENTFLOW_PASS" -X PUT \
  -H 'Content-Type: application/json' \
  -d '{"id":"rule-secure","name":"安全规范","content":"不得提交密钥","priority":100}' \
  "$AGENTFLOW_URL/api/rules"
```

## MCP Server

`MCPServerDefinition` 字段为 `id`、`name`、`description`、`transport`、`command`、`args`、`workingDirectory`、`installScript`、`fileRefs`、`url`、`environment`、`headers`、`authType`、`timeoutSec`、`updatedAt`。`authType=github-token` 表示运行时为 GitHub 官方 MCP 注入需求责任人的 GitHub Token，资产本身不得保存个人 Token。stdio 上传文件的内容保存在 `mcp_files`，payload 只保存 `fileRefs` 清单。

### `GET /api/mcp-servers`

返回 `MCPServerDefinition[]`，`200`。

### `PUT /api/mcp-servers`

`id` 必填。`transport=http` 时要求 `http://` 或 `https://` URL；`transport=stdio` 或空时要求 `command`；`timeoutSec` 范围为 0–600。成功 `200 {"ok":true}`，并重新加载同步配置；校验失败 `400`。

### `POST /api/mcp-servers/:id/files`

上传 stdio MCP 文件夹或 ZIP，multipart 文件字段为 `files`，文件夹相对路径通过同序 `paths` 字段传递。上传批次替换该 MCP 的完整文件树，内容存入 MySQL；单文件 1MB、总量 64MB、最多 500 个文件。ZIP 路径穿越、绝对路径和符号链接会被拒绝。

### `GET|DELETE /api/mcp-servers/:id/files/:path`

下载或删除一个上传文件。删除后同步刷新 MCP payload 的 `fileRefs`。

### `POST /api/mcp-servers/import`

批量导入。请求可为：

- 单个 MCP 对象；
- MCP 对象数组；
- `{"mcpServers": ...}` 或 `{"servers": ...}`；
- 以 server id 为 key 的对象映射。

所有条目逐项校验、保存；成功 `200`：

```json
{"imported":2,"servers":[{"id":"gongfeng","name":"工蜂","transport":"http","url":"https://..."}]}
```

无效 JSON/空列表/条目校验失败返回 `400`。

```bash
curl -u "$AGENTFLOW_USER:$AGENTFLOW_PASS" -X POST \
  -H 'Content-Type: application/json' \
  -d '[{"id":"docs","name":"文档 MCP","transport":"http","url":"https://mcp.example.com","timeoutSec":30}]' \
  "$AGENTFLOW_URL/api/mcp-servers/import"
```

## 执行器

### `GET /api/executors`

返回只读的内置 CLI 目录（CodeBuddy、Codex、Claude Code，以及 OpenCode、Cursor CLI、Antigravity、Kimi Code、Pi、DeepSeek Harness、ZCode）。CLI 不允许通过 API 新增或修改；模型在 Agent 中设置，API Key/Base URL 使用需求责任人（未指定时为项目 Owner）的个人配置。

## Sandbox Profile

docker 沙箱的 Dockerfile 存在沙箱里，随沙箱一起共享，没有单独的 Dockerfile 资产。native 沙箱只有环境变量，使用实际执行它的机器（用户的执行机器、云端 Runner 或平台本机）上已安装的工具，仓库从那台机器的仓库缓存共享克隆。旧的 `/api/dockerfiles`、`/api/environments`、环境安装脚本和 `local` 类型已移除；现有部署在启动新版前需要完成 [沙箱迁移 041](../deployment.md#migrating-existing-sandboxes-to-inline-assets)。

### `GET /api/sandboxes`

返回 `SandboxProfile[]`，`200`。字段为 `id`、`name`、`driver`（`native|docker`；保存 `seatbelt` 或 `bwrap` 会归一成 `native`，运行时在 macOS 解析为 seatbelt、在 Linux 解析为 bwrap；尚未迁移的 `local` 行读出时也是 `native`）、`dockerfile`、`readOnlyRootFS`、`environment` 和可选的 `toolchain`、`cpuMillicores`、`memoryMiB`。`toolchain` 记录沙箱内的工具和版本，供 Agent 选择沙箱。`dockerfile` 为 `{content, files}`，`files` 是构建上下文文件（相对路径 → 内容）。

### `PUT /api/sandboxes`

`id` 必填，成功 `200 {"ok":true}`；校验/存储失败 `400`。`docker` 必须带非空的 `dockerfile.content`；`dockerfile` 和 `readOnlyRootFS` 只对 `docker` 生效，改成 `native` 后在保存时丢弃。`files` 的 key 必须是安全的相对路径，变量名不得含 `=`/NUL。`driver` 为 `local` 时返回 `400`。

Docker 沙箱可设置整数 `cpuMillicores` 和 `memoryMiB`。`1000` 毫核等于 1 核，
启用时 CPU 至少 `10` 毫核，内存至少 `6` MiB。省略或传 `0` 使用执行机器的配置。
两处均设置时采用较小值。Native 沙箱的这两个字段可省略或传 `0`。

### `DELETE /api/sandboxes?id={id}`

删除沙箱配置。前置条件：不是内置 `generic-docker`、未共享、且未被任何 LOOP 引用，否则 `409`；成功 `204`。

```bash
curl -u "$AGENTFLOW_USER:$AGENTFLOW_PASS" -X PUT \
  -H 'Content-Type: application/json' \
  -d '{"id":"sandbox-go","name":"Go 隔离环境","projectId":"my-project","driver":"docker","cpuMillicores":1500,"memoryMiB":2048,"dockerfile":{"content":"FROM golang:1.23\nWORKDIR /workspace\n"},"readOnlyRootFS":false}' \
  "$AGENTFLOW_URL/api/sandboxes"
```

`/api/sandboxes` 仅管理供 SOP 引用的配置，不创建、查询或回收运行时沙箱；沙箱回收不是公共 API。

## MCP 市场

平台把内置的 MCP 目录（`mcp_market` 静态目录）暴露为只读市场，并支持一键安装到项目或安装自定义 MCP。

### `GET /api/mcp-market`

查询参数 `q`（空格分词，全部命中才算匹配；匹配 id/名称/描述/分类/URL/标签/别名）。

```json
{
  "source": "builtin",
  "fetchedAt": "2026-11-20T00:00:00Z",
  "total": 24,
  "items": [
    {
      "id": "gongfeng",
      "name": "工蜂",
      "description": "工蜂代码托管 MCP",
      "category": "研发工具",
      "url": "https://...",
      "tags": ["git"],
      "aliases": ["gongfeng-mcp"]
    }
  ]
}
```

`total` 是目录总数（不受 `q` 影响），`items` 是过滤后的结果。

### `POST /api/mcp-market/install`

```json
{"marketId": "gongfeng", "scope": "project", "projectId": "proj-a"}
```

| 状态码 | 错误 |
|---|---|
| `201` | 返回 `PublicMCPServer(server)` |
| `400` | `{"error":"市场 MCP 只能添加到项目；个人范围请添加自定义 MCP"}`、`{"error":"项目级 MCP ..."}` |
| `404` | `{"error":"MCP 市场条目不存在"}`、`{"error":"项目不存在"}` |
| `409` | `{"error":"当前范围已经添加过这个 MCP"}` |

安装成功后平台会重新加载同步配置（`configureSync`）。

### `POST /api/mcp-servers/custom`

安装一个自定义 MCP（不在市场目录里）。

```json
{
  "server": {"id": "my-mcp", "name": "自建 MCP", "transport": "http", "url": "https://mcp.example.com"},
  "scope": "project",
  "projectId": "proj-a"
}
```

- 服务端会清空 `marketId`，并用 `<scope 前缀>-<id>` 重写 `id`：项目级为 `<projectId>` 作用域、个人级为 `<userId>` 作用域；同范围重复安装 `409`。
- `scope=project`：`projectId` 必填（`400` `{"error":"项目级 MCP 需要当前项目"}`），项目不存在 `404`。
- `scope=personal`：需要登录（`401` `{"error":"添加个人 MCP 前请先登录"}`）。
- 其它 `scope`：`400` `{"error":"请选择项目级或个人级"}`。
- `server.id` 为空：`400` `{"error":"自定义 MCP 需要标识"}`。
- 标识冲突：`409` `{"error":"当前范围已经存在相同标识的自定义 MCP"}`。
- 成功 `201`。

> 个人级 MCP 只在本人可见（`visibleMCPServersForUser`）；项目级对项目成员可见。

## SkillHub

SkillHub（`https://api.skillhub.cn`，站点 `https://skillhub.cn`）是团队技能市场。平台把它的公开接口代理成只读浏览 + 一键安装。

### 配置

| 环境变量 | 说明 |
|---|---|
| `SKILLHUB_BASE_URL` | 上游 API 地址，缺省 `https://api.skillhub.cn` |
| `SKILLHUB_API_KEY` | 上游 API Key；**只存在服务端**，不会出现在任何响应里 |

### 通用约定

- `:slug` 只允许 `[A-Za-z0-9._-]`，且以字母或数字开头；`?namespace=` 同理。非法 `400` `{"error":"无效的 SkillHub 技能标识"}`。
- 版本号非法：`400` `{"error":"无效的版本号"}`。
- 上游错误统一映射：

| 上游 | 返回 |
|---|---|
| `404` | `404` `{"error":"SkillHub 上未找到该技能或文件（可能已下架或不可见）"}` |
| `413` | `422` `{"error":"文件超过 SkillHub 单文件上限"}` |
| `429` | `429` `{"error":"SkillHub 请求过于频繁，请稍后重试"}` |
| `5xx` | `502` `{"error":"SkillHub 服务暂时不可用（HTTP 503），请稍后重试"}` |
| 其它 `4xx` | `502` `{"error":"SkillHub 请求失败（HTTP 4xx）"}`（带上游 `message`） |
| 超时 | `504` `{"error":"SkillHub 响应超时，请稍后重试"}` |
| 连接失败 | `502` `{"error":"无法连接 SkillHub，请检查网络后重试"}` |
| 响应不可解析 | `502` `{"error":"SkillHub 返回了无法解析的数据"}` |
| 响应超限 | `422` `{"error":"SkillHub 返回内容超过平台限额"}` |

上游 `429`/`5xx` 会重试一次。

### `GET /api/skillhub/skills`

| 参数 | 说明 |
|---|---|
| `keyword` | 关键词，最多 100 字符（超出截断） |
| `category` | 分类 slug |
| `sortBy` | 白名单字段，非法值回落 `downloads` |
| `page` | 从 1 开始，非法值按 1 |
| `pageSize` | 默认 `skillhubDefaultPageSize`，上限 `skillhubMaxPageSize` |

```json
{
  "total": 128,
  "page": 1,
  "pageSize": 20,
  "items": [
    {
      "slug": "code-review",
      "namespace": "team",
      "name": "代码评审",
      "description": "…",
      "iconUrl": "https://...",
      "category": "研发",
      "version": "1.2.0",
      "ownerName": "团队",
      "homepage": "https://skillhub.cn/skills/team/code-review",
      "downloads": 1024,
      "stars": 32,
      "labels": {"lang": "go"},
      "verified": true,
      "updatedAt": 1760000000
    }
  ]
}
```

### `GET /api/skillhub/categories`

`200` `{"items":[...]}`，直接透传上游分类列表。

### `GET /api/skillhub/skills/:slug`

```json
{
  "skill": {
    "slug": "code-review", "namespace": "team", "name": "代码评审",
    "summary": "…", "iconUrl": "https://...", "category": "研发",
    "subCategories": ["review"], "labels": {"lang": "go"},
    "createdAt": 1750000000, "downloads": 1024, "stars": 32,
    "installs": 8, "versionCount": 12,
    "homepage": "https://skillhub.cn/skills/team/code-review"
  },
  "latestVersion": {
    "version": "1.2.0", "changelog": "…", "createdAt": 1760000000,
    "securityReports": {"snyk": {"status": "pass", "statusText": "通过", "reportUrl": "https://...", "safe": true}}
  },
  "owner": {"displayName": "团队", "handle": "team"},
  "securityReports": {}
}
```

### `GET /api/skillhub/skills/:slug/versions`

`200` `{"versions":[{"version","changelog","createdAt","securityReports"}]}`。

### `GET /api/skillhub/skills/:slug/files?version=`

`200` `{"version":"1.2.0","files":[{"path":"SKILL.md","size":1024}]}`。

### `GET /api/skillhub/skills/:slug/file?path=&version=`

预览单个文本文件。

| 情况 | 响应 |
|---|---|
| 正常 | `200 {"path":"SKILL.md","size":1024,"previewable":true,"content":"…"}` |
| 超过 1 MB | `200 {"path":"…","previewable":false,"reason":"文件超过 1MB，不支持预览"}` |
| 二进制 | `200 {"path":"…","size":1024,"previewable":false,"reason":"二进制文件，不支持预览"}` |
| 路径非法 | `400 {"error":"无效的文件路径"}` |

### `GET /api/skillhub/skills/:slug/evaluation`

`200` `{"available":true,"dimensions":{...},"summary":"…","userSummary":"…","updatedAt":1760000000}`；上游 `404` 或没有维度时 `200` `{"available":false}`。

### `POST /api/skillhub/install`

```json
{"slug": "code-review", "namespace": "team", "version": "1.2.0", "projectId": "proj-a", "id": "code-review", "name": "代码评审"}
```

- `projectId` 必填：`400` `{"error":"请先选择项目"}`；项目不存在 `404`。
- `id` 缺省用 `slug`；必须匹配 `[A-Za-z0-9][A-Za-z0-9._-]{0,63}`，否则 `400` `{"error":"技能标识只能包含字母、数字、点、下划线和连字符，且以字母或数字开头（最长 64 位）"}`。
- `version` 为空时取上游最新版本；上游无版本 `502` `{"error":"SkillHub 未返回可安装的版本"}`。
- 本项目已安装同一 slug：`409` `{"error":"本项目已安装该技能（标识 <id>），如需新版本请使用更新"}`。
- 标识被占用：`409` `{"error":"技能标识「<id>」已被<本项目|项目「X」|其他项目>使用，请换一个"}`。
- 技能包无法解析/超限：`422`，例如 `{"error":"技能包无法安装：包含 800 个文件，超过单个技能最多 500 个文件的限额"}`、`{"error":"技能包超过平台 64MB 总量限额"}`。
- 成功 `201`，返回保存后的 `SkillDefinition`（`source` 含 `provider=skillhub`、`namespace`、`slug`、`version`、`homepage`、`installedAt`、`updatedAt`）。

### `POST /api/skillhub/update`

```json
{"skillId": "code-review", "version": "1.3.0"}
```

- 技能不存在：`404` `{"error":"skill not found"}`。
- 不是从 SkillHub 安装的：`400` `{"error":"该技能不是从 SkillHub 安装的，无法更新"}`。
- 版本为空取最新；并发改动后技能已变：`409` `{"error":"技能已被删除或修改，请刷新后重试"}`。
- 成功 `200`，返回更新后的技能（版本与文件快照一并替换）。
