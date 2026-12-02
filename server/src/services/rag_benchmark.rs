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

use super::{HybridSearchService, MemoryRetrievalService};
use crate::database;
use crate::models::Memo;
use pgvector::Vector;
use serde_json::{json, Value};
use sqlx::PgPool;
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
