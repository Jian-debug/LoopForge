# 执行机器（Runner）与任务 API

本册覆盖**执行机器注册与心跳**、**任务领取与执行生命周期**、**租约与取消**、**控制通道（WebSocket）**、**机器维护与账号模型探测**，以及**安装脚本与二进制分发**。

事实来源：`internal/httpapi/server.go` 的 `/api/runners/*`、`/runners/*`、`/deploy/*` 路由组，`internal/httpapi/runners.go`、`runner_ws.go`、`runner_maintenance.go`、`runner_models.go`、`runner_binary.go`，以及 `internal/domain/runner.go`。通用 HTTP 约定（基础 URL、编码、错误格式、状态码语义）见 [README](README.md#基础约定)。

## 路由总表

### 管理面（需要用户身份）

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/runners` | 执行机器列表（`?mine=1` 只看自己绑定的） |
| `POST` | `/api/runners/register` | 注册执行机器并换取 session token |
| `POST` | `/api/runners/deregister` | 注销执行机器 |
| `POST` | `/api/runners/disconnect` | 断开连接（保留注册记录） |
| `POST` | `/api/runners/bind-codes` | 生成一次性绑定码（接入命令） |
| `POST` | `/api/runners/heartbeat` | 心跳，刷新 `lastSeenAt` 与在线状态 |
| `GET`, `PUT` | `/api/runners/default` | 默认执行机器（个人默认 + 云端池状态） |
| `DELETE` | `/api/runners/:id` | 移除自己绑定的执行机器 |
| `PUT` | `/api/runners/:id/run-limit` | 设置并发上限 |
| `GET`, `POST` | `/api/runners/:id/maintenance` | 读取 / 触发执行机器上 CLI 的维护操作 |
| `POST` | `/api/runners/:id/models/probe` | 从执行机器探测账号可用模型 |
| `PUT`, `POST` | `/api/runners/runtimes` | 更新 / 重建某个 provider 的运行时状态 |
| `POST` | `/api/runners/runtimes/test` | 在指定执行机器上做一次 CLI 连通性测试 |
| `GET`, `POST` | `/api/runners/tasks` | 任务列表 / 直接创建任务（平台管理员） |
| `POST` | `/api/runners/tasks/claim` | 领取任务（长轮询） |
| `GET` | `/api/runners/tasks/:id` | 任务详情 |
| `POST` | `/api/runners/tasks/:id/cancel` | 请求取消（写 `desiredState`） |
| `POST` | `/api/runners/tasks/:id/start` | 标记任务开始执行 |
| `POST` | `/api/runners/tasks/:id/lease/renew` | 续租 |
| `GET`, `POST` | `/api/runners/tasks/:id/events` | 读取 / 追加任务事件（stdout 等） |
| `POST` | `/api/runners/tasks/:id/complete` | 上报完成、产物与仓库变更 |
| `GET` | `/api/runners/tasks/:id/control` | 读取控制状态（是否要求取消） |

### 机器面（`/runners` 前缀，豁免用户鉴权）

机器面路由使用 **Runner session token** 鉴权（不是用户 Cookie/Bearer），供 `agentflow-runner` 进程调用；同一条命令也挂在 `/api/runners/*` 下以便统一反代。

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/runners/install.sh` | 安装脚本（同 `/deploy/bind-cli.sh`） |
| `GET` | `/runners/agentflow-runner` | 下载 runner 二进制（同 `/deploy/agentflow-runner`） |
| `GET` | `/runners/health` | 机器面健康检查 |
| `GET` | `/runners/connect` | WebSocket 控制通道 |
| `POST` | `/runners/register` | 注册 |
| `POST` | `/runners/deregister` | 注销 |
| `POST` | `/runners/disconnect` | 断开 |
| `POST` | `/runners/heartbeat` | 心跳 |
| `POST` | `/runners/tasks/claim` | 领取任务 |
| `POST` | `/runners/tasks/:id/start` | 开始 |
| `POST` | `/runners/tasks/:id/lease/renew` | 续租 |
| `POST` | `/runners/tasks/:id/events` | 上报事件 |
| `POST` | `/runners/tasks/:id/complete` | 完成 |
| `GET` | `/runners/tasks/:id/control` | 控制状态 |
| `PUT` | `/runners/previews/:previewId/content` | 上传预览内容（runner 侧） |
| `POST` | `/runners/previews/:previewId/complete` | 预览上传完成（runner 侧） |
| `GET` | `/deploy/bind-cli.sh` | 安装脚本（部署别名） |
| `GET` | `/deploy/agentflow-runner` | runner 二进制（部署别名） |
| `GET` | `/deploy/agentflow-gate-mcp` | gate MCP 二进制（部署别名） |

## 认证

### 两种令牌

| 令牌 | 前缀 / 来源 | 用途 |
|---|---|---|
| Runner session token | `afr_`，注册时签发，`30` 天有效 | 机器面全部 `/runners/*` 调用 |
| 用户 Token / 登录 Cookie | `afp_`，或 `agentflow_user` Cookie | 管理面 `/api/runners/*` |

机器面校验：`Authorization: Bearer afr_...` → 服务端取 **SHA-256 哈希**查 `RunnerSessionByHash`，校验未过期。失败统一：

```
HTTP/1.1 401 Unauthorized
WWW-Authenticate: Bearer realm="AgentFlow Runner"

{"error":"invalid runner session"}
```

### 注册时可用的三种凭据

`POST /api/runners/register` 按顺序尝试：

1. 请求头 `X-Bootstrap-Token: <bind code>`，或 `Authorization: Bearer <bind code>` —— 一次性绑定码（前缀 `bind-`，10 分钟有效）；
2. `Authorization: Bearer <bootstrap token>` —— 服务端 `AGENTFLOW_RUNNER_BOOTSTRAP_TOKEN` 配置的共享口令；
3. `Authorization: Bearer afp_...` —— 任意用户的个人 Token，注册后机器绑定到该用户。

未提供任何凭据且服务端未配置共享口令时：

```json
{"error":"runner registration is disabled: set AGENTFLOW_RUNNER_BOOTSTRAP_TOKEN on the server"}
```

绑定码失效（已被使用 / 过期 / 不存在）时返回 `401`：

```json
{"error":"绑定码无效、已使用或已过期：请在「个人 → 执行器」页面刷新后重新复制命令"}
```

其它凭据错误返回 `{"error":"invalid bind token"}`。

### 生成绑定码

`POST /api/runners/bind-codes`

- 未登录：`401` `{"error":"请先登录后生成接入命令"}`
- 内部错误：`500` `{"error":"生成绑定码失败"}`
- 成功：`200`

```json
{"code":"bind-ab12cd34","expiresAt":"2026-11-23T03:30:00Z"}
```

## 注册与心跳

### 注册

`POST /api/runners/register`

```json
{
  "runnerId": "r-1234",
  "name": "mac-mini-ci",
  "os": "darwin",
  "arch": "arm64",
  "version": "0.11.0",
  "labels": ["ci", "macos"],
  "maxConcurrency": 4,
  "runtimes": [
    {"provider": "codebuddy", "binaryPath": "/usr/local/bin/codebuddy", "status": "online", "authMode": "personal"}
  ]
}
```

- `maxConcurrency` 会被夹到 `1–32`；缺省按 1 处理。
- `runtimes[].status` 取 `online | offline | disabled`；`authMode` 取 `local | personal`。
- 运行时归一化（`normalizeRunnerRuntimes`）：`disabled` 原样保留；Agent CLI 类执行器若不支持 runner 登录，强制 `personal`；其余沿用上一次的 `local | personal`；`codebuddy` 默认 `personal`，其它 provider 默认 `local`。

成功 `200`：

```json
{
  "runnerId": "r-1234",
  "sessionToken": "afr_xxx",
  "expiresAt": "2026-12-23T03:00:00Z",
  "heartbeatInterval": "30s",
  "leaseTTL": "2m0s"
}
```

签发失败：`500` `{"error":"生成 session token 失败"}`。

### 心跳

`POST /api/runners/heartbeat`（机器面）、`GET|POST /api/runners/heartbeat`（管理面）

刷新 `lastSeenAt` 与在线状态。超过 `runnerOfflineThreshold = 90s` 未心跳即视为离线；后台 `runnerSweepInterval = 15s` 扫描一次。

### 断开与注销

`POST /api/runners/disconnect`、`POST /api/runners/deregister`

幂等：机器不存在时同样返回 `200` `{"ok":true}`。

### 移除

`DELETE /api/runners/:id`

| 状态码 | 错误 |
|---|---|
| `200` | `{"ok":true}`（不存在也返回，幂等） |
| `403` | `{"error":"只能移除自己绑定的执行机器"}` |
| `409` | `{"error":"机器在线，请先在该机器上执行卸载命令，或停止后再移除"}` |

## 默认执行机器与并发上限

### 读取默认机器

`GET /api/runners/default`

- 未登录：`401` `{"error":"请先登录后管理执行机器"}`
- 成功 `200`：

```json
{
  "runnerId": "r-1234",
  "runner": {"id":"r-1234","name":"mac-mini-ci","status":"online","runnerVersion":"0.11.0"},
  "online": true,
  "cloudPool": {"configured": true, "online": 3},
  "minRunnerVersion": "0.8.0"
}
```

`minRunnerVersion` 即可被选为默认执行机器的最低版本（`RunnerVersionDefaultSelection = 0.8.0`）。

### 设置默认机器

`PUT /api/runners/default`，body `{"runnerId":"r-1234"}`（空字符串表示切回云端执行）。

| 状态码 | 错误 / 结果 |
|---|---|
| `200` | `{"runnerId":"r-1234","message":"已设为默认执行机器，你的任务和沙箱将在这台机器上执行"}` |
| `200` | `{"runnerId":"","message":"已切回云端执行"}` |
| `403` | `{"error":"只能选择自己绑定的执行机器"}` |
| `404` | `{"error":"执行机器不存在"}` |
| `409` | `DefaultSelectionBlocker` 的说明文案，例如「执行机器版本 0.7.1 过低，需升级至 0.8.0 及以上才能设为默认」 |

### 并发上限

`PUT /api/runners/:id/run-limit`，body `{"runLimit":8}`。

| 状态码 | 错误 |
|---|---|
| `400` | `{"error":"runLimit 需为 0-<MaxRunnerRunLimit> 的整数，0 表示不限制"}` |
| `403` | `{"error":"只能设置自己绑定的执行机器"}` |
| `404` | `{"error":"执行机器不存在"}` |

### 运行时状态

`PUT|POST /api/runners/runtimes`，body `{"runnerId":"r-1234","provider":"codebuddy","status":"online","authMode":"personal"}`。

| 状态码 | 错误 |
|---|---|
| `400` | `{"error":"runnerId 和 provider 不能为空"}`、`{"error":"status 和 authMode 至少提供一个"}` |
| `401` | 未登录 |
| `403` | `{"error":"只能管理自己绑定的执行机器"}` |
| `404` | `{"error":"执行机器不存在"}` |

## 任务生命周期

### 任务模型

`RunnerTask` 关键字段：

| 字段 | 说明 |
|---|---|
| `id` | 任务 ID，直接创建时形如 `rt-xxxxx` |
| `runnerId` | 指定执行机器；空串表示任意兼容机器都可以领 |
| `provider` | 执行器 provider，例如 `codebuddy` |
| `prompt` | 提示词；列表接口会截断到 512 字符 |
| `workspace` | 工作目录（相对 runner 工作区根，或绝对路径） |
| `args` | 附加 CLI 参数，位于 prompt 之前 |
| `status` | `queued \| leased \| running \| success \| failed \| canceled` |
| `desiredState` | 期望状态，目前只有 `cancel` |
| `leaseOwner` / `leaseUntil` | 租约持有者与到期时间 |
| `attempt` / `maxAttempts` | 重试次数（创建时夹到 `1–5`） |
| `exitCode` / `result` / `error` | 执行结果 |
| `runId` / `nodeId` | 关联的 run 与工作流节点 |
| `invocation` | 执行上下文（仓库、凭据、MCP、产物契约等） |
| `sandbox` | 沙箱规格（profile、dockerfile、environment） |

状态常量：`RunnerStatusOnline = "online"`、`RunnerStatusOffline = "offline"`；`RunnerTaskDesiredCancel = "cancel"`。

### 列表与直接创建

- `GET /api/runners/tasks` —— 平台管理员接口。启用鉴权且调用者不是平台管理员时返回 `403` `{"error":"只有平台管理员可以直接管理执行机器任务"}`。列表中的 `prompt` 截断为 512 字符。
- `POST /api/runners/tasks` —— body `{provider,prompt,workspace,args,runnerId}`。

| 状态码 | 错误 |
|---|---|
| `201` | 返回创建的任务，并唤醒等待中的 `claim` |
| `400` | `{"error":"provider 不能为空"}`、`{"error":"prompt 不能为空"}` |

### 领取（长轮询）

`POST /api/runners/tasks/claim`

```json
{"availableRuntimes":["codebuddy"],"capacity":4,"preflight":false,"noWait":false}
```

- `availableRuntimes` 为空 → `400` `{"error":"availableRuntimes 不能为空"}`。
- `capacity <= 0` 视为 1；仍为 0 时直接 `204`。
- `preflight: true` 只探测是否有可领任务，返回 `{"taskAvailable":true}`，不占租约。
- 有任务：`200` `{"task":{...}}`；无任务：`204 No Content`。
- 若任务的 `invocation` 带 `GitSSHUserID` / `GitHTTPUserID`，响应会注入对应密钥并把该 ID 置 0，同时设置 `Cache-Control: no-store`。

任务可见性（`runnerMaySeeTask`）：`leaseOwner` 匹配，或任务未指定 `runnerId` / `runnerId` 与调用者一致。

### 开始

`POST /api/runners/tasks/:id/start`

租约已失效时返回 `409` `{"error":"task lease lost"}`。

### 续租与控制状态

- `POST /api/runners/tasks/:id/lease/renew` → `200` `{"leaseUntil":"...","desiredState":"cancel"}`；`desiredState` 为空表示继续执行。
- `GET /api/runners/tasks/:id/control` → `200` `{"desiredState":"","status":"running","leaseOwner":"r-1234"}`；`404` 任务不存在；`409 task lease lost`。

### 取消

`POST /api/runners/tasks/:id/cancel` 只写 `desiredState = "cancel"`，真正的终止由 runner 在下次续租或控制查询时读取并执行。WebSocket 通道也会即时下发控制消息（见下节）。

### 事件

`POST /api/runners/tasks/:id/events`

```json
{"events":[{"type":"stdout","data":"building…","ts":"2026-11-23T03:00:00Z"}]}
```

- 单批最多 500 条：`400` `{"error":"单批事件数量不能超过 500"}`。
- `type` 缺省为 `stdout`，`ts` 缺省为当前时间。
- 成功：`200` `{"accepted":1}`。

`GET /api/runners/tasks/:id/events` 读取已记录事件（字段 `seq/type/data/ts`，`type ∈ stdout|stderr|system|observation`）。

### 完成

`POST /api/runners/tasks/:id/complete`

```json
{
  "status": "success",
  "exitCode": 0,
  "result": "done",
  "outputs": {
    "files": {"dist/app.js": "..."},
    "tooLarge": ["dist/app.js.map"],
    "patches": {"repo-1": "diff --git …"},
    "recovered": ["src/index.ts"],
    "facts": {"frontend": true}
  },
  "repositories": [{"repositoryId":"repo-1","workBranch":"feature/x","head":"abc123"}]
}
```

- `status` 缺省 `success`（取值 `success | failed | canceled`）。
- 租约丢失：`409` `{"error":"task lease lost"}`。
- 成功：`200` `{"ok":true}`，并触发 `NotifyRunnerTaskChanged` 与 `OnRunnerTaskCompleted`（推进 run / 工作流节点）。

上限与校验（`400`）：

| 错误文案 | 触发条件 |
|---|---|
| `单次最多上报 64 个产物文件` | `outputs.files` 超过 64 项 |
| `产物 %s 超过 1MB 上传限制` | 单个产物内容超过 1 MB |
| `单次最多上报 64 个仓库的变更清单` | `outputs.patches` 超过 64 项 |
| `产物路径 %q 不合法` | 路径越界或非法 |
| `仓库目录 %q 不合法` | 仓库目录越界 |
| `仓库 %s 的变更清单超过 1MB` | 单个 patch 超过 1 MB |
| `单次最多上报 64 条收回记录` | `outputs.recovered` 超过 64 项 |

## 控制通道（WebSocket）

`GET /runners/connect` —— 先用 runner session 鉴权，再升级协议。读上限 20 MiB，读超时由 ping/pong 续期（`runnerWSReadTimeout` 大于两个 ping 周期，避免半开连接长期占位）。

### 消息格式

```json
{
  "type": "hello | agent_tool.request | agent_tool.response | agent_tool.cancel | workspace.response",
  "toolRequest": {"token":"...","body":{...},"supportsCancel":true},
  "toolResponse": {"body":{...},"error":"..."},
  "requestId": "1",
  "taskId": "rt-xxx",
  "desiredState": "cancel",
  "activeTaskIds": ["rt-xxx"],
  "workspaceRequest": {...},
  "workspaceResponse": {...}
}
```

### 各类型语义

| `type` | 方向 | 行为 |
|---|---|---|
| `hello` | runner → 服务端 | 按 `activeTaskIds` 对齐：租约归属本机且 `desiredState = cancel` 的任务会被重新下发控制消息（消除「持久化取消」与「重连」之间的竞态） |
| `agent_tool.request` | runner → 服务端 | 按 `toolRequest.token` 查会话；`executionRunnerId` 必须是本机，否则回 `error: "invalid conversation gateway"`；body 解析失败回 `error: "invalid tool request"` |
| `agent_tool.response` | 服务端 → runner | 返回 RPC 结果 |
| `agent_tool.cancel` | 服务端 → runner | 按 `requestId` 取消进行中的工具调用 |
| `workspace.response` | runner → 服务端 | 解析工作区 RPC 的等待者 |

### 重连与进程切换

| 常量 | 值 | 含义 |
|---|---|---|
| `runnerReconnectGrace` | `15s` | 临时断线（进程交接、网络抖动）的容忍窗口，短等待把断线转成延迟而不是失败 |
| `runnerStartupGrace` | `30s` | 新进程启动期等待 runner 重连的窗口 |
| `runnerHandoverDrain` | `10s` | 监听器交接后，旧进程为「已在 socket 上执行」的请求保留连接的时长 |

工作区 RPC 语义：尚未发出 socket 的请求可以在重连后重投或经后继进程中继；**已经交给 socket 的请求绝不重放**，因此写文件与命令不会执行两次。

## 维护与账号模型

### 机器维护

`GET|POST /api/runners/:id/maintenance`

- `GET` → `200`，返回当前维护状态（`Cache-Control: no-store`）。
- `POST` → `202`，异步下发；`GET` 轮询结果。
- 超时 `20s`。

| 状态码 | 错误 |
|---|---|
| `400` | 参数非法（`POST` 直接透传） |
| `401` | `{"error":"请先登录后管理执行机器"}` |
| `403` | `{"error":"只能更新自己绑定的执行机器"}` |
| `404` | `{"error":"执行机器不存在"}` |
| `409` | `{"error":"网页更新需要 Runner 0.10.2 或以上版本，请先在执行机器上升级"}` |
| `409` | `{"error":"请在执行机器上使用该 CLI 原来的安装方式更新"}` |
| `502` | 机器返回了非法状态 |
| `503` | `{"error":"执行机器暂未连接，请稍后重试"}` / `{"error":"暂时无法连接 Runner，请稍后重试"}` |

### 探测账号模型

`POST /api/runners/:id/models/probe`

从指定执行机器上读取某个 CLI 已登录账号的可用模型（响应 `Cache-Control: private, no-store`）。

| 状态码 | 错误 |
|---|---|
| `200` | `{"models":[...],"source":"saved"}`；账号无模型时 `{"error":"账号没有返回可用模型，可以手动添加模型"}` |
| `401` | `{"error":"请先登录后获取模型"}` |
| `403` | `{"error":"只能从自己绑定的执行机器获取账号模型"}` |
| `404` | `{"error":"执行机器不存在"}` |
| `409` | `{"error":"请先为该 CLI 启用账号登录"}`、`{"error":"获取账号模型需要 Runner 0.10.2 或以上版本"}` |
| `502` | 机器返回的错误、`{"error":"执行机器返回了无效的模型列表"}` |
| `503` | `{"error":"执行机器或所选 CLI 当前不可用"}`、`{"error":"无法连接执行机器，请稍后重试"}` |

`source` 取 `saved`（使用已保存凭据）或 `runner`（执行机器上读到的登录态）。

### CLI 连通性测试

`POST /api/runners/runtimes/test`

```json
{"runnerId": "r-1234", "provider": "codebuddy"}
```

在指定执行机器上跑一次真实 CLI 调用（超时 `30s`），用于确认凭据、CLI 安装与模型服务都通。

| 状态码 | 错误 |
|---|---|
| `200` | `{"ok":true}` |
| `400` | `{"error":"不支持的 CLI"}`、`assistantEngineMissingKey(provider)` 的文案（本机未配置该 CLI 凭据且未使用执行机器登录态） |
| `401` | `{"error":"请先登录后测试执行机器"}` |
| `403` | `{"error":"只能测试自己绑定的执行机器"}` |
| `404` | `{"error":"执行机器不存在"}` |
| `409` | `{"error":"执行机器离线，请启动 Runner 后重试"}`、`{"error":"执行机器需升级至 0.10.2 才能测试 CLI"}`、`{"error":"该 CLI 未安装或已停用"}` |
| `504` | `{"error":"CLI 测试超时，请检查执行机器和模型服务的连接"}` |
| 其它 | `{"error":"执行机器未安装该 CLI"}` / `{"error":"CLI 测试失败，请检查执行机器上的 CLI、认证和模型服务配置"}` |

## 安装脚本与二进制分发

### 安装脚本

`GET /runners/install.sh`、`GET /deploy/bind-cli.sh`

返回 `deployassets.BindCLIScript()` 的内容：

```
Content-Type: text/x-shellscript; charset=utf-8
Cache-Control: no-store
```

未内嵌脚本时 `404`。

### 下载 runner 二进制

`GET /runners/agentflow-runner`、`GET /deploy/agentflow-runner`、`GET /deploy/agentflow-gate-mcp`

查询参数 `?os=&arch=`：

- `os ∈ {darwin, linux}`，缺省 `darwin`；否则 `400` `{"error":"unsupported os \"windows\" (darwin, linux)"}`
- `arch ∈ {amd64, arm64}`，缺省 `amd64`；否则 `400` `{"error":"unsupported arch \"386\" (amd64, arm64)"}`

| 状态码 | 错误 |
|---|---|
| `404` | `{"error":"runner binary darwin/amd64 is not deployed"}` —— 该平台未放入预编译产物 |
| `404` | `{"error":"此平台未配置 runner 二进制分发：请设置 AGENTFLOW_RUNNER_BINARY（预编译产物）或 AGENTFLOW_SOURCE_ROOT（源码目录）后重启服务，或在执行机上使用 bind-cli.sh --from <二进制> 安装"}` |
| `500` | `{"error":"构建 runner 二进制失败：<原因>：<编译输出末 400 字节>"}` |

源码构建产物按源码 sha256 前 16 位缓存，避免每次下载都重编。

## 配置项

| 变量 | 默认 | 说明 |
|---|---|---|
| `AGENTFLOW_RUNNER_BOOTSTRAP_TOKEN` | 空 | 共享注册口令；为空且无绑定码/个人 Token 时拒绝注册 |
| `AGENTFLOW_RUNNER_BINARY` | 空 | 预编译二进制路径模板，支持 `{os}` / `{arch}` 占位 |
| `AGENTFLOW_SOURCE_ROOT` | 空 | 源码根目录，用于按需构建二进制 |
| `AGENTFLOW_RUNNER_LONG_POLL_TIMEOUT` | `30s` | `claim` 长轮询上限，最大 `5m` |
| `AGENTFLOW_RUNNER_DB_POLL_INTERVAL` | `1s` | 长轮询期间的数据库轮询间隔，最大 `30s` |

服务端固定常量：`runnerOfflineThreshold = 90s`、`runnerTaskLeaseTTL = 120s`、`runnerSweepInterval = 15s`、`runnerSessionTTL = 30 天`、绑定码有效 `10 分钟`。

## Runner 版本门槛

机器上报的 `version` 决定它能执行哪些能力；低于门槛的操作会被拒绝：

| 常量 | 版本 | 启用能力 |
|---|---|---|
| `RunnerVersionWorkBranchSync` | `0.2.0` | 同步工作分支 |
| `RunnerVersionReportedOutputs` | `0.3.0` | 上报产物文件 |
| `RunnerVersionIntegrate` | `0.4.0` | 集成分支 |
| `RunnerVersionAlignBaseline` | `0.5.0` | 对齐基线 |
| `RunnerVersionWorkspacePreparation` | `0.6.0` | 准备恢复的工作区 |
| `RunnerVersionExistingWorkBranch` | `0.7.0` | 拒绝创建已存在的工作分支 |
| `RunnerVersionWorkspaceOwnerPreparation` | `0.7.1` | 子运行准备父运行的工作区 |
| `RunnerVersionConversationWorkspace` | `0.8.0` | 对话工作区（也是可被设为默认机器的最低版本） |
| `RunnerVersionSharedPush` | `0.9.0` | 共享分支推送 |
| `RunnerVersionCreateNewWorkBranch` | `0.9.1` | 拒绝「应新建却已存在」的工作分支 |
| `RunnerVersionGitSSH` | `0.9.3` | Git SSH 凭据注入 |
| `RunnerVersionConversationCLI` | `0.10.1` | 对话式 CLI 调用 |
| `RunnerVersionCLISettings` | `0.10.2` | 网页端 CLI 登录、CLI 测试、模型发现 |
| `RunnerVersionGitHTTP` | `0.11.0` | Git HTTP 凭据 |

## 相关源码

| 文件 | 内容 |
|---|---|
| `internal/httpapi/runners.go` | 管理面与任务面全部 handler、常量表 |
| `internal/httpapi/runner_ws.go` | WebSocket 控制通道、工作区 RPC 中继 |
| `internal/httpapi/runner_maintenance.go` | 机器维护 |
| `internal/httpapi/runner_models.go` | 账号模型探测 |
| `internal/httpapi/runner_binary.go` | 二进制分发与构建缓存 |
| `internal/domain/runner.go` | `Runner` / `RunnerTask` / `RunnerRuntime` 模型与版本门槛 |
| `internal/repo/runners.go` | 存储层（注册表、任务、事件） |


### 工作区对话的生成图片

本分支的 Runner 0.13.3 支持通过已有的认证控制连接回传当前工作区 `generated-images/` 中新生成的 PNG、JPEG、GIF 和 WebP。每轮最多 4 张，每张最多 8 MiB。控制面将图片保存到原会话所属用户和项目，两台机器可以使用独立磁盘。旧 Runner 如需回传，需在控制面通过 `AGENTFLOW_RUNNER_WORKSPACE_ROOT` 提供对应执行机工作区的只读挂载。
