# 页面反馈 API

本册覆盖 Studio 右下角浮动「页面反馈」组件的全部接口：提交、列表、详情与图片下载。反馈**不属于任何项目或 Issue**，也没有任务、运行或通知关联。

事实来源：`internal/httpapi/server.go` 中 `/api/page-feedback*` 路由段 + `internal/httpapi/page_feedback.go`；数据类型见 `internal/domain/page_feedback.go`。通用 HTTP 约定（基础 URL、编码、错误格式、状态码语义）见 [README](README.md#基础约定)。

## 路由总表

| 方法 | 路径 | 说明 |
|---|---|---|
| `POST` | `/api/page-feedback` | 提交反馈（`multipart/form-data`，含图片） |
| `GET` | `/api/page-feedback` | 反馈列表（分页） |
| `GET` | `/api/page-feedback/{id}` | 反馈详情 |
| `GET` | `/api/page-feedback/{id}/images/{imageId}` | 下载/内联查看反馈图片 |

## 通用约定

### 认证

所有接口都要求**已登录的平台用户**（访客不算）。

- 提交（`POST`）**只接受登录会话**（HttpOnly Cookie）：带 `Authorization` 头会被直接拒绝，因为全局中间件已经把 Bearer 用户解析进请求上下文，只认头无法区分来源。
- 列表、详情、图片下载允许 Bearer Token。
- 未登录或访客：`401 {"error":"请先登录"}`；提交时带 Bearer：`401 {"error":"提交反馈需使用登录会话，不支持 API Token"}`。

### 提交者身份

请求体里**没有**提交者字段。服务端从会话取 `userId`、`loginName`、`chineseName`（中文名为空时回落 `loginName`），并在提交时冻结快照。

### 请求体上限

`feedbackMaxBody = 27 MiB`（5 张 × 5 MB + 2 MB 的表单与 JSON 余量），超过 `413 {"error":"提交内容过大，图片总大小请控制在 25MB 以内"}`。表单解析缓冲 `8 MiB`。

## 提交

### `POST /api/page-feedback`

请求为 `multipart/form-data`：

| 部件 | 说明 |
|---|---|
| `payload` | 一个 JSON 字符串（见下） |
| `images` | 0–5 个图片文件，字段名固定为 `images` |

`payload` 结构：

```json
{
  "title": "运行详情页表格错位",
  "description": "1280 宽时右列被裁掉",
  "url": "http://127.0.0.1:8090/runs/run-1",
  "route": "#/runs?tab=logs",
  "view": "runs",
  "frameUrl": "http://127.0.0.1:5173/",
  "context": {
    "scroll": {"x": 0, "y": 320},
    "viewport": {"width": 1280, "height": 720},
    "dpr": 2,
    "userAgent": "Mozilla/5.0 …",
    "language": "zh-CN",
    "theme": "dark",
    "capturedAt": "2026-11-20T10:00:00Z"
  },
  "element": {
    "selector": "main table > tbody > tr:nth-child(2) > td:nth-child(3)",
    "tag": "td",
    "text": "已完成",
    "rect": {"x": 640, "y": 300, "width": 120, "height": 32},
    "pageRect": {"x": 640, "y": 620, "width": 120, "height": 32},
    "point": {"x": 700, "y": 316},
    "inFrame": false
  }
}
```

| 字段 | 规则 |
|---|---|
| `title` | 必填，去空白后 1–120 字 |
| `description` | 可选，≤5000 字 |
| `url` | 必须是不含凭据的 `http(s)` URL，≤2048；否则置空 |
| `route` | 前端 hash 路由，≤512；敏感查询参数会被剔除 |
| `view` | 视图名，≤128 |
| `frameUrl` | 同 `url` 规则 |
| `context.userAgent` | ≤512 |
| `context.language` | ≤32 |
| `context.theme` | ≤16 |
| `context.capturedAt` | ≤40 |
| `element.selector` | 存在且非空时才记录，≤1024 |
| `element.tag` | ≤32 |
| `element.text` | 空白折叠后 ≤200 |
| `element.rect`/`pageRect`/`point` | 原样保存（CSS 像素） |
| `element.inFrame` | 元素是否在 iframe 内 |

### 敏感信息清洗

- `url` 与 `frameUrl` 会去掉用户名密码（`u.User = nil`）。
- 查询参数按名字过滤：短词（`code`、`key`、`sig`、`pwd`、`auth`）只匹配整名或 `_`/`-` 后缀；长词片段（`token`、`ticket`、`session`、`secret`、`password`、`passwd`、`credential`、`signature`、`apikey`）只要出现就丢弃。
- 同样的规则也作用于 hash 路由里的查询串（`#/runs?token=x` → `#/runs`）。

### 图片

| 规则 | 错误 |
|---|---|
| 最多 5 张 | `400 {"error":"最多上传 5 张图片"}` |
| 单张 ≤ 5 MB | `400 {"error":"<文件名> 超过 5MB"}` |
| 不能为空文件 | `400 {"error":"<文件名> 是空文件"}` |
| 内容必须是 PNG / JPEG / GIF / WebP（按文件头嗅探，**不信**客户端声明） | `400 {"error":"<文件名> 不是支持的图片格式（仅支持 PNG / JPEG / GIF / WebP）"}` |
| 读取失败 | `400 {"error":"读取图片失败"}` |

文件名只保留 basename，≤255 字；为空时取 `图片` 作为提示名。每张图额外记录 `sha256` 与 `size`。

### 响应

成功 `201`，body 是保存后的 `PageFeedback`（`images[].url` 已填好）：

```json
{
  "id": "pf-abc123",
  "title": "运行详情页表格错位",
  "description": "1280 宽时右列被裁掉",
  "url": "http://127.0.0.1:8090/runs/run-1",
  "route": "#/runs?tab=logs",
  "view": "runs",
  "frameUrl": "http://127.0.0.1:5173/",
  "context": {...},
  "element": {...},
  "submitter": {"userId": 12, "loginName": "zhangsan", "chineseName": "张三"},
  "images": [
    {"id": "img-1", "position": 0, "fileName": "shot.png", "mimeType": "image/png", "size": 204800, "sha256": "…", "url": "/api/page-feedback/pf-abc123/images/img-1", "createdAt": "2026-11-20T10:00:00Z"}
  ],
  "createdAt": "2026-11-20T10:00:00Z"
}
```

| 状态码 | 错误 |
|---|---|
| `201` | 提交成功 |
| `400` | `{"error":"请求格式不正确"}`（不是合法 multipart）、`{"error":"反馈内容格式不正确"}`（`payload` 不是合法 JSON）、`{"error":"请填写反馈内容"}`（标题为空）、`{"error":"标题不能超过 120 字"}`、`{"error":"反馈内容不能超过 5000 字"}` |
| `401` | 见「认证」 |
| `413` | 请求体超限 |
| `500` | `{"error":"保存反馈失败，请稍后重试"}` |

## 列表

### `GET /api/page-feedback`

| 参数 | 说明 |
|---|---|
| `limit` | 默认 `20`，上限 `100`；非法值按默认处理 |
| `offset` | 默认 `0`，负数按 `0` |

```json
{
  "items": [{...}],
  "total": 42,
  "offset": 0,
  "limit": 20,
  "hasMore": true
}
```

`hasMore` 由 `offset + len(items) < total` 计算。读取失败 `500 {"error":"读取反馈失败"}`。

## 详情

### `GET /api/page-feedback/{id}`

`200` 返回单条 `PageFeedback`。不存在 `404 {"error":"反馈不存在"}`；读取失败 `500 {"error":"读取反馈失败"}`。

## 图片

### `GET /api/page-feedback/{id}/images/{imageId}`

以原始字节返回图片，`Content-Type` 使用提交时嗅探出的 MIME 类型。

响应头：

| 头 | 值 |
|---|---|
| `X-Content-Type-Options` | `nosniff` |
| `Content-Security-Policy` | `default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox` |
| `Content-Disposition` | `inline`，带文件名时 `inline; filename=…` |
| `Cache-Control` | `private, max-age=86400` |

图片不存在、或存储的 MIME 不在白名单：`404 {"error":"图片不存在"}`；读取失败 `500 {"error":"读取图片失败"}`。

## 相关源码

| 文件 | 内容 |
|---|---|
| `internal/httpapi/server.go` | `/api/page-feedback*` 路由段 |
| `internal/httpapi/page_feedback.go` | 全部 handler、长度上限、敏感参数清洗、图片嗅探 |
| `internal/domain/page_feedback.go` | `PageFeedback`、`PageFeedbackContext`、`PageFeedbackElement`、`PageFeedbackImage` |
| `internal/repo/feedback.go` | `FeedbackRepo`（`page_feedbacks` / `page_feedback_images` 独立表） |
