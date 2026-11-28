# AI 助手（Main Bot）API

认证、通用状态码和基础 URL 见 [README](README.md)。本页覆盖 Studio 里 Main Bot 的会话、轮次生成、工作区/沙箱、附件与引用、原生审批、模型目录、个人偏好和助手定时任务。

路由定义在 `internal/httpapi/server.go:310-344`，处理器分布在 `internal/httpapi/assistant*.go`。

## 通用约定

- 除 `/api/bot-bindings/*` 外，全部接口都要求已登录用户（Cookie 会话或 `Authorization: Bearer afp_<token>` 均可）。未登录返回 `401 {"error":"请先登录"}`（列表接口为「请先登录后使用 AI 助手」）。
- 会话、轮次、附件都按「登录用户」隔离；跨用户共享只发生在 SOP 运行会话（`shared=true`）和项目共享会话上。
- 写接口的 JSON 请求体上限按接口区分：`/api/assistant/chat`、`/api/assistant/generations`、`PUT /api/assistant/sessions/:id` 为 32 MiB（`assistantRequestBodyLimit`），分支/改写会话为 128 KiB，附件上传为 10 MiB。
- 时间均为 UTC 的 RFC 3339。

### 能力与执行目标

- `executionTarget` 选择本轮在哪个执行机器上跑：`{"pool":"cloud","runnerId":""}`（内置执行主机的云池）或 `{"pool":"runner","runnerId":"<runner-id>"}`。
- 会话第一次生成后执行目标即固定（`executionTargetLocked`）；后续请求换目标返回 `409`，需要新建会话。历史会话默认 `pool=cloud`。
- `executor` 是 CLI 引擎（`codebuddy`、`codex`、`claude`、`kimi`、`antigravity` 等）；`model` 可带引擎前缀（如 `codex:gpt-5`），不带时按会话已有引擎解释。会话内换引擎会被 `assistantEngineSwitchRefusal` 拒绝（`409`）。
- `effort` 是推理强度，可选值来自 `/api/assistant/models` 的 `efforts`。

### 会话模型 `AssistantSession`

```json
{
  "id":"a1b2c3",
  "userId":11,
  "title":"整理下完整的接口文档",
  "titleEdited":false,
  "titleGenerated":true,
  "projectId":"platform",
  "issueId":"",
  "model":"claude-sonnet-4",
  "effort":"high",
  "executor":"claude",
  "runId":"",
  "workspaceRunId":"",
  "ownWorkspaceRunIds":[],
  "sandboxProfileId":"",
  "executionTarget":{"pool":"cloud"},
  "executionTargetLocked":true,
  "runtimeMode":"platform",
  "source":"chat",
  "taskId":"",
  "shared":false,
  "archived":false,
  "participants":[{"id":11,"name":"jian"}],
  "historyRevision":3,
  "parentSessionId":"",
  "rootSessionId":"",
  "forkMessageIndex":0,
  "generationStatus":"completed",
  "generationId":"g-1",
  "unread":false,
  "messages":[],
  "createdAt":"2026-09-02T08:00:00Z",
  "updatedAt":"2026-09-02T08:03:00Z"
}
```

- `source`：`chat`（普通对话）、`sop`（SOP 运行的共享会话）、`scheduled`（定时任务产生）。
- `runtimeMode`：`platform`（平台模式）或 `workspace`（工作区模式）。
- `generationStatus` / `generationId` / `unread` 只在列表接口上投影，不落库。
- 列表项额外带 `readOnly`（共享会话只读时为 true）和 `projectName`。

### 消息模型 `AssistantMessage`

`role` 为 `user` 或 `assistant`。用户消息带 `content`、`attachments`、`references`、`authorId`、`authorName`、`createdAt`；助手消息的 `content` 是 JSON 字符串（`{"message":"…","drafts":[…],"sources":[…]}` 形态），并带 `activity`（执行过程事件）、`model`、`usage`、`unfinished`、`failure`、`generationId`。

`AssistantActivityEvent` 只含用户可见的执行流，不含原始工具参数：

```json
{"kind":"tool","tool":"issues_list","text":"正在查看需求","id":"tool-1","failed":false,"parent":"","subagent":"","role":"","agentId":"","model":"","at":"2026-09-02T08:01:00Z"}
```

`kind` 取值包括 `status`、`thinking`、`answer`、`answerReset`、`tool`、`agentText`、`agentModel` 等；`parent` 是派发该事件的 Agent 工具调用 ID，用于把子代理自己的过程与 Main Bot 分开展示。

## 会话

### `GET /api/assistant/sessions`

返回当前登录用户可见的 `AssistantSession[]`（含共享会话、项目会话），按 `updatedAt` 倒序，并按 `generationStatus`/`unread` 投影未读状态。

- 支持 `?issueId=` 过滤：只返回与指定需求关联的会话（共享会话按运行 `executionContext.issueId` 判断）。
- 只读共享会话若读者不在项目成员内会被过滤掉。
- 失败 `500 {"error":"读取对话失败"}`。

```bash
curl -H "Authorization: Bearer $AGENTFLOW_TOKEN" "$AGENTFLOW_URL/api/assistant/sessions"
```

### `GET /api/assistant/sessions/{id}`

返回单个 `AssistantSession`。只读共享会话返回 `{"readOnly":true,"projectName":"…", …}`；共享会话会从运行补 `issueId`。不存在 `404 {"error":"对话不存在"}`。

### `PUT /api/assistant/sessions/{id}`

整体改写会话（历史回执/标题）。请求体是 `AssistantSession` 加可选 `effort`、`approvalUserId`。

服务端接管、不接受客户端覆盖的字段：`source`、`taskId`、`workspaceRunId`、`runtimeMode`、`executionTargetLocked`、既有的 `sandboxProfileId`、既有消息的 `authorId`/`authorName`。`shared` 会话只能追加用户回执，不能改写回复。

- `409 {"error":"生成期间不能改写会话"}`：本轮仍在生成。
- `400`：`effort`/`model` 无法解析。
- `403 {"error":"无权绑定此项目"}`、`409 {"error":"会话已绑定其他项目，请新建会话或创建分支"}`。
- `409`：`ErrAssistantExecutionLocked`（执行目标已固定）、`ErrAssistantPersonalWorkspaceProject`。
- `500 {"error":"保存对话失败"}`。
- 成功 `200` 返回落库后的会话。

### `DELETE /api/assistant/sessions/{id}`

删除会话及其工作区。

- 共享 SOP 会话：`403 {"error":"共享 SOP 会话随运行保留，不能个人删除"}`（项目会话除外）。
- 生成中：`409 {"error":"请先停止生成后删除会话"}`。
- 不存在：`404 {"error":"对话不存在"}`；成功 `200 {"ok":true}`。

### `POST /api/assistant/sessions/{id}/archive`

```json
{"archived":true}
```

`archived` 必填，缺失 `400 {"error":"请提供归档状态"}`；共享 SOP 会话 `403 {"error":"共享 SOP 会话不能个人归档"}`；成功 `200 {"ok":true}`。

### `POST /api/assistant/sessions/{id}/read`

标记某轮回复为已读（多端同步蓝点）。

```json
{"generationId":"g-1"}
```

`generationId` 必填且 ≤64 字符，否则 `400 {"error":"请提供回复 ID"}`；回复不存在 `404`；成功 `200 {"ok":true,"recorded":true}`（`recorded=false` 表示没有更新最新一条）。

### `POST /api/assistant/sessions/{id}/fork`

从某条用户消息分支出新会话。

```json
{"messageIndex":3,"content":"改写后的用户消息","updatedAt":"2026-09-02T08:00:00Z"}
```

- `messageIndex` 必须指向 `user` 消息，`content` 非空且 ≤64 KiB，否则 `400 {"error":"请选择用户消息并填写内容（最多 64 KB）"}`。
- `updatedAt` 必须等于服务端当前值，否则 `409 {"error":"原会话已更新，请重新打开后编辑"}`。
- 原会话生成中：`409 {"error":"请先停止原会话的生成，再创建分支"}`。
- 跨用户附件会复制一份，失败 `400 {"error":"无法复制原消息附件"}`。
- 继承的历史草稿会加 `"inherited":true`，只作为历史，不再可审批。
- 成功 `201` 返回新会话（`parentSessionId`、`rootSessionId`、`forkMessageIndex`、标题 `分支 · …`）。

### `POST /api/assistant/sessions/{id}/edit`

从某条用户消息改写主会话（不新建分支）。请求体与 `fork` 相同，`400 {"error":"请选择用户消息并填写内容"}`；共享分支找不到主讨论 `409 {"error":"主讨论不存在"}`；成功 `200` 返回改写后的会话。

### `PUT /api/assistant/sessions/{id}/issue`

```json
{"issueId":"iss-1","updatedAt":"2026-09-02T08:00:00Z"}
```

`issueId` 为空表示解绑。校验：无项目或无权限 `403 {"error":"请先选择有权限的项目，再关联需求"}`；需求不存在或不属于当前项目 `403 {"error":"需求不存在或不属于当前项目"}`；`updatedAt` 过期 `409`；成功 `200` 返回会话。

### `GET /api/issues/{id}/conversations`

返回与该需求关联的会话列表（等价 `GET /api/assistant/sessions?issueId=…`）。需求不存在 `404 {"error":"需求不存在"}`，无项目权限 `403 {"error":"无权访问项目"}`。

### `POST /api/assistant/sessions/{id}/sandbox`

```json
{"sandboxProfileId":"sb-docker"}
```

只改运行环境偏好，不动 transcript，也不改已冻结的工作区环境。仅普通项目会话可用（`403 {"error":"仅普通项目会话可以选择运行环境"}`）；缺字段 `400 {"error":"请提供 sandboxProfileId，空字符串表示跟随项目默认"}`；沙箱不存在 `400`；冻结后 `409`；成功 `200` 返回会话。

### `PUT /api/assistant/sessions/{id}/mode`

```json
{"mode":"workspace"}
```

`mode` 为 `platform` 或 `workspace`。切到 `workspace` 需要绑定的运行存在且与会话同一执行机器（`409 {"error":"工作区与会话不在同一执行机器"}`）、个人工作区只能本人访问（`403 {"error":"无权访问个人工作区"}`）、SOP 运行需先暂停或接管（`409 {"error":"请先暂停或接管 SOP，再进入工作区模式"}`）、需要工作区引擎（`409 {"error":"工作区引擎不可用"}`）、沙箱驱动必须是 Docker 或 native（`409 {"error":"对话工作区只支持 Docker 或 native 沙箱"}`）。生成中切换 `409 {"error":"请先停止当前生成再切换模式"}`；成功 `200` 返回会话。

### `PUT /api/assistant/preferences` / `GET`

```json
{
  "proactiveRoles":false,
  "proactiveSops":false,
  "steerOnSend":false,
  "instructions":"回答尽量短。"
}
```

- `proactiveRoles`：更积极地交给角色；`proactiveSops`：更积极地交给 SOP；两者默认关闭。
- `steerOnSend=true` 时发消息会打断正在生成的回复，否则默认排队等回复结束。
- `instructions` 追加到每一轮，最多 4000 字，超限 `400 {"error":"自定义规则最多 4000 字"}`。
- 格式错误 `400 {"error":"设置格式不正确"}`；保存失败 `500 {"error":"保存设置失败，请重试"}`。响应为保存后的偏好（含 `updatedAt`）。

## 对话与轮次生成

两个入口：`POST /api/assistant/chat` 是同步对话（可流式），`POST /api/assistant/generations` 是后台生成（先返回任务，再轮询/流式读事件）。二者请求体同为 `assistantRequest`：

```json
{
  "projectId":"platform",
  "sessionId":"a1b2c3",
  "model":"claude-sonnet-4",
  "effort":"high",
  "executor":"claude",
  "approvalMode":"auto",
  "approvalUserId":0,
  "runId":"",
  "spaceId":"",
  "mcpServerIds":["mcp-1"],
  "executionTarget":{"pool":"cloud"},
  "messages":[{"role":"user","content":"整理下完整的接口文档"}]
}
```

`messages` 必须非空、最后一条为 `user`、角色只能是 `user`/`assistant` 且内容非空。服务端只接受「旧消息不变 + 追加用户消息」的历史；被改写的旧消息返回 `409 {"error":"会话已更新，请重新打开后发送"}`。

### `POST /api/assistant/chat`

同步对话。`Accept: text/event-stream` 时走 SSE（`Content-Type: text/event-stream`，`X-Accel-Buffering: no`）；否则一次性返回 `assistantReply`。

SSE 事件：

| event | data | 说明 |
|---|---|---|
| `thought` | `AssistantActivityEvent` | 执行过程（状态、思考、工具、子代理文本…），可多次 |
| `result` | `assistantReply` | 最终回答，一次 |
| `error` | `{"error":"…","failure":{…}}` | 失败；`failure` 可选（`code`/`phase`/`message`/`suggestion`） |
| `workspace_warning` | `string` | 工作区保存未完成，暂缓回收 |

`assistantReply` 字段：`speakerName`、`speakerAgentId`、`message`、`drafts`、`sources`、`images`、`sessionId`。`drafts` 是待确认的写操作卡片：

```json
{
  "tool":"issues_save",
  "path":{"id":"iss-1"},
  "query":{},
  "body":{"title":"新需求"},
  "saved":false,
  "auto":false,
  "warnings":["…"],
  "saveError":"",
  "review":{"…":""},
  "proposal":{"reason":"这件事走 SOP 更合适","timing":"start","expiresAt":"2026-09-02T08:03:00Z"},
  "decision":""
}
```

错误码：

| 状态 | 文案 |
|---|---|
| `401` | `请先登录后使用 AI 助手` |
| `400` | `请提供对话消息` / `消息角色或内容无效` / `最后一条消息必须来自用户` |
| `400` | `请先在个人配置中配置自己的 CodeBuddy API Key` |
| `403` | 无项目/需求权限 |
| `404` | `项目不存在` |
| `409` | `已有对话正在生成，请稍后重试`（同一 owner/session 并发） |
| `409` | `会话执行机器已固定，不能更换；请新建对话` |

```bash
curl -N -H "Authorization: Bearer $AGENTFLOW_TOKEN" \
  -H 'Accept: text/event-stream' -H 'Content-Type: application/json' \
  -d '{"projectId":"platform","messages":[{"role":"user","content":"介绍一下这个仓库"}]}' \
  "$AGENTFLOW_URL/api/assistant/chat"
```

### `POST /api/assistant/generations`

后台创建一轮生成，立即返回 `202`：

```json
{"id":"g-1","sessionId":"a1b2c3","status":"running","executionTarget":{"pool":"cloud"}}
```

- 未登录 `401 {"error":"请先登录"}`；未配置凭据 `400 {"error":"请先配置个人 CodeBuddy API Key"}`。
- 消息校验：`400 {"error":"请提供用户消息"}` / `{"error":"消息无效"}`。
- `sessionId` 为空时服务端生成；非记录 ID 或超 64 字符 `400 {"error":"会话 ID 无效"}`。
- 执行目标已固定 `409 {"error":"会话执行机器已固定，不能更换"}`。
- 共享会话只能追加用户消息，伪造助手回复 `400 {"error":"不能伪造共享回复"}`。
- 会话已被改写 `409 {"error":"会话已更新，请重新打开后发送"}`；共享前缀不一致 `409 {"error":"共享会话已更新，请重新打开后发送"}`。
- 运行工作区占用冲突 `409`。

生成状态：`running`、`completed`、`cancelled`、`failed`、`interrupted`（进程重启或心跳丢失后由清理任务置为中断）。

### `GET /api/assistant/sessions/{id}/generation`

读取当前轮次。

| 查询参数 | 说明 |
|---|---|
| `after` | 只返回 `sequence > after` 的事件 |
| `stream=1` | 以 SSE 持续推送（事件名 `generation`，`: heartbeat` 心跳） |

响应头带 `Cache-Control: no-store`，响应体为 `AssistantGeneration`：

```json
{
  "id":"g-1","sessionId":"a1b2c3","projectId":"platform","status":"running",
  "startedAt":"2026-09-02T08:00:00Z","updatedAt":"2026-09-02T08:00:20Z",
  "actorId":11,"actorName":"jian","messageCount":1,
  "events":[{"sequence":7,"data":{"kind":"tool","tool":"issues_list","text":"正在查看需求"}}],
  "stream":{"sequence":7,"answer":"…","activity":[]},
  "steer":null,"cancelRequested":false,"error":"","failure":null
}
```

不存在 `404 {"error":"生成不存在"}`；无权限 `403`。

### `POST /api/assistant/sessions/{id}/generation/cancel`

取消当前轮次，可带 `?generationId=` 做乐观校验（不匹配 `409`）。成功 `200 {"ok":true}`。

### `POST /api/assistant/sessions/{id}/generation/steer`

在一轮回复进行中追加用户消息（steer），本轮保留已写内容后从该点继续。

```json
{"content":"顺便补上 runners 那一节","attachments":[],"references":[],"model":"","effort":"","approvalMode":"auto","approvalUserId":0}
```

- `content` 为空但带附件时，服务端补一句「请阅读本轮附件并回答。」
- 没有进行中的回复 `409 {"error":"当前没有进行中的回复"}`；`generationId` 已结束 `409 {"error":"这一轮已经结束，请重新发送"}`。
- 会话不存在 `404 {"error":"会话不存在"}`；模型无效 `400 {"error":"模型 ID 无效"}`。
- 成功 `200 {"ok":true}`。

### `GET /api/assistant/sessions/{id}/generations/{generationId}/diagnostics`

返回该轮的脱敏诊断报告 `AssistantDiagnostics`（版本、状态、失败、CLI 尝试、环境、时间线、工具调用、终止原因、评估、覆盖率、丢弃计数）。不含提示词、命令参数、环境变量或原始供应商流。

- 不存在 `404 {"error":"该轮次没有可用的诊断记录"}`。
- `?download=1` 直接下载 `loopforge-diagnostics-<generationId>.json`（`Content-Disposition: attachment`，`X-Content-Type-Options: nosniff`）。
- 响应头 `Cache-Control: no-store`。

### `POST /api/assistant/sessions/{id}/proposals`

处理 Main Bot 主动提交的「交给 SOP」建议卡片。

```json
{"messageIndex":5,"draftIndex":0,"decision":"accepted"}
```

`decision` 只能是 `accepted`、`declined`、`muted`（`muted` 同时关闭后续建议），否则 `400 {"error":"未知的处理方式"}`。

- 回复生成中：`409 {"error":"请等待回复结束后再处理建议"}`。
- 索引非法或草稿不是派发建议：`400 {"error":"建议不存在"}` / `400 {"error":"这不是派发建议"}`。
- 已处理过：`409 {"error":"这条建议已经处理过"}`；并发覆盖 `409 {"error":"会话已更新，请刷新后再处理"}`；保存失败 `500`。
- 成功 `200 {"session":{…},"followUp":{"text":"不走 SOP，这件事由你直接完成。"}}`。`followUp` 只在拒绝 `timing=start` 的建议时出现，客户端应把它作为下一条用户消息发送。
- `timing=start` 的建议 3 分钟未处理会超时交回 Main Bot 自己完成（`proposal_timeout`）。

## 原生审批

CLI 引擎自带的工具调用需要人工确认时，会挂到当前会话上。

### `GET /api/assistant/sessions/{id}/native-approvals`

返回 `AssistantNativeApproval[]`，只含当前登录用户的待审批项。字段：`id`、`generationId`、`actorId`、`tool`、`summary`、`input`、`decision`、`createdAt`。`input` 中命中密钥字段（`token`/`secret`/`password`/`apikey`/`authorization`/`cookie` 等后缀）和密钥形态字符串（Bearer、`ghp_`、`glpat-`、`xox*`、`sk-`、AWS、JWT、PEM）的值会被替换为 `[redacted]`。

### `POST /api/assistant/sessions/{id}/native-approvals/{approvalId}`

```json
{"decision":"approved"}
```

- 审批不存在 `404 {"error":"审批不存在"}`。
- 所属轮次已结束 `409 {"error":"本轮已结束，审批已失效"}`。
- 重复处理或非法决定 `409`（来自 `DecideNativeApproval`）。
- 成功 `200 {"decision":"approved"}`。

## 附件

### `POST /api/assistant/attachments`

`multipart/form-data`：`projectId`（必填）+ `file`。单文件上限 10 MiB。

- 未登录 `401 {"error":"请先登录"}`；项目无权限 `403 {"error":"无权访问该项目"}`。
- 超限 `413 {"error":"附件不能超过 10 MB"}`；无文件 `400 {"error":"请选择文件"}`；空文件 `400 {"error":"不能上传空文件"}`。
- 生成 ID 失败 `500 {"error":"创建附件失败"}`；落盘失败 `500 {"error":"保存附件失败"}`。
- 成功 `201 {"id":"…","name":"design.png","mimeType":"image/png","size":10240}`。

```bash
curl -H "Authorization: Bearer $AGENTFLOW_TOKEN" \
  -F projectId=platform -F file=@design.png \
  "$AGENTFLOW_URL/api/assistant/attachments"
```

### `GET /api/assistant/attachments/{id}`

下载附件。`?sessionId=` 用于共享会话：只读查看者只能取 transcript 中列出的文件。

- 不存在 `404 {"error":"附件不存在"}`；共享会话中不匹配 `404 {"error":"附件不在此共享会话中"}`；项目无权限 `403 {"error":"无权访问该项目"}`。
- 响应头：`Content-Type` 为探测到的 MIME、`X-Content-Type-Options: nosniff`、`Cache-Control: private, no-store`、`Content-Disposition: attachment`。

## 引用（@ 提及）

### `GET /api/assistant/references`

为输入框提供可 @ 的对象：`agent`、`sop`、`skill`、`issue`、`run`、`repository`。

| 查询参数 | 说明 |
|---|---|
| `projectId` | 项目范围；无权限 `403 {"error":"无权访问该项目"}` |
| `runId` | 限定为某次运行可见的对象；无权限 `403 {"error":"无权访问任务"}` |
| `scope=all` | 全局选择器，返回分页对象 |
| `q` | 按名称/ID/项目名子串过滤（小写匹配） |
| `type` | 按类型过滤 |
| `offset` | 仅 `scope=all` 时生效 |

默认返回 `AssistantReference[]`（`type`、`id`、`name`、`projectId`、`projectName`，页面元素引用还带 `element`），按名称、类型、ID 排序。`scope=all` 时返回 `{"items":[…],"nextOffset":0}`，每页 30 条，`nextOffset=0` 表示最后一页。读取运行失败 `500 {"error":"读取运行失败"}`。

## 模型目录

### `GET /api/assistant/models`

返回当前用户可用的 `assistantModelCatalog`：

```json
{
  "default":"claude-sonnet-4",
  "defaultEfforts":["low","high"],
  "models":[{"id":"claude-sonnet-4","name":"Claude Sonnet 4","family":"claude","credits":"","efforts":["low","high"]}],
  "engines":[{"id":"codebuddy","name":"CodeBuddy","configured":true,"credential":"codeBuddyApiKey"}],
  "sponsoredModel":"",
  "sponsoredModels":[],
  "cursorModelsPending":false
}
```

- 已登录用户的响应带 `Cache-Control: private, no-store`。
- `?executor=<engine>` 返回该 CLI 的模型列表；不支持时 `400 {"error":"不支持的执行器"}`。
- `?schedule=1` 时会额外检查每个引擎是否配置了 runner 登录，并相应把 `engines[].configured` 置为 true。
- 没有个人 Key 但平台配置了共享 Key 时，`sponsoredModel`/`sponsoredModels` 指出可用共享 Key 跑哪些模型。
- `cursorModelsPending` 为 true 表示 Cursor 模型目录仍在后台刷新，可稍后重试。

## CLI 安装

### `POST /api/assistant/cli-install`

```json
{"engine":"codex"}
```

在服务器上下载并安装白名单内的 CLI（后台任务，断开浏览器也会继续，超时 10 分钟）。

- 未登录 `401 {"error":"请先登录后再安装 CLI"}`；不在白名单 `400 {"error":"这个 CLI 不能从对话里安装"}`。
- 安装失败 `502 {"error":"…"}`；成功 `200 {"engine":"codex","installed":true}`。

### `GET /api/assistant/cli-install?engine=codex`

返回 `{"engine":"codex","status":"installing"}`，`status` 为 `installed`、`installing`、`missing`、`failed`（失败时附 `error`）。页面重载后用它恢复按钮状态。

## 运行侧入口

### `GET /api/runs/{id}/conversation`

获取（必要时创建）某次 SOP 运行的共享会话。

- 运行不存在 `404 {"error":"运行不存在"}`；运行未绑定项目 `403 {"error":"运行未绑定项目，不能创建共享会话"}`；无项目权限 `403 {"error":"无权访问项目"}`。
- 会话标题取 `workflowSnapshot.name`，回落到 `workflowId`。
- 成功 `200` 返回 `AssistantSession`（`shared=true`），响应头 `Cache-Control: no-store`。

### `GET /api/runs/{id}/control`

返回该运行在对话侧的控制信息（`runsHandlers.runControl`）：

```json
{
  "runId":"run-1","projectId":"platform","mode":"sop","status":"waiting",
  "pauseRequested":false,"waitingReason":"有节点等待人工审批",
  "allowedActions":["runs_approve","runs_reject"],
  "acceptance":{},
  "notice":"节点执行完成不等于测试通过或用户验收；以实际记录为准"
}
```

`mode` 为 `sop` 或 `workspace`；`allowedActions` 只在需要人工介入时给出（`runs_approve`/`runs_reject`/`runs_resume`）。运行不存在 `404 {"error":"任务不存在"}`；对非 SOP 记录调用审批类接口会返回 `409 {"code":"NON_SOP_RUN","error":"该记录不执行 SOP 节点，请使用普通对话工作区或新建 SOP 运行","control":{…}}`。

## 助手定时任务

### `GET /api/assistant/tasks`

返回当前用户的 `AssistantTask[]`，支持 `?projectId=` 过滤。未登录 `401 {"error":"请先登录后使用 AI 助手"}`；读取失败 `500 {"error":"读取定时任务失败"}`。

```json
{
  "id":"task-1","userId":11,"name":"每日接口变更摘要","prompt":"汇总昨天的接口变更",
  "model":"claude-sonnet-4","projectId":"platform","sessionId":"a1b2c3",
  "cron":"0 9 * * *","intervalSec":0,"enabled":true,
  "lastStatus":"ok","lastError":"","lastMessage":"已汇总 3 条",
  "lastRunAt":"2026-09-02T01:00:00Z",
  "createdAt":"2026-09-01T00:00:00Z","updatedAt":"2026-09-02T01:00:00Z",
  "notifications":[{"…":""}],"notificationSnapshot":[],"notificationResult":""
}
```

- `cron` 为 5 段（分 时 日 月 周，东八区）；给出 `cron` 时 `intervalSec` 被忽略。没有 `cron` 时必须给 `intervalSec`（60 秒 – 7 天）。
- `lastStatus`：`idle`、`ok`、`failed` 等。

### `PUT /api/assistant/tasks`

按 `id` 新建或更新（`id` 为空时生成）。

- 名称或指令为空 `400 {"error":"请填写任务名称和指令"}`；名称超 80 字 `400 {"error":"任务名称过长"}`。
- 缺项目 `400 {"error":"请先在顶栏选择项目后再保存定时任务"}`；项目不存在 `404 {"error":"项目不存在"}`。
- `cron` 非法 `400 {"error":"Cron 表达式无效，需为 5 段（分 时 日 月 周，东八区），例如 0 * * * *"}`；间隔不足 `400 {"error":"间隔至少 60 秒，或改用 Cron 表达式"}`；间隔过长 `400 {"error":"间隔过长"}`。
- 配置了通知时校验项目通知权限（`403`）。
- 保存失败 `500 {"error":"保存定时任务失败"}`；成功 `200` 返回任务。

### `DELETE /api/assistant/tasks/{id}`

删除任务，同时清理其绑定会话。不存在 `404 {"error":"定时任务不存在"}`；成功 `200 {"ok":true}`。

### `POST /api/assistant/tasks/{id}/run`

立即执行一次（后台），`202` 返回任务快照。

- 没有对应引擎的个人凭据 `400`（CodeBuddy 为「请先在个人配置中配置自己的 CodeBuddy API Key」）。
- 任务不存在 `404 {"error":"定时任务不存在"}`；已在运行 `429 {"error":"该定时任务正在运行，请稍后重试"}`。

定时任务每 30 秒扫描一次（`AGENTFLOW_ASSISTANT_TASKS=0` 可关闭）；无人值守运行不会等待人工确认，未落库的写入会被判为失败（`部分平台写入未落库`）。

## Bot 绑定与通知

通知 Bot 本身（`/api/notification-bots*`）见 [认证与用户](auth.md)。此处仅列与助手执行身份相关的绑定接口，它们**只接受登录 Cookie**（带 Bearer 返回 `401 {"error":"请使用平台网页登录确认身份"}`）：

| 方法 | 路径 | 说明 |
|---|---|---|
| `POST` | `/api/bot-bindings/claim` | 领取绑定码，成功 `200 {"status":"claimed","loginName":"…","command":"/bind <code>"}` |
| `POST` | `/api/bot-bindings/status` | 查询绑定状态 `200 {"status":"…","loginName":"…"}` |
| `GET` | `/api/bot-bindings` | 列出当前用户的绑定 |
| `DELETE` | `/api/bot-bindings/{id}` | 解绑 |

`/claim` 在状态非 `confirmed` 时要求同源，否则 `403 {"error":"请从平台绑定页面操作"}`；绑定 token 长度不为 64 `400 {"error":"绑定链接无效"}`；未登录 `401 {"error":"请先登录平台"}`；账号不存在 `401 {"error":"平台账号不存在"}`。绑定查询响应头带 `Cache-Control: no-store`。

## 相关源码

- 路由：`internal/httpapi/server.go:304-344`
- 对话与生成：`internal/httpapi/assistant.go`、`assistant_generation.go`、`assistant_live.go`、`assistant_generation_recorder.go`、`assistant_unfinished.go`
- 会话与分支：`internal/httpapi/assistant_session.go`、`assistant_fork.go`、`assistant_context.go`、`assistant_shared.go`、`assistant_sandbox.go`、`assistant_execution.go`
- 建议与审批：`internal/httpapi/assistant_proposals.go`、`assistant_native_approval.go`、`assistant_approval.go`
- 附件与引用：`internal/httpapi/assistant_workbench.go`、`assistant_attachment_sweep.go`
- 模型与 CLI：`internal/httpapi/assistant_models.go`、`assistant_engines.go`、`assistant_engine_*.go`、`assistant_cli_install.go`、`assistant_effort.go`
- 定时任务：`internal/httpapi/assistant_tasks.go`、`assistant_schedule.go`、`assistant_session_cleanup.go`
- 数据模型：`internal/domain/assistant.go`、`assistant_generation.go`、`assistant_preferences.go`、`assistant_diagnostics.go`
