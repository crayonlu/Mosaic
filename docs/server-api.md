> 所有业务时间字段（`createdAt`、`updatedAt` 等）均为 Unix 毫秒时间戳；JWT 的 `exp`/`iat` 仍为 Unix 秒；`date`/`targetDate` 等日期字段为 `YYYY-MM-DD` 字符串。

# Mosaic Server API 文档

> 对照基线：Go 服务端 `server-v1.1.5`；本次源码新增 OpenAPI 入口
> 更新时间：2026-10-06
> 基于 `server-go/internal/httpapi/`、`server-go/internal/service/` 及 `packages/api/src/` 实际实现
> 机器可读规范：[OpenAPI 3.1](../server-go/internal/httpapi/openapi.json)，运行时入口 `GET /openapi.json`。规范契约版本与发布标签独立。本文示例均为虚构。

## 1. 基础信息

- Base URL（本地默认）：`http://localhost:8080`
- 健康检查：`GET /health`
- 认证接口前缀：`/api/auth`
- 业务接口前缀：`/api`（chi 路由注册）
- OpenAPI：`GET /openapi.json`，无需鉴权，嵌入服务端二进制，无需额外文件部署
- 所有 GET API 均支持 HEAD；HEAD 返回同样状态和响应头，省略响应体
- 管理 API 前缀：`/admin/api`（需要管理员权限）
- Content-Type：
  - JSON 接口使用 `application/json`
  - 文件上传使用 `multipart/form-data`

## 2. 认证与鉴权

### 2.1 鉴权方式

`GET /health`、`GET /openapi.json`、`POST /api/auth/login`、`POST /api/auth/refresh` 无需鉴权。业务接口需携带：

```http
Authorization: Bearer <access_token>
```

管理后台 `/admin/api/*` 需要管理员 Bearer token。待修改初始密码的 token 可访问 `/api/auth/me` 和 `/api/auth/change-password`；其余 `/api/*` 业务接口会返回 403，需先修改密码。当前管理 API 单独检查管理员角色。

### 2.2 Token 生命周期

- Access Token：24 小时
- Refresh Token：7 天

### 2.3 常见认证错误

- `401 Unauthorized`
- `401 Invalid token`

## 3. 全局约定

### 3.1 命名风格

- JSON 字段采用 `camelCase`（Go JSON tags 固定字段名）
- 查询参数按接口契约使用：大多数为 `camelCase`；memory context 使用 `memo_id`、`bot_id`，兼容 `memoId`、`botId`；管理员用户分页使用 `page_size`，兼容 `pageSize`
- 搜索兼容 `start_date`、`end_date`、`is_archived`、`page_size` 与 `tags[]`。同时提供同一字段的两种拼写时，优先级以接口说明和规范为准

### 3.2 时间与日期

- 日期字符串：`YYYY-MM-DD`
- 时间戳字段（如 `createdAt`、`updatedAt`）为毫秒级 Unix 时间戳

### 3.3 分页默认值

- Memos 列表：`page=1`、`pageSize=20`
- Memos 搜索：`page=1`、`pageSize=50`
- Diaries 列表：`page=1`、`pageSize=20`
- Resources 列表：`page=1`、`pageSize=100`

## 4. 错误响应格式

### 4.1 统一错误结构（AppError）

处理器中的多数服务错误返回：

```json
{
  "error": "400 Bad Request",
  "message": "Invalid input: ..."
}
```

鉴权中间件拒绝使用 `text/plain`，如 `Unauthorized`。AI 辅助接口和上传体积超限错误可返回单字段 `{"error":"..."}`。客户端应结合 Content-Type 和状态码处理。

### 4.2 状态码映射

- `401`：未授权 / Token 无效 / Token 过期
- `403`：权限不足、账户需修改密码
- `404`：请求的实体不存在；日记按日期读取的空状态例外，返回 `200` 和 JSON `null`
- `400`：参数不合法
- `500`：数据库、存储或内部错误

---

## 5. 健康检查

### GET /health

无需鉴权，路由直接注册在根路径。`version` 是构建时注入值；当前 Docker 构建未注入时会显示 `dev`，发布版本应核验镜像标签与摘要。

响应示例：

```json
{
  "status": "ok",
  "version": "dev"
}
```

---

## 6. Auth 模块

`/api/auth/**`

### 6.1 POST /api/auth/login

登录。

请求体：

```json
{
  "username": "admin",
  "password": "admin123"
}
```

响应体：

```json
{
  "accessToken": "...",
  "refreshToken": "...",
  "user": {
    "id": "uuid",
    "username": "admin",
    "avatarUrl": null,
    "role": "admin",
    "mustChangePassword": false,
    "createdAt": 1700000000000,
    "updatedAt": 1700000000000
  },
  "mustChangePassword": false
}
```

### 6.2 POST /api/auth/refresh

刷新 token。无需鉴权。

请求体：

```json
{
  "refreshToken": "..."
}
```

响应体：

```json
{
  "accessToken": "...",
  "refreshToken": "..."
}
```

### 6.3 GET /api/auth/me

获取当前用户信息。

响应体：`UserResponse`

### 6.4 POST /api/auth/change-password

修改密码。

请求体：

```json
{
  "oldPassword": "old",
  "newPassword": "new"
}
```

成功返回：`200`，响应为 `{ "accessToken": "...", "refreshToken": "..." }`。客户端应保存新 token。

### 6.5 PUT /api/auth/update-user

更新用户名和/或头像 URL。

请求体（字段均可选）：

```json
{
  "username": "new-name",
  "avatarUrl": "/api/avatars/{id}/download"
}
```

返回更新后的 `UserResponse`。

### 6.6 POST /api/auth/update-avatar

通过已有头像 URL 更新当前用户头像（非上传，上传请使用 `POST /api/resources/upload-avatar`）。

请求体：

```json
{
  "avatarUrl": "/api/avatars/{id}/download"
}
```

返回更新后的 `UserResponse`。

### 数据结构

#### UserResponse

| 字段               | 类型          | 说明               |
| ------------------ | ------------- | ------------------ |
| id                 | string (uuid) |                    |
| username           | string        |                    |
| avatarUrl          | string?       | 头像下载 URL       |
| role               | string        | admin 或 user      |
| mustChangePassword | boolean       | 是否需修改初始密码 |
| createdAt          | number        | 毫秒时间戳         |
| updatedAt          | number        | 毫秒时间戳         |

---

## 7. Memo 模块

`/api/memos/**`

### 7.1 POST /api/memos

创建 memo。

请求体（`CreateMemoRequest`）：

```json
{
  "content": "今天完成了接口联调",
  "tags": ["work", "api"],
  "diaryDate": "2026-02-24",
  "resourceIds": ["resource-uuid"],
  "aiSummary": "可选的 AI 摘要"
}
```

所有字段除 `content` 外均为可选。

### 7.2 GET /api/memos

分页查询 memo。

Query 参数（`ListMemosQuery`）：

| 参数      | 类型                 | 说明           |
| --------- | -------------------- | -------------- |
| page      | number?              | 默认 1         |
| pageSize  | number?              | 默认 20        |
| archived  | boolean?             | 筛选归档状态   |
| diaryDate | string (YYYY-MM-DD)? | 按日记日期筛选 |
| search    | string?              | 全文搜索       |

返回：`PaginatedResponse<MemoWithResources>`

### 7.3 GET /api/memos/{id}

按 ID 获取 memo。

返回：`MemoWithResources`

### 7.4 GET /api/memos/{id}/detail

获取 memo 完整详情（含修订历史和 Bot 回复）。

返回：`MemoDetail`

```json
{
  "memo": {/* MemoWithResources */},
  "revisions": [/* MemoRevision[] */],
  "botReplies": [/* BotReplyResponse[] */]
}
```

### 7.5 PUT /api/memos/{id}

更新 memo。字段均可选，未提供的字段保持不变；显式传 `null` 可清空某些字段。

请求体（`UpdateMemoRequest`）：

```json
{
  "content": "更新后的内容",
  "tags": ["edited"],
  "resourceIds": ["resource-uuid"],
  "isArchived": false,
  "diaryDate": "2026-02-24",
  "aiSummary": "新的摘要"
}
```

说明：

- `diaryDate` 传 `null` 可清除日记日期绑定
- `aiSummary` 传 `null` 可清除 AI 摘要

### 7.6 DELETE /api/memos/{id}

删除 memo。

成功返回：`200`（空 body）

### 7.7 PUT /api/memos/{id}/archive

归档 memo。

请求体（可选）：

```json
{
  "diaryDate": "2026-02-24"
}
```

> `diaryDate` 可选，归档时同时绑定到指定日记日期。

### 7.8 PUT /api/memos/{id}/unarchive

取消归档。

成功返回：`200`（空 body）

### 7.9 GET /api/memos/date/{date}

按创建日期获取 memo 列表。

- `date`：`YYYY-MM-DD`
- Query：`archived`（可选，boolean）

返回：`MemoWithResources[]`

### 7.10 GET /api/memos/search

搜索 memo（支持关键词 + 向量语义混合搜索）。

Query 参数：

| 参数          | 类型                 | 说明                 |
| ------------- | -------------------- | -------------------- |
| query         | string               | **必填**。搜索关键词 |
| tags / tags[] | string?              | 可重复，每次传一个值 |
| startDate     | string (YYYY-MM-DD)? | 起始日期             |
| endDate       | string (YYYY-MM-DD)? | 结束日期             |
| isArchived    | boolean?             | 是否归档             |
| page          | number?              | 默认 1               |
| pageSize      | number?              | 默认 50              |

返回：`SearchMemosResponse`

```json
{
  "memos": [
    {
      "id": "uuid",
      "content": "...",
      "tags": ["tag1"],
      "isArchived": false,
      "createdAt": 1700000000000,
      "updatedAt": 1700000000000,
      "revisionCount": 1,
      "aiSummary": "可选的摘要",
      "semanticScore": 0.85,
      "keywordScore": 0.72,
      "matchType": "hybrid"
    }
  ],
  "total": 10,
  "page": 1,
  "pageSize": 50,
  "semanticEnabled": true
}
```

> 注意：搜索返回的不是 `PaginatedResponse`，而是独立结构体，包含 `semanticEnabled` 字段表示此次查询是否使用了查询向量。短查询或向量生成失败时可退回关键词搜索。

### 7.11 GET /api/memos/tags

获取用户全部标签及计数。

返回：`TagResponse[]`

```json
[
  { "tag": "work", "count": 15 },
  { "tag": "api", "count": 3 }
]
```

### 7.12 POST /api/memos/clip

剪辑 web 内容为 memo（调用 AI 解析 URL 或原始文本）。

请求体（`ClipRequest`）：

```json
{
  "clipType": "url",
  "url": "https://example.com/article",
  "content": null,
  "resourceId": null,
  "userNote": "我的备注"
}
```

| 字段       | 类型                       | 说明                       |
| ---------- | -------------------------- | -------------------------- |
| clipType   | "url" \| "text" \| "image" | 必填                       |
| url        | string?                    | clipType=url 时需要        |
| content    | string?                    | clipType=text 时需要       |
| resourceId | string?                    | clipType=image 时需要      |
| userNote   | string?                    | 用户备注，会拼入 AI 提示词 |

返回：`ClipResult`

```json
{
  "title": "页面标题",
  "content": "提取后的正文",
  "aiSummary": "AI 摘要",
  "tags": ["tag1", "tag2"],
  "sourceUrl": "https://example.com/article",
  "sourceType": "url",
  "originalTitle": "原始页面标题"
}
```

### 7.13 GET /api/memos/{id}/revisions

获取 memo 的编辑历史。

返回：`MemoRevision[]`

```json
[
  {
    "id": "revision-uuid",
    "memoId": "memo-uuid",
    "revisionNumber": 1,
    "content": "历史版本内容",
    "tags": ["tag1"],
    "aiSummary": "历史摘要",
    "createdAt": 1700000000000
  }
]
```

### 7.14 DELETE /api/memos/{id}/revisions/{revisionId}

删除指定修订版本。

成功返回：`200`（空 body）

### 数据结构

#### MemoWithResources

| 字段          | 类型          | 说明       |
| ------------- | ------------- | ---------- |
| id            | string (uuid) |            |
| content       | string        |            |
| tags          | string[]      |            |
| isArchived    | boolean       |            |
| diaryDate     | string?       | YYYY-MM-DD |
| aiSummary     | string?       | AI 摘要    |
| createdAt     | number        | 毫秒时间戳 |
| updatedAt     | number        | 毫秒时间戳 |
| revisionCount | number        | 修订版本数 |
| resources     | Resource[]    | 关联资源   |

#### Memo（搜索结果中的精简格式）

| 字段          | 类型                                 | 说明                 |
| ------------- | ------------------------------------ | -------------------- |
| id            | string (uuid)                        |                      |
| content       | string                               |                      |
| tags          | string[]                             |                      |
| isArchived    | boolean                              |                      |
| diaryDate     | string?                              |                      |
| aiSummary     | string?                              |                      |
| createdAt     | number                               |                      |
| updatedAt     | number                               |                      |
| revisionCount | number                               |                      |
| semanticScore | number?                              | 语义搜索相关性分数   |
| keywordScore  | number?                              | 关键词搜索相关性分数 |
| matchType     | "keyword" \| "semantic" \| "hybrid"? | 匹配方式             |

#### MemoDetail

| 字段       | 类型              | 说明         |
| ---------- | ----------------- | ------------ |
| memo       | MemoWithResources |              |
| revisions  | MemoRevision[]    |              |
| botReplies | BotReply[]        | Bot 回复列表 |

#### MemoRevision

| 字段           | 类型          | 说明   |
| -------------- | ------------- | ------ |
| id             | string (uuid) |        |
| memoId         | string (uuid) |        |
| revisionNumber | number        | 版本号 |
| content        | string        |        |
| tags           | string[]      |        |
| aiSummary      | string?       |        |
| createdAt      | number        |        |

---

## 8. Diary 模块

`/api/diaries/**`

### 8.1 GET /api/diaries

分页查询日记。

Query 参数（`ListDiariesQuery`）：

| 参数      | 类型                 | 说明    |
| --------- | -------------------- | ------- |
| page      | number?              | 默认 1  |
| pageSize  | number?              | 默认 20 |
| startDate | string (YYYY-MM-DD)? |         |
| endDate   | string (YYYY-MM-DD)? |         |

返回：`PaginatedResponse<DiaryResponse>`

### 8.2 GET /api/diaries/{date}

获取某天日记及其 memos。

- `date`：`YYYY-MM-DD`

返回：`DiaryWithMemosResponse`

### 8.3 POST /api/diaries/{date}

创建或覆盖当日日记。

路径中的 `date` 为准（请求体内 `date` 会被服务端覆盖为路径值）。`moodScore` 必填，范围为 1–10。

请求体（`CreateDiaryRequest`）：

```json
{
  "date": "2026-02-24",
  "summary": "今天状态不错",
  "moodKey": "joy",
  "moodScore": 8
}
```

### 8.4 PUT /api/diaries/{date}

部分更新日记。

请求体（`UpdateDiaryRequest`，字段均可选）：

```json
{
  "summary": "新的摘要",
  "moodKey": "calm",
  "moodScore": 7
}
```

### 8.5 PUT /api/diaries/{date}/summary

仅更新摘要。

请求体：

```json
{
  "summary": "新的摘要"
}
```

### 8.6 PUT /api/diaries/{date}/mood

仅更新心情。

请求体：

```json
{
  "moodKey": "calm",
  "moodScore": 7
}
```

### 数据结构

#### DiaryResponse

| 字段                 | 类型                                                                                    | 说明                           |
| -------------------- | --------------------------------------------------------------------------------------- | ------------------------------ |
| date                 | string                                                                                  | YYYY-MM-DD                     |
| summary              | string                                                                                  |                                |
| moodKey              | "joy" \| "calm" \| "neutral" \| "sadness" \| "anxiety" \| "anger" \| "focus" \| "tired" |                                |
| moodScore            | number                                                                                  | 1-10                           |
| generationSource     | string                                                                                  | 生成来源（"ai" / "manual" 等） |
| autoGenerationLocked | boolean                                                                                 | 自动生成锁定状态               |
| generatedFromMemoIds | string[]                                                                                | 生成时引用的 memo ID 列表      |
| lastAutoGeneratedAt  | number?                                                                                 | 上次自动生成时间               |
| createdAt            | number                                                                                  |                                |
| updatedAt            | number                                                                                  |                                |

#### DiaryWithMemosResponse

继承 `DiaryResponse` 所有字段，另加：

| 字段  | 类型                | 说明                  |
| ----- | ------------------- | --------------------- |
| memos | MemoWithResources[] | 该日记日期关联的 memo |

#### MoodKey 枚举

```typescript
;'joy' | 'calm' | 'neutral' | 'sadness' | 'anxiety' | 'anger' | 'focus' | 'tired'
```

---

## 9. Resource 模块

`/api/resources/**`、`/api/avatars/**`

### 9.1 GET /api/resources

分页查询资源。

Query 参数：

| 参数     | 类型    | 说明     |
| -------- | ------- | -------- |
| page     | number? | 默认 1   |
| pageSize | number? | 默认 100 |

返回：`PaginatedResponse<ResourceResponse>`

### 9.2 POST /api/resources/upload

上传资源（`multipart/form-data`）。

表单字段：

- `file`：文件内容
- `memoId`：可选，关联 memo UUID

限制：

- 最大文件大小：100MB

返回：`ResourceResponse`

### 9.3 POST /api/resources/presigned-upload

创建 R2 预签名直传 URL（仅 `STORAGE_TYPE=r2` 可用）。

请求体（`CreateResourceRequest`）：

```json
{
  "memoId": "uuid",
  "filename": "image.png",
  "mimeType": "image/png",
  "fileSize": 12345,
  "metadata": { "width": 1920, "height": 1080 }
}
```

响应体（`PresignedUploadResponse`）：

```json
{
  "uploadUrl": "https://...",
  "resourceId": "uuid",
  "storagePath": "resources/{userId}/{resourceId}"
}
```

### 9.4 POST /api/resources/confirm-upload

确认直传完成并获取可访问资源信息。

请求体：

```json
{
  "resourceId": "uuid"
}
```

返回：`ResourceResponse`

### 9.5 POST /api/resources/upload-avatar

上传头像（`multipart/form-data`）。

表单字段：

- `file`：图片文件（最大 10MB）

返回：`UserResponse`（带更新后的 `avatarUrl`）

### 9.6 GET /api/resources/{id}/download

资源下载代理（支持 Range 请求和 ETag 缓存）。

Query 参数：

| 参数    | 类型              | 说明                 |
| ------- | ----------------- | -------------------- |
| variant | "thumb" \| "opt"? | 缩略图或优化后的变体 |

### 9.7 GET /api/resources/{id}/thumbnail

资源缩略图下载代理。

### 9.8 GET /api/avatars/{id}/download

头像下载代理。

### 9.9 DELETE /api/resources/{id}

删除资源。

成功返回：`200`（空 body）

### 数据结构

#### ResourceResponse

| 字段         | 类型               | 说明                         |
| ------------ | ------------------ | ---------------------------- |
| id           | string (uuid)      |                              |
| memoId       | string?            | 关联 memo                    |
| filename     | string             |                              |
| resourceType | "image" \| "video" |                              |
| mimeType     | string             |                              |
| fileSize     | number             | 字节                         |
| storageType  | string             | "local" \| "r2"              |
| url          | string             | 可访问的下载 URL             |
| thumbnailUrl | string?            | 缩略图 URL（处理完成后提供） |
| metadata     | object             | 元数据（宽高、时长等）       |
| createdAt    | number             |                              |

---

## 10. Bot 模块

`/api/bots/**`、`/api/memos/{id}/bot-replies`、`/api/bot-replies/{id}/**`

### 10.1 GET /api/bots

列出所有 bot。

返回：`Bot[]`

### 10.2 POST /api/bots

创建 bot。

请求体（`CreateBotRequest`）：

```json
{
  "name": "我的助手",
  "description": "一个友好的助手",
  "tags": ["assistant", "friendly"],
  "autoReply": true,
  "avatarUrl": null,
  "model": null,
  "aiConfig": {}
}
```

- `autoReply` 默认为 `true`
- `model` 可选，为空则使用 AI config 默认模型
- `avatarUrl` 可选

成功返回：`201`，响应：`Bot`

### 10.3 GET /api/bots/{id}

获取单个 bot。

返回：`Bot`

### 10.4 PUT /api/bots/{id}

更新 bot。字段均可选。

请求体（`UpdateBotRequest`）：

```json
{
  "name": "新名称",
  "description": "新描述",
  "tags": ["new-tag"],
  "autoReply": false,
  "sortOrder": 1,
  "avatarUrl": null,
  "model": null,
  "aiConfig": {}
}
```

- 传 `null` 可清空 `avatarUrl`、`model`、`aiConfig`

返回：`Bot`

### 10.5 DELETE /api/bots/{id}

删除 bot。

成功返回：`204`（空 body）

### 10.6 PUT /api/bots/reorder

排序 bot。

请求体：

```json
{
  "order": ["bot-uuid-1", "bot-uuid-2", "bot-uuid-3"]
}
```

### 10.7 GET /api/memos/{id}/bot-replies

获取某 memo 的所有 Bot 回复。

返回：`BotReply[]`

每条 BotReply 含 `children`（嵌套回复树）和 `threadCount`（线程总回复数）。

### 10.8 GET /api/bot-replies/{id}/thread

获取 Bot 回复线程完整对话。

- `id` 可以是该线程内任意一条 Bot 回复 ID

返回：`BotThread`

```json
{
  "memoId": "memo-uuid",
  "bot": {
    "id": "bot-uuid",
    "name": "助手名称",
    "avatarUrl": null
  },
  "messages": [
    {
      "id": "msg-uuid",
      "role": "assistant",
      "content": "回复内容",
      "thinkingContent": "思考过程（如有）",
      "resourceIds": [],
      "createdAt": 1700000000000
    },
    {
      "id": "msg-uuid",
      "role": "user",
      "content": "追问内容",
      "resourceIds": ["img-uuid"],
      "createdAt": 1700000000000
    }
  ],
  "latestReplyId": "latest-reply-uuid"
}
```

### 10.9 POST /api/memos/{id}/trigger-replies

手动触发启用自动回复的 Bot 对此 memo 生成回复。使用后台任务并通过 PostgreSQL advisory lock 防止重复并发触发。无需请求体；`botIds` 不作为筛选参数。

成功返回：`202`（空 body）

### 10.10 POST /api/bot-replies/{id}/reply

对 Bot 回复进行追问（或首次对话）。

请求体（`ReplyToBotRequest`）：

```json
{
  "question": "能详细说说吗？",
  "resourceIds": ["img-uuid"],
  "clientRequestId": "4f0c8e1a-7b2d-4c6e-9f3a-1d2b3c4d5e6f"
}
```

- `resourceIds` 可选，用于传入图片等资源
- `clientRequestId` 可选。客户端为每次发送生成稳定 UUID；相同 ID 的重试不会再次生成，而是返回已有回复
- 成功返回 `201`（本次生成完成）；相同 ID 的生成仍在进行时返回 `202`，重复请求返回 `200` 和已有节点
- 线程中的 pending/failed 消息通过 `status` 和 `errorMessage` 暴露

### 数据结构

#### Bot

| 字段        | 类型            | 说明                                |
| ----------- | --------------- | ----------------------------------- |
| id          | string (uuid)   |                                     |
| name        | string          |                                     |
| avatarUrl   | string?         |                                     |
| description | string          |                                     |
| tags        | string[]        |                                     |
| autoReply   | boolean         | 是否自动回复匹配的 memo             |
| sortOrder   | number          | 排序序号                            |
| model       | string?         | 使用的模型名（覆盖 AI config 默认） |
| aiConfig    | object?         | 自定义 AI 配置参数                  |
| createdAt   | number          |                                     |
| updatedAt   | number          |                                     |
| memoryStats | BotMemoryStats? |                                     |

#### BotMemoryStats

| 字段               | 类型    | 说明             |
| ------------------ | ------- | ---------------- |
| totalContextsBuilt | number  | 已构建的上下文数 |
| lastContextAt      | number? | 上次构建时间     |

#### BotReply

| 字段            | 类型          | 说明                                                |
| --------------- | ------------- | --------------------------------------------------- |
| id              | string (uuid) |                                                     |
| memoId          | string (uuid) |                                                     |
| bot             | BotSummary    | 摘要信息                                            |
| content         | string        | 回复内容                                            |
| thinkingContent | string?       | AI 思考过程                                         |
| parentReplyId   | string?       | 父回复 ID（用于构建线程树）                         |
| userQuestion    | string?       | 用户的追问原文                                      |
| revisionNumber  | number?       |                                                     |
| clientRequestId | string?       | 客户端生成的幂等键                                  |
| status          | "pending" \| "completed" \| "failed" | 回复生成状态 |
| errorMessage    | string?       | 失败原因                                            |
| createdAt       | number        |                                                     |
| children        | BotReply[]    | 子回复（嵌套结构）                                  |
| threadCount     | number        | 同 memo、bot、revision 线程的总回复数，包含整条线程 |
| latestReplyId   | string        | 同 memo、bot、revision 线程中最新的回复 ID          |

#### BotThreadMessage

| 字段            | 类型                  | 说明          |
| --------------- | --------------------- | ------------- |
| id              | string (uuid)         |               |
| role            | "user" \| "assistant" |               |
| content         | string                |               |
| thinkingContent | string?               |               |
| resourceIds     | string[]              | 关联的资源 ID |
| clientRequestId | string?               | 客户端幂等键  |
| status          | "pending" \| "completed" \| "failed" | 回复生成状态 |
| errorMessage    | string?               | 失败原因      |
| createdAt       | number                |               |

#### BotThread

| 字段          | 类型               | 说明         |
| ------------- | ------------------ | ------------ |
| memoId        | string (uuid)      |              |
| bot           | BotSummary         |              |
| messages      | BotThreadMessage[] | 线性消息列表 |
| latestReplyId | string             |              |

---

## 11. Memory 模块

`/api/memory/**`、`/api/memos/{id}/memory-contexts`

### 11.1 GET /api/memory/stats

获取向量嵌入统计。

返回：

```json
{
  "totalMemos": 100,
  "indexedMemos": 85
}
```

### 11.2 GET /api/memory/activity

获取内存检索活动日志。

Query 参数：

| 参数  | 类型    | 说明                |
| ----- | ------- | ------------------- |
| limit | number? | 返回条目数，默认 20 |

返回：`MemoryActivityEntry[]`

```json
[
  {
    "id": "log-uuid",
    "botId": "bot-uuid",
    "botName": "助手名",
    "memoId": "memo-uuid",
    "retrievedCount": 5,
    "promptSize": 1234,
    "createdAt": 1700000000000
  }
]
```

### 11.3 GET /api/memory/context

获取指定 memo+bot 的记忆上下文。`retrievedMemos` 为该 bot 已记录的检索结果；`similarMemos` 和 `debug` 为当前重新检索的结果。每个必填标识传一种拼写即可；同时传两种时 snake_case 优先。

Query 参数：

| 参数    | 类型          | 说明                  |
| ------- | ------------- | --------------------- |
| memo_id | string (uuid) | **必填**，兼容 memoId |
| bot_id  | string (uuid) | **必填**，兼容 botId  |
| limit   | number?       | 限制返回的上下文条数  |

返回结构：

```json
{
  "retrievedMemos": [],
  "similarMemos": [],
  "debug": {
    "candidateCount": 0,
    "retrievedMemoIds": [],
    "promptChars": 0
  }
}
```

两个记录数组中的条目含 `id`、`excerpt`、`score`、`reason`、`createdAt`。

### 11.4 GET /api/memos/{id}/memory-contexts

获取某 memo 所有相关联 Bot 的合并上下文。

Query 参数：

| 参数  | 类型    | 说明                      |
| ----- | ------- | ------------------------- |
| limit | number? | 每个 Bot 的上下文条数限制 |

返回：

```json
{
  "contexts": {
    "bot-uuid-1": {
      "retrievedMemos": [/* RetrievedMemoItem[] */]
    },
    "bot-uuid-2": {
      "retrievedMemos": [/* RetrievedMemoItem[] */]
    }
  }
}
```

---

## 12. Sync 模块

`/api/sync/pull`

### 12.1 POST /api/sync/pull

拉取数据变更（基于游标的时间戳同步）。

请求体：

```json
{
  "clientId": "device-unique-id",
  "cursors": {
    "memo": 1700000000000,
    "diary": 1700000000000,
    "resource": 1700000000000,
    "bot": 1700000000000
  }
}
```

`cursors` 以 `updatedAt` 毫秒时间戳为游标，传入已同步到的位置。空对象 `{}` 表示全量拉取。

响应体：

```json
{
  "cursors": {
    "memo": 1700000005000,
    "diary": 1700000005000
  },
  "changes": {
    "memo": {
      "updated": [/* JSON 对象数组 */],
      "deletedIds": ["deleted-uuid"]
    },
    "diary": { "updated": [], "deletedIds": [] },
    "resource": { "updated": [], "deletedIds": [] },
    "bot": { "updated": [], "deletedIds": [] }
  }
}
```

> 每次 pull 每种实体最多查询 200 条变更（包含删除标记）。当前返回游标推进到服务器时间，且未提供截断标记；若积压超过上限，后续 pull 可能跳过未返回的记录。大规模首次同步需核对完整性，见 [已知问题](./known.md)。

---

## 13. Stats 模块

`/api/stats/**`

### 13.1 GET /api/stats/heatmap

获取热力图数据。

Query 参数（必填）：

| 参数      | 类型                | 说明 |
| --------- | ------------------- | ---- |
| startDate | string (YYYY-MM-DD) |      |
| endDate   | string (YYYY-MM-DD) |      |

返回：

```json
{
  "dates": ["2026-01-01", "2026-01-02"],
  "counts": [5, 3],
  "moods": ["joy", null],
  "moodScores": [8, null]
}
```

### 13.2 GET /api/stats/timeline

获取时间线数据。

Query 参数同上。

返回：

```json
{
  "entries": [
    {
      "date": "2026-01-01",
      "moodKey": "joy",
      "moodScore": 8,
      "summary": "日记摘要",
      "memoCount": 5,
      "color": "#ffcc00"
    }
  ]
}
```

### 13.3 GET /api/stats/trends

获取趋势数据。

Query 参数同上。

返回：

```json
{
  "moods": [{ "moodKey": "joy", "count": 10, "percentage": 0.4 }],
  "tags": [{ "tag": "work", "count": 20 }]
}
```

### 13.4 GET /api/stats/summary

获取全量数据计数摘要。`year`、`month` 目前作为整数参数读取，聚合结果为全量计数，当前实现未按月份筛选。

Query 参数（必填）：

| 参数  | 类型   | 说明 |
| ----- | ------ | ---- |
| year  | number |      |
| month | number | 1-12 |

返回：

```json
{
  "totalMemos": 50,
  "totalDiaries": 20,
  "totalResources": 100
}
```

---

## 14. AI 模块

`/api/ai/**`

### 14.1 POST /api/ai/summarize

AI 摘要生成。

请求体：

```json
{
  "content": "需要摘要的长文本"
}
```

响应：

```json
{
  "summary": "生成的摘要"
}
```

### 14.2 POST /api/ai/suggest-tags

AI 标签推荐。

请求体：

```json
{
  "content": "需要打标签的内容",
  "existingTags": ["已有的标签"]
}
```

`existingTags` 可选，已标注的标签将作为 AI 参考。

响应：

```json
{
  "tags": ["推荐标签1", "推荐标签2"]
}
```

---

## 15. Admin 管理 API

`/admin/api/**`

需要管理员权限（通过 Bearer token 鉴权）。

### 15.1 GET /admin/api/health

管理后台健康检查。

返回：

```json
{
  "uptime": "1h 23m",
  "startedAt": 1700000000000,
  "version": "dev",
  "storageType": "local",
  "storageUsed": 12345678,
  "storageUsedFormatted": "11.8 MB",
  "dbSize": 9876543,
  "dbSizeFormatted": "9.4 MB"
}
```

### 15.2 GET /admin/api/stats

获取管理统计数据。

### 15.3 GET /admin/api/activity

管理员活动日志。

Query 参数：

| 参数  | 类型    | 说明         |
| ----- | ------- | ------------ |
| limit | number? | 默认 50      |
| level | string? | 日志级别过滤 |

### 15.4 GET /admin/api/config

获取服务配置（安全信息脱敏）。

```json
{
  "port": 8080,
  "storageType": "local"
}
```

### 15.5 GET /admin/api/ai-config

获取 AI 配置：`bot` 为当前登录管理员的用户对话配置，`embedding` 为服务端共享嵌入配置。

```json
{
  "bot": {
    "key": "bot",
    "provider": "openai",
    "baseUrl": "https://api.openai.com/v1",
    "apiKey": "****demo",
    "model": "gpt-4o",
    "temperature": 0.7,
    "maxTokens": 4096,
    "timeoutSeconds": 30,
    "supportsVision": true,
    "supportsThinking": false,
    "embeddingDim": null,
    "updatedAt": 1700000000000
  },
  "embedding": {
    "key": "embedding",
    "provider": "openai",
    "baseUrl": "https://api.openai.com/v1",
    "apiKey": "****demo",
    "model": "text-embedding-3-small",
    "temperature": null,
    "maxTokens": null,
    "timeoutSeconds": null,
    "supportsVision": false,
    "supportsThinking": false,
    "embeddingDim": 1536,
    "updatedAt": 1700000000000
  }
}
```

### 15.6 PUT /admin/api/ai-config/{key}

更新 AI 配置。`{key}` 为 `bot` 或 `embedding`。

请求体（`ServerAiConfigPayload`）：

```json
{
  "provider": "openai",
  "baseUrl": "https://api.openai.com/v1",
  "apiKey": "sk-...",
  "model": "gpt-4o",
  "temperature": 0.7,
  "maxTokens": 4096,
  "timeoutSeconds": 30,
  "supportsVision": true,
  "supportsThinking": false,
  "embeddingDim": null
}
```

### 15.7 POST /admin/api/clear-cache

清除缓存。

```json
{ "message": "Cache cleared" }
```

### 15.8 POST /admin/api/backfill-memory

回填向量嵌入（为尚未嵌入的 memo 生成 embedding）。

```json
{ "message": "Backfill completed" }
```

### 15.9 GET /admin/api/settings

获取应用设置。

```json
{
  "autoTagEnabled": true,
  "autoSummaryEnabled": false,
  "autoDiaryEnabled": true,
  "autoDiaryMinMemos": 2,
  "autoDiaryMinChars": 150,
  "appTimezone": "Asia/Shanghai"
}
```

### 15.10 PUT /admin/api/settings

更新应用设置。

请求体同 `GET /admin/api/settings` 返回格式。

校验规则：

- `autoDiaryMinMemos` >= 1
- `autoDiaryMinChars` >= 1
- `appTimezone` 必须为合法 IANA 时区（如 `Asia/Shanghai`、`America/New_York`）

---

## 16. 关键数据结构

### 16.1 PaginatedResponse\<T\>

```json
{
  "items": [],
  "total": 100,
  "page": 1,
  "pageSize": 20,
  "totalPages": 5
}
```

### 16.2 ApiError

```json
{
  "error": "400 Bad Request",
  "message": "Invalid input: ..."
}
```

---

## 17. AI 图片输入与资源鉴权约定

该约定服务于 Bot 伴侣系统的 AI 评论/追问能力。

### 17.1 客户端传参原则

- AI 评论/追问接口只接收 `resourceIds`，不接收图片下载 URL。
- `resourceIds` 必须是当前用户有权限访问的资源。
- 仅 `resourceType=image` 的资源可进入 AI 视觉输入。
- 视频资源、头像资源暂不作为 AI 评论图片输入。

### 17.2 服务端转交原则

`GET /api/resources/{id}/download` 需要 Bearer 鉴权，AI Provider 不能直接访问该地址。服务端必须先校验资源权限，再通过内部存储层读取图片，并由 Provider Adapter 转换为对应格式：

- Provider 支持 inline image：传 base64 / data URL。
- Provider 支持文件上传：上传到 Provider 后传文件 ID。
- Provider 只支持 URL：生成短时、一次性、不可枚举的临时 URL。

严禁向 AI Provider 发送以下内容：

- `/api/resources/{id}/download` 原始业务 URL
- 用户 `Authorization` Header
- Cookie / Refresh Token
- 内部对象存储路径或长期公开 URL

### 17.3 校验与限制

- 支持 MIME：`image/jpeg`、`image/png`、`image/webp`
- 默认单次最多 4 张图片
- 默认单张最大 10MB
- 超限、无权限、非图片资源返回 `400` 或在异步初始回复中静默忽略

---

## 18. 环境变量（接口行为相关）

- `PORT`：服务端口（默认 `8080`）
- `JWT_SECRET`：JWT 签名密钥（必填）
- `STORAGE_TYPE`：`local` / `r2`
- `LOCAL_STORAGE_PATH`：本地存储目录
- `R2_ENDPOINT`、`R2_BUCKET`、`R2_ACCESS_KEY_ID`、`R2_SECRET_ACCESS_KEY`：R2 配置
- `ADMIN_USERNAME`、`ADMIN_PASSWORD`：启动时自动确保管理员账号存在
- `HTML2LLM_URL`：网页内容提取服务地址（Clip 功能使用）
- `MCP_ALLOW_PRIVATE_URLS`：设为 `true` 时 MCP 服务器可使用 http 和内网地址，仅用于本地开发（默认关闭）

## 18. 用户 AI 配置

### GET /api/ai-config

返回当前用户 AI 配置，`apiKey` 是脱敏字符串。未设置时返回 `404`。

### PUT /api/ai-config

必填字段：`provider`、`baseUrl`、`apiKey`、`model`。可选：`temperature`、`maxTokens`、`timeoutSeconds`、`supportsVision`、`supportsThinking`。返回 `200` 和脱敏后的配置。客户端提交实际密钥，文档与测试不得包含真实凭证。

### DELETE /api/ai-config

删除当前用户配置，返回 `204` 空响应。

## 19. 管理员用户接口

全部需要管理员 token。

| 方法与路径                              | 请求或查询                                      | 成功响应                          |
| --------------------------------------- | ----------------------------------------------- | --------------------------------- |
| GET /admin/api/users                    | page 默认 1，page_size 默认 50（兼容 pageSize） | 200；users、total、page、pageSize |
| POST /admin/api/users                   | username、password                              | 201；托管用户                     |
| PATCH /admin/api/users/{id}             | 可选 isActive、role、resetPassword              | 200；更新后的用户                 |
| GET /admin/api/users/{userId}/ai-config | 用户 UUID 路径参数                              | 200；脱敏后的 AI 配置             |
| PUT /admin/api/users/{userId}/ai-config | 同管理员 AI 配置请求字段                        | 200；脱敏后的 AI 配置             |

托管用户字段：`id`、`username`、`avatarUrl`、`role`、`isActive`、`mustChangePassword`、`createdAt`、`updatedAt`。

## 20. Bot 回复与记忆边界

- 首次回复和追问共享通用表达规则，使用指令式约束，包含零条 few-shot 对话示例。
- 日常分享采用简短回应；求建议或复杂问题按需展开。角色称呼、语气和幽默来自用户设置。
- 对比句用于具体纠正或有效差异；避免固定反转、空泛升华、替用户判断隐藏动机和编造行为。
- 追问优先回答最新消息，并支持纠正前文。
- 记忆前缀包含记录日期和记录标识。共同话题不自动代表同一人物或事件；旧状态不自动代表当前状态。
- 通用规则与公开测试仅含通用约束和虚构数据。实际记录只在所属用户的运行时请求上下文中使用。
- 手动触发和 memo 写入产生的新回复使用当前规则，已存储的历史回复保留原文。

## 21. OpenAPI 维护

规范源文件：`server-go/internal/httpapi/openapi.json`（OpenAPI 3.1）。运行 Go 服务后可通过 `GET /openapi.json` 下载；接口在本次源码中新增，需要部署包含该文件的新版镜像后才可在运行服务访问。

规范覆盖健康检查、认证、全部业务和管理 API，以及 GET 对应的 HEAD。管理后台 HTML 和静态资源作为页面路由单独维护。

更新路由或 DTO 时同步更新规范，再运行：

```bash
cd server-go
go test ./internal/httpapi -run TestOpenAPI
go test ./...
```

回归检查验证规范引用、操作 ID、鉴权边界、必填路径参数、DTO 字段以及实际注册路由覆盖。鉴权中间件拒绝保留纯文本响应，文件下载支持 ETag、单区间 Range 和 304/206/416。

## 22. Agent 工具（MCP 服务器、Skill 与 Bot 能力）

`/api/mcp-servers/**`、`/api/skills/**`、`/api/bots/{id}/capabilities`

Bot 在对话（`POST /api/conversations/{id}/chat`）中可以调用工具。能力分三类：内置工具、用户自己的远程 MCP 服务器（Streamable HTTP）和上传的 Skill。每个 bot 单独授权；没有能力记录的 bot 按原方式直接回复。所有接口只操作调用者自己的数据，访问其他用户的资源返回 `404`。

### 22.1 GET /api/mcp-servers

列出 MCP 服务器。

返回：`MCPServer[]`

### 22.2 POST /api/mcp-servers

添加 MCP 服务器。

请求体（`MCPServerRequest`）：

```json
{
  "name": "docs",
  "url": "https://mcp.example.com/mcp",
  "headers": { "Authorization": "Bearer <token>" },
  "enabled": true
}
```

- `url` 必须使用 https 并指向公网地址；拨号时对 DNS 解析结果再次校验，解析到内网、回环、链路本地或 CGNAT 地址的请求会被拒绝。凭据放在 `headers` 中。
- `headers` 的值加密存储（AES-GCM，密钥由 `JWT_SECRET` 派生），响应只返回 `headerNames`。
- `enabled` 默认为 `true`。启用的服务器创建后立即连接一次并缓存工具列表；连接失败记录在 `lastError`，请求本身仍然成功。
- 每个用户最多 20 个服务器，每个服务器最多 16 个请求头；同一用户下名称唯一，重名返回 `409`。

成功返回：`201`，响应：`MCPServer`

### 22.3 PUT /api/mcp-servers/{id}

更新 MCP 服务器。请求体同 `MCPServerRequest`，所有字段可选：

- `name`、`url` 为空时保留原值；`headers` 出现时整体替换已存的请求头。
- 修改 `url` 会清空缓存的工具列表。`url` 或 `headers` 变化、或从停用改为启用时，服务端重新拉取工具列表。

响应：`MCPServer`

### 22.4 DELETE /api/mcp-servers/{id}

删除 MCP 服务器，同时移除所有 bot 对它的授权。成功返回 `204`。

### 22.5 POST /api/mcp-servers/{id}/refresh

重新连接服务器并刷新工具列表（超时 20 秒）。失败时保留上次成功的工具列表并更新 `lastError`。

响应：`MCPServer`

### 22.6 GET /api/skills

列出 Skill，列表项不含 `body`。

返回：`Skill[]`

### 22.7 POST /api/skills

上传 Skill。同名 Skill 会被替换：`version` 加一，保留原来的 `enabled`，参考文件整体替换。

请求体（`UploadSkillRequest`）：

```json
{
  "markdown": "---\nname: weekly-review\ndescription: 帮用户整理一周记录\n---\n按日期回顾本周 memo……",
  "files": [{ "path": "reference/template.md", "content": "……" }]
}
```

- `markdown` 是 SKILL.md：以 YAML frontmatter 开头，包含 `name` 和 `description`，frontmatter 之后是指令正文。
- `name`：1-64 个小写字母或数字，用单个连字符连接；`description`：1-1024 个字符。
- SKILL.md 不超过 64 KB；参考文件最多 32 个，单个不超过 256 KB，合计不超过 1 MB；路径为相对路径，不超过 200 个字符，使用 `/` 分隔。
- 文件均为 UTF-8 文本，服务端只存储和读取，脚本文件不会执行。
- 每个用户最多 100 个 Skill。

成功返回：`201`，响应：`Skill`（含 `body`）

### 22.8 GET /api/skills/{id}

获取 Skill，含 `body`。

响应：`Skill`

### 22.9 PATCH /api/skills/{id}

启用或停用 Skill。请求体：`{ "enabled": false }`，`enabled` 必填。

响应：`Skill`

### 22.10 DELETE /api/skills/{id}

删除 Skill 及其文件，同时移除所有 bot 对它的授权。成功返回 `204`。

### 22.11 GET /api/bots/{id}/capabilities

返回可授权的全部能力和 bot 当前已选的能力。

响应：`BotCapabilities`

### 22.12 PUT /api/bots/{id}/capabilities

整体替换 bot 的能力。

```json
{
  "capabilities": [
    { "kind": "builtin", "ref": "search_memos" },
    { "kind": "mcp", "ref": "<MCP 服务器 id>" },
    { "kind": "skill", "ref": "<Skill id>" }
  ]
}
```

- 每个引用必须是内置工具名，或调用者自己的 MCP 服务器、Skill 的 id，否则返回 `400`。
- 重复项自动去重；最多 64 项；传空数组即移除全部能力。

响应：`BotCapabilities`

### 22.13 运行时行为

- 内置工具：`search_memos`（按语义和关键词搜索 memo，可按日期过滤）、`read_memo`（按 id 读取 memo 全文）、`read_diary`（读取某天的日记摘要和心情）。
- Skill：系统提示列出已授权且启用的 Skill 名称和描述；模型调用 `load_skill` 读取指令和文件列表，调用 `read_skill_file` 读取参考文件。
- MCP 工具以 `{服务器名}__{工具名}` 暴露给模型（只保留字母、数字、`_`、`-`，最长 64 个字符，重名追加序号），描述前缀为 `[服务器名]`。只有启用的服务器参与运行。
- MCP 会话在首次调用时建立，运行结束时关闭。单次工具调用超时 60 秒；输出最长 16000 个字符，图片内容以占位文本代替。
- 系统提示要求模型把工具结果当作参考信息使用。
- 加载工具失败时服务端记录警告，bot 以无工具方式继续回复。

### 数据结构

#### MCPServer

| 字段        | 类型          | 说明                               |
| ----------- | ------------- | ---------------------------------- |
| id          | string (uuid) |                                    |
| name        | string        |                                    |
| url         | string        |                                    |
| headerNames | string[]      | 已存请求头的名称（值只写不读）     |
| enabled     | boolean       |                                    |
| tools       | MCPTool[]     | 最近一次成功检查得到的工具列表     |
| lastError   | string?       | 最近一次检查的错误，成功时为 null  |
| checkedAt   | number?       | 最近一次检查时间                   |
| createdAt   | number        |                                    |
| updatedAt   | number        |                                    |

#### MCPTool

| 字段        | 类型    | 说明                 |
| ----------- | ------- | -------------------- |
| name        | string  |                      |
| description | string  |                      |
| inputSchema | object? | 工具参数 JSON Schema |

#### Skill

| 字段        | 类型                             | 说明                       |
| ----------- | -------------------------------- | -------------------------- |
| id          | string (uuid)                    |                            |
| name        | string                           |                            |
| description | string                           |                            |
| enabled     | boolean                          |                            |
| version     | number                           | 每次同名上传加一           |
| files       | { path: string, size: number }[] | 参考文件列表（不含内容）   |
| body        | string?                          | SKILL.md 正文，详情和上传时返回 |
| createdAt   | number                           |                            |
| updatedAt   | number                           |                            |

#### BotCapabilities

| 字段     | 类型                                                                       | 说明             |
| -------- | -------------------------------------------------------------------------- | ---------------- |
| builtins | { name, description }[]                                                    | 可用的内置工具   |
| servers  | { id, name, enabled, toolCount, lastError }[]                              | 用户的 MCP 服务器 |
| skills   | { id, name, description, enabled }[]                                       | 用户的 Skill     |
| selected | { kind: "builtin" \| "mcp" \| "skill", ref: string }[]                     | bot 已授权的能力 |
