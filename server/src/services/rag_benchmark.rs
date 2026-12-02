//! Real-service RAG benchmark and quality tests.
//!
//! These tests seed a disposable Postgres+pgvector database with a small
//! diary-like corpus, compute real embeddings through the configured
//! OpenAI-compatible embedding provider, and drive the shipped
//! `HybridSearchService::search` and `MemoryRetrievalService::retrieve_related_memos`
//! entry points as a black box.
//!
//! Run with:
//!   RAG_TEST_DATABASE_URL=... RAG_EMBEDDING_BASE_URL=... \
//!   RAG_EMBEDDING_API_KEY=... RAG_EMBEDDING_MODEL=... \
//!   RAG_BENCHMARK_OUT=/path/benchmark.json cargo test rag_benchmark -- --nocapture

use super::{HybridFusionConfig, HybridSearchService, MemoryRetrievalService, MemoryScoringConfig};
use crate::database;
use crate::models::Memo;
use pgvector::Vector;
use serde_json::{json, Value};
use sqlx::PgPool;
use std::collections::HashMap;
use uuid::Uuid;

struct SeedMemo {
    content: &'static str,
    tags: &'static [&'static str],
    summary: &'static str,
}

const SEEDS: &[SeedMemo] = &[
    SeedMemo {
        content: "今天去看了牙医，医生说我有两颗蛀牙需要补牙，下周还要复诊。",
        tags: &["health", "dentist"],
        summary: "牙医发现两颗蛀牙，需要补牙",
    },
    SeedMemo {
        content: "周末去了西湖边骑车，天气很好，拍了很多照片，还吃了片儿川。",
        tags: &["travel", "hangzhou"],
        summary: "西湖骑行和拍照",
    },
    SeedMemo {
        content: "学习 Rust 的所有权和 borrow checker，终于理解了生命周期标注的作用。",
        tags: &["study", "rust"],
        summary: "Rust 所有权与生命周期",
    },
    SeedMemo {
        content: "和女朋友吵架了，因为忘记了我们的纪念日，她不开心。",
        tags: &["relationship"],
        summary: "忘记纪念日导致吵架",
    },
    SeedMemo {
        content: "公司项目上线，部署了 PostgreSQL 和 pgvector 的 RAG 检索服务。",
        tags: &["work", "rag"],
        summary: "RAG 检索服务上线",
    },
    SeedMemo {
        content: "读完了《人类简史》，印象最深的是认知革命和虚构故事的能力。",
        tags: &["reading", "history"],
        summary: "人类简史与认知革命",
    },
    SeedMemo {
        content: "晚上跑步 5 公里，配速 5:30，跑完膝盖有点疼。",
        tags: &["health", "running"],
        summary: "5 公里跑步，膝盖不适",
    },
    SeedMemo {
        content: "用 Python 的 FastAPI 写接口，遇到浏览器跨域 CORS 报错。",
        tags: &["study", "python"],
        summary: "FastAPI CORS 跨域问题",
    },
    SeedMemo {
        content: "去超市买了牛奶、鸡蛋、面包和一点水果。",
        tags: &["life", "shopping"],
        summary: "超市采购日常",
    },
    SeedMemo {
        content: "看了一部科幻电影《沙丘2》，视觉效果和配乐都很震撼。",
        tags: &["movie", "scifi"],
        summary: "沙丘2影评",
    },
    SeedMemo {
        content: "调试 RAG 的混合检索，关键词和向量分数的融合效果不好，需要调权重。",
        tags: &["work", "rag"],
        summary: "混合检索分数融合调优",
    },
    SeedMemo {
        content: "计划下个月去日本京都旅行，查了樱花季大概在什么时候。",
        tags: &["travel", "japan"],
        summary: "京都樱花季旅行计划",
    },
    SeedMemo {
        content: "Rust 项目打包部署到 Docker，遇到依赖编译和镜像体积问题。",
        tags: &["work", "rust"],
        summary: "Rust 项目 Docker 部署",
    },
    SeedMemo {
        content: "公司 RAG 检索服务的成本统计、日志监控和告警配置。",
        tags: &["work", "rag"],
        summary: "RAG 服务成本与监控",
    },
    SeedMemo {
        content: "每天跑步但膝盖受伤，去看了骨科医生，建议休息两周。",
        tags: &["health", "running"],
        summary: "跑步膝盖受伤看骨科",
    },
    SeedMemo {
        content: "京都旅行的酒店预订和交通攻略，比较了几条路线。",
        tags: &["travel", "japan"],
        summary: "京都酒店与交通攻略",
    },
    SeedMemo {
        content: "Python 数据分析入门，用 pandas 处理 CSV 和缺失值。",
        tags: &["study", "python"],
        summary: "pandas 数据分析入门",
    },
    SeedMemo {
        content: "科幻电影的配乐赏析，汉斯·季默的作品很有辨识度。",
        tags: &["movie", "scifi"],
        summary: "科幻电影配乐赏析",
    },
    SeedMemo {
        content: "超市买菜做饭的日常，尝试了新菜谱。",
        tags: &["life", "shopping"],
        summary: "买菜做饭日常",
    },
    SeedMemo {
        content: "读《枪炮、病菌与钢铁》，从地理和生态角度理解历史。",
        tags: &["reading", "history"],
        summary: "枪炮病菌与钢铁读书笔记",
    },
    SeedMemo {
        content: "今天面试了一家公司，聊了分布式系统和数据库索引的设计。",
        tags: &["work", "interview"],
        summary: "分布式系统与数据库索引面试",
    },
    SeedMemo {
        content: "周末去爬香山，红叶很美，但人非常多，排队坐缆车。",
        tags: &["travel", "beijing"],
        summary: "香山红叶爬山",
    },
    SeedMemo {
        content: "学习 Go 的 goroutine 和 channel，理解了 CSP 并发模型。",
        tags: &["study", "go"],
        summary: "Go 并发模型学习",
    },
    SeedMemo {
        content: "晚上做了番茄牛腩，炖了两个小时，味道很浓。",
        tags: &["life", "cooking"],
        summary: "番茄牛腩做法",
    },
    SeedMemo {
        content: "看了一部悬疑剧《漫长的季节》，结局很震撼。",
        tags: &["movie", "mystery"],
        summary: "漫长的季节结局",
    },
    SeedMemo {
        content: "牙医复诊，补牙后牙齿有点酸，医生说过几天会好。",
        tags: &["health", "dentist"],
        summary: "补牙后牙齿酸",
    },
    SeedMemo {
        content: "和同事讨论 RAG 的 rerank 和 RRF，准备做离线评测。",
        tags: &["work", "rag"],
        summary: "RAG rerank 与 RRF 离线评测",
    },
    SeedMemo {
        content: "买了新的跑鞋，准备下周参加半程马拉松。",
        tags: &["health", "running"],
        summary: "半程马拉松跑鞋",
    },
    SeedMemo {
        content: "读《置身事内》，理解地方政府和土地财政的关系。",
        tags: &["reading", "economics"],
        summary: "置身事内与土地财政",
    },
    SeedMemo {
        content: "去大阪旅行，吃了章鱼烧和拉面，逛了心斋桥。",
        tags: &["travel", "japan"],
        summary: "大阪旅行美食",
    },
    SeedMemo {
        content: "调试 Python 的 asyncio 任务取消，踩了取消传播的坑。",
        tags: &["study", "python"],
        summary: "asyncio 任务取消",
    },
    SeedMemo {
        content: "公司团建去露营，晚上看了星星，还玩了桌游。",
        tags: &["work", "life"],
        summary: "公司团建露营",
    },
    SeedMemo {
        content: "感冒发烧，去社区医院开了药，医生让多休息。",
        tags: &["health"],
        summary: "感冒发烧看医生",
    },
    SeedMemo {
        content: "学习 PostgreSQL 的 EXPLAIN ANALYZE，优化了几个慢查询。",
        tags: &["study", "database"],
        summary: "PostgreSQL 慢查询优化",
    },
    SeedMemo {
        content: "看科幻小说《三体》，黑暗森林法则很震撼。",
        tags: &["reading", "scifi"],
        summary: "三体黑暗森林",
    },
    SeedMemo {
        content: "周末在家整理房间，扔了很多旧东西。",
        tags: &["life"],
        summary: "周末整理房间",
    },
    SeedMemo {
        content: "写了一个 Rust CLI 工具，用 clap 解析命令行参数。",
        tags: &["study", "rust"],
        summary: "Rust CLI clap",
    },
    SeedMemo {
        content: "去京都看樱花，哲学之道人很多，但景色很美。",
        tags: &["travel", "japan"],
        summary: "京都哲学之道樱花",
    },
    SeedMemo {
        content: "和女朋友去看电影，买了爆米花和可乐。",
        tags: &["relationship", "movie"],
        summary: "和女朋友看电影",
    },
    SeedMemo {
        content: "复盘 RAG 检索的召回率和 MRR，准备调权重。",
        tags: &["work", "rag"],
        summary: "RAG 召回率与 MRR 复盘",
    },
];

struct QueryCase {
    query: &'static str,
    expected: &'static [usize],
}

const QUERIES: &[QueryCase] = &[
    QueryCase {
        query: "牙疼要看什么医生",
        expected: &[0],
    },
    QueryCase {
        query: "西湖骑行拍照",
        expected: &[1],
    },
    QueryCase {
        query: "Rust 所有权和生命周期",
        expected: &[2],
    },
    QueryCase {
        query: "忘记纪念日惹女朋友生气",
        expected: &[3],
    },
    QueryCase {
        query: "pgvector 混合检索分数融合",
        expected: &[4, 10],
    },
    QueryCase {
        query: "人类简史 认知革命",
        expected: &[5],
    },
    QueryCase {
        query: "跑步配速 膝盖疼",
        expected: &[6],
    },
    QueryCase {
        query: "FastAPI 跨域 CORS",
        expected: &[7],
    },
    QueryCase {
        query: "京都樱花季旅行",
        expected: &[11],
    },
    QueryCase {
        query: "科幻电影 视觉效果",
        expected: &[9],
    },
];

struct RelatedCase {
    anchor: usize,
    expected: &'static [usize],
}

const RELATED_CASES: &[RelatedCase] = &[
    // RAG deployment is related to both RAG tuning and RAG monitoring.
    RelatedCase {
        anchor: 4,
        expected: &[10, 13],
    },
    // Dental visit is related to the other health/running notes.
    RelatedCase {
        anchor: 0,
        expected: &[6, 14],
    },
    // Kyoto travel is related to the other Japan travel note.
    RelatedCase {
        anchor: 1,
        expected: &[11, 15],
    },
    // Rust study is related to the other Rust and Python study notes.
    RelatedCase {
        anchor: 2,
        expected: &[7, 12],
    },
];

const TUNING_QUERIES: &[QueryCase] = &[
    QueryCase {
        query: "牙疼要看什么医生",
        expected: &[0],
    },
    QueryCase {
        query: "西湖骑行拍照",
        expected: &[1],
    },
    QueryCase {
        query: "Rust 所有权和生命周期",
        expected: &[2],
    },
    QueryCase {
        query: "忘记纪念日惹女朋友生气",
        expected: &[3],
    },
    QueryCase {
        query: "pgvector 混合检索分数融合",
        expected: &[4, 10],
    },
    QueryCase {
        query: "人类简史 认知革命",
        expected: &[5],
    },
    QueryCase {
        query: "跑步配速 膝盖疼",
        expected: &[6],
    },
    QueryCase {
        query: "FastAPI 跨域 CORS",
        expected: &[7],
    },
    QueryCase {
        query: "京都樱花季旅行",
        expected: &[11],
    },
    QueryCase {
        query: "科幻电影 视觉效果",
        expected: &[9],
    },
    QueryCase {
        query: "香山红叶爬山",
        expected: &[21],
    },
    QueryCase {
        query: "goroutine channel 并发",
        expected: &[22],
    },
    QueryCase {
        query: "补牙后牙齿酸",
        expected: &[25],
    },
    QueryCase {
        query: "RRF rerank 离线评测",
        expected: &[26, 39],
    },
];

const HELDOUT_QUERIES: &[QueryCase] = &[
    QueryCase {
        query: "分布式系统面试",
        expected: &[20],
    },
    QueryCase {
        query: "番茄牛腩怎么做",
        expected: &[23],
    },
    QueryCase {
        query: "漫长的季节结局",
        expected: &[24],
    },
    QueryCase {
        query: "半程马拉松跑鞋",
        expected: &[27],
    },
    QueryCase {
        query: "土地财政 地方政府",
        expected: &[28],
    },
    QueryCase {
        query: "大阪章鱼烧拉面",
        expected: &[29],
    },
    QueryCase {
        query: "asyncio 任务取消",
        expected: &[30],
    },
    QueryCase {
        query: "PostgreSQL 慢查询 EXPLAIN",
        expected: &[33],
    },
    QueryCase {
        query: "三体 黑暗森林",
        expected: &[34],
    },
    QueryCase {
        query: "Rust CLI clap",
        expected: &[36],
    },
    QueryCase {
        query: "京都哲学之道樱花",
        expected: &[37],
    },
    QueryCase {
        query: "感冒发烧 社区医院",
        expected: &[32],
    },
    QueryCase {
        query: "和女朋友看电影",
        expected: &[38],
    },
    QueryCase {
        query: "RAG 召回率 MRR 调权重",
        expected: &[39],
    },
];

const TUNING_RELATED: &[RelatedCase] = &[
    RelatedCase {
        anchor: 4,
        expected: &[10, 13],
    },
    RelatedCase {
        anchor: 0,
        expected: &[6, 14],
    },
    RelatedCase {
        anchor: 1,
        expected: &[11, 15],
    },
    RelatedCase {
        anchor: 2,
        expected: &[7, 12],
    },
    RelatedCase {
        anchor: 20,
        expected: &[33],
    },
    RelatedCase {
        anchor: 26,
        expected: &[39],
    },
];

const HELDOUT_RELATED: &[RelatedCase] = &[
    RelatedCase {
        anchor: 21,
        expected: &[29, 37],
    },
    RelatedCase {
        anchor: 22,
        expected: &[30, 36],
    },
    RelatedCase {
        anchor: 25,
        expected: &[27, 32],
    },
    RelatedCase {
        anchor: 28,
        expected: &[5, 34],
    },
    RelatedCase {
        anchor: 30,
        expected: &[7, 22, 36],
    },
    RelatedCase {
        anchor: 37,
        expected: &[11, 29],
    },
];

struct Env {
    db_url: String,
    base_url: String,
    api_key: String,
    model: String,
}

fn env() -> Option<Env> {
    Some(Env {
        db_url: std::env::var("RAG_TEST_DATABASE_URL").ok()?,
        base_url: std::env::var("RAG_EMBEDDING_BASE_URL").ok()?,
        api_key: std::env::var("RAG_EMBEDDING_API_KEY").ok()?,
        model: std::env::var("RAG_EMBEDDING_MODEL").ok()?,
    })
}

fn build_source_text(seed: &SeedMemo) -> String {
    format!(
        "A personal diary entry for retrieving relevant historical context.\nsummary: {}\ncontent: {}\ntags: {}",
        seed.summary,
        seed.content,
        seed.tags.join(", ")
    )
}

async fn embed(client: &reqwest::Client, env: &Env, text: &str) -> Result<Vec<f32>, String> {
    let url = format!("{}/embeddings", env.base_url.trim_end_matches('/'));
    let response = client
        .post(url)
        .bearer_auth(&env.api_key)
        .json(&json!({ "model": env.model, "input": text }))
        .send()
        .await
        .map_err(|err| format!("embedding request failed: {err}"))?;
    let status = response.status();
    let value: Value = response
        .json()
        .await
        .map_err(|err| format!("embedding response was not JSON: {err}"))?;
    if !status.is_success() {
        return Err(format!("embedding HTTP {status}: {value}"));
    }
    let vector = value["data"][0]["embedding"]
        .as_array()
        .ok_or_else(|| format!("embedding response missing data[0].embedding: {value}"))?
        .iter()
        .filter_map(|item| item.as_f64())
        .map(|item| item as f32)
        .collect::<Vec<_>>();
    if vector.is_empty() {
        return Err("embedding response was empty".into());
    }
    Ok(vector)
}

async fn seed(
    pool: &PgPool,
    env: &Env,
    username: &str,
) -> Result<(Uuid, Vec<(Uuid, Memo)>), String> {
    let client = reqwest::Client::new();
    let user_id = Uuid::new_v4();
    let now = chrono::Utc::now().timestamp_millis();

    sqlx::query("DELETE FROM users WHERE username = $1")
        .bind(username)
        .execute(pool)
        .await
        .map_err(|err| err.to_string())?;
    sqlx::query(
        "INSERT INTO users (id, username, password_hash, created_at, updated_at)
         VALUES ($1, $2, 'x', $3, $3)",
    )
    .bind(user_id)
    .bind(username)
    .bind(now)
    .execute(pool)
    .await
    .map_err(|err| err.to_string())?;

    let mut memos = Vec::with_capacity(SEEDS.len());
    for (index, seed) in SEEDS.iter().enumerate() {
        let memo_id = Uuid::new_v4();
        let created_at = now - (index as i64) * 3_600_000;
        let tags = serde_json::json!(seed.tags);
        sqlx::query(
            "INSERT INTO memos
               (id, user_id, content, tags, is_archived, is_deleted, diary_date,
                ai_summary, created_at, updated_at, revision_count)
             VALUES ($1, $2, $3, $4, false, false, NULL, $5, $6, $6, 1)",
        )
        .bind(memo_id)
        .bind(user_id)
        .bind(seed.content)
        .bind(&tags)
        .bind(seed.summary)
        .bind(created_at)
        .execute(pool)
        .await
        .map_err(|err| err.to_string())?;

        let source_text = build_source_text(seed);
        let vector = embed(&client, env, &source_text).await?;
        sqlx::query(
            "INSERT INTO memo_embeddings
               (memo_id, source_text, provider, model, embedding, updated_at)
             VALUES ($1, $2, 'openai', $3, $4, $5)",
        )
        .bind(memo_id)
        .bind(&source_text)
        .bind(&env.model)
        .bind(Vector::from(vector))
        .bind(now)
        .execute(pool)
        .await
        .map_err(|err| err.to_string())?;

        let memo = Memo {
            id: memo_id,
            user_id,
            content: seed.content.to_string(),
            tags,
            is_archived: false,
            is_deleted: false,
            diary_date: None,
            ai_summary: Some(seed.summary.to_string()),
            created_at,
            updated_at: created_at,
            revision_count: 1,
        };
        memos.push((memo_id, memo));
    }
    Ok((user_id, memos))
}

fn returned_ids(results: &[Value]) -> Vec<Uuid> {
    results
        .iter()
        .filter_map(|item| item["id"].as_str())
        .filter_map(|id| Uuid::parse_str(id).ok())
        .collect()
}

fn metrics(returned: &[Uuid], expected: &[Uuid], k: usize) -> (Option<usize>, f64, f64, f64, f64) {
    let expected_set: std::collections::HashSet<Uuid> = expected.iter().copied().collect();
    let top: Vec<Uuid> = returned.iter().take(k).copied().collect();
    let first_rank = returned
        .iter()
        .position(|id| expected_set.contains(id))
        .map(|index| index + 1);
    let hits = top.iter().filter(|id| expected_set.contains(*id)).count();
    let recall = if expected.is_empty() {
        0.0
    } else {
        hits as f64 / expected.len() as f64
    };
    let precision = if top.is_empty() {
        0.0
    } else {
        hits as f64 / top.len() as f64
    };
    let mrr = first_rank.map(|rank| 1.0 / rank as f64).unwrap_or(0.0);
    let dcg = top
        .iter()
        .enumerate()
        .map(|(index, id)| {
            if expected_set.contains(id) {
                1.0 / ((index as f64) + 2.0).log2()
            } else {
                0.0
            }
        })
        .sum::<f64>();
    let ideal_hits = expected.len().min(k);
    let idcg = (0..ideal_hits)
        .map(|index| 1.0 / ((index as f64) + 2.0).log2())
        .sum::<f64>();
    let ndcg = if idcg == 0.0 { 0.0 } else { dcg / idcg };
    (first_rank, recall, precision, mrr, ndcg)
}

fn average(values: &[f64]) -> f64 {
    if values.is_empty() {
        0.0
    } else {
        values.iter().sum::<f64>() / values.len() as f64
    }
}

async fn run_benchmark(env: &Env) -> Result<Value, String> {
    let pool = database::create_pool(&env.db_url)
        .await
        .map_err(|err| err.to_string())?;
    database::run_migrations(&pool)
        .await
        .map_err(|err| err.to_string())?;
    let (user_id, memos) = seed(&pool, env, "rag-benchmark-user").await?;
    let client = reqwest::Client::new();
    let hybrid = HybridSearchService::new(pool.clone());
    let related = MemoryRetrievalService::new(pool.clone());

    let mut hybrid_queries = Vec::new();
    for case in QUERIES {
        let query_embedding = embed(&client, env, case.query).await?;
        let (results, _total) = hybrid
            .search(
                user_id,
                case.query,
                None,
                None,
                None,
                None,
                1,
                10,
                Some(query_embedding),
            )
            .await
            .map_err(|err| format!("hybrid search failed: {err:?}"))?;
        let expected: Vec<Uuid> = case.expected.iter().map(|index| memos[*index].0).collect();
        let ids = returned_ids(&results);
        let (first_rank, recall, precision, mrr, ndcg) = metrics(&ids, &expected, 5);
        hybrid_queries.push(json!({
            "query": case.query,
            "expected": expected,
            "returned": ids,
            "first_relevant_rank": first_rank,
            "recallAt5": recall,
            "precisionAt5": precision,
            "mrr": mrr,
            "ndcgAt5": ndcg,
        }));
    }

    let mut related_queries = Vec::new();
    for case in RELATED_CASES {
        let anchor = &memos[case.anchor].1;
        let contexts = related
            .retrieve_related_memos(user_id, anchor, 5)
            .await
            .map_err(|err| format!("related retrieval failed: {err:?}"))?;
        let expected: Vec<Uuid> = case.expected.iter().map(|index| memos[*index].0).collect();
        let ids: Vec<Uuid> = contexts.iter().map(|context| context.memo_id).collect();
        let (first_rank, recall, precision, mrr, ndcg) = metrics(&ids, &expected, 5);
        related_queries.push(json!({
            "anchor": SEEDS[case.anchor].content,
            "expected": expected,
            "returned": ids,
            "first_relevant_rank": first_rank,
            "recallAt5": recall,
            "precisionAt5": precision,
            "mrr": mrr,
            "ndcgAt5": ndcg,
        }));
    }

    let aggregate = |queries: &[Value]| {
        let get = |key: &str| {
            average(
                &queries
                    .iter()
                    .filter_map(|query| query[key].as_f64())
                    .collect::<Vec<_>>(),
            )
        };
        json!({
            "recallAt5": get("recallAt5"),
            "precisionAt5": get("precisionAt5"),
            "mrr": get("mrr"),
            "ndcgAt5": get("ndcgAt5"),
        })
    };

    Ok(json!({
        "generatedAt": chrono::Utc::now().to_rfc3339(),
        "model": env.model,
        "memoCount": SEEDS.len(),
        "queryCount": QUERIES.len(),
        "relatedCaseCount": RELATED_CASES.len(),
        "hybridSearch": {
            "queries": hybrid_queries,
            "aggregate": aggregate(&hybrid_queries),
        },
        "relatedMemos": {
            "queries": related_queries,
            "aggregate": aggregate(&related_queries),
        },
    }))
}

#[tokio::test]
async fn rag_benchmark() {
    let Some(env) = env() else {
        eprintln!("skipping rag_benchmark: RAG_TEST_DATABASE_URL / RAG_EMBEDDING_* not set");
        return;
    };
    let report = run_benchmark(&env).await.expect("rag benchmark failed");
    let encoded = serde_json::to_string_pretty(&report).expect("serialize benchmark");
    if let Ok(path) = std::env::var("RAG_BENCHMARK_OUT") {
        std::fs::write(&path, &encoded).expect("write benchmark output");
    }
    println!("{encoded}");
}

#[tokio::test]
async fn hybrid_search_returns_expected_memos() {
    let Some(env) = env() else {
        eprintln!("skipping hybrid_search_returns_expected_memos: env not set");
        return;
    };
    let pool = database::create_pool(&env.db_url)
        .await
        .expect("connect test database");
    database::run_migrations(&pool)
        .await
        .expect("run migrations");
    let (user_id, memos) = seed(&pool, &env, "rag-unit-user")
        .await
        .expect("seed corpus");
    let client = reqwest::Client::new();
    let service = HybridSearchService::new(pool);

    let query = "Rust 所有权和生命周期";
    let expected = memos[2].0;
    let embedding = embed(&client, &env, query).await.expect("embed query");
    let (results, _total) = service
        .search(
            user_id,
            query,
            None,
            None,
            None,
            None,
            1,
            5,
            Some(embedding),
        )
        .await
        .expect("hybrid search");
    let ids = returned_ids(&results);
    assert!(
        ids.iter().take(3).any(|id| *id == expected),
        "expected memo to rank in top 3, got {ids:?}"
    );
    assert!(
        results
            .iter()
            .any(|result| result["semanticScore"].as_f64().unwrap_or(0.0) > 0.0),
        "semantic scores must be populated"
    );
}

#[tokio::test]
async fn related_memos_include_expected() {
    let Some(env) = env() else {
        eprintln!("skipping related_memos_include_expected: env not set");
        return;
    };
    let pool = database::create_pool(&env.db_url)
        .await
        .expect("connect test database");
    database::run_migrations(&pool)
        .await
        .expect("run migrations");
    let (user_id, memos) = seed(&pool, &env, "rag-related-unit")
        .await
        .expect("seed corpus");
    let service = MemoryRetrievalService::new(pool);

    for case in RELATED_CASES {
        let anchor = &memos[case.anchor].1;
        let contexts = service
            .retrieve_related_memos(user_id, anchor, 5)
            .await
            .expect("related retrieval");
        let ids: Vec<Uuid> = contexts.iter().map(|context| context.memo_id).collect();
        for expected_index in case.expected {
            let expected = memos[*expected_index].0;
            assert!(
                ids.contains(&expected),
                "anchor {:?} missing expected memo {:?}; got {:?}",
                anchor.content,
                SEEDS[*expected_index].content,
                ids
            );
        }
    }
}

#[derive(Clone, Copy, Default)]
struct Aggregate {
    recall: f64,
    precision: f64,
    mrr: f64,
    ndcg: f64,
    count: usize,
}

impl Aggregate {
    fn add(&mut self, values: (Option<usize>, f64, f64, f64, f64)) {
        self.recall += values.1;
        self.precision += values.2;
        self.mrr += values.3;
        self.ndcg += values.4;
        self.count += 1;
    }

    fn finish(self) -> Self {
        if self.count == 0 {
            return self;
        }
        let count = self.count as f64;
        Self {
            recall: self.recall / count,
            precision: self.precision / count,
            mrr: self.mrr / count,
            ndcg: self.ndcg / count,
            count: self.count,
        }
    }

    fn json(&self) -> Value {
        json!({
            "count": self.count,
            "recallAt5": self.recall,
            "precisionAt5": self.precision,
            "mrr": self.mrr,
            "ndcgAt5": self.ndcg,
        })
    }
}

fn memory_config_json(config: &MemoryScoringConfig) -> Value {
    json!({
        "semanticWeight": config.semantic_weight,
        "recencyWeight": config.recency_weight,
        "tagWeight": config.tag_weight,
        "minSemantic": config.min_semantic,
        "minTagOverlap": config.min_tag_overlap,
        "minTagSemantic": config.min_tag_semantic,
    })
}

fn hybrid_config_json(config: &HybridFusionConfig) -> Value {
    json!({
        "semanticWeight": config.semantic_weight,
        "keywordWeight": config.keyword_weight,
        "minFinal": config.min_final,
        "semanticFloor": config.semantic_floor,
        "keywordLimit": config.keyword_limit,
        "semanticLimit": config.semantic_limit,
    })
}

async fn eval_memory_cases(
    service: &MemoryRetrievalService,
    user_id: Uuid,
    memos: &[(Uuid, Memo)],
    cases: &[RelatedCase],
) -> Aggregate {
    let mut aggregate = Aggregate::default();
    for case in cases {
        let anchor = &memos[case.anchor].1;
        let contexts = service
            .retrieve_related_memos(user_id, anchor, 5)
            .await
            .expect("related retrieval");
        let expected: Vec<Uuid> = case.expected.iter().map(|index| memos[*index].0).collect();
        let ids: Vec<Uuid> = contexts.iter().map(|context| context.memo_id).collect();
        aggregate.add(metrics(&ids, &expected, 5));
    }
    aggregate.finish()
}

async fn eval_hybrid_cases(
    service: &HybridSearchService,
    user_id: Uuid,
    memos: &[(Uuid, Memo)],
    cases: &[QueryCase],
    embeddings: &HashMap<String, Vec<f32>>,
) -> Aggregate {
    let mut aggregate = Aggregate::default();
    for case in cases {
        let embedding = embeddings
            .get(case.query)
            .expect("query embedding was precomputed")
            .clone();
        let (results, _total) = service
            .search(
                user_id,
                case.query,
                None,
                None,
                None,
                None,
                1,
                10,
                Some(embedding),
            )
            .await
            .expect("hybrid search");
        let expected: Vec<Uuid> = case.expected.iter().map(|index| memos[*index].0).collect();
        let ids = returned_ids(&results);
        aggregate.add(metrics(&ids, &expected, 5));
    }
    aggregate.finish()
}

async fn query_embeddings(
    env: &Env,
    queries: &[&str],
) -> Result<HashMap<String, Vec<f32>>, String> {
    let client = reqwest::Client::new();
    let mut map = HashMap::new();
    for query in queries {
        map.insert((*query).to_string(), embed(&client, env, query).await?);
    }
    Ok(map)
}

#[tokio::test]
async fn rag_tuning() {
    let Some(env) = env() else {
        eprintln!("skipping rag_tuning: env not set");
        return;
    };
    let pool = database::create_pool(&env.db_url)
        .await
        .expect("connect test database");
    database::run_migrations(&pool)
        .await
        .expect("run migrations");
    let (user_id, memos) = seed(&pool, &env, "rag-tuning-user")
        .await
        .expect("seed tuning corpus");

    let mut all_queries: Vec<&str> = TUNING_QUERIES.iter().map(|case| case.query).collect();
    all_queries.extend(HELDOUT_QUERIES.iter().map(|case| case.query));
    let embeddings = query_embeddings(&env, &all_queries)
        .await
        .expect("embed tuning queries");

    // Memory scoring grid. Weights are normalised so tag weight is the
    // remainder; configurations with a negative tag weight are skipped.
    let mut memory_results: Vec<(MemoryScoringConfig, Aggregate)> = Vec::new();
    for semantic_weight in [0.40_f64, 0.50, 0.55, 0.60, 0.70] {
        for recency_weight in [0.10_f64, 0.20, 0.25, 0.30] {
            let tag_weight = 1.0 - semantic_weight - recency_weight;
            if tag_weight < 0.05 {
                continue;
            }
            for min_semantic in [0.45_f64, 0.50, 0.55, 0.60] {
                for min_tag_overlap in [0.30_f64, 0.50] {
                    for min_tag_semantic in [0.25_f64, 0.35, 0.45] {
                        let config = MemoryScoringConfig {
                            semantic_weight,
                            recency_weight,
                            tag_weight,
                            min_semantic,
                            min_tag_overlap,
                            min_tag_semantic,
                            recent_days: 30,
                            max_candidates: 30,
                        };
                        let service =
                            MemoryRetrievalService::new(pool.clone()).with_scoring(config);
                        let tuning =
                            eval_memory_cases(&service, user_id, &memos, TUNING_RELATED).await;
                        memory_results.push((config, tuning));
                    }
                }
            }
        }
    }
    memory_results.sort_by(|a, b| {
        b.1.ndcg
            .partial_cmp(&a.1.ndcg)
            .unwrap_or(std::cmp::Ordering::Equal)
            .then(
                b.1.mrr
                    .partial_cmp(&a.1.mrr)
                    .unwrap_or(std::cmp::Ordering::Equal),
            )
            .then(
                b.1.precision
                    .partial_cmp(&a.1.precision)
                    .unwrap_or(std::cmp::Ordering::Equal),
            )
    });
    let best_memory = memory_results[0].0;
    let best_memory_service = MemoryRetrievalService::new(pool.clone()).with_scoring(best_memory);
    let memory_tuning =
        eval_memory_cases(&best_memory_service, user_id, &memos, TUNING_RELATED).await;
    let memory_holdout =
        eval_memory_cases(&best_memory_service, user_id, &memos, HELDOUT_RELATED).await;
    let baseline_memory = MemoryRetrievalService::new(pool.clone());
    let baseline_memory_holdout =
        eval_memory_cases(&baseline_memory, user_id, &memos, HELDOUT_RELATED).await;
    let memory_grid: Vec<Value> = memory_results
        .iter()
        .map(|(config, tuning)| {
            json!({"config": memory_config_json(config), "tuning": tuning.json()})
        })
        .collect();

    // Hybrid fusion grid. Limits are fixed; the benchmark is saturated, so
    // this mostly documents sensitivity rather than picking a new default.
    let mut hybrid_results: Vec<(HybridFusionConfig, Aggregate)> = Vec::new();
    for semantic_weight in [0.4_f64, 0.5, 0.6, 0.7, 0.8] {
        for min_final in [0.15_f64, 0.20, 0.25] {
            for semantic_floor in [0.30_f64, 0.40, 0.50] {
                let config = HybridFusionConfig {
                    semantic_weight,
                    keyword_weight: 1.0 - semantic_weight,
                    min_final,
                    semantic_floor,
                    keyword_limit: 200,
                    semantic_limit: 50,
                };
                let service = HybridSearchService::new(pool.clone()).with_fusion_config(config);
                let tuning =
                    eval_hybrid_cases(&service, user_id, &memos, TUNING_QUERIES, &embeddings).await;
                hybrid_results.push((config, tuning));
            }
        }
    }
    hybrid_results.sort_by(|a, b| {
        b.1.ndcg
            .partial_cmp(&a.1.ndcg)
            .unwrap_or(std::cmp::Ordering::Equal)
            .then(
                b.1.mrr
                    .partial_cmp(&a.1.mrr)
                    .unwrap_or(std::cmp::Ordering::Equal),
            )
    });
    let best_hybrid = hybrid_results[0].0;
    let best_hybrid_service =
        HybridSearchService::new(pool.clone()).with_fusion_config(best_hybrid);
    let hybrid_tuning = eval_hybrid_cases(
        &best_hybrid_service,
        user_id,
        &memos,
        TUNING_QUERIES,
        &embeddings,
    )
    .await;
    let hybrid_holdout = eval_hybrid_cases(
        &best_hybrid_service,
        user_id,
        &memos,
        HELDOUT_QUERIES,
        &embeddings,
    )
    .await;
    let baseline_hybrid = HybridSearchService::new(pool.clone());
    let baseline_hybrid_holdout = eval_hybrid_cases(
        &baseline_hybrid,
        user_id,
        &memos,
        HELDOUT_QUERIES,
        &embeddings,
    )
    .await;
    let hybrid_grid: Vec<Value> = hybrid_results
        .iter()
        .map(|(config, tuning)| {
            json!({"config": hybrid_config_json(config), "tuning": tuning.json()})
        })
        .collect();

    let report = json!({
        "generatedAt": chrono::Utc::now().to_rfc3339(),
        "dataset": {
            "memoCount": SEEDS.len(),
            "tuningQueries": TUNING_QUERIES.len(),
            "holdoutQueries": HELDOUT_QUERIES.len(),
            "tuningRelated": TUNING_RELATED.len(),
            "holdoutRelated": HELDOUT_RELATED.len(),
        },
        "memory": {
            "gridSize": memory_results.len(),
            "grid": memory_grid,
            "selected": memory_config_json(&best_memory),
            "tuning": memory_tuning.json(),
            "holdout": memory_holdout.json(),
            "baselineHoldout": baseline_memory_holdout.json(),
        },
        "hybrid": {
            "gridSize": hybrid_results.len(),
            "grid": hybrid_grid,
            "selected": hybrid_config_json(&best_hybrid),
            "tuning": hybrid_tuning.json(),
            "holdout": hybrid_holdout.json(),
            "baselineHoldout": baseline_hybrid_holdout.json(),
        },
    });
    let encoded = serde_json::to_string_pretty(&report).expect("serialize tuning report");
    if let Ok(path) = std::env::var("RAG_TUNING_OUT") {
        std::fs::write(&path, &encoded).expect("write tuning report");
    }
    println!("{encoded}");
}
