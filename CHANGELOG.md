# Changelog

## 2026-12-17 — v1.2.0 聊天页交互升级

- 发送后消息停在页头下方，回复在它下面展开；只有键盘弹出等布局变化才会让列表跟到底部。
- 往上翻后出现「回到最新消息」按钮。
- 回复结束后可以复制，最后一条回复可以重新生成；长按自己发的消息可以复制。
- 思考过程显示在回复上方：思考时是「思考中」，结束后折叠为「已思考」，点开查看全文。

## 2026-12-17 — v1.1.9 聊天页只显示一个回复中提示

- 修复发送消息后同时出现两个「回复中」加载提示：列表底部的提示只在助手消息出现前显示，之后由助手消息自身显示，直到收到文字或思考内容。

## 2026-12-17 — v1.1.8 聊天页短对话从顶部显示

- 修复消息少于一屏时对话被压到输入框上方：短对话从顶部往下排，长对话打开时仍停在最新消息，停在底部时跟随新内容滚动，与 IM 应用一致。
- 服务器地址请改为 `https://m.cyni.top`（`cyncyn.xyz` 已停用）。

## 2026-12-17 — server-v1.2.1 域名迁移到 cyni.top

- `cyncyn.xyz` 停用，服务入口改为 `https://m.cyni.top`；移动端和管理后台在设置里把服务器地址改为新域名即可，数据库中的资源地址均为相对路径，无需迁移。
- `HTML2LLM_URL` 默认值改为 `https://html2llm.cyni.top`（Go 服务端、Rust 参考实现、`.env.example` 和文档同步）。
- 旧的 `m.cyncyn.xyz` 绝对地址仍会被客户端改写到当前服务器地址。

## 2026-12-17 — v1.1.7 / server-v1.2.0 流式 Bot 对话 + Bot 工具（MCP 服务器、Skill）

### 流式 Bot 对话

- Bot 回复改为会话模型：新增会话、消息和 run 表，旧 `bot_replies` 在迁移时回填到会话；旧的 bot-replies、thread、reply、trigger-replies 接口和写 memo 后的自动回复改由会话驱动，接口保持兼容。
- 生成任务通过 River 队列在服务端执行，支持停止、服务关闭时标记中断和卡住任务的救援；回复按 AI SDK UI Message Stream v1 以 SSE 推送，断线后可从事件日志续传，响应带 `X-Accel-Buffering: no`。
- 新增会话接口（打开会话、消息列表、发送、续传、取消）以及用户通知流 `/api/stream`。
- 移动端新增独立聊天页 `/chat/[conversationId]`：`useChat` 流式显示、LegendList 列表、enriched-markdown 渲染、图片附件、停止生成；memo 页根据 run 通知实时刷新 bot 回复，回复卡片渲染 markdown。浅色主题代码块配色与主题一致。

### Bot 工具

- Bot 对话支持工具调用：内置 `search_memos`、`read_memo`、`read_diary`，用户的远程 MCP 服务器（Streamable HTTP），以及上传的 Agent Skill（`load_skill` / `read_skill_file`）。
- 新增 `/api/mcp-servers`、`/api/skills`、`/api/bots/{id}/capabilities` 接口；每个 bot 单独授权，没有授权的 bot 按原方式回复。
- 管理后台新增「工具」页（MCP 服务器、Skill 的增删改、启停、重新连接和查看），机器人列表新增「工具」按钮，为每个 bot 选择内置工具、MCP 服务器和 Skill。
- `packages/api` 新增 `agentToolsApi` 及类型，`ApiClient` 新增 `patch`。
- MCP 请求头用 AES-GCM 加密存储，响应只返回请求头名称；MCP 地址要求 https 和公网地址，拨号时校验 DNS 解析结果。`MCP_ALLOW_PRIVATE_URLS=true` 供本地开发使用。
- 新增迁移 `20261217090000_add_agent_tools.sql`（`mcp_servers`、`skills`、`skill_files`、`bot_capabilities`）。
- OpenAPI 规范、路由清单测试、HTTP 路由测试和 PostgreSQL 存储集成测试覆盖新接口。

## 2026-12-16 — v1.1.6 Android 恢复 RN 组件 + 日记心情背景 + 离线状态机

- Expo UI 只在 iOS 使用，Android 恢复迁移前的 React Native 组件（含 `@gorhom/bottom-sheet`、`react-native-pager-view`、`@react-native-masked-view/masked-view`）。
- 修复 Android 点按钮中间无响应；修复关闭系统动画时主题选择页空白。
- 日记页心情背景铺满全屏（含状态栏），去掉中间暗带。
- iOS 使用原生 Tab（Liquid Glass）；离线优先的连接状态机与持久化写队列。
- memo 详情页三点菜单阴影修复；旧主机 URL 重写到当前 API 地址。

## 2026-12-16 — Expo UI 仅用于 iOS，Android 恢复 RN 组件

- Expo UI 控件按平台拆分：`X.ios.tsx` 保留 Expo UI（SwiftUI），`X.tsx` 恢复迁移前的 React Native 实现给 Android 使用。涉及 `Button`、`Input`、`SwitchBtn`、`DatePickerSheet`、`SlidingSegmentedControl`、`MoodDragBar`、`ArchiveDialog`、`SearchFilters`。
- pager、masked view、bottom-sheet provider 改走 `lib/native/*` 平台封装：iOS 用 `@expo/ui/community/*`，Android 用 `react-native-pager-view`、`@react-native-masked-view/masked-view`、`@gorhom/bottom-sheet`（重新加回依赖）。
- 修复 Android 上点按钮中间没反应：Compose `ExpoButton` 会抢走外层 `Pressable` 的点击，恢复 RN `Button` 后解决；Android `Button` 保留 `testID` 供 E2E 使用。
- 修复系统关闭动画（减少动态效果）时主题选择页卡片不显示：此时跳过 `FadeInUp` 入场动画。
- `expo-ui-migration.test.js` 改为校验 `@expo/ui` 只出现在 iOS 平台文件中。

## 2026-12-16 — memo 详情页三点菜单阴影修复

- memo 详情页右上角三点菜单改回自研 `Modal` 弹出菜单：iOS 26 系统 `Menu` 的阴影只有左右两侧可见、上下被裁掉。
- 菜单面板去掉 `overflow: hidden`，阴影改用居中的 `shadowOffset { width: 0, height: 0 }`（沿用 `theme.shadows.medium` 的色值/模糊/透明度），四边阴影对称；菜单项 icon 也随之恢复。
- `expo-ui-migration.test.js` 去掉 `HeaderActionMenu` 的 `@expo/ui/community/menu` 断言，新增 `components/ui/headerActionMenu.test.js`。

## 2026-12-16 — Offline-first connectivity state machine

- Core connectivity logic is now a pure state machine separating device network state from server reachability; it covers online, degraded, offline, reconnecting and auth-expired states, backoff, retry, foreground and recovery events.
- expo-network and AppState feed the state machine; health probes use exponential backoff and stop when the device is offline or the session is expired.
- App shell renders a non-blocking, actionable `ConnectionBanner`; lists show a dedicated offline-without-cache empty state; write screens retain drafts/offline edits with explicit queue copy instead of silently disabled inputs.
- Auth expiry is wired from real 401 paths through `apiClient.onAuthFailed` and the shared `useErrorHandler`, so the auth-expired banner state is reachable in the app.
- Offline reads report cache/stale/error classification through the real `withOfflineFallback` path.
- Durable SQLite write queue with idempotency key, backoff and reconnect flush; memo create/update/delete queue locally when offline.
## 2026-12-15 — v1.1.5 Expo UI 原生控件迁移 + Maestro E2E

- 移动端控件迁移到 Expo UI 58.1.2：BottomSheet / PagerView / MaskedView 三个 drop-in，DatePickerSheet / HeaderActionMenu / SlidingSegmentedControl / MoodDragBar 四个等价原生控件，以及 Button / Input / SwitchBtn 三个 universal 封装。
- 新增 Maestro E2E 脚手架：3 条默认 smoke flow、1 条需要后端与账号的登录 flow、EAS `e2e-test` profile 与 Android/iOS workflow；`bun run e2e` / `bun run e2e:smoke` / `mobile:e2e` 脚本可用。
- 补齐稳定 testID，并为视觉回归修复 Button 双层胶囊/文字裁切、SegmentedControl 深色选中块、设置页 Switch 未右对齐等问题；重构前后主要屏幕内容层像素差异为 0–0.43%。
- 验证：typecheck 通过，`bun test` 19 pass / 0 fail，iOS export 两次成功；iPhone 17 Pro Simulator 上 Maestro 3/3 smoke 与线上实例登录 flow 通过。
- docs 新增 `expo-ui-migration-experiment.md`、`e2e-testing.md`、`ui-visual-regression.md`。

## 2026-12-15 — v1.1.4 参考记录展开内容对齐

- 参考记录 `ExpandablePanel` 展开内容补上 16px 左右 padding，与入口行和 memo 正文对齐，不再贴边。
- 无行为变化。

## 2026-12-15 — v1.1.3 参考记录使用 ExpandablePanel 内联展开

- memo 详情页的“参考记录”从每个 BotReplyCard 的独立按钮收拢为 memo 级单入口（`BookOpen` icon + 参考记录 · N 条 + `ChevronRight`），点击用现有 `ExpandablePanel` 在 memo 内展开参考记录列表（按 memo 去重）；移除 v1.1.2 的 Modal/Bottom Sheet。
- `BotReplyCard` 不再渲染 `MemoryContextPanel` 和 per-bot `useMemoryContext` 查询；复用 `useMemoMemoryContexts` 一次取回全部 context。
- “心路历程”改为共享 `ThinkingDisclosure`：沿用原 `ExpandablePanel` 的 220ms 高度渐变展开动画，无背景卡片、无 border；11px 行内 trigger（`Lightbulb`/`ChevronDown` icon，无 emoji），12px 文本 maxHeight 240。
- `BotThreadSheet` 同步使用共享 `ThinkingDisclosure`；新增 `countUniqueReferences` 去重 helper 及 2 个单测。
- 移动端 `bun test` 11 pass、`tsc`/lint 通过。

## 2026-12-15 — Bot 回复改为朋友圈评论体（英文 prompt）

- 自动回复从“AI 对 memo 做总结”改成“朋友在朋友圈评论”：新增 `momentsCommentRules`，必须 1-2 句、只接一个细节/情绪、禁止总结/分析/建议/复盘和“信息量/信号/流程”等分析词。
- 所有 bot prompt 统一为英文；新增 10 个社交评论角色（reaction/tease/care/praise/catch up/relate/curious/joke/short reaction/remember），替换旧的 insight/observation/reframe/scene 分析角色。
- 不添加 few-shot 示范，只保留约束，避免固定句式导致新的同质化。
- 内置 blader/humanizer v5.0.0 的 26 类去 AI 味规范与许可：`server-go/third-party/humanizer/SKILL.md`、`LICENSE`，prompt 规则引用其约束。
- 线程追问改为短 IM 聊天体（`threadChatRules`）；Go 生产与 Rust 参考实现同步。
- A/B（9 bots，真实 memo）：mean chars 83 → 14.2，summary-term rate 0.667 → 0.111，long reply rate 0.778 → 0，comment-marker rate 0.111 → 0.556；证据 `server/benchmarks/bot_comment_ab.json`。
- 生产实测（同一 memo，9 bots）：mean chars 83 → 15，summary-term rate 0.667 → 0，long rate 0.778 → 0，advice rate 0.222 → 0；证据 `server/benchmarks/bot_comment_production_after.json`。

## 2026-12-11 — 业务时间戳统一为 Unix 毫秒

- Go 生产服务端和 Rust 参考服务端的所有业务时间字段统一为 Unix epoch milliseconds：memo、diary、resource、bot、reply、sync、user、user_ai_config、app_settings。
- JWT `exp`/`iat` 继续使用 Unix seconds（协议标准）；`diaries.date`、`target_date`、`diary_date` 继续使用 `YYYY-MM-DD` date 字符串。
- 新增迁移 `20261204110000_unify_timestamp_units.sql`（Go goose + Rust 原始版本），把历史 `users`、`user_ai_configs`、`app_settings`、`server_ai_configs` 的秒值幂等转换为毫秒。
- 移动端 API 类型/格式化继续按 Unix milliseconds 处理；`docs/server-api.md` 增加单位说明。
- 新增断言：user 管理 API 返回毫秒时间戳，JWT `exp` 仍为秒；Go 全量测试、`-race`、迁移 parity 和 Rust 全量测试通过。

## 2026-12-11 — 媒体派生改为持久化任务 + 后台 worker

- 上传路径只保存原文件并事务性写入 `resource_jobs`，不再在 HTTP 请求里同步生成视频缩略图，也不再 fire-and-forget 启动派生 goroutine。
- 新增资源任务表（Go goose + Rust 原始迁移，PK 为 `resource_id + job_type`），后台 worker 用 `FOR UPDATE SKIP LOCKED` 领取，按类型生成图片/视频缩略图、optimized 和图片 AI 描述。
- 失败任务记录 `last_error`、`attempts`，指数退避重试，达到上限进入 `failed`；重复入队/重复执行/并发 worker 通过唯一键、原子 metadata merge 和 `SetAIDescription` 空值保护保持幂等。
- 下载路径只读取已有派生；缺失时回退原文件并投递任务，不在请求内执行 ffmpeg/图像处理。
- 新增 service 单测、真实 PostgreSQL integration 测试、迁移 parity、全量 `go test ./...` 与 `-race` 证据；不引入任何外部消息队列。
- 生产链路建议：先以 DB job + 进程内 worker 运行；多实例、视频转码或高并发需求出现后再替换消费端为 Redis Streams/SQS/Asynq。

## 2026-12-04 — v1.1.1 单图自适应展示

- 单图改为宽度固定、高度按图片宽高比自适应：宽图完整显示，不裁两侧。
- 长图设置最大高度：普通长图 `contain` + 主题背景；极长图使用顶部对齐的 `cover` 预览 + “长图”标记，点击进入全屏。
- 多图保持等宽网格（2 图 150 高、3+ 图方形），避免破坏 feed 节奏。
- 资源 `metadata.width/height` 已接入；缺失时用 `expo-image` `onLoad` 尺寸回填。
- 新增 `mediaLayout` 纯函数与 6 个单测；移动端 `bun test` 9 pass、`tsc`/lint 通过。

## 2026-12-02 — AI 可用性修复 + RAG 检索质量优化

### 1. 修复的问题

#### 1.1 生产 AI 突然不可用（DNS）

- **现象**：移动端和 bot 自动回复都拿不到结果，但 `mosaic-server` 进程健康、数据库正常，`/health` 返回 200；7 天内服务器没有收到任何新的 bot 回复请求。
- **根因**：`mosaic-server` 容器创建于 5 周前，容器内 `/etc/resolv.conf` 的 Docker 嵌入式 DNS 仍把外部查询转发给宿主机旧的 `127.0.0.53`；宿主机现在实际使用 `223.5.5.5 / 1.1.1.1`。容器内 `api.ppio.com` 解析失败（`Temporary failure in name resolution`），所有 embedding 和 chat 调用在后台生成阶段失败，而 `domain.Internal` 又把真实原因包装成泛化的 `Internal server error`，所以日志里看不到 provider 的 HTTP 细节。
- **修复**：在 Seoul 的 `docker-compose.yml` 中为 `mosaic-server` 固定 `dns: [223.5.5.5, 1.1.1.1]`，并重建容器（保留原 compose 备份 `docker-compose.yml.bak-2026-12-02`）；同样的 `dns` 配置已写入仓库的 `server/docker-compose.yml`，避免后续部署回归。
- **验证**：容器内 `getent hosts api.ppio.com` 正常；新建测试 memo 后 `memo_embeddings` 写入 4096 维真实向量，8 个 `auto_reply` bot 的回复全部 `completed`，日志无错误。
- **建议的后续可观测性改进**：`domain.Error.Error()` 目前只返回通用 message，日志应打印 `Unwrap()` 后的 cause，否则 provider 的 HTTP 状态和响应体不会出现在日志里。本次没有改错误封装，避免影响对外错误契约。

#### 1.2 移动端离线 SQLite 缺少 `ai_summary`

- `mobile/lib/storage/database.ts` 的本地 `memos` 表新增 `ai_summary TEXT` 与 `revision_count INTEGER NOT NULL DEFAULT 1`，并加入 `user_version = 2` 的增量迁移。
- `mobile/lib/storage/repositories.ts` 的 `upsertMemo`、`upsertMemos`、`applyPulledMemos` 和两个行映射函数已读写这两个字段，离线/同步路径不再丢失 AI 摘要与修订号。

#### 1.3 `/openapi.json` 部署验证

- `v1.1.0` 镜像已部署到 Seoul，`/openapi.json` 可访问并包含 `clientRequestId` 等新契约；`docs/known.md` 已把该项移入“已修复历史”。

#### 1.4 `docs/known.md` 遗留项

- 已修复并记录：AI 容器 DNS、离线 `ai_summary`、`/openapi.json` 部署。
- 明确保留为遗留/非代码项：同步 200 条游标限制、部分 Android 设备图片加载慢、iOS Apple Developer Program、移动端自动化覆盖。详见第 6 节。

### 2. 当前 RAG 流程（优化前）

Rust 参考实现（`server/src/services/`）与 Go 生产实现保持同一套行为：

- **索引单元**：一条 memo 生成一个 embedding，不做 chunk 切分；source text 为 `summary + content（最多 500 字符）+ tags`。
- **HybridSearchService**：关键词腿用 `ILIKE` 匹配 content/tags（命中即 1.0，无词频权重），语义腿用 pgvector 余弦相似度（阈值 0.4，最多 50 条），融合公式 `0.6 * semantic + 0.4 * keyword`，再按 `final_score < 0.2` 过滤。
- **MemoryRetrievalService**：取最近 30 天内最多 30 个候选，按 `0.55 * semantic + 0.25 * recency + 0.20 * tag_overlap` 排序；候选必须通过 `semantic >= 0.55` 的硬阈值。

### 3. 现代 RAG 架构研究结论

调研来源包括 InfoQ 的 RAG 架构实践、Microsoft Azure RAG 架构指南、LlamaIndex 生产 RAG 指南、NVIDIA Enterprise RAG/Agentic RAG、Qdrant 混合检索教程，以及 arXiv 的检索评估论文。结论：

- **完整分层**：Ingestion → 解析/清洗 → Chunking → Chunk enrichment（summary、keywords、metadata）→ Embedding → Hybrid index → Retrieval → Fusion/Rerank → Generation → Evaluation。
- **Chunking**：段落/结构感知切分通常优于固定字符切分；语义切分收益不稳定且索引成本高；small-to-big（父文档）在“检索要小、生成要大”时有效。对个人日记这种短文本，当前“一条 memo 一个向量”是合理起点，暂不引入 chunking。
- **混合检索与融合**：BM25/关键词与向量分数的量纲不可直接相加；生产上常用 **Reciprocal Rank Fusion（RRF，k=60）**，只使用排名，免调参且对分数尺度鲁棒。若使用加权分数融合，需要先做分数归一化。
- **Rerank**：检索阶段追 recall，rerank 阶段追 precision；cross-encoder 对 top 20–50 重排到 3–5 条效果最好，但会增加延迟和成本。当前项目不做模型级 rerank，优先修好检索候选和融合。
- **评估**：必须建立 golden query→relevant memo 集合，使用 Recall@K、Precision@K、MRR、nDCG@K，并按 query 类型（标识符/关键词 vs 语义改写）切片；只看延迟会掩盖质量问题。
- **Agentic RAG**：只在多跳、动态数据源、需要迭代补全时使用；普通查询走单次检索更快更便宜。当前日记搜索不需要 agentic 循环。

### 4. Benchmark 方法

- **数据库**：Seoul 上临时启动独立 `pgvector/pgvector:pg15` 容器（端口仅绑定 `127.0.0.1:55433`，通过 SSH tunnel 访问），与生产数据库完全隔离；测试前执行全部 migration。
- **语料**：20 条中文日记式 memo（含 8 条与查询共享关键词的干扰项），10 条 query→expected memo 的 ground truth，4 组 anchor→expected related memos。
- **Embedding**：使用生产同款 `qwen/qwen3-embedding-8b` 生成真实向量（不是 mock 距离）；memo 向量按生产 source text 格式生成。
- **入口**：直接调用 shipped 的 `HybridSearchService::search` 和 `MemoryRetrievalService::retrieve_related_memos`，不进入私有内部函数。
- **指标**：Recall@5、Precision@5、MRR、nDCG@5；逐 query 记录 rank 和返回 ID。
- **可复现文件**：`server/src/services/rag_benchmark.rs`（ground truth + harness），`server/benchmarks/rag_before.json`、`rag_after.json`、`rag_unit_tests.txt`。

运行方式（不要提交任何 key）：

```bash
RAG_TEST_DATABASE_URL='postgres://ragtest:ragtest@127.0.0.1:55433/ragtest' \
RAG_EMBEDDING_BASE_URL='https://api.ppio.com/openai' \
RAG_EMBEDDING_API_KEY='<provider key>' \
RAG_EMBEDDING_MODEL='qwen/qwen3-embedding-8b' \
RAG_BENCHMARK_OUT=server/benchmarks/rag_after.json \
cargo test rag_ -- --nocapture --test-threads=1
```

### 5. Before / After

| 服务         | 指标        | Before |     After | 变化           |
| ------------ | ----------- | -----: | --------: | -------------- |
| HybridSearch | Recall@5    |  1.000 |     1.000 | 中性（已饱和） |
| HybridSearch | Precision@5 |  0.800 |     0.800 | 中性           |
| HybridSearch | MRR         |  1.000 |     1.000 | 中性           |
| HybridSearch | nDCG@5      |  1.000 |     1.000 | 中性           |
| RelatedMemos | Recall@5    |  0.500 | **1.000** | +0.500         |
| RelatedMemos | Precision@5 |  0.625 | **0.750** | +0.125         |
| RelatedMemos | MRR         |  0.750 | **1.000** | +0.250         |
| RelatedMemos | nDCG@5      |  0.557 | **1.000** | +0.443         |

逐条结果（related）：

- RAG deployment anchor：expected {RAG tuning, RAG monitoring} 从命中 1/2 → 2/2，rank 1。
- Dentist anchor：expected {running 5km, running knee} 从 1/2 → 2/2，rank 1。
- Travel anchor：expected {Kyoto cherry blossom, Kyoto hotel} 从 1/2 → 2/2，rank 1。
- Rust anchor：expected {FastAPI study, Rust Docker} 从 0/2 → 2/2，rank 1。

HybridSearch 在 20 条 memo / 10 条 query 的集合上已经满分，因此本次不为了“改而改”去动融合权重；它保留现状，并在第 6 节列为后续可在大规模语料上验证的优化方向。

#### 5.1 参数调优实验（2026-12-02）

为了避免把“继承默认值”说成“评测调参值”，补做了一轮真实网格搜索：

- 数据集扩充到 **40 条 memo**；**14 条 tuning query + 14 条 holdout query**；**6 组 tuning related + 6 组 holdout related**。
- RelatedMemos 网格：**456 组**配置，覆盖 `semantic/recency/tag` 权重和 `minSemantic/minTagOverlap/minTagSemantic` 门控；按 tuning nDCG 选型。
- HybridSearch 网格：**45 组**融合权重/阈值；按 tuning nDCG 选型。

RelatedMemos 的关键结果：

| 配置                                          | tuning nDCG@5 | holdout nDCG@5 | holdout Recall@5 | holdout MRR | holdout Precision@5 |
| --------------------------------------------- | ------------: | -------------: | ---------------: | ----------: | ------------------: |
| 网格选型：0.40/0.10/0.50，门控 0.45/0.30/0.45 |         0.607 |          0.660 |            0.722 |       0.833 |               0.500 |
| 当前默认：0.55/0.25/0.20，门控 0.55/0.50/0.35 |             — |      **0.727** |        **0.944** |       0.722 |               0.444 |

结论：网格选型在 tuning 上更高，但 **holdout 上默认配置的 nDCG 和 recall 更好**；选型配置只是用 MRR/precision 换取了召回（漏掉约 22% 的相关记忆）。因此**保留现有默认值**，这是评测后的取舍，不是拍脑袋。

HybridSearch：选型配置（0.4/0.6，minFinal 0.15，floor 0.30）在 holdout 上与默认完全一致（Recall 1.0 / nDCG 1.0 / MRR 1.0 / Precision 0.860），保留默认 `0.6/0.4`，并记录为中性结果。

完整网格与原始指标：`server/benchmarks/tuning_results.json`。

### 5.2 Bot 回复同质化 A/B（2026-12-04）

用户反馈同一条 memo 的 9 个 bot 回复高度同质。先量化，再做 A/B：

- 数据：2 条真实 memo、9 个 bot、18 条生产 baseline 回复；同一模型 `tencent/hy4-flash`。
- 指标：回复间 pairwise cosine 均值/最大值、字符 bigram Jaccard、distinct-2、开头唯一率、主题覆盖率。

| 方案                      | mean pairwise cosine | max cosine | mean Jaccard | distinct-2 | 主题覆盖率 |
| ------------------------- | -------------------: | ---------: | -----------: | ---------: | ---------: |
| 生产 baseline             |                0.831 |      0.911 |        0.103 |      0.654 |       100% |
| 仅加“分工 prompt”         |            **0.642** |      0.876 |        0.030 |  **0.867** |      83.3% |
| 分工 prompt + 每 bot 温度 |                0.689 |  **0.823** |        0.035 |      0.855 |   **100%** |

结论：同质化的主因在 **prompt/persona 与采样层**，不是 RAG 检索层。仅加分工 prompt 多样性最好，但部分角度开始评论 memo 的字数而不是主题；加上每 bot 温度后主题覆盖回到 100%，同时 mean cosine 从 0.831 降到 0.689、max 从 0.911 降到 0.823、distinct-2 从 0.654 升到 0.855。

生产验证（2026-12-04，部署 `latest` 后）：

- 同一条 memo 内容「有点困倦」，9 个 bot 的回复：mean pairwise cosine **0.763 → 0.619**，max **0.886 → 0.796**，Jaccard **0.074 → 0.015**，distinct-2 **0.705 → 0.925**。
- 建议类短语从 **100% → 22.2%**（不再 9 个 bot 全部给“眯十分钟/定闹钟”），主题覆盖率 **88.9%**（1 条 scene 角度用画面表达困意，未出现“困/睡”关键词）。
- 证据：`server/benchmarks/bot_diversity_production_after.json`。

已实现：

- `ReplyAngleForBot` 按 `ai_config.angle`（可覆盖）或 `sort_order` 分配 10 个角度：共情/观察/实用/玩笑/追问/回忆/换角度/短反应/画面/洞察。
- `BuildAutoReplySystemPromptWithAngle` 在 system prompt 追加 diversity contract。
- `AutoReplyConfig` 按角度设置 temperature（0.4–0.95），`ai_config.temperature` 可覆盖。
- 新增测试：`TestReplyAnglesAreDistinct`、`TestReplyAngleOverrideFromAIConfig`、`TestAutoReplyConfigUsesAngleTemperatureAndOverride`。
- 证据：`server/benchmarks/bot_diversity_ab.json`、`server/benchmarks/bot_diversity_production_after.json`。

## 6. 应用的优化

**问题定位**：related-memo 的硬阈值 `semantic >= 0.55` 会丢掉标签高度相关、但 embedding 相似度略低的记录。例如：

- dentist anchor → running memo 相似度 0.505（共享 `health`），被 0.55 阈值丢弃；
- Rust anchor → FastAPI memo 相似度 0.426（共享 `study`），被丢弃，导致返回空列表。

**优化**：把“硬语义阈值”改成“语义或标签”双通道准入：

```text
keep = semantic >= 0.55
       OR (tag_overlap >= 0.50 AND semantic >= 0.35)
```

- 保留原 0.55 语义门槛，避免把无标签、语义 0.54 左右的无关记录放进来。
- 对标签重叠 >= 0.5 的候选，放宽到 0.35，覆盖“同主题但措辞不同”的日记。
- 排序仍使用 `0.55 * semantic + 0.25 * recency + 0.20 * tag_overlap`，不改权重。

Rust `MemoryRetrievalService` 与 Go `RankCandidates` 同步实现该门控，保证参考实现与生产逻辑一致。该优化不需要 schema 变更或新索引。

#- 技术方案：`docs/rag-technical-design.md`（总体架构、索引/查询链路、benchmark 方法、优化路线图）。

## 7. 验证

- **Rust**：`cargo test` 通过（10 passed, 0 failed）；新增 `rag_benchmark`、`hybrid_search_returns_expected_memos`、`related_memos_include_expected`。
- **Go**：`go test ./...` 全部包通过；新增 `TestRankCandidatesKeepsTagRelatedBelowSemanticFloor`，覆盖“标签相关但语义低于 0.55 仍保留、无关记录不保留”。
- **移动端**：`tsc --noEmit`、ESLint 通过（0 errors, 18 warnings），离线 schema v2 与同步映射已对齐。
- **生产**：Seoul 运行 `ghcr.io/crayonlu/mosaic/mosaic-server:latest`，迁移 `20261022130000` 已应用；`/health`、`/admin/`、`/openapi.json` 正常；AI 自动回复和 embedding 已恢复。
- **证据文件**：`server/benchmarks/rag_before.json`、`rag_after.json`、`rag_unit_tests.txt`；本地 scratch 还保留了 `cargo_test_before/after/final.log`、`go_test_final.log`。

### 8. 遗留项（明确不掩盖）

- **同步 200 条游标限制**：仍可能漏拉积压数据，需单独设计可靠分页。
- **部分 Android 设备图片加载慢**：需要具体设备/样例复现，当前无结论。
- **iOS Apple Developer Program**：外部账号与审核流程，非代码问题。
- **移动端自动化测试覆盖**：仍需补齐。
- **混合检索进一步优化**：当前 benchmark 已满分，未改融合；在更大语料上应评估 BM25/trigram 词法打分 + RRF（k=60）、分数归一化、cross-encoder rerank、以及 small-to-big chunking。
- **生产 Go 的相关记忆门控**已改代码与测试，并已于 2026-12-02 随 `latest` 镜像部署（digest `sha256:ed52d623ac220d5c80e7c0860ad59bef160c07d998c2eacc67bcf75a6467ad85`）；部署后新建 memo 的 6 个 bot 回复全部 `completed`，embedding 4096 维，日志无错误。
