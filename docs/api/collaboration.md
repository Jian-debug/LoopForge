# 协作域 API（项目 / 业务域 / 仓库 / 需求 / 房间 / 空间 / 任务）

本册覆盖「协作」这条线：项目与业务域归属、代码仓库、需求（Issue）及其评论/运行/澄清、命令行澄清（chat-clarify）、房间（Room）、空间（Space）及其产物与泳道、跨实例任务记录（Task）。

事实来源：`internal/httpapi/server.go:348-517` 的路由表 + `projects.go`、`business_domains.go`、`catalog.go`、`issues.go`、`issue_routes.go`、`rooms.go`、`room_runs.go`、`spaces.go`、`space_artifacts.go`、`space_lanes.go`、`tasks.go` 等 handler 源码。通用 HTTP 约定（基础 URL、编码、错误格式、状态码语义）见 [README](README.md#基础约定)。

## 路由总表

| 方法 | 路径 | 处理器 |
|---|---|---|
| `GET` | `/api/projects` | `projects.projects` |
| `POST` / `PUT` | `/api/projects` | `projects.projects` |
| `GET` | `/api/projects/{id}` | `projects.project` |
| `DELETE` | `/api/projects/{id}` | `projects.deleteProject` |
| `POST` | `/api/projects/{id}/restore` | `projects.restoreProject` |
| `PUT` | `/api/projects/{id}/business-domain` | `projects.businessDomainAssignment` |
| `GET` | `/api/projects/{id}/business-domain/history` | `projects.businessDomainAssignment` |
| `GET` / `PUT` | `/api/business-domains` | `businessDomains.domains` |
| `GET` | `/api/business-domain-report` | `businessDomains.report` |
| `GET` / `POST` / `PUT` / `DELETE` | `/api/repositories` | `catalog.repositories` |
| `GET` | `/api/repositories/{id}` | `catalog.repository` |
| `GET` / `POST` / `PUT` | `/api/issues` | `issues.issues` |
| `POST` | `/api/issues/import-tapd` | `issues.importTAPD` |
| `GET` / `DELETE` | `/api/issues/{id}` | `issues.issueDetail` / `issues.deleteIssue` |
| `POST` | `/api/issues/{id}/comments` | `issues.addIssueComment` |
| `GET` | `/api/issues/{id}/runs` | `issues.issueRuns` |
| `POST` | `/api/issues/{id}/clarification` | `issues.submitIssueClarification` |
| `GET` / `POST` | `/api/issues/{id}/chat-clarify` | `issues.chatClarifyIssue` |
| `POST` | `/api/issues/{id}/chat-clarify/cancel` | `issues.cancelChatClarifyIssue` |
| `POST` | `/api/issues/{id}/reopen` | `issues.reopenIssue` |
| `POST` | `/api/issues/{id}/close` | `issues.closeIssue` |
| `POST` | `/api/issues/{id}/resync-tapd` | `issues.resyncTAPDIssue` |
| `GET` | `/api/issues/{id}/requirement` | `issues.issueRequirement` |
| `GET` / `PUT` | `/api/issues/{id}/sops` | `issues.issueSOPs` |
| `POST` | `/api/issues/{id}/dispatch` | `issues.dispatchIssueRoute` |
| `POST` / `GET` | `/api/chat-clarify` | `stream.chatClarify` / `stream.attachChatClarify` |
| `POST` | `/api/chat-clarify/cancel` | `stream.chatClarifyCancel` |
| `GET` / `POST` | `/api/rooms` | `rooms.rooms` |
| `GET` / `PATCH` | `/api/rooms/{id}` | `rooms.room` |
| `GET` / `POST` | `/api/rooms/{id}/messages` | `rooms.messages` |
| `POST` | `/api/rooms/{id}/issues` | `rooms.createIssue` |
| `POST` | `/api/rooms/{id}/decisions` | `rooms.decide` |
| `GET` / `POST` | `/api/spaces` | `spaces.spaces` |
| `GET` / `PATCH` | `/api/spaces/{id}` | `spaces.space` |
| `POST` | `/api/spaces/{id}/requirement` | `spaces.requirement` |
| `GET` / `POST` | `/api/spaces/{id}/messages` | `spaces.messages` |
| `GET` / `POST` / `DELETE` | `/api/spaces/{id}/members` | `spaces.members` |
| `GET` / `POST` | `/api/spaces/{id}/threads` | `spaces.threads` |
| `GET` / `POST` | `/api/spaces/{id}/artifacts` | `spaceArtifacts.artifacts` |
| `GET` / `PUT` / `DELETE` | `/api/spaces/{id}/artifacts/{artifactId}` | `spaceArtifacts.artifact` |
| `GET` | `/api/spaces/{id}/artifacts/{artifactId}/raw` | `spaceArtifacts.artifactRaw` |
| `GET` | `/api/spaces/{id}/artifacts/{artifactId}/revisions` | `spaceArtifacts.artifactRevisions` |
| `GET` | `/api/spaces/{id}/artifacts/{artifactId}/revisions/{version}` | `spaceArtifacts.artifactRevisions` |
| `GET` | `/api/spaces/{id}/catalog` | `spaceLanes.catalog` |
| `GET` | `/api/spaces/{id}/attachments/{attachmentId}` | `spaces.attachment` |
| `GET` | `/api/spaces/{id}/lanes` | `spaceLanes.laneList` |
| `GET` | `/api/spaces/{id}/lanes/{runId}` | `spaceLanes.lane` |
| `POST` | `/api/spaces/{id}/sops` | `spaceLanes.startSOPs` |
| `POST` | `/api/spaces/{id}/decisions` | `rooms.decide` |
| `POST` | `/api/spaces/{id}/flows` | `spaceLanes.saveFlow` |
| `GET` | `/api/spaces/{id}/usage` | `spaceLanes.usage` |
| `GET` | `/api/tasks` | `tasks.tasks` |
| `GET` | `/api/tasks/{id}` | `tasks.task` |

`/api/issues/{id}` 及其全部子路径在 `server.go` 里用 `Any` 注册，再由 `issues.issue` 按 `c.FullPath()` 分派（`issue_routes.go:444-478`）。因此：**路径存在但方法不在白名单时返回 404 `text/plain`**（不是 405）；需求不存在时返回 `404 {"error":"issue not found"}`。

## 通用约定

| 项 | 说明 |
|---|---|
| 认证 | 全部接口要求登录（HttpOnly Cookie 或 `Authorization: Bearer afp_<token>`）。未登录由 `userAccessAuth` 直接 `401`。 |
| 写权限 | 非 GET 请求先过 `requireProjectWriter`（`project_write_access.go:19`）；无权限 `403 {"error":"只有项目成员、项目 Owner 或平台管理员可以修改该项目的内容"}`。 |
| 列表形态 | 除 `GET /api/issues` 外都没有分页参数，直接返回完整数组。 |
| 时间 | RFC 3339（UTC）。 |
| 请求体 | 默认上限 2 MiB（`decode`）；`decodeOptional` 允许空 body。 |

## 项目

### `GET /api/projects`

返回 `Project[]`——**服务端不做用户级过滤**，直接回传仓库层的完整列表（`domain.PublicProjects` 只清除凭据字段）。

```json
[
  {
    "id": "platform",
    "key": "PLATFORM",
    "name": "LoopForge 平台",
    "description": "AI 研发平台",
    "color": "#4f6ef7",
    "businessDomainId": "dev-efficiency",
    "defaultRepositoryId": "repo-1",
    "workflowId": "generic-backend-delivery",
    "ownerId": 11,
    "members": [{"userId": 12, "role": "maintainer"}],
    "createdAt": "2026-08-01T00:00:00Z",
    "updatedAt": "2026-09-02T00:00:00Z"
  }
]
```

### `POST` / `PUT` /api/projects

`POST` 与 `PUT` 是同一处理器：`id` 已存在即更新，否则新建。**成功一律 `200`**（新建也是 200，不是 201）。

```json
{
  "id": "loopforge-web",
  "name": "LoopForge Web",
  "key": "LFW",
  "description": "Studio 前端",
  "color": "#4f6ef7",
  "businessDomainId": "dev-efficiency",
  "defaultRepositoryId": "repo-1",
  "workflowId": "generic-frontend-delivery",
  "ownerId": 11,
  "members": [{"userId": 12, "role": "member"}],
  "tapdWorkspaceId": "123456",
  "tapdIterationId": "",
  "tapdClear": false
}
```

| 状态码 | 错误 |
|---|---|
| 400 | `id and name are required` |
| 400 | `请通过业务域归属接口调整项目归属` |
| 400 | `project owner must reference an existing user` |
| 400 | `project members must reference unique existing users` / `project member must reference an existing user` |
| 400 | `default repository must belong to project` |
| 401 | `请先登录` |
| 403 | `只有项目 Owner 或平台管理员可以修改项目设置` |
| 403 | `新项目 Owner 必须为当前用户` |
| 409 | `项目「<名称>」已删除，标识 <id> 仍被占用；请换一个标识，或先恢复该项目` |

补充语义：

- `businessDomainId` **不能**通过本接口改（与库里不同即 400），要走 `PUT /api/projects/{id}/business-domain`。
- 新项目未传 `workflowId` 时绑定 `generic-backend-delivery`；`sopPlaybooks` 非空时 `workflowId` 取默认套餐的首个 binding。
- `key` 为空时取 `strings.ToUpper(id)`。
- `ownerId` 为空时取当前用户。
- TAPD 字段：`tapdClear=true` 清空，否则空值继承旧值；`runEval` 零值继承旧值。
- 响应经 `domain.PublicProject` 剥掉 Git/CodeBuddy 凭据字段。

### `GET` / `DELETE` /api/projects/{id}

`GET`：不存在 `404 {"error":"project not found"}`，成功 200 返回 `PublicProject`。

`DELETE` 是软删除（写入 `archivedAt`/`archivedBy`）：

| 状态码 | 错误 |
|---|---|
| 401 | `请先登录` |
| 403 | `只有项目 Owner 或平台管理员可以删除或恢复项目` |
| 404 | `项目不存在` / `项目不存在或已删除` |
| 409 | `项目「<名称>」还有未结束的运行（N 个）／启用中的定时任务「X」，请先停止后再删除` |

成功 200 返回已归档的 `PublicProject`。

### `POST` /api/projects/{id}/restore

从回收站恢复，权限同 `DELETE`，成功 200 返回 `PublicProject`。

### `PUT` /api/projects/{id}/business-domain

请求体 `{"businessDomainId":"dev-efficiency","expectedDomainId":"","reason":"拆分团队"}`。

| 状态码 | 错误 |
|---|---|
| 400 | `归属调整原因不能超过 500 字` |
| 403 | `项目 Owner 只能设置首次归属；迁移或清除归属需要平台管理员` |
| 404 | `项目或业务域不存在` |
| 409 | 业务域归属并发冲突（仓库层原文） |
| 500 | `业务归属已更新，但读取项目失败，请刷新后重试` |

成功 200 返回 `PublicProject`。

### `GET` /api/projects/{id}/business-domain/history

返回归属变更历史 `BusinessDomainAssignment[]`；非平台管理员且非项目 Owner → `403 {"error":"只有平台管理员和项目 Owner 可以查看归属历史"}`。

### `Project` 模型

| 字段 | 说明 |
|---|---|
| `id` | 稳定标识（小写字母/数字/短横线），创建后不可改 |
| `key` | 展示用短标识，默认 `strings.ToUpper(id)` |
| `name` / `description` / `color` | 名称、描述、主题色 |
| `businessDomainId` | 业务域标识，空串表示未归类 |
| `workflowId` | 默认 SOP；新项目缺省为 `generic-backend-delivery` |
| `sopPlaybooks` / `sopBindings` | 需求套餐（新版）／兼容的单一套餐（旧版） |
| `defaultRepositoryId` | 默认仓库，必须属于本项目 |
| `ownerId` | 项目 Owner 的用户 ID |
| `members` | `[{userId, role}]`，`role` 为 `maintainer`／`member`／`viewer` |
| `runEval` | 运行评测策略 |
| `tapdWorkspaceId` / `tapdIterationId` | TAPD 同步绑定 |
| `archivedAt` / `archivedBy` | 软删除标记 |

## 业务域

### `GET` / `PUT` /api/business-domains

`GET` 返回全平台业务域及当前用户的操作/可见能力：

```json
{
  "items": [
    {
      "domain": {
        "id": "dev-efficiency",
        "name": "研发效能",
        "description": "",
        "active": true,
        "managerIds": [11],
        "viewerIds": [],
        "createdAt": "2026-08-01T00:00:00Z",
        "updatedAt": "2026-08-01T00:00:00Z"
      },
      "canManage": true,
      "canView": true
    }
  ],
  "canAdmin": true,
  "userId": 11
}
```

`POST` / `PUT` 写入（请求体为 `BusinessDomain`，`?createOnly=true` 时已存在即冲突）：

| 状态码 | 错误 |
|---|---|
| 400 | `标识须为 1–64 位字母、数字、下划线或短横线；名称须为 1–100 字，说明不超过 2000 字` |
| 400 | `管理员和查看者必须为不重复的有效用户` |
| 400 | `授权用户不存在` |
| 403 | `只有平台管理员或本业务域管理员可以维护业务域` |
| 403 | `只有平台管理员可以调整业务域状态和管理员` |
| 409 | `业务域标识已存在` |
| 409 | `业务域名称已存在` |

`id` 不能是保留值 `all`、`unclassified`。成功 200 返回 `BusinessDomain`。

### `GET` /api/business-domain-report

| 查询参数 | 说明 |
|---|---|
| `businessDomainId` | 缺省 `all`；可用 `unclassified` 表示未归类 |
| `grain` | `day`（默认）／`week`／`month` |
| `timeZone` | IANA 时区，默认 `UTC`（不接受 `Local`） |
| `from` / `to` | RFC 3339 |

| 状态码 | 错误 |
|---|---|
| 400 | `timeZone 须为有效的 IANA 时区` |
| 400 | `grain 必须为 day、week 或 month` |
| 400 | `时间须使用 RFC3339 格式` |
| 400 | `开始时间不能晚于结束时间` |
| 403 | `未授权查看该业务域汇总` |
| 404 | `业务域不存在` |

成功 200 返回 `BusinessDomainReport`（`attribution`／`summary`／`delivery`／`trend`／`projects`／`businessDomains`／`deliveryMetrics`／`deliveryTrend`／`timeZone`／`grain`／`from`／`to`／`generatedAt`）。结果按「可见项目集合 + 域归属」缓存 10 秒。

## 仓库

### `GET` / `POST` / `PUT` / `DELETE` /api/repositories

`GET` 返回 `PublicRepository[]`；`DELETE` 用查询串 `?id=<仓库标识>`，成功 `200 {"status":"deleted"}`，并把引用它的项目的 `defaultRepositoryId` 清空。

`POST`/`PUT` 请求体是 `Repository` 加 `repoUrl`、`url` 两个别名（`repoUrl` 与 `url` 同时给出时必须指向同一仓库）：

```json
{
  "id": "repo-1",
  "projectId": "platform",
  "name": "LoopForge",
  "provider": "github",
  "gongfengProjectId": "acme/loopforge",
  "cloneUrl": "git@github.com:acme/loopforge.git",
  "webUrl": "https://github.com/acme/loopforge",
  "defaultBranch": "main",
  "integrateBranch": "",
  "pipelineProjectId": 0,
  "pipelineDefId": 0,
  "pipelineUrlPattern": "",
  "localPath": ""
}
```

| 状态码 | 错误 |
|---|---|
| 400 | `id is required`（`DELETE` 缺 `id`） |
| 400 | `请提供 projectId 和 GitHub 仓库地址 repoUrl，名称和仓库标识会自动识别` |
| 400 | `provider must be github or gongfeng` |
| 400 | `仓库 URL 无法识别，请提供 GitHub 链接或 Git SSH 克隆地址` |
| 400 | `仓库链接无法识别：请提供有效的 GitHub 仓库地址` |
| 400 | `repoUrl 与 url 指向不同仓库` |
| 400 | `仓库地址与 cloneUrl 不一致` |
| 400 | `仓库网页地址必须是无凭据的 HTTP(S) 地址` / `仓库网页地址必须是不含凭据的 HTTP(S) 地址` |
| 400 | `webUrl 不能包含账号、密码或 Token，请去掉 @ 前的部分` |
| 400 | `cloneUrl 不能包含账号、密码或 Token，请去掉 @ 前的部分，并在个人配置中填写 Git Token` |
| 400 | `cloneUrl 无效：…` |
| 400 | `project not found`（项目不存在） |
| 401 | `请先登录` |
| 403 | `只有项目 Owner 或平台管理员可以管理项目仓库` |

补充语义：

- `id` 为空时服务端生成 `repo-<纳秒>`。
- `localPath` 只有平台管理员能写；非管理员写入时被清空并继承旧值。
- `defaultBranch` 缺省：SSH/GitHub 形态为 `main`，工蜂形态为 `master`。
- 成功 200 返回 `PublicRepository`。

### `GET` /api/repositories/{id}

不存在 `404 {"error":"repository not found"}`，成功 200 返回 `PublicRepository`。

### `Repository` 模型

| 字段 | 说明 |
|---|---|
| `id` / `projectId` | 仓库标识与所属项目 |
| `provider` | `github`、`gongfeng`、`ssh`、`https`（`ssh`/`https` 走纯 Git 传输，没有托管平台适配） |
| `name` | 展示名 |
| `gongfengProjectId` | 工蜂/GitHub 的项目路径 |
| `webUrl` / `cloneUrl` | 网页地址与克隆地址，响应中已剥离凭据 |
| `defaultBranch` | 默认分支 |
| `localPath` | 仅平台管理员可见/可写 |
| `pipelineProjectId` / `pipelineDefId` / `pipelineUrlPattern` | 流水线绑定 |
| `integrateBranch` | 集成分支（`domain.NormalizeIntegrateBranch` 规范化） |
| `createdAt` / `updatedAt` | 时间戳 |

凭据不进仓库记录：认证走 [个人 Git 凭据](auth.md#git-凭据)。

## 需求（Issue）

需求是「一次要交付的事」，可挂多次运行、多个澄清会话、多条评论。

### `GET` /api/issues

| 查询参数 | 说明 |
|---|---|
| `projectId` | 精确匹配项目 |
| `status` | 支持逗号分隔多值（大小写不敏感） |
| `source` | 支持逗号分隔多值（`local`／`gongfeng`／`tapd`） |
| `assignee` | 用户 ID 或 `AssigneeID`；特值 `unassigned` 表示未指派 |
| `q` | 标题、ID、编号、TAPD ID、外部 ID 的子串；标题额外做去标点模糊匹配 |
| `limit` | 传了才分页；`<1` 回落到 50，`>200` 截到 200 |
| `offset` | 非负整数，仅配合 `limit` 生效 |

不带 `limit` 时返回 `issueDeletionView[]`；带 `limit` 时返回分页对象：

```json
{"items": [], "total": 0, "offset": 0, "limit": 50, "hasMore": false}
```

排序：`updatedAt` 倒序 → `number` 倒序 → `id` 倒序。

| 状态码 | 错误 |
|---|---|
| 400 | `limit 必须是整数` |
| 400 | `offset 必须是非负整数` |

### `POST` / `PUT` /api/issues

`POST` 与 `PUT` 同一处理器：`id` 命中即更新（未传字段从旧值继承），否则新建。**成功 200** 返回 `issueDeletionView`。

```json
{
  "id": "",
  "projectId": "platform",
  "title": "整理下完整的接口文档",
  "description": "…",
  "status": "todo",
  "priority": "medium",
  "kind": "requirement",
  "assigneeType": "member",
  "assigneeId": "",
  "assigneeUserId": 11,
  "workflowId": "generic-backend-delivery",
  "playbookId": "",
  "sopBindings": [],
  "repositoryId": "repo-1",
  "repositoryIds": ["repo-1"],
  "baseBranch": "",
  "repositoryBranches": {"repo-1": "feature/docs"},
  "tapdId": "",
  "syncTarget": "local"
}
```

| 状态码 | 错误 |
|---|---|
| 400 | `projectId and title are required` |
| 400 | `project not found` |
| 400 | `assignee must reference an existing user` |
| 400 | `澄清开始时间不能晚于当前时间` |
| 400 | `repository must belong to issue project` |
| 400 | `syncTarget 只能是 local、gongfeng 或 tapd` |
| 400 | `手动 TAPD ID 仅用于平台需求；同步单请使用原始外部 ID` |
| 400 | `TAPD ID 只能包含数字` |
| 400 | `SOP %s 不存在` / `SOP %s 不属于当前项目` / `步骤责任人必须是有效用户` |
| 400 | `同步到工蜂 Issue 需要先绑定代码仓库` |
| 403 | `只有项目成员、项目 Owner 或平台管理员可以修改该项目的内容` |

补充语义：

- 缺省值：`status` → `backlog`，`priority` → `medium`，`kind` → `requirement`，`source` → `local`，`assigneeUserId` → 当前用户。
- `id` 为空时服务端生成 `issue-<纳秒>`。
- `repositoryIds` 为空时回落到项目的 `defaultRepositoryId`；`repositoryId` 恒等于首个 `repositoryIds`。
- `repositoryBranches` 非 nil 时逐仓库选分支；`baseBranch` 只对单仓库（或该仓库本身）生效。
- `syncTarget=gongfeng|tapd` 且需求尚未绑定跟踪单时，会**同步创建**外部跟踪单；`local` 清空 `externalRef`。
- 每次写入追加一条 `operations` 审计（`create`／`update`），仓库层保留最近 200 条。

### `GET` / `DELETE` /api/issues/{id}

`GET` 返回 `{"issue": issueDeletionView, "comments": IssueComment[]}`。

`DELETE`：

| 状态码 | 错误 |
|---|---|
| 204 | 删除成功（无响应体） |
| 404 | `issue not found` |
| 409 | 存在运行记录且未带 `?force=true`：`{"error":"<原因>","deletionRequiresForce":true}` |
| 409 | 仍被占用：`{"error":"<原因>","deletionBlock":{…}}` |

`?force=true` 会先删掉该需求下所有已结算的运行，再删需求本身。

### `POST` /api/issues/import-tapd

从 TAPD 导入单条需求（按 URL 识别 story）。

```json
{
  "projectId": "platform",
  "url": "https://www.tapd.cn/123456/bugtrace/bugs/view?bug_id=111",
  "workflowId": "",
  "repositoryId": "repo-1",
  "repositoryIds": ["repo-1", "repo-2"],
  "baseBranch": "feature/x",
  "repositoryBranches": {"repo-1": "feature/a"}
}
```

| 状态码 | 错误 |
|---|---|
| 400 | `projectId and url are required` |
| 400 | `project not found` |
| 400 | `请至少选择一个代码仓库` |
| 400 | `TAPD 同步未配置` |
| 400 | `repository must belong to issue project` |

成功 200 返回导入后的 `Issue`。

### 需求子资源

| 方法 | 路径 | 说明 |
|---|---|---|
| `POST` | `/api/issues/{id}/comments` | 新增评论，body 为 `IssueComment`；成功 `200 {"ok":true}`；body 为空时**不写任何响应**（200 空体） |
| `GET` | `/api/issues/{id}/runs` | 该需求的全部历史运行（`runSummaries`，仅含 `executionContext.issueId` 匹配的记录） |
| `POST` | `/api/issues/{id}/clarification` | 保存澄清面板结论（见下） |
| `GET` / `POST` | `/api/issues/{id}/chat-clarify` | `POST` 发起澄清（SSE）；`GET` 订阅/重放进行中的澄清 |
| `POST` | `/api/issues/{id}/chat-clarify/cancel` | 取消进行中的澄清，恒 `200 {"cancelled":bool}` |
| `POST` | `/api/issues/{id}/reopen` | 重新打开已交付需求；冲突 `409` 仓库层原文 |
| `POST` | `/api/issues/{id}/close` | 关闭需求；占用中 `409`（`repo.ErrIssueCloseBusy`），成功 200 返回视图 |
| `POST` | `/api/issues/{id}/resync-tapd` | 从 TAPD 重新拉取；非 TAPD 来源 `400 {"error":"仅 TAPD 来源的需求支持重新同步"}`、未配置 `400 {"error":"TAPD 同步未配置"}` |
| `GET` | `/api/issues/{id}/requirement` | 需求文档快照；不存在 `404 {"error":"issue not found"}`；`conversation.available` 表示共享会话是否仍可打开 |
| `GET` / `PUT` | `/api/issues/{id}/sops` | 读取/覆盖需求套餐绑定 |
| `POST` | `/api/issues/{id}/dispatch` | 按 SOP 派发运行（见下） |

`POST /api/issues/{id}/clarification` 请求体：

```json
{
  "summary": "## 结论\n…",
  "ready": true,
  "history": [{"role": "user", "content": "…"}],
  "questions": [{"id": "q1", "question": "…", "options": ["A"], "multiSelect": false, "freeText": true}],
  "retry": false
}
```

- `ready=true` 且 `summary` 为空 → `400 {"error":"clarification summary is required"}`。
- `ready=true` 会把摘要以 `## LoopForge 澄清结论` 段落追加进 `description`，并把 `backlog`/空状态提升为 `todo`。
- 已绑定外部跟踪单时，`ready`/`retry` 会把 `clarification.writeBackStatus` 置为 `pending` 并尝试写回；写回结果落在 `writeBackStatus`/`writeBackError`/`writeBackAt`。
- 成功 200 返回需求。

`GET /api/issues/{id}/sops` 返回 `{"playbookId":…,"playbooks":[…],"bindings":[…]}`；`PUT` 请求体 `{"playbookId":"…","bindings":[…]}`，未知套餐 `400 {"error":"未知的需求套餐"}`，成功 200 返回需求。

### `POST` /api/issues/{id}/dispatch

```json
{"rerun": false, "workflowId": "generic-backend-delivery"}
```

成功 **201** 返回 `publicTask(task)`；随后把 `dispatch`／`重新运行 SOP` 写入需求审计，并回填派发会话。

### 需求模型（`Issue` + 视图字段）

| 字段 | 说明 |
|---|---|
| `id` / `projectId` / `number` | 标识、项目、项目内编号 |
| `title` / `description` | 标题与描述（澄清摘要会追加进描述） |
| `status` | `backlog`、`todo`、`in_progress`、`in_review`、`done`、`closed`、`blocked`、`cancelled` |
| `closeSource` | `manual`／`external`（旧数据可能为空） |
| `priority` | 默认 `medium` |
| `assigneeType` / `assigneeId` / `assigneeUserId` | 责任人（成员或角色） |
| `workflowId` / `playbookId` / `sopBindings` / `sopMode` | SOP 绑定；`sopMode=none` 表示不走 SOP |
| `repositoryId` / `repositoryIds` / `baseBranch` / `repositoryBranches` | 代码仓库与工作分支选择 |
| `latestTaskId` | 最新任务记录 |
| `automationState` | `ignored` 表示定时 SOP 不得认领 |
| `deliveryState` / `deliveryMrUrl` / `deliveryMrState` / `deliveryMrs` / `deliveryUpdatedAt` | MR 交付状态 |
| `kind` | `requirement`／`issue` |
| `source` / `tapdId` / `externalRef` | 来源与外部跟踪单 |
| `clarification` | 澄清评估（`summary`／`status`／`history`／`questions`／`sessionId`／写回状态） |
| `conversationSessionId` | 由对话工作区创建时记录（客户端不可写） |
| `operations` | 审计记录 `[{at,actor,actorUserId,action,detail}]`，保留最近 200 条 |
| `createdAt` / `updatedAt` / `completedAt` | 时间戳 |
| `deletionAllowed` / `deletionRequiresForce` / `deletionBlock` / `closureAllowed` | 视图派生字段（由 `repo.IssueDeletionStates` 计算） |

## 命令行澄清（chat-clarify）

### `POST /api/issues/{id}/chat-clarify`

请求体 `chatClarifyRequest`：

```json
{
  "projectId": "platform",
  "repositoryId": "repo-1",
  "repositoryIds": ["repo-1"],
  "baseBranch": "main",
  "repositoryBranches": {},
  "title": "整理下完整的接口文档",
  "description": "…",
  "message": "帮我把接口文档补全",
  "model": "claude-sonnet-4",
  "sessionId": "",
  "jobId": "",
  "history": [{"role": "user", "content": "…"}]
}
```

响应 `Content-Type: text/event-stream`，事件：

| event | data | 说明 |
|---|---|---|
| `open` | `{"repository":…,"model":…,"sessionId":"…"}` | 分析环境就绪 |
| `thought` | `{"kind":"status|thinking|tool","text":"…"}` | 过程状态（含 MCP 工具调用） |
| `done` | `{"parsed":…,"issue":{…}}` 等 | 本轮结论已落库 |
| `error` | `{"error":"…"}` | 失败 |

服务端单轮超时 10 分钟（`clarifyJobTimeout`）。客户端断开后台继续跑，可用 `GET /api/issues/{id}/chat-clarify` 重放。

### `GET /api/issues/{id}/chat-clarify`

订阅/重放该需求进行中的澄清（SSE，同一事件集合）。

### `POST /api/issues/{id}/chat-clarify/cancel`

恒 `200 {"cancelled":true|false}`——没有进行中的任务时也是 200，只有 `cancelled=false`。

### 独立入口：`POST /api/chat-clarify`

不挂在某条需求下、直接按「项目 + 仓库 + 标题/描述」发起澄清时用这个入口（`stream.chatClarify`）。请求体与 `POST /api/issues/{id}/chat-clarify` 同构，但 `projectId` 必填、`id` 由服务端在落库时生成：

```json
{
  "projectId": "platform",
  "repositoryId": "repo-1",
  "repositoryIds": ["repo-1"],
  "baseBranch": "",
  "repositoryBranches": {},
  "title": "整理下完整的接口文档",
  "description": "…",
  "message": "帮我把接口文档补全",
  "model": "",
  "sessionId": "",
  "jobId": "",
  "history": []
}
```

| 状态码 | 错误 |
|---|---|
| 400 | `projectId is required` |
| 400 | `project not found` |
| 400 | `repository must belong to issue project` |
| 400 | `normalizeIssueRepositoryBranches` 返回的原文（分支不在该仓库的合法范围） |

补充语义：

- `repositoryIds` 与 `repositoryId` 会合并去重，`repositoryId` 恒等于首个仓库（兼容单仓库老客户端）。
- 传了 `baseBranch`/`repositoryBranches` 时逐个校验仓库归属，并通过 `normalizeIssueRepositoryBranches` 规范化分支；都没传时不做仓库校验。
- `title`/`description` 为空时用 `message` 兜底。
- 响应是 SSE，事件与 `POST /api/issues/{id}/chat-clarify` 完全一致。

### `GET /api/chat-clarify?jobId=`

订阅/重放进行中的澄清（`stream.attachChatClarify`，SSE），供刷新页面或换标签页后重连。

| 状态码 | 错误 |
|---|---|
| 400 | `jobId is required` |
| 404 | `没有正在进行的分析` |

### `POST /api/chat-clarify/cancel`

```json
{"jobId": "job-1"}
```

`jobId` 也可走查询串 `?jobId=`。带 `jobId` 时恒 `200 {"cancelled":true|false}`（没有该任务时 `false`）；不带 `jobId` 时只有平台管理员能取消全部进行中的分析（`{"cancelled":true}`），其余用户回 `{"cancelled":false}`。

## 房间（Room）

房间是「项目群聊 + 派单 + 审批」的载体。`ChatRoomView` = `ChatRoom` + 项目名册（`members`，由项目 owner 与成员组成，`name` 形如 `login(中文名)`）。

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/rooms?projectId=` | 项目房间列表（必须带 `projectId`） |
| `POST` | `/api/rooms` | `{"projectId":"platform","name":"接口文档"}`，成功 201 |
| `GET` | `/api/rooms/{id}` | 房间详情 |
| `PATCH` | `/api/rooms/{id}` | `{"name":"…"}`，成功 200 |
| `GET` | `/api/rooms/{id}/messages` | 消息列表（最新 200 条，含运行进度/审批同步） |
| `POST` | `/api/rooms/{id}/messages` | `{"body":"…"}`，成功 201 返回 `ChatMessage` |
| `POST` | `/api/rooms/{id}/issues` | 建需求并派单（见下），成功 201 |
| `POST` | `/api/rooms/{id}/decisions` | 审批等待中的节点（见下），成功 200 返回 `ChatMessage` |

| 状态码 | 错误 |
|---|---|
| 400 | `projectId is required`（列表缺参） |
| 400 | `projectId and name are required`（创建缺参） |
| 400 | `project not found` |
| 400 | `群名称不能为空` / `群名称不能超过 80 个字` |
| 400 | `消息不能为空` / `消息不能超过 4000 个字` |
| 401 | `authentication required` |
| 403 | `只读成员不能在群里发言或派单` / `你不是该项目成员，不能访问协作群` |
| 404 | `room not found` / `project not found` |

`POST /api/rooms/{id}/issues` 请求体 `roomIssueRequest`：

```json
{
  "title": "补全接口文档",
  "description": "…",
  "workflowId": "",
  "workflowIds": ["generic-backend-delivery"],
  "agentId": "",
  "issueId": ""
}
```

| 状态码 | 错误 |
|---|---|
| 400 | `title is required`（无 `issueId` 时标题必填） |
| 400 | `标题或描述过长`（标题 >200 字或描述 >8000 字） |
| 400 | `请选择要派发的 SOP` |
| 400 | `一次最多派给 5 条 SOP`（`roomMaxSOPs`） |
| 400 | `SOP 不存在或不属于当前项目` |
| 400 | `需求不存在或不属于当前项目` |

成功 201 返回 `roomIssueResult`：`{message, messages, issue, task, tasks, dispatchError}`。多条 SOP 时每个 SOP 一条 lane，失败信息用「；」拼接进 `dispatchError`。

`POST /api/rooms/{id}/decisions` 请求体 `{"runId":"run-1","nodeId":"node-2","action":"approve|reject","reason":"…"}`：

| 状态码 | 错误 |
|---|---|
| 400 | `runId、nodeId 和 action(approve/reject) 必填` |
| 400 | `「<节点>」前面没有可以打回的步骤，也没有配置打回目标，只能批准或到运行详情里取消` |
| 403 | `这个运行不是从当前群派发的` |
| 404 | `run not found` |
| 409 | `这一步已经不在等待审批了` / 需求执行被阻塞 / 引擎错误原文 |

### `ChatMessage` 关键字段

`id`、`roomId`、`kind`（`text`／`dispatch`／`progress`／`approval`／`decision`／`milestone`／`artifact`／`flow`／`ai`）、`body`、`userId`、`author`、`issueId`／`issueNumber`／`issueTitle`、`targetType`／`targetId`／`targetName`、`workflowId`／`workflowName`、`agentId`、`taskId`、`runId`、`lane`、`runStatus`／`runTotal`／`runCompleted`／`runCurrent`、`nodeId`／`nodeName`／`nodeStatus`／`attempt`、`resolved`、`threadId`、`toAi`／`aiStatus`／`aiError`／`aiSessionId`、`artifactId`／`artifactVersion`、`attachments`、`canReject`、`createdAt`。

## 空间（Space）

空间**不是独立实体**：它是「会话（`ChatRoom`）+ 附加状态（`RequirementSpace`）」，两者 `ID` 相同（见 `internal/domain/space.go` 顶部注释）。因此：

- 空间权限完全复用房间的 `roomAccess`（项目成员可读，`viewer` 不能写）。
- 空间可以关联一条平台需求（`issueId`）；关联后进度落在需求与其运行上，不再有第二套生命周期。
- 同一需求只允许一个空间：重复创建返回既有空间（幂等 200）。

### 空间列表与创建

`GET /api/spaces?projectId=` 返回 `spaceListItem[]`（`RequirementSpace` + `title` + `requirement` + `pendingApprovals` + `liveRuns`）。

`POST /api/spaces` 请求体：

```json
{
  "projectId": "platform",
  "title": "接口文档",
  "summary": "…",
  "creatorTitle": "后端",
  "members": [{"userId": 12, "title": "前端"}],
  "issueId": ""
}
```

| 状态码 | 错误 |
|---|---|
| 200 | 该需求已有空间，直接返回既有空间 |
| 201 | 新建成功，返回 `spaceView` |
| 400 | `请填写项目和会话标题` |
| 400 | `标题不能超过 80 个字` / `描述不能超过 4000 个字` |
| 400 | `project not found` |
| 400 | `需求不存在或不属于这个项目` |
| 400 | `只能邀请项目成员，请先把 TA 加入项目` |
| 404 | `project not found`（列表时的项目不存在） |

创建者会自动成为空间成员（`title` 取 `creatorTitle`，截断 20 字）。关联需求时会写一条 `milestone`：「为需求 #N「标题」开了这个会话」。

### `GET` / `PATCH` /api/spaces/{id}

`GET` 返回 `spaceView`：

```json
{
  "id": "space-1",
  "projectId": "platform",
  "issueId": "issue-1",
  "summary": "…",
  "pinned": false,
  "laneInputs": {"run-1": [{"id": "artifact-1", "version": 2}]},
  "title": "接口文档",
  "requirement": {"id": "issue-1", "number": 7, "title": "…", "status": "todo", "priority": "medium", "updatedAt": "…"},
  "projectName": "平台",
  "members": [{"spaceId": "space-1", "userId": 11, "name": "…", "title": "后端", "projectRole": "maintainer"}],
  "artifacts": [],
  "threads": [{"id": "thread-1", "title": "…", "count": 3}],
  "lanes": [],
  "pendingApprovals": 0,
  "liveRuns": 0
}
```

`PATCH` 请求体 `{"title":"…","summary":"…","pinned":true}`；`title` 空或 >80 字 → `400 {"error":"标题需要 1 到 80 个字"}`，`summary` >4000 字 → `400 {"error":"描述不能超过 4000 个字"}`。

### `POST` /api/spaces/{id}/requirement

为空间创建并关联需求：

```json
{"title": "补全接口文档", "description": "…", "priority": "high"}
```

| 状态码 | 错误 |
|---|---|
| 201 | 创建成功，返回 `spaceView` |
| 400 | `需求标题需要 1 到 200 个字` |
| 400 | `需求描述不能超过 8000 个字` |
| 400 | `优先级只能是 urgent、high、medium 或 low` |
| 409 | `这个会话已经关联了需求 #N` |

新需求 `status=todo`、`kind=issue`、`source=local`、责任人为当前用户，并写一条 milestone「建了需求 #N「标题」」。

### 成员

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/spaces/{id}/members` | `{"members":[spaceMemberView],"roster":[ChatMember]}`（`roster` 按 `userId` 升序） |
| `POST` | `/api/spaces/{id}/members` | `{"userId":12,"title":"前端"}`，成功 **200** 返回 `members` 数组 |
| `DELETE` | `/api/spaces/{id}/members?userId=12` | 成功 200 返回 `members` 数组 |

| 状态码 | 错误 |
|---|---|
| 400 | `只能邀请项目成员，请先把 TA 加入项目` |
| 400 | `userId is required`（删除缺参或非正整数） |
| 405 | `method not allowed` |

首次邀请会写一条 milestone「邀请了 <名字>（<title 20 字>）」。

### 子线程

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/spaces/{id}/threads` | 线程列表 `[{id,title,runId,messageId,createdBy,createdAt,count}]` |
| `POST` | `/api/spaces/{id}/threads` | `{"title":"…","runId":"","messageId":""}`，成功 **200** 返回 `SpaceThread` |

| 状态码 | 错误 |
|---|---|
| 400 | `只能从主线消息开子线程` |
| 400 | `子线程标题需要 1 到 80 个字` |
| 400 | `这个运行不是从当前会话派发的` |
| 404 | `子线程不存在`（`?threadId=` 无效时） |

同一 `messageId` 重复创建直接 200 返回既有线程；`runId` 为空时标题回落到 SOP 名。

### 消息

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/spaces/{id}/messages?threadId=` | 主线取最新 200 条（含运行进度/审批同步与 AI 回复对账） |
| `POST` | `/api/spaces/{id}/messages` | 成功 **201** 返回 `{"message":…,"reply":…}` |

`POST` 请求体：

```json
{
  "body": "…",
  "threadId": "",
  "toAi": false,
  "model": "",
  "approvalMode": "",
  "aiSessionId": "",
  "attachments": [{"id": "attachment-1"}]
}
```

| 状态码 | 错误 |
|---|---|
| 400 | `消息不能为空`（body 空且无附件） |
| 400 | `一条消息最多附加 %d 个文件` |
| 400 | `消息不能超过 4000 个字` |
| 400 | `附件不存在或不属于当前用户和项目，请重新上传` |

`toAi=true` 时同步调用 AI，回复放在 `reply`。

### `GET` /api/spaces/{id}/attachments/{attachmentId}

| 状态码 | 错误 |
|---|---|
| 200 | 附件字节 |
| 404 | `附件不存在` / `附件不在这个会话里` |

响应头：`Content-Type`、`Cache-Control: private, max-age=86400`、`Content-Disposition`（图片且非 SVG 默认 `inline`，带 `?download=` 时强制 `attachment`）。

### 产物（Artifact）

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/spaces/{id}/artifacts` | 列表（`body` 被清空） |
| `POST` | `/api/spaces/{id}/artifacts` | 新建，**版本 1 返回 201** |
| `GET` | `/api/spaces/{id}/artifacts/{artifactId}` | 完整记录 |
| `PUT` | `/api/spaces/{id}/artifacts/{artifactId}` | 追加新版本，**返回 200** |
| `DELETE` | `/api/spaces/{id}/artifacts/{artifactId}` | 成功 `200 {"ok":true}` |
| `GET` | `/api/spaces/{id}/artifacts/{artifactId}/raw?version=` | 原始内容 |
| `GET` | `/api/spaces/{id}/artifacts/{artifactId}/revisions?version=` | 版本列表或单版本 |

请求体 `spaceArtifactRequest`：

```json
{
  "kind": "doc",
  "title": "接口文档",
  "summary": "…",
  "format": "markdown",
  "body": "# …",
  "url": "",
  "baseVersion": 2,
  "announce": true
}
```

| 状态码 | 错误 |
|---|---|
| 400 | `format 只能是 markdown、html、json、text 或图片` |
| 400 | `不支持的产物类型 %q` |
| 400 | `产物标题不能为空` / `产物标题不能超过 120 个字` |
| 400 | `产物内容不能超过 1 MiB` |
| 400 | `产物链接必须是 http(s) 地址或站内路径` |
| 400 | `图片内容无法读取`（base64 解码失败） |
| 400 | `version 无效` |
| 404 | `产物不存在` / `版本不存在` |
| 409 | `baseVersion` 乐观锁冲突（`repo.ErrArtifactConflict`） |

- `kind` 取值：`doc`、`prototype`、`api`、`diff`、`report`、`ppt`、`sop`、`browser`、`file`。
- `format` 取值：空、`markdown`、`html`、`json`、`text`、`png`、`jpeg`、`gif`、`webp`。
- `announce` 为真时写一条 `artifact` 消息「发布了/更新了「标题」vN」。
- `raw` 响应：统一 `Cache-Control: no-store` + `X-Content-Type-Options: nosniff`；图片按二进制输出并带 CSP `default-src 'none'; img-src 'self'; frame-ancestors 'self'`；HTML 带 `text/html; charset=utf-8`、`sandbox allow-scripts allow-forms` CSP 与 `X-Frame-Options: SAMEORIGIN`；其它为 `text/plain; charset=utf-8`。

### 泳道（Lane）

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/spaces/{id}/lanes` | 由派发消息派生的泳道数组 |
| `GET` | `/api/spaces/{id}/lanes/{runId}` | 单次运行详情（含最近 300 条事件） |
| `POST` | `/api/spaces/{id}/sops` | 在空间内发起 SOP，成功 **201** 返回 `roomIssueResult` |

| 状态码 | 错误 |
|---|---|
| 400 | `输入产物不存在` |
| 404 | `这个运行不是从当前需求空间派发的` / `run not found` |

`spaceLane` 字段：`runId`、`issueId`、`messageId`、`workflowId`、`workflowName`、`sopLane`、`status`、`dispatchError`、`ownerId`、`ownerName`、`startedAt`、`updatedAt`、`nodes`、`edges`、`inputs`、`threadId`、`tokens`、`costUsd`、`toolCalls`、`workspace`。节点 `output` 截断 1200 字、`error` 截断 600 字；`workspace.state` 为 `none`／`running`／`sleeping`／`cleaned`。

`POST /api/spaces/{id}/sops` 请求体是 `roomIssueRequest` 加 `"inputs":["artifact-1","artifact-2"]`：输入产物会以 `## 输入产物` 段落拼进描述（文档/接口类型带 2500 字正文），总长超过 8000 字截断并加「…」。

### 编排（Flow）

`POST /api/spaces/{id}/flows` 把画布保存成 SOP：

```json
{
  "artifactId": "",
  "workflowId": "",
  "name": "接口文档流水线",
  "description": "…",
  "sopLane": "",
  "sandboxProfileId": "sandbox-1",
  "nodes": [{"id": "n1", "name": "分析", "type": "agent", "agentId": "agent-1", "script": "", "metricStage": "", "x": 0, "y": 0}],
  "edges": [{"source": "n1", "target": "n2", "when": "rework"}]
}
```

| 状态码 | 错误 |
|---|---|
| 200 | 成功 `{"artifact":…,"workflow":{"id","name","revision","status"}}` |
| 400 | `编排名称需要 1 到 60 个字` |
| 400 | `编排需要 1 到 30 个步骤` |
| 400 | `只能更新当前项目里由需求空间保存的 SOP` |
| 400 | `项目还没有可用的沙箱，请先在「沙箱」里创建一个` |
| 400 | `步骤 ID 不能为空或重复` |
| 400 | `第 N 步「X」还没有选定可用的角色` |
| 400 | `第 N 步的类型只能是 agent、script 或 approval` |
| 400 | `连线指向了不存在的步骤` |
| 其他 | 透传 `PUT /api/workflows` 的状态码，消息经 `保存 SOP 失败` 包装 |

`when="rework"` 的连线会转成节点的 `rejectTo` + `onFailure="reject"`。保存后写一条 `flow` 消息「保存了/更新了编排「X」vN，可以直接启动」。

### `GET` /api/spaces/{id}/catalog

返回 `{"workflows":[…],"agents":[…],"sandboxes":[…]}`：工作流按名称排序、过滤已归档，且只保留本项目可见或已共享的条目；`agents` 为 `{id,name,description}`，`sandboxes` 为 `{id,name}`。

### `GET` /api/spaces/{id}/usage

```json
{
  "tokens": 34567,
  "costUsd": 1.23,
  "toolCalls": 42,
  "seconds": 3600,
  "lanes": [{"runId": "run-1", "name": "接口文档", "status": "succeeded", "tokens": 12000, "costUsd": 0.4, "toolCalls": 12, "seconds": 900, "nodes": 5}],
  "days": [{"day": "2026-09-01", "lanes": {"接口文档": 12000}}]
}
```

秒数按节点 `startedAt`／`finishedAt` 计算，`days` 按服务器本地时区的 `2006-01-02` 聚合。

## 跨实例任务记录（Task）

任务记录用于「同一次交付在多次运行/多个实例之间做幂等」。协作域**只读**，由 runner 侧接口驱动。

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/tasks` | 全量任务数组（先做一次状态同步，节流 2 秒） |
| `GET` | `/api/tasks/{id}` | 单条任务，不存在 `404 {"error":"task not found"}` |

`Task` 模型：

| 字段 | 说明 |
|---|---|
| `id` / `issueId` / `agentId` / `workflowId` / `runId` | 标识与关联 |
| `status` | `queued`、`dispatched`、`running`、`completed`、`failed`、`cancelled` |
| `dispatchMode` | `primary`、`scheduled`、`rerun` |
| `scheduleJobId` | 由定时任务派发时的任务 ID |
| `triggerOrigin` | `manual`、`timer`、`manual_run` |
| `repository` | 仓库上下文（经 `PublicRepositoryContext` 脱敏） |
| `createdAt` / `updatedAt` | 时间戳 |

运行状态到任务状态的映射：`queued→queued`、`running→running`、`waiting→running`、`succeeded→completed`、`failed→failed`、`cancelled→cancelled`。同步时还会把「run 已删除但任务仍活动」的记录收敛为 `cancelled`，并回写需求的 `latestTaskId` 与派生状态。

## 相关源码

| 主题 | 源码 |
|---|---|
| 路由 | `internal/httpapi/server.go:352-429` |
| 项目 | `internal/httpapi/projects.go`、`internal/domain/project.go` |
| 业务域 | `internal/httpapi/business_domains.go`、`internal/domain/business_domain.go` |
| 仓库 | `internal/httpapi/catalog.go`（`repositories` / `repository`） |
| 需求 | `internal/httpapi/issues.go`、`issue_routes.go`、`issue_deletion_view.go`、`issue_base_branch.go` |
| 写权限 | `internal/httpapi/project_write_access.go` |
| 澄清 | `internal/httpapi/stream.go`、`clarify_jobs.go`、`clarify_mcp.go`、`clarify_session.go` |
| 房间 | `internal/httpapi/rooms.go`、`room_runs.go`、`internal/domain/room.go` |
| 空间 | `internal/httpapi/spaces.go`、`space_artifacts.go`、`space_lanes.go`、`space_ai.go`、`internal/domain/space.go` |
| 任务 | `internal/httpapi/tasks.go`、`internal/domain/task.go` |
