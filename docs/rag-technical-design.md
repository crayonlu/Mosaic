# Mosaic RAG 技术方案

> 版本：1.0（2026-12-02）
> 适用服务端：Go 生产实现（`server-go/`）与 Rust 参考实现（`server/`）
> 相关代码：`server-go/internal/service/hybrid_search.go`、`server-go/internal/store/hybrid_search_store.go`、`server-go/internal/service/memory_ranking.go`、`server/src/services/hybrid_search_service.rs`、`server/src/services/memory_retrieval_service.rs`

## 1. 背景与目标

Mosaic 是一个以 memo（日记/随手记）为核心的个人知识库。RAG 在当前产品里承担两类检索：

1. **用户主动搜索**：在 memo 列表中按自然语言查询，返回相关 memo。
2. **Bot 相关记忆**：用户与 bot 对话或创建 memo 时，自动召回与该 memo 相关的历史记录，作为 bot 的上下文。

本方案的目标：

- 用一套可解释、可测试的检索链路同时服务上述两类场景。
- 用真实数据 benchmark 衡量检索质量，而不是只凭感觉调参。
- 在数据量增长后，明确下一步优化顺序和验收指标。

非目标：

- 不在本阶段引入完整文档解析、OCR、多模态 embedding、图 RAG 或外部向量数据库。
- 不改变现有 memo/bot 的 API 契约；所有改动通过新增字段或内部排序实现。
- 不把 provider key 或用户内容发送到非配置的第三方。

## 2. 总体架构

```
memo 写入 (create/update)
        │
        ▼
┌──────────────────────────────┐
│ MemoGenerationService         │
│ - 生成 summary / tags         │
│ - 构造 embedding source text  │
│ - 调用 embedding provider     │
│ - 写 memo_embeddings         │
└──────────────┬───────────────┘
               │
               ▼
       PostgreSQL + pgvector
       memos / memo_embeddings / memo_tags
               │
     ┌─────────┴──────────────────────────────┐
     │                                        │
     ▼                                        ▼
HybridSearchService                 MemoryRetrievalService
（用户主动搜索）                     （bot 相关记忆）
keyword ILIKE + semantic cosine     candidate 30 条 + 语义/标签门控
0.6*sem + 0.4*kw                   0.55*sem + 0.25*recency + 0.20*tag
     │                                        │
     └──────────────┬─────────────────────────┘
                    ▼
            BotService / 搜索接口
            构造 prompt / 返回结果
```

## 3. 数据模型

### 3.1 `memos`

核心字段：

| 字段                        | 说明                                       |
| --------------------------- | ------------------------------------------ |
| `id` / `user_id`            | 主键与用户隔离键；所有查询必须带 `user_id` |
| `content`                   | 原始 memo 内容                             |
| `tags`                      | JSONB 数组                                 |
| `ai_summary`                | AI 生成的摘要，可为空                      |
| `revision_count`            | 修订号，用于防止过期生成覆盖新版本         |
| `is_deleted`                | 软删除                                     |
| `created_at` / `updated_at` | 毫秒时间戳                                 |

### 3.2 `memo_embeddings`

| 字段                 | 说明                                                      |
| -------------------- | --------------------------------------------------------- |
| `memo_id`            | 一条 memo 对应一条 embedding（当前不做 chunk 切分）       |
| `source_text`        | 生成 embedding 的实际输入，保留用于审计和重建             |
| `provider` / `model` | 记录向量来源                                              |
| `embedding`          | `vector`，当前生产为 `qwen/qwen3-embedding-8b` 的 4096 维 |
| `updated_at`         | 重建时间                                                  |

注意：迁移 `20260430052615_fix_embedding_dimension.sql` 为了支持可变维度，删除了原来的 `ivfflat` 向量索引，之后没有重建。当前语义检索是**全表扫描 + 排序**，数据量增长后会成为主要延迟来源；这是优化路线中的 P0 项。

## 4. 写入与索引流程

### 4.1 触发时机

- 创建 memo：`MemoService.Create` → `startGeneration`，设置 `ContentChanged: true`、`QueueDiary: true`，并按需请求自动标签/摘要。
- 更新 memo：`startGenerationForUpdate` 根据实际变更字段决定是否运行完整生成、只跑标签或只刷新 embedding。
- 生成在后台 goroutine 中执行，使用 `context.WithoutCancel`，避免客户端断开导致索引丢失。

### 4.2 Source text 构造

Go 实现 `BuildEmbeddingSourceText`（Rust 参考实现同义）：

```text
A personal diary entry for retrieving relevant historical context.
summary: <ai_summary>
content: <content 前 500 字符，若存在 revisionContext 则用其前 2000 字符>
tags: <tags 以逗号连接>
```

设计理由：

- 把 summary 和 tags 放入 source text，让“短查询”也能命中语义相关的 memo。
- 保留 revisionContext，让编辑前的历史内容在 embedding 中仍可被发现，避免“改完就搜不到”。
- 一条 memo 一个向量，符合个人日记“短文本、单一主题”的特点；长文档场景需要后续引入 chunking / small-to-big。

### 4.3 Embedding 调用

- 配置来源：`server_ai_configs` 中 `key = 'embedding'` 的服务端级配置。
- 当前生产：provider `openai` 兼容接口，`base_url = https://api.ppio.com/openai`，model `qwen/qwen3-embedding-8b`，维度 4096，超时 30s。
- 失败处理：`RefreshForMemo` 外层有重试（3 次），失败只记录日志，不阻塞 memo 写入。
- 过期保护：写入前重新读取 `revision/updatedAt`，若已经被更新则丢弃本次 embedding，避免旧向量覆盖新版本。

### 4.4 生产事故经验

2026-12-02 生产 AI 不可用的根因不是 provider，而是 `mosaic-server` 容器 DNS 仍指向宿主机已失效的 `127.0.0.53`，容器内无法解析 `api.ppio.com`。修复方式是在 compose 固定 `dns: [223.5.5.5, 1.1.1.1]` 并重建容器。该配置已写入仓库 `server/docker-compose.yml`，并有 `TestComposePinsStableDNS` 做回归保护。

同时建议改进错误日志：`domain.Internal` 只对外暴露 “Internal server error”，日志里应打印 `Unwrap()` 后的 cause，否则 provider 的 HTTP 状态和响应体会被隐藏。

## 5. 查询流程

### 5.1 用户主动搜索：HybridSearchService

实现位置：

- Go：`server-go/internal/service/hybrid_search.go` + `server-go/internal/store/hybrid_search_store.go`
- Rust：`server/src/services/hybrid_search_service.rs`

流程：

1. 用同一个 embedding 配置对查询做 embedding；如果 provider 失败或返回全零向量，则退化为纯关键词搜索。
2. **关键词腿**：
   ```sql
   SELECT ... FROM memos
   WHERE user_id = $1 AND is_deleted = false
     AND (content ILIKE '%query%' OR tags::text ILIKE '%query%')
   LIMIT 200
   ```
   当前关键词分数是二值：命中即 `1.0`，不命中 `0.0`。
3. **语义腿**：
   ```sql
   SELECT m.id, (1.0 - (me.embedding <=> $query::vector)) AS similarity
   FROM memos m JOIN memo_embeddings me ON me.memo_id = m.id
   WHERE m.user_id = $1 AND m.is_deleted = false
     AND (1.0 - (me.embedding <=> $query::vector)) >= 0.4
   ORDER BY similarity DESC
   LIMIT 50
   ```
4. **融合**：
   ```text
   final_score = 0.6 * semantic_score + 0.4 * keyword_score
   ```
   当语义腿参与时，过滤 `final_score < 0.2`；没有 query embedding 时不过滤。
5. 按 `final_score` 降序返回，再做分页。

当前约束：

- 关键词腿无词频/字段权重，`ILIKE` 对中文只能做子串匹配；分词、BM25/trigram、RRF 尚未接入。
- 语义腿有 0.4 下限，低相似度结果会被丢弃；对“近义但措辞不同”的查询可能召回不足。
- 没有向量索引，语义腿是顺序扫描；memo 数量大时需要 HNSW/IVFFlat。

### 5.2 Bot 相关记忆：MemoryRetrievalService

实现位置：

- Go：`server-go/internal/service/memory.go` + `memory_ranking.go`
- Rust：`server/src/services/memory_retrieval_service.rs`

候选查询：

- 取同一用户、未删除、排除 anchor 自身、且（有 embedding 或最近 30 天内）的 memo。
- 按语义相似度降序取最多 30 条候选。
- 相似度 = `1 - cosine_distance(memo.embedding, anchor.embedding)`。

候选门控（2026-12-02 优化后）：

```text
keep = semantic >= 0.55
       OR (tag_overlap >= 0.50 AND semantic >= 0.35)
```

- 保留原 0.55 语义门槛，避免无关记录进入。
- 对标签重叠 >= 0.5 的候选放宽到 0.35，覆盖“健康/学习/旅行”等同主题但措辞不同的记录。
- 优化前硬门槛 0.55 会漏掉 dentist → running（0.505）、Rust → FastAPI（0.426）等标签强相关记录。

排序分数：

```text
final = 0.55 * semantic
      + 0.25 * recency      # exp(-age_days / 30)
      + 0.20 * tag_overlap  # |交集| / max(|anchor_tags|, |candidate_tags|)
```

- 取 `limit` 条（bot memory 默认最多 30，prompt 前缀最多 1600 字符）。
- 每条结果带 `reason`：`semantic` / `recent` / `tags` 的组合，便于调试和前端展示。

### 5.3 Bot 对话中的使用

- `BotService.ReplyToBot` 先加载 thread、历史消息、图片和 memory context，再构造 system prompt 与 messages。
- memory context 通过 `BuildMemoryPrefix(similarMemos, now, loc)` 注入，前缀有字符预算，避免挤占对话上下文。
- 追问（`POST /api/bot-replies/{id}/reply`）使用 `clientRequestId` 做幂等，pending 状态由服务端持有，详见 §7.3。
- 线程返回的 `status`/`clientRequestId`/`errorMessage` 支持前端恢复“回复中”/失败状态。

### 5.4 移动端与离线

- 在线搜索走服务端 `/api/memos?query=...`，由 HybridSearchService 排序。
- 离线状态下 `mobile/lib/storage/repositories.ts` 的 `searchMemos` 使用本地 SQLite `LIKE` 对 `content` 做子串搜索；本地没有向量表，因此离线是关键词搜索，不是语义搜索。
- 离线 memo 表已包含 `ai_summary`、`revision_count`（`user_version = 2`），同步时不会丢失摘要/修订号。

## 6. 评估与 Benchmark

### 6.1 方法

- **测试库**：独立 `pgvector/pgvector:pg15` 容器 + SSH tunnel，与生产库隔离；测试前执行全部 migration。
- **语料**：20 条中文日记式 memo，其中 8 条是与查询共享关键词的干扰项。
- **查询集**：10 条 query→expected memo；4 组 anchor→expected related memos。
- **Embedding**：真实 `qwen/qwen3-embedding-8b` 向量，按生产 source text 生成。
- **入口**：直接调用 shipped 的 `HybridSearchService::search` 和 `MemoryRetrievalService::retrieve_related_memos`。
- **指标**：Recall@5、Precision@5、MRR、nDCG@5。
- **证据**：`server/src/services/rag_benchmark.rs`、`server/benchmarks/rag_before.json`、`rag_after.json`、`rag_unit_tests.txt`。

### 6.2 当前结果

| 服务         | 指标        | Before |     After |
| ------------ | ----------- | -----: | --------: |
| HybridSearch | Recall@5    |  1.000 |     1.000 |
| HybridSearch | Precision@5 |  0.800 |     0.800 |
| HybridSearch | MRR         |  1.000 |     1.000 |
| HybridSearch | nDCG@5      |  1.000 |     1.000 |
| RelatedMemos | Recall@5    |  0.500 | **1.000** |
| RelatedMemos | Precision@5 |  0.625 | **0.750** |
| RelatedMemos | MRR         |  0.750 | **1.000** |
| RelatedMemos | nDCG@5      |  0.557 | **1.000** |

结论：

- HybridSearch 在该语料上已经饱和，暂不为了“改而改”调整融合权重；下一步应在更大、更难的语料上验证 RRF/BM25。
- RelatedMemos 的瓶颈是硬语义阈值，改为标签双通道后 recall/MRR/nDCG 显著提升，precision 也上升。

### 6.3 参数调优实验

为避免把默认值误称为“评测调参值”，补做了真实网格搜索：

- 40 条 memo；14 条 tuning query + 14 条 holdout query；6 组 tuning related + 6 组 holdout related。
- RelatedMemos：456 组权重/门控组合，按 tuning nDCG 选型。
- HybridSearch：45 组融合权重/阈值，按 tuning nDCG 选型。

| 配置                                         | holdout nDCG@5 | holdout Recall@5 | holdout MRR | holdout Precision@5 |
| -------------------------------------------- | -------------: | ---------------: | ----------: | ------------------: |
| 网格选型 0.40/0.10/0.50，门控 0.45/0.30/0.45 |          0.660 |            0.722 |       0.833 |               0.500 |
| 当前默认 0.55/0.25/0.20，门控 0.55/0.50/0.35 |      **0.727** |        **0.944** |       0.722 |               0.444 |

结论：网格选型在 tuning 集更高，但 holdout 上默认配置的 nDCG/recall 更好；选型配置用 MRR/precision 换取了召回。**保留默认权重与门控**。HybridSearch 的选型配置在 holdout 上与默认完全一致，保留 `0.6/0.4`。

完整网格：`server/benchmarks/tuning_results.json`。

### 6.4 Bot 回复多样性（与 RAG 分离的层）

同质化不是检索层问题。对 2 条真实 memo、9 个 bot 的 A/B：

| 方案                      | mean pairwise cosine | max cosine | distinct-2 | 主题覆盖率 |
| ------------------------- | -------------------: | ---------: | ---------: | ---------: |
| 生产 baseline             |                0.831 |      0.911 |      0.654 |       100% |
| 仅加分工 prompt           |                0.642 |      0.876 |      0.867 |      83.3% |
| 分工 prompt + 每 bot 温度 |                0.689 |      0.823 |      0.855 |       100% |

生产验证（同一 memo「有点困倦」，9 个 bot）：mean pairwise cosine **0.763 → 0.619**、max **0.886 → 0.796**、distinct-2 **0.705 → 0.925**、建议类短语占比 **100% → 22.2%**；一条 scene 角度用画面表达困意，未出现“困/睡”关键词，主题覆盖率 88.9%。证据：`server/benchmarks/bot_diversity_production_after.json`。

采用“分工 prompt + 每 bot 温度”：`ReplyAngleForBot` 给每个 bot 分配不同回答角度，`BuildAutoReplySystemPromptWithAngle` 注入 diversity contract，`AutoReplyConfig` 设置角度温度。RAG 记忆仍然共享；若后续需要进一步差异化，可再做按 bot 的 memory retrieval。

## 7. API 与状态

### 7.1 搜索

`GET /api/memos?query=...&tags=...&startDate=...&endDate=...&page=...&pageSize=...`

- 返回 `Memo[]`，字段包含 `semanticScore`、`keywordScore`、`matchType`（keyword/semantic/hybrid）。
- 无 query embedding 时 `semanticScore=0`，结果按关键词返回。

### 7.2 Bot 相关记忆

- `GET /api/memos/{id}/bot-replies`：memo 的根回复列表。
- `GET /api/bot-replies/{id}/thread`：完整对话线程。
- `POST /api/memos/{id}/trigger-replies`：手动触发 bot 回复。
- `POST /api/bot-replies/{id}/reply`：追问，支持 `clientRequestId` 幂等。
- memory debug：`MemoryService.Context` / `MemoContexts` / `Activity` 提供候选、分数、reason 的可观测数据。

### 7.3 幂等与 pending（bot 追问）

- 客户端每次发送生成 `clientRequestId`，服务端 `bot_replies.client_request_id` 唯一索引。
- 服务端先插入 `status='pending'` 占位行，再调用模型；完成更新 `completed`，失败更新 `failed`。
- `claim_version` 防止过期生成覆盖新一次尝试；`updated_at` + 6 分钟阈值回收僵死 pending。
- 线程接口返回 `status`，前端持久化 pending 并轮询，关闭弹层/重启后可恢复。

## 8. 优化路线图

### P0（稳定性与性能，先做）

1. **恢复向量索引**：在 `memo_embeddings.embedding` 上建 HNSW 索引（`vector_cosine_ops`）；数据量到万级前必须完成。
2. **关键词可排序**：给 `memos.content` 建 `pg_trgm` GIN 索引，关键词腿按 `similarity(content, query)` 排序，替代二值分数。
3. **错误可观测**：日志打印 `domain.Error.Unwrap()` 的 cause；provider 的 HTTP 状态/响应体进入日志。
4. **索引/查询指标**：增加 p50/p95 检索延迟、embedding 失败率、空结果率、bot memory 命中率。

### P1（检索质量）

1. **RRF 融合**：关键词腿与语义腿按排名做 `1/(60+rank)` 融合，替代不可比的原始分数加权；先在更大语料上 benchmark，确认收益。
2. **Query 改写**：对过长/模糊查询做摘要或关键词抽取；对中文可评估分词器（jieba/zhparser）或 trigram。
3. **Rerank**：对 top 20–50 候选做 cross-encoder（本地 `cross-encoder/ms-marco-MiniLM-L6-v2` 或托管 API），只把 3–5 条送进 prompt。
4. **Source text 调优**：对比 `summary+content+tags`、`content only`、`revision context` 三种构造的召回差异；用 benchmark 决策。

### P2（规模化与高级 RAG）

1. **Chunking / small-to-big**：长 memo 或导入文档场景，检索用小 chunk，生成用父段落。
2. **Agentic RAG**：只在多跳、需要迭代补充的查询上启用；路由先判断是否值得进入循环，限制 4 次迭代/12s 超时。
3. **多路召回**：标签过滤、时间过滤、实体/人物索引与向量并行的结构化检索。
4. **缓存**：查询 embedding、热门 query 结果、bot memory context 的短期缓存。

## 9. 运维与安全

- **配置**：embedding 使用 `server_ai_configs` 服务端级配置；chat 使用用户级 `user_ai_configs`；两者分离，避免用户 key 影响全局索引。
- **密钥**：provider key 只在服务端读取，不写入客户端、不写日志、不提交仓库。
- **隔离**：所有检索 SQL 强制 `user_id`；bot/thread 接口走 JWT；软删除记录不参与检索。
- **失败降级**：embedding provider 不可用 → 关键词搜索；没有 memo embedding → 相关记忆回退到近期记录（`recent_24h`/recency）。
- **DNS/网络**：compose 显式固定 DNS；容器内 `/etc/resolv.conf` 应定期巡检。
- **数据增长**：`memo_embeddings` 无向量索引前，语义检索是 O(N) 全扫；上线前按 memo 数量评估。

## 10. 风险与取舍

| 风险                             | 现状                   | 应对                                  |
| -------------------------------- | ---------------------- | ------------------------------------- |
| 一条 memo 一个向量，长文会丢细节 | 当前日记较短，可接受   | P2 chunking / small-to-big            |
| 关键词 ILIKE 无词频，中文分词弱  | 已能覆盖子串查询       | P0 trigram 排序；P1 BM25/分词         |
| 语义阈值硬编码                   | 0.4 / 0.55 / 0.35      | benchmark 驱动调参；按用户/语料可配置 |
| 无向量索引                       | 全表扫描               | P0 建 HNSW                            |
| Provider 故障/网络故障           | 降级关键词；DNS 已修复 | 日志 cause + 监控 + 告警              |
| 跨用户数据泄漏                   | 所有 SQL 带 `user_id`  | 新增查询必须复用同一过滤构造器        |
| 评估集小                         | 20 条 memo / 10 query  | 扩充真实用户查询、按 query 类型切片   |

## 11. 附录：关键常量与测试命令

### 11.1 常量

| 名称               |                                 值 | 位置                              |
| ------------------ | ---------------------------------: | --------------------------------- |
| 关键词行上限       |                                200 | `domain.HybridKeywordLimit`       |
| 语义行上限         |                                 50 | `domain.HybridSemanticLimit`      |
| 语义相似度下限     |                                0.4 | `domain.HybridSemanticFloor`      |
| 融合权重           |         0.6 semantic / 0.4 keyword | `memory.go`                       |
| 融合最低分         |                  0.2（语义参与时） | `memory.go`                       |
| 相关记忆候选       |                                 30 | `memory.go`                       |
| 相关记忆语义门槛   |                               0.55 | `memory.go`                       |
| 标签通道           | overlap >= 0.5 且 semantic >= 0.35 | `memory.go`                       |
| 相关记忆权重       |                 0.55 / 0.25 / 0.20 | `memory.go`                       |
| Memory prompt 预算 |                          1600 字符 | `memory.go`                       |
| Embedding 维度     |                       4096（当前） | `server_ai_configs.embedding_dim` |

### 11.2 测试与 benchmark

```bash
# Rust 全量
cd server && cargo test

# 真实 pgvector + 真实 embedding 的 RAG 测试
cd server && \
RAG_TEST_DATABASE_URL='postgres://ragtest:ragtest@127.0.0.1:55433/ragtest' \
RAG_EMBEDDING_BASE_URL='https://api.ppio.com/openai' \
RAG_EMBEDDING_API_KEY='<provider key>' \
RAG_EMBEDDING_MODEL='qwen/qwen3-embedding-8b' \
RAG_BENCHMARK_OUT=server/benchmarks/rag_after.json \
cargo test rag_ -- --nocapture --test-threads=1

# Go 全量（含 rank gate / compose DNS 回归）
cd server-go && go test ./...

# 移动端本地 schema 测试
cd mobile && bun test lib/storage/schema.test.js
```

### 11.3 关键文件

- `server-go/internal/service/hybrid_search.go`
- `server-go/internal/store/hybrid_search_store.go`
- `server-go/internal/service/memory_ranking.go`
- `server-go/internal/service/memory_embedding.go`
- `server/src/services/hybrid_search_service.rs`
- `server/src/services/memory_retrieval_service.rs`
- `server/src/services/memory_embedding_service.rs`
- `server/src/services/rag_benchmark.rs`
- `server/benchmarks/rag_before.json` / `rag_after.json` / `rag_unit_tests.txt`
- `mobile/lib/storage/database.ts` / `repositories.ts`
