# 上报数据源 API（Insights）

本册覆盖「运营上报」入口：项目维护者为**外部执行平台**（例如别人的 SOP 引擎）签发数据源凭据，外部平台用该凭据把执行汇总推进 LoopForge，用于运营分析。

事实来源：`internal/httpapi/server.go` 的 `/api/insights/v1/*` 路由段 + `internal/httpapi/insights.go`；数据类型见 `internal/domain/insights.go`。通用 HTTP 约定（基础 URL、编码、错误格式、状态码语义）见 [README](README.md#基础约定)。

> 这组接口**不在** `application.PublicOperations()` 里，因此不会出现在 `/api/openapi.yaml`，也不通过 MCP 暴露。

## 路由总表

| 方法 | 路径 | 说明 |
|---|---|---|
| `POST` | `/api/insights/v1/ingest` | 外部平台推送执行汇总（数据源 Token 认证） |
| `GET` | `/api/insights/v1/sources` | 列出项目的上报数据源 |
| `POST` | `/api/insights/v1/sources` | 新建数据源（返回一次性明文 Token） |
| `DELETE` | `/api/insights/v1/sources/{id}` | 撤销数据源 |

## 权限模型

管理操作（列/建/撤销）通过 `manageProject` 判定：

| 角色 | 是否允许 |
|---|---|
| 平台管理员 | 是 |
| 项目负责人（`project.ownerId`） | 是 |
| 项目成员且 `role="maintainer"` | 是 |
| 其它项目成员（含 `viewer`、`editor`） | 否 |

| 状态码 | 错误 |
|---|---|
| `401` | `{"error":"请先登录"}` |
| `403` | `{"error":"只有项目负责人、维护者或平台管理员可以管理上报数据源"}` |
| `404` | `{"error":"项目不存在"}` |

## 请求体解析

管理接口与 ingest 共用 `decodeInsightJSON`：

| 规则 | 错误 |
|---|---|
| 请求体 ≤ 1 MiB | `413 {"error":"请求不能超过 1 MiB"}` |
| 必须是**单个** JSON 对象（`DisallowUnknownFields`） | `400 {"error":"无效的上报 JSON: <解析错误>"}`；尾部还有内容时 `400 {"error":"无效的上报 JSON: 仅允许一个 JSON 对象"}` |

## 管理数据源

### `GET /api/insights/v1/sources?projectId={projectId}`

`200` 直接返回 `InsightSource[]`（未包装）：

```json
[
  {
    "id": "src-a1b2c3",
    "projectId": "proj-a",
    "name": "外部 SOP 引擎",
    "userMappings": {"zhangsan": 12, "lisi": 34},
    "tokenPrefix": "afi_ab12cd34",
    "createdAt": "2026-11-20T10:00:00Z",
    "expiresAt": "2027-02-18T10:00:00Z"
  }
]
```

- 明文 Token 只在创建时返回一次；列表只有 `tokenPrefix`。
- 已撤销的数据源带 `revokedAt`。

### `POST /api/insights/v1/sources`

```json
{
  "projectId": "proj-a",
  "name": "外部 SOP 引擎",
  "userMappings": {"zhangsan": 12, "lisi": 34},
  "expiresInDays": 90
}
```

| 字段 | 规则 |
|---|---|
| `projectId` | 必填，且必须通过 `manageProject` |
| `name` | 去空白后 1–256 字节 |
| `userMappings` | 外部用户 ID → 平台用户 ID，最多 500 项 |
| `expiresInDays` | 缺省 `90`；范围 1–365 |

`userMappings` 的每一项都要满足：`externalId` 去空白后非空且 ≤128 字节；目标用户存在；目标用户属于该项目（负责人或成员）。

| 状态码 | 错误 |
|---|---|
| `201` | `{"source": {...}, "token": "afi_…"}`，并带 `Cache-Control: no-store` |
| `400` | `{"error":"名称须为 1–256 字节，用户映射最多 500 项"}`、`{"error":"外部用户须映射到本项目的现有成员或负责人"}`、`{"error":"有效期须为 1–365 天"}` |
| `401` / `403` / `404` | 见「权限模型」 |

Token 形如 `afi_` + 随机串（由平台 API Token 生成器产生，`afp_` 前缀替换为 `afi_`）；服务端只保存 `sha256(token)` 的十六进制。

### `DELETE /api/insights/v1/sources/{id}`

撤销数据源（写 `revokedAt`），`200 {"ok": true}`。数据源不存在 `404 {"error":"数据源不存在"}`；无权限同上。

## 推送执行汇总

### `POST /api/insights/v1/ingest`

认证：`Authorization: Bearer afi_…`（数据源凭据）。凭据必须**未过期且未撤销**。

请求体 `InsightExecution`：

```json
{
  "id": "ext-exec-1",
  "type": "workflow_execution",
  "externalExecutionId": "ext-exec-1",
  "workflow": {"id": "wf-1", "name": "发布流程"},
  "externalUserId": "zhangsan",
  "url": "https://sop.example.com/executions/ext-exec-1",
  "startedAt": "2026-11-20T09:00:00Z",
  "finishedAt": "2026-11-20T09:12:30Z",
  "executionDurationMs": 720000,
  "status": "succeeded",
  "usage": [
    {
      "provider": "codebuddy",
      "model": "default",
      "inputTokens": 12000,
      "outputTokens": 3400,
      "cacheReadTokens": 8000,
      "cacheWriteTokens": 500,
      "reasoningTokens": 900,
      "costUsd": 0.42,
      "costStatus": "reported"
    }
  ]
}
```

字段校验：

| 字段 | 规则 |
|---|---|
| `type` | 必须为 `workflow_execution` |
| `id`、`externalExecutionId`、`workflow.id`、`workflow.name` | 必填，各自 ≤256 字节 |
| `externalUserId` | 可选，≤128 字节；非空时必须命中该数据源的 `userMappings` |
| `status` | 只接受终态 `succeeded` / `failed` / `cancelled` |
| `startedAt` / `finishedAt` | 开始年份 ≥2000；结束不早于开始、不晚于当前时间 +5 分钟；均截断到毫秒 |
| `executionDurationMs` | 可选，0–315360000000（约 10 年） |
| `url` | 可选，必须是无凭据的 `http(s)` URL，≤2048 |
| `usage` | 1–64 项；同一 `provider`+`model` 只能出现一次 |
| `usage[].provider` / `model` | 非空，各 ≤128 字节 |
| `usage[].inputTokens` 等五个计数 | 0–10^12 |
| 缓存与推理 | `cacheReadTokens + cacheWriteTokens ≤ inputTokens`；`reasoningTokens ≤ outputTokens` |
| `costStatus` | `reported` / `estimated` / `unknown` |
| `costUsd` | `unknown` 时必须为 `null`；`reported`/`estimated` 时必须是 0–10⁹ 的有限数 |

| 状态码 | 错误 |
|---|---|
| `201` | `{"id":"ext-exec-1","sourceId":"src-…","status":"accepted"}` |
| `200` | `{"id":"ext-exec-1","sourceId":"src-…","status":"duplicate"}`（幂等命中） |
| `400` | 见下表 |
| `401` | `{"error":"需要数据源 Bearer Token"}`、`{"error":"数据源凭据无效、已过期或撤销"}`、`{"error":"数据源凭据已失效"}` |
| `403` | `{"error":"数据源项目不存在"}` |
| `409` | `{"error":"<repo.ErrInsightConflict 的文案>"}`（同一执行 ID 内容冲突） |

`400` 的具体文案：

| 场景 | 文案 |
|---|---|
| `type` 不为 `workflow_execution` | `type 必须为 workflow_execution` |
| 必填 ID/名称缺失或超长 | `记录 ID、执行 ID、工作流 ID 与名称必填且不超过 256 字节` |
| `externalUserId` 超长 | `externalUserId 不能超过 128 字节` |
| 非终态 | `只接受 succeeded、failed、cancelled 终态执行汇总` |
| 时间非法 | `开始/结束时间无效，结束时间不能早于开始或晚于当前时间 5 分钟` |
| 时长越界 | `executionDurationMs 超出范围` |
| URL 非法 | `url 必须为无凭据的 HTTP(S) 地址` |
| usage 数量非法 | `usage 须包含 1–64 项模型用量` |
| usage 缺 provider/model | `每项 usage 须提供 provider 和 model（不超过 128 字节）` |
| 重复 provider/model | `同一 provider/model 请合并为一项` |
| Token 计数越界 | `Token 数须在 0–10^12 之间` |
| 子集关系不满足 | `缓存 Token 必须包含在输入中，推理 Token 必须包含在输出中` |
| `unknown` 却给了成本 | `未知成本必须为 null` |
| 已知成本越界 | `已知成本须为 0–10^9 USD` |
| `costStatus` 非法 | `costStatus 必须为 reported、estimated 或 unknown` |
| 未配置映射 | `externalUserId 未配置用户映射；无责任人时请省略` |

## 相关源码

| 文件 | 内容 |
|---|---|
| `internal/httpapi/server.go` | `/api/insights/v1/*` 路由段（常量 `insightIngestPath`） |
| `internal/httpapi/insights.go` | `insightsHandlers`、`manageProject`、`decodeInsightJSON`、`validateInsightExecution`、`validateInsightUsageAmounts` |
| `internal/domain/insights.go` | `InsightSource`、`InsightExecution`、`InsightWorkflow`、`InsightUsage` |
| `internal/repo/insights.go` | `InsightsRepo`：`CreateInsightSource`、`InsightSources`、`ActiveInsightSource`、`RevokeInsightSource`、`IngestInsightExecution` |
| `internal/repo/analytics.go` | 运营分析读侧（`/api/analytics`） |
