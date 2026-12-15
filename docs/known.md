# 已知问题

> 更新时间：2026-12-02

## 服务端

- 媒体派生已改为 `resource_jobs` 持久化任务 + 后台 worker；上传请求不再同步执行 ffmpeg/图像处理，缺失派生按需入队。
- Go 服务端已完成生产切流，当前部署为 `v1.1.0`。
- 查询参数与分页默认值按接口区分，兼容拼写见 [API 文档](./server-api.md) 和 [OpenAPI](../server-go/internal/httpapi/openapi.json)。
- 缺少可用查询向量时，语义搜索使用关键词结果；缺少 memo 嵌入时，相关记忆检索会使用近期记录。
- 同步每种实体查询上限为 200 条，返回游标直接推进到服务器时间；积压超限时可能漏拉后续记录，可靠分页仍需修复（见 changelog 的遗留项）。

## 移动端

- 图片在某些 Android 设备上加载慢（调查中，需要具体设备与样例复现）。
- 移动端自动化测试覆盖仍需完善（不影响当前功能）。

## 跨平台

- iOS 已完成适配测试，待加入 Apple Developer Program（外部账号/审核流程，非代码问题）。

## 已修复历史

- Bot 自动回复已改为朋友圈评论体（英文 prompt + 社交角色，无 few-shot）；去 AI 味规范来自 blader/humanizer v5.0.0。
- ✅ 业务时间单位已统一为 Unix 毫秒；JWT `exp`/`iat` 保持 Unix 秒；历史 users/user_ai_configs/app_settings 秒值已迁移。
- ✅ 生产 AI 调用失败：`mosaic-server` 容器 DNS 仍指向宿主机已失效的 `127.0.0.53`，导致容器内无法解析 `api.ppio.com`；已在 compose 中固定 `223.5.5.5` / `1.1.1.1` 并重建容器，embedding 与 bot 自动回复恢复。
- ✅ `/openapi.json` 已随 `v1.1.0` 镜像部署，公网可访问。
- ✅ 相关记忆检索候选门控已优化：保留 0.55 语义阈值，新增标签相关通道（`tag_overlap >= 0.5` 且 `semantic >= 0.35`），benchmark Recall@5 从 0.5 提升到 1.0。
- ✅ 离线 SQLite `ai_summary` 字段已补全：`memos` 表新增 `ai_summary` 与 `revision_count`（`user_version = 2`），本地读写与同步映射已对齐。
- ✅ 服务端时区已通过 dashboard 配置化（字段为 `appTimezone`）
- ✅ `vision_enabled` 字段已从数据库、服务端、前端类型中移除（migration: `20260424120003_drop_bot_vision_enabled.sql`）
- ✅ `bot_replies.thinking_content` 字段已添加（migration: `20260424120002_add_bot_reply_thinking.sql`）
- ✅ 服务端 Bot CRUD 已实现（`/api/bots` 完整 CRUD + `/api/memos/{id}/trigger-replies` + 追问）
- ✅ 移动端 Bot CRUD 类型已对齐（无 `visionEnabled`）
- ✅ Memo 修订历史、主题精简、UI/UX 重构已合并（squash merge）
