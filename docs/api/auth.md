# 认证、用户与通知 API

本册覆盖**身份与凭据**（登录会话、个人 Token、Git 凭据、CLI 模型凭据）、**平台管理**（管理员名单、成员账号、平台共享 CodeBuddy Key）、**通知 Bot** 与 **Bot 绑定**四组能力。

事实来源：`internal/httpapi/server.go` 的路由表 + 各 handler 源码。通用 HTTP 约定（基础 URL、编码、错误格式、状态码语义）见 [README](README.md#基础约定)。

## 路由总表

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/health` | 健康检查（`/runners/health` 同一 handler） |
| `GET` | `/api/auth/current` | 当前身份：网关透传 → 业务 Cookie → 本地验收用户 → 访客兜底 |
| `POST` | `/api/auth/password` | 用户名密码登录，签发会话 Cookie |
| `GET` | `/api/auth/setup` | 是否处于首次初始化、是否开放自助注册 |
| `POST` | `/api/auth/register` | 自助注册（首个账号自动成为平台管理员） |
| `GET` | `/api/auth/local` | 本地验收登录是否启用 |
| `POST` | `/api/auth/local` | 以本地验收身份登录 |
| `GET` | `/api/auth/gongfeng` | 是否配置了工蜂 OAuth 应用 |
| `GET` | `/api/auth/gongfeng/start` | 302 跳转工蜂授权页 |
| `GET` | `/api/auth/gongfeng/callback` | 工蜂授权回调，落库后跳转完成页 |
| `GET` | `/api/auth/github` | GitHub 连接状态 |
| `PUT` | `/api/auth/github/config` | 配置 GitHub OAuth App 的 Client ID（平台管理员） |
| `POST` | `/api/auth/github/device` | 发起 GitHub Device Flow |
| `POST` | `/api/auth/github/poll` | 轮询 Device Flow 结果 |
| `GET` | `/api/auth/github/repositories` | 列举 GitHub 仓库（分页） |
| `GET`, `POST` | `/api/auth/exchange` | 用一次性 code 兑换员工会话 |
| `POST` | `/api/auth/logout` | 退出登录，清 Cookie |
| `GET` | `/api/auth/photo` | 当前用户头像 |
| `GET` | `/api/auth/photo/:spec/:username` | 指定规格与用户名的头像 |
| `GET`, `POST` | `/api/auth/tokens` | 列出 / 创建个人 API Token |
| `DELETE` | `/api/auth/tokens/:id` | 撤销个人 API Token |
| `GET` | `/api/users` | 用户列表（凭据已脱敏） |
| `PUT` | `/api/users/:id/credentials` | 更新当前登录用户的 CLI 凭据（其它方法 `405`） |
| `GET`, `PUT` | `/api/platform/admins` | 平台管理员名单 |
| `GET`, `POST` | `/api/platform/accounts` | 成员账号列表 / 创建成员账号 |
| `PUT` | `/api/platform/accounts/:id/password` | 重置成员账号密码 |
| `GET`, `PUT`, `DELETE` | `/api/platform/codebuddy-key` | 平台共享 CodeBuddy Key |
| `GET`, `POST` | `/api/users/:id/git-token/verify` | 校验已存储的 Git Token |
| `GET`, `PUT` | `/api/users/:id/git-ssh-keys` | Git SSH 密钥列表 / 新增或替换 |
| `DELETE` | `/api/users/:id/git-ssh-keys/:keyID` | 删除 Git SSH 密钥 |
| `GET`, `PUT` | `/api/users/:id/git-http-credentials` | Git HTTP 访问令牌列表 / 新增或替换 |
| `DELETE` | `/api/users/:id/git-http-credentials/:credID` | 删除 Git HTTP 访问令牌 |
| `POST` | `/api/users/:id/git-http-credentials/:credID/verify` | 校验 Git HTTP 访问令牌 |
| `POST` | `/api/users/:id/cli-models/probe` | 用表单中的未保存凭据探测可用模型 |
| `GET`, `POST` | `/api/notification-bots` | 通知 Bot 列表 / 新建 |
| `PUT`, `DELETE` | `/api/notification-bots/:id` | 更新 / 删除通知 Bot |
| `GET` | `/api/notification-bots/:id/sessions` | 拉取可接收消息的会话（支持 `q` 过滤） |
| `POST` | `/api/notification-bots/:id/test` | 发送测试通知 |
| `POST` | `/api/notification-preview` | 渲染通知模板预览（不发消息） |
| `GET` | `/api/notification-deliveries` | 通知发送记录 |
| `POST` | `/api/notification-deliveries/:deliveryId/retry` | 重试发送 |
| `GET` | `/api/notification-bots/:id/interactions` | Bot 连接态、会话与交互记录 |
| `POST` | `/api/bot-bindings/claim` | 认领绑定码（同源页面） |
| `POST` | `/api/bot-bindings/status` | 查询绑定码状态 |
| `GET` | `/api/bot-bindings` | 当前用户的 Bot 绑定列表 |
| `DELETE` | `/api/bot-bindings/:id` | 解除一条 Bot 绑定 |

## 通用约定

### 部署开关

| 变量 / 参数 | 作用 |
|---|---|
| `AGENTFLOW_AUTH_REQUIRED=true` | 打开登录与鉴权；受保护接口未登录返回 `401` |
| `-basic-user` / `-basic-pass` | 兼容旧部署的外围 Basic Auth（`WWW-Authenticate: Basic realm="AgentFlow"`） |
| `AGENTFLOW_PREVIEW_LOCAL_LOGIN=1` 等本地验收变量 | 预览环境自动以本地验收用户登录（见 `/api/auth/local`） |
| 工蜂 OAuth 环境变量 | 未配置时 `/api/auth/gongfeng` 返回 `{"enabled":false}`，`/start` 直接渲染错误页 |

### 两种凭据

| 凭据 | 载体 | 适用范围 |
|---|---|---|
| 登录会话 | HttpOnly Cookie（`agentflow_user`，签名载荷，超时后自动清理） | Studio、绑定/认领、Token 管理、页面反馈提交 |
| 个人 Token | `Authorization: Bearer afp_<token>` | REST 与 MCP；**不能**创建/撤销 Token、**不能**做 Bot 绑定 |

`401` 响应统一携带 `WWW-Authenticate: Bearer realm="AgentFlow"`（Runner 面为 `Bearer realm="AgentFlow Runner"`，知识库代理为 `Bearer realm="AgentFlow Knowledge"`）。

### 同源与限流

- 登录、注册、Bot 绑定等交互式写操作要求同源 `Origin`，异源返回 `403`（`invalid request origin` / `请从平台绑定页面操作`）。
- 密码类接口带一分钟级失败限流，超限返回 `429`（`Too many attempts. Try again in a minute.`）。
- 请求体上限：登录/注册/平台设置 4 KiB，用户凭据与平台 Key 16 KiB–2 MiB（以各节为准）。

## 登录与会话

### `GET /api/auth/current`

用途：解析当前身份，并在可解析时续签 Cookie。解析顺序：网关透传 Header（`Staffname`/`Staffid`、`x-staff-id`）→ 业务 Cookie → 预览本地验收用户 → 访客兜底。

响应 `200`：

```json
{
  "user": {"id": 1, "loginName": "alice", "chineseName": "Alice", "avatarUrl": "..."},
  "authRequired": true,
  "appDomain": "",
  "loginUrl": "https://id.example.com/login?return=..."
}
```

- 已登录时不含 `loginUrl`；`loginUrl` 仅在访客兜底分支返回。
- `user.isGuest=true` 表示访客，受保护接口将返回 `401`。

### `POST /api/auth/password`

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `login` | string | 是 | 登录名 |
| `password` | string | 是 | 密码 |

成功 `200` `{"user":{...}}` 并写入会话 Cookie。错误：`403 invalid request origin`、`429`、`400 invalid login request`、`401 Invalid username or password`。

### `GET /api/auth/setup`

响应 `200` `{"needsSetup":true,"signupEnabled":true}`。`needsSetup=true` 表示尚无任何账号。

### `POST /api/auth/register`

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `login` | string | 是 | 2–64 位，以字母或数字开头，仅字母、数字、`_`、`.`、`-` |
| `password` | string | 是 | 长度受 `repo.MinPasswordLength`–`MaxPasswordLength` 约束 |

成功 `200` `{"user":{...},"admin":true}`（`admin=true` 表示这是首个账号，自动成为平台管理员）。
错误：`403`（异源 / 自助注册已关闭）、`400`（用户名或密码不合规）、`409`（用户名已占用）、`429`。

### `GET` / `POST /api/auth/local`

本地验收登录。`GET` 返回 `{"enabled":bool}`；`POST` 在未启用或异源时 `403`，用户不存在 `404`，成功 `200` `{"user":{...}}`。

### 工蜂 OAuth

| 端点 | 行为 |
|---|---|
| `GET /api/auth/gongfeng` | `200 {"enabled":bool}` |
| `GET /api/auth/gongfeng/start?return=quick-access` | 302 跳转工蜂授权；未配置 `503`，未登录 `401`，签名失败 `500` |
| `GET /api/auth/gongfeng/callback?code=&state=` | 校验 state（含用户、过期时间、nonce）→ 兑换令牌 → 读取工蜂账号 → 与平台登录名比对 → 落库 → 302 跳 `gongfeng-oauth-done.html` |

回调错误页状态：`400`（授权失效/无 code）、`403`（工蜂账号与当前登录人不一致）、`502`（换取令牌或读取账号失败）、`500`（保存失败）。完成页会通过 `BroadcastChannel` 通知打开者并自我关闭，因此必须与打开者同源。

### GitHub Device Flow

| 端点 | 请求 | 响应 |
|---|---|---|
| `GET /api/auth/github` | — | `200` 连接状态（含已连接账号） |
| `PUT /api/auth/github/config` | `{"clientId":"Iv1.xxx"}` | `200`；环境变量托管时 `409`；格式错误 `400` |
| `POST /api/auth/github/device` | — | `200 {"flowId","userCode","verificationUri","expiresIn","interval"}`；未配置 `503`；配置变更 `409`；上游失败 `502`；频繁 `429` |
| `POST /api/auth/github/poll` | `{"flowId":"..."}` | 待授权 `200 {"status":"pending","interval":N}`；成功 `200 {"status":"connected","login":"...","user":{...}}` |
| `GET /api/auth/github/repositories?page=1` | — | `200 {"repositories":[{full_name,html_url,default_branch,private}],"hasMore":bool,"page":1}` |

`poll` 的失败语义：`flowId` 失效 `400`，应用配置变更 `409`，上游错误 `502`，拒绝/过期 `400`，不支持过期令牌 `400`。

### `GET`, `POST /api/auth/exchange`

`code` 可来自查询串，`POST` 时也可来自 `{"code":"..."}`。成功 `200 {"user":{...},"authRequired":bool,"appDomain":"..."}` 并签发 Cookie；缺少 code `400 code is required`；兑换失败回落为访客身份而非报错。

### `POST /api/auth/logout`

清 Cookie，`200 {"user":{...guest...}}`。

### 头像

| 端点 | 说明 |
|---|---|
| `GET /api/auth/photo` | 当前用户头像 |
| `GET /api/auth/photo/:spec/:username` | 指定规格（如 `100`）与用户名；`400` 用户名非法，`404` 无头像，`502` 上游失败 |

## 个人 Token

Token 明文形如 `afp_<随机串>`，服务端只存 SHA-256 哈希；明文仅在创建响应中出现一次。

### `GET /api/auth/tokens`

仅接受登录 Cookie（Bearer 会被拒绝，`401 请先登录后管理个人 Token`）。响应 `200` 为 token 元数据数组（名称、创建时间、最近使用时间、过期时间、是否已撤销）。

### `POST /api/auth/tokens`

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `name` | string | 是 | 1–128 字符 |
| `expiresInDays` | int | 否 | 默认 90，范围 1–365 |

成功 `201`：

```json
{"token":"afp_xxxxxxxx","metadata":{"id":"...","name":"ci","createdAt":"2026-09-02T12:00:00Z","expiresAt":"2026-12-01T12:00:00Z"}}
```

错误：`400`（名称为空 / 超过 128 字符 / 有效期越界）、`500`（生成或保存失败）。

### `DELETE /api/auth/tokens/:id`

仅接受登录 Cookie。成功 `200 {"ok":true}`；`400` ID 为空；`404` 不存在或已撤销。

## 用户与平台管理

### `GET /api/users`

返回脱敏后的用户数组（`domain.PublicUsers`），不含密钥明文。

### `PUT /api/users/:id/credentials`

只能修改**当前登录用户**，否则 `403 只能配置当前登录用户的凭据`。请求体（`DisallowUnknownFields`，上限 2 MiB）：

```json
{
  "codeBuddyApiKey": "...", "codeBuddyApiKeyClear": false,
  "codeBuddyInternetEnvironment": "internal",
  "codeBuddyModels": [{"id":"...","name":"..."}],
  "codexApiKey": "...", "codexApiKeyClear": false,
  "codexBaseUrl": "https://gateway.example.com/v1",
  "codexModels": [],
  "claudeCodeApiKey": "...", "claudeCodeApiKeyClear": false,
  "claudeCodeBaseUrl": "",
  "claudeCodeModels": [],
  "agentCliCredentials": {
    "gemini": {"apiKey":"...","apiKeyClear":false,"baseUrl":"","protocol":"","models":[]}
  }
}
```

语义：

- `*Clear=true` 清空该凭据；否则空字符串表示保持原值。
- `codeBuddyInternetEnvironment` 仅接受 `""`（国际站）、`internal`（国内站）、`ioa`。
- 所有 Base URL 必须为空或纯 HTTP(S) 服务地址：不能带账号密码、查询串、片段，长度 ≤ 2048。
- `agentCliCredentials` 按 CLI kind 合并，未出现的 kind 保持原值。

成功 `200` 返回脱敏后的用户对象。错误：`400`（JSON 非法、环境非法、Base URL 非法）、`403`、`404`（用户不存在时由 repo 错误映射）。

其它方法（`GET`/`POST`/`DELETE` 等）返回 `405`。

### 平台管理员名单

`GET /api/platform/admins` → `200` 管理员记录数组；非管理员 `403 只有平台管理员可以管理该名单`。

`PUT /api/platform/admins`：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `loginName` | string | 是 | 登录名 |
| `role` | string | 否 | 空 / `none` / `revoke` 表示撤销；否则为 `domain.PlatformRoleAdmin`（`admin`） |

成功 `200` 返回最新名单。

### 成员账号

| 端点 | 说明 |
|---|---|
| `GET /api/platform/accounts` | `200 {"accounts":[...],"signupEnabled":bool}`；非管理员 `403` |
| `POST /api/platform/accounts` | 建账号。`{"loginName","password","admin"}`；用户名 2–64 位、以字母或数字开头、仅字母数字 `_ . -`；密码 `Min–MaxPasswordLength`；成功 `201` 返回账号；重名 `409 该用户名已被使用`；参数非法 `400` |
| `PUT /api/platform/accounts/:id/password` | 重置密码。`{"password":"..."}`；成功 `200` 返回账号；`400` 参数非法或该账号不是密码账号；`404 账号不存在` |

平台设置写操作额外校验同源 `Origin`（`403 invalid request origin`）。

### 平台共享 CodeBuddy Key

| 端点 | 说明 |
|---|---|
| `GET /api/platform/codebuddy-key` | 管理员返回 `{"...status","catalog":[...]}`；非管理员 `403 只有平台管理员可以查看共享 Key` |
| `PUT /api/platform/codebuddy-key` | `{"apiKey","internetEnvironment","models":[]}`；Key 必填且格式校验；环境仅 `""`/`internal`/`ioa`；成功 `200` 返回最新状态 |
| `DELETE /api/platform/codebuddy-key` | 清空共享 Key |

## Git 凭据

所有 Git 凭据端点都只操作**当前登录用户**（`403 只能管理当前登录用户的 Git ...`），`id` 非法时 `400 valid user id is required`。

### `GET`, `POST /api/users/:id/git-token/verify`

请求体可选 `{"token":"..."}`；不传则校验已存储的 Token。始终以 `200` 返回结构化结果：

```json
{"valid":true,"login":"alice","scopes":["repo"],"missing":[],"error":""}
```

未配置、存储不可用、上游失败都体现在 `error` 字段。

### Git SSH 密钥

| 端点 | 请求 | 说明 |
|---|---|---|
| `GET /api/users/:id/git-ssh-keys` | — | `200` 密钥数组（`id`/`host`/`name`，不含私钥） |
| `PUT /api/users/:id/git-ssh-keys` | `{"id":"","host":"github.com","name":"work","privateKey":"-----BEGIN..."}` | `id` 为空新增；名称 1–80 字符；新增必须带私钥；同主机重复 `409`；主机不存在 `404` |
| `DELETE /api/users/:id/git-ssh-keys/:keyID` | — | 成功 `200` |

### Git HTTP 访问令牌

| 端点 | 请求 | 说明 |
|---|---|---|
| `GET /api/users/:id/git-http-credentials` | — | `200` 令牌数组（`id`/`host`/`name`/`platform`/`username`） |
| `PUT /api/users/:id/git-http-credentials` | `{"id":"","host":"git.example.com","name":"ci","platform":"gitlab","username":"bot","token":"..."}` | `id` 为空新增；重复 `409`；主机不存在 `404` |
| `DELETE /api/users/:id/git-http-credentials/:credID` | — | 成功 `200` |
| `POST /api/users/:id/git-http-credentials/:credID/verify` | — | 不存在 `404`；否则 `200` 结构化校验结果 |

### `POST /api/users/:id/cli-models/probe`

「获取可用模型」：用表单里**尚未保存**的凭据探测，不落库。

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `engine` | string | 是 | `codebuddy` 或 `assistantCLIEngines()` 之一，否则 `400 不支持的 CLI：<engine>` |
| `apiKey` | string | 否 | 表单值，优先于已存储的 Key |
| `baseUrl` | string \| null | 否 | `null` 沿用已存储值，`""` 表示官方端点；非法时 `200 {"error":"Base URL 必须为 HTTP(S) 服务地址..."}` |
| `protocol` | string \| null | 否 | `null` 沿用已存储协议 |
| `environment` | string \| null | 否 | CodeBuddy 网络环境 |

响应 `200`：`{"models":[{"id":"...","name":"..."}],"source":"gateway|official|runner|catalog","error":""}`。

## 通知 Bot

通知 Bot 归属于项目（`projectId` 可空表示平台级），负责把运行/节点/AI 结果推送到企业微信。读写都走 `access`（项目可见性）与 `managed`（Bot 管理权）校验。

### `GET`, `POST /api/notification-bots`

`GET` 查询串 `projectId` 可选，返回 Bot 数组（Secret 仅以 `secretConfigured` 布尔体现）。
`POST` 请求体：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `projectId` | string | 否 | 归属项目 |
| `name` | string | 是 | ≤ 80 字符 |
| `botId` | string | 是 | ≤ 191 字节 |
| `secret` | string | 新建必填 | ≤ 512 字节 |
| `enabled` | bool | 否 | 启用状态 |
| `model` | string \| null | 否 | 报告模型；空串回落 `domain.DefaultNotificationReportModel`；非法 `400 请选择有效的 CodeBuddy 模型` |
| `interactionEnabled` | bool \| null | 否 | 是否允许对话交互 |
| `targetId` | string \| null | 否 | 接收会话 ID；空串表示清空 |

成功 `200` 返回落库后的 Bot。规则与错误：

- `400 新建机器人需要 Secret`、`400 请填写有效的名称、Bot ID 和 Secret`。
- 修改 `botId` 必须同时提交新 `secret`（`400 修改 Bot ID 时必须同时填写新 Secret`），并重置 `target`/`health`。
- `interactionEnabled=true` 需要登录用户作为执行身份（`400 请登录后创建支持对话的 Bot...`）；同一 `botId` 已在其它配置启用对话时 `409 这只企业微信 Bot 已在另一个配置中启用对话，请复用原配置`。
- 设置 `targetId` 前必须先保存凭据（`400 请先保存凭据，再刷新并选择接收会话`），且目标必须在实时会话列表中存在（`409 目标会话已不可用，请刷新列表`）；成功后 `health=ready`。
- 上游错误统一经 `providerError`：`502 {"error":"...","code":<providerCode>}`。

### `PUT`, `DELETE /api/notification-bots/:id`

`PUT` 语义同 `POST`（`old != nil` 分支）。`DELETE` 成功 `200`。找不到 Bot 时 `404`。

### `GET /api/notification-bots/:id/sessions`

查询串 `q` 为不区分大小写的名称过滤。响应 `200`：

```json
{"sessions":[{"id":"...","name":"..."}],"total":12,"checkedAt":"2026-09-02T12:00:00Z"}
```

上游错误 `502`。

### `POST /api/notification-bots/:id/test`

必须先保存接收会话，否则 `400 请先选择并保存接收会话`。会写一条 `eventType=test` 的发送记录再实际发送。

成功 `200 {"success":true,"targetName":"..."}`。失败时按 provider code 落库状态并返回 `502`：`850003`/`853004` → `awaiting_authorization`，`404` → `target_unavailable`。

### `POST /api/notification-preview`

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `projectId` | string | 是 | 用于取项目名与权限校验 |
| `binding` | object | 是 | `domain.NotificationBinding`（`scope` 为 `run` 时使用运行模板） |
| `sourceType` | string | 否 | `schedule_job` / `assistant_task` 会切换状态文案 |

响应 `200`：`{"content":"...","contentSource":"binding|...","note":"示例预览，不发送消息；AI 内容在实际执行时生成"}`。渲染失败 `400`。

### `GET /api/notification-deliveries`

查询串 `projectId` 可选，返回发送记录数组（`status`、`attempts`、`error`、`targetName` 等）。

### `POST /api/notification-deliveries/:deliveryId/retry`

`projectId` 查询串参与权限判定；只能由 Bot 管理者重试。Bot 已删除 `404 机器人已删除`，记录不存在 `404 发送记录不存在`，当前状态不可重试 `409 当前记录不可重试`。

### `GET /api/notification-bots/:id/interactions`

响应 `200`：

```json
{"connection":{...},"conversations":[...],"messages":[...]}
```

## Bot 绑定

绑定用于把 IM 侧账号与平台账号关联。**只接受登录 Cookie**：带 Bearer 一律 `401 请使用平台网页登录确认身份`；未登录 `401 请先登录平台`；账号不存在 `401 平台账号不存在`。响应带 `Cache-Control: no-store`。

| 端点 | 请求 | 响应 |
|---|---|---|
| `POST /api/bot-bindings/claim` | `{"token":"<64 位>"}` | 待确认时：`200 {"status":"claimed","loginName":"alice","command":"/bind 123456"}`；已确认时回落状态查询 |
| `POST /api/bot-bindings/status` | `{"token":"<64 位>"}` | `200 {"status":"pending|claimed|confirmed|expired","loginName":"alice"}` |
| `GET /api/bot-bindings` | — | `200` 当前用户的绑定列表 |
| `DELETE /api/bot-bindings/:id` | — | 解除绑定 |

`token` 长度不是 64 时 `400 绑定链接无效`；`claim` 还要求同源 `Origin`，否则 `403 请从平台绑定页面操作`。

## 待确认

- `GET /api/auth/photo` 无用户名参数时的具体规格默认值未在本文展开（实现按调用方传入的 `spec` 解析）。
- `GET /api/users` 的完整字段集合以 `domain.PublicUser` 为准，本文只保证「凭据已脱敏」。
- 平台共享 CodeBuddy Key 的 `models` 上限与去重规则在 `repo` 层实现，本文未逐一列举。

## 相关源码

- 路由装配：`internal/httpapi/server.go:227-344`
- 登录与会话：`internal/httpapi/auth.go:212`、`internal/httpapi/auth_password.go:81`、`internal/httpapi/auth_register.go:34`
- 工蜂授权：`internal/httpapi/gongfeng_oauth.go:37`
- GitHub 授权：`internal/httpapi/github_auth.go:61`
- 个人 Token：`internal/httpapi/auth_tokens.go:40`、`internal/httpapi/auth_tokens.go:203`
- 用户与平台：`internal/httpapi/users.go:20`、`internal/httpapi/platform_settings.go:39`、`internal/httpapi/cli_models_probe.go:37`
- Git 凭据：`internal/httpapi/git_ssh_keys.go:17`、`internal/httpapi/git_http_credentials.go:37`、`internal/httpapi/git_token_verify.go:41`
- 通知与绑定：`internal/httpapi/notifications.go:79`、`internal/httpapi/bot_identities.go:36`、`internal/httpapi/bot_interaction_records.go:10`
