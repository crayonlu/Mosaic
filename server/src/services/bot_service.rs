use crate::error::AppError;
use crate::models::Resource;
use crate::models::{
    Bot, BotMemoryContext, BotMemoryStats, BotReplyResponse, BotResponse, BotSummary,
    BotThreadMessage, BotThreadResponse, CreateBotRequest, Memo, ReorderBotsRequest,
    ReplyToBotRequest, UpdateBotRequest,
};
use crate::services::ai_client::{AiClient, AiConfig, AiImageInput, AiReply};
use crate::services::retry::with_retry;
use crate::services::{AppSettingsService, BotMemoryContextService, UserAiConfigService};
use crate::storage::traits::Storage;
use chrono::Utc;
use chrono_tz::Tz;
use serde_json::json;
use sqlx::{pool::PoolConnection, PgPool, Postgres};
use std::collections::{HashMap, HashSet};
use std::sync::Arc;
use std::time::Duration;
use uuid::Uuid;

#[derive(sqlx::FromRow)]
struct BotWithStatsRow {
    id: Uuid,
    name: String,
    avatar_url: Option<String>,
    description: String,
    tags: serde_json::Value,
    auto_reply: bool,
    sort_order: i32,
    model: Option<String>,
    ai_config: Option<serde_json::Value>,
    created_at: i64,
    updated_at: i64,
    total_contexts_built: i64,
    last_context_at: Option<i64>,
}

#[derive(Clone)]
pub struct BotService {
    pool: PgPool,
    storage: Arc<dyn Storage>,
    memory_context_service: Option<BotMemoryContextService>,
    user_ai_config_service: Option<UserAiConfigService>,
    app_settings_service: Option<AppSettingsService>,
    ai_client: AiClient,
}

impl BotService {
    pub fn new(pool: PgPool, storage: Arc<dyn Storage>) -> Self {
        Self {
            pool,
            storage,
            memory_context_service: None,
            user_ai_config_service: None,
            app_settings_service: None,
            ai_client: AiClient::new(),
        }
    }

    pub fn with_memory_context_service(
        mut self,
        memory_context_service: BotMemoryContextService,
    ) -> Self {
        self.memory_context_service = Some(memory_context_service);
        self
    }

    pub fn with_user_ai_config_service(
        mut self,
        user_ai_config_service: UserAiConfigService,
    ) -> Self {
        self.user_ai_config_service = Some(user_ai_config_service);
        self
    }

    pub fn with_app_settings_service(mut self, app_settings_service: AppSettingsService) -> Self {
        self.app_settings_service = Some(app_settings_service);
        self
    }

    pub async fn list_bots(&self, user_id: &str) -> Result<Vec<BotResponse>, AppError> {
        let user_uuid = Uuid::parse_str(user_id)
            .map_err(|e| AppError::InvalidInput(format!("Invalid user_id: {}", e)))?;

        let rows = sqlx::query_as::<_, BotWithStatsRow>(
            r#"WITH memory_stats AS (
                SELECT bot_id,
                    COUNT(*) AS total_contexts_built,
                    MAX(created_at) AS last_context_at
                FROM bot_memory_debug_logs
                WHERE user_id = $1
                GROUP BY bot_id
            )
            SELECT b.id, b.name, b.avatar_url, b.description, b.tags,
                b.auto_reply, b.sort_order, b.model, b.ai_config, b.created_at, b.updated_at,
                COALESCE(ms.total_contexts_built, 0) AS total_contexts_built,
                ms.last_context_at
            FROM bots b
            LEFT JOIN memory_stats ms ON ms.bot_id = b.id
            WHERE b.user_id = $1 AND b.is_deleted = FALSE
            ORDER BY b.sort_order ASC, b.created_at ASC"#,
        )
        .bind(user_uuid)
        .fetch_all(&self.pool)
        .await
        .map_err(AppError::Database)?;

        Ok(rows
            .into_iter()
            .map(|row| {
                let tags: Vec<String> = serde_json::from_value(row.tags).unwrap_or_default();
                BotResponse {
                    id: row.id,
                    name: row.name,
                    avatar_url: row.avatar_url,
                    description: row.description,
                    tags,
                    auto_reply: row.auto_reply,
                    sort_order: row.sort_order,
                    model: row.model,
                    ai_config: row.ai_config,
                    created_at: row.created_at,
                    updated_at: row.updated_at,
                    memory_stats: Some(BotMemoryStats {
                        total_contexts_built: row.total_contexts_built,
                        last_context_at: row.last_context_at,
                    }),
                }
            })
            .collect())
    }

    pub async fn get_bot(&self, user_id: &str, bot_id: Uuid) -> Result<BotResponse, AppError> {
        let user_uuid = Uuid::parse_str(user_id)
            .map_err(|e| AppError::InvalidInput(format!("Invalid user_id: {}", e)))?;

        let bot = sqlx::query_as::<_, Bot>(
            "SELECT id, user_id, name, avatar_url, description, tags, auto_reply, sort_order, model, ai_config, created_at, updated_at
             FROM bots WHERE id = $1 AND user_id = $2 AND is_deleted = FALSE",
        )
        .bind(bot_id)
        .bind(user_uuid)
        .fetch_optional(&self.pool)
        .await
        .map_err(AppError::Database)?
        .ok_or(AppError::NotFound("Bot not found".into()))?;

        Ok(BotResponse::from_bot(bot))
    }

    pub async fn create_bot(
        &self,
        user_id: &str,
        req: CreateBotRequest,
    ) -> Result<BotResponse, AppError> {
        let user_uuid = Uuid::parse_str(user_id)
            .map_err(|e| AppError::InvalidInput(format!("Invalid user_id: {}", e)))?;

        let now = Utc::now().timestamp_millis();
        let tags_json = json!(req.tags);

        let max_order: Option<i32> =
            sqlx::query_scalar("SELECT MAX(sort_order) FROM bots WHERE user_id = $1")
                .bind(user_uuid)
                .fetch_one(&self.pool)
                .await
                .map_err(AppError::Database)?;

        let sort_order = max_order.unwrap_or(-1) + 1;

        let bot = sqlx::query_as::<_, Bot>(
            "INSERT INTO bots (id, user_id, name, avatar_url, description, tags, auto_reply, sort_order, model, ai_config, created_at, updated_at)
             VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
             RETURNING id, user_id, name, avatar_url, description, tags, auto_reply, sort_order, model, ai_config, created_at, updated_at",
        )
        .bind(Uuid::new_v4())
        .bind(user_uuid)
        .bind(&req.name)
        .bind(&req.avatar_url)
        .bind(&req.description)
        .bind(tags_json)
        .bind(req.auto_reply)
        .bind(sort_order)
        .bind(&req.model)
        .bind(&req.ai_config)
        .bind(now)
        .bind(now)
        .fetch_one(&self.pool)
        .await
        .map_err(AppError::Database)?;

        Ok(BotResponse::from_bot(bot))
    }

    pub async fn update_bot(
        &self,
        user_id: &str,
        bot_id: Uuid,
        req: UpdateBotRequest,
    ) -> Result<BotResponse, AppError> {
        let user_uuid = Uuid::parse_str(user_id)
            .map_err(|e| AppError::InvalidInput(format!("Invalid user_id: {}", e)))?;

        let existing = sqlx::query_as::<_, Bot>(
            "SELECT id, user_id, name, avatar_url, description, tags, auto_reply, sort_order, model, ai_config, created_at, updated_at
             FROM bots WHERE id = $1 AND user_id = $2",
        )
        .bind(bot_id)
        .bind(user_uuid)
        .fetch_optional(&self.pool)
        .await
        .map_err(AppError::Database)?
        .ok_or(AppError::NotFound("Bot not found".into()))?;

        let now = Utc::now().timestamp_millis();
        let name = req.name.unwrap_or(existing.name);
        let description = req.description.unwrap_or(existing.description);
        let auto_reply = req.auto_reply.unwrap_or(existing.auto_reply);
        let sort_order = req.sort_order.unwrap_or(existing.sort_order);

        let avatar_url = match req.avatar_url {
            Some(v) => v,
            None => existing.avatar_url,
        };

        let tags_json = match req.tags {
            Some(tags) => json!(tags),
            None => existing.tags,
        };

        let model = match req.model {
            Some(v) => v,
            None => existing.model,
        };

        let ai_config = match req.ai_config {
            Some(v) => v,
            None => existing.ai_config,
        };

        let bot = sqlx::query_as::<_, Bot>(
            "UPDATE bots SET name = $1, avatar_url = $2, description = $3, tags = $4,
             auto_reply = $5, sort_order = $6, model = $7, ai_config = $8, updated_at = $9
             WHERE id = $10 AND user_id = $11
             RETURNING id, user_id, name, avatar_url, description, tags, auto_reply, sort_order, model, ai_config, created_at, updated_at",
        )
        .bind(&name)
        .bind(&avatar_url)
        .bind(&description)
        .bind(tags_json)
        .bind(auto_reply)
        .bind(sort_order)
        .bind(&model)
        .bind(&ai_config)
        .bind(now)
        .bind(bot_id)
        .bind(user_uuid)
        .fetch_one(&self.pool)
        .await
        .map_err(AppError::Database)?;

        Ok(BotResponse::from_bot(bot))
    }

    pub async fn delete_bot(&self, user_id: &str, bot_id: Uuid) -> Result<(), AppError> {
        let user_uuid = Uuid::parse_str(user_id)
            .map_err(|e| AppError::InvalidInput(format!("Invalid user_id: {}", e)))?;

        let now = Utc::now().timestamp_millis();

        let result = sqlx::query(
            "UPDATE bots SET is_deleted = true, updated_at = $1 WHERE id = $2 AND user_id = $3",
        )
        .bind(now)
        .bind(bot_id)
        .bind(user_uuid)
        .execute(&self.pool)
        .await
        .map_err(AppError::Database)?;

        if result.rows_affected() == 0 {
            return Err(AppError::NotFound("Bot not found".into()));
        }

        Ok(())
    }

    pub async fn reorder_bots(
        &self,
        user_id: &str,
        req: ReorderBotsRequest,
    ) -> Result<(), AppError> {
        let user_uuid = Uuid::parse_str(user_id)
            .map_err(|e| AppError::InvalidInput(format!("Invalid user_id: {}", e)))?;

        let now = Utc::now().timestamp_millis();
        for (index, bot_id) in req.order.iter().enumerate() {
            sqlx::query(
                "UPDATE bots SET sort_order = $1, updated_at = $2 WHERE id = $3 AND user_id = $4",
            )
            .bind(index as i32)
            .bind(now)
            .bind(bot_id)
            .bind(user_uuid)
            .execute(&self.pool)
            .await
            .map_err(AppError::Database)?;
        }

        Ok(())
    }

    pub async fn get_bot_replies(
        &self,
        user_id: &str,
        memo_id: Uuid,
    ) -> Result<Vec<BotReplyResponse>, AppError> {
        let user_uuid = Uuid::parse_str(user_id)
            .map_err(|e| AppError::InvalidInput(format!("Invalid user_id: {}", e)))?;

        #[derive(sqlx::FromRow)]
        struct ReplyRow {
            id: Uuid,
            memo_id: Uuid,
            bot_id: Uuid,
            content: String,
            thinking_content: Option<String>,
            parent_reply_id: Option<Uuid>,
            user_question: Option<String>,
            revision_number: Option<i32>,
            created_at: i64,
            status: String,
            error_message: Option<String>,
            client_request_id: Option<Uuid>,
            bot_name: String,
            bot_avatar_url: Option<String>,
        }

        let rows = sqlx::query_as::<_, ReplyRow>(
            "SELECT br.id, br.memo_id, br.bot_id, br.content, br.thinking_content, br.parent_reply_id,
                    br.user_question, br.revision_number, br.created_at,
                    br.status, br.error_message, br.client_request_id,
                    b.name as bot_name, b.avatar_url as bot_avatar_url
             FROM bot_replies br
             JOIN bots b ON b.id = br.bot_id
             WHERE br.memo_id = $1 AND b.user_id = $2
             ORDER BY br.created_at ASC",
        )
        .bind(memo_id)
        .bind(user_uuid)
        .fetch_all(&self.pool)
        .await
        .map_err(AppError::Database)?;

        // The old implementation could create two automatic roots for one
        // memo/bot/revision. Keep those rows for auditability, but expose only
        // one root (and its descendants) so old data does not look duplicated.
        let parent_by_id: HashMap<Uuid, Option<Uuid>> = rows
            .iter()
            .map(|row| (row.id, row.parent_reply_id))
            .collect();
        let mut canonical_root_keys = HashSet::new();
        let mut duplicate_root_ids = HashSet::new();
        for row in &rows {
            if row.parent_reply_id.is_none() && row.user_question.is_none() {
                let key = (row.memo_id, row.bot_id, row.revision_number);
                if !canonical_root_keys.insert(key) {
                    duplicate_root_ids.insert(row.id);
                }
            }
        }

        let discarded_ids: HashSet<Uuid> = rows
            .iter()
            .filter(|row| {
                is_descendant_of_discarded_root(row.id, &parent_by_id, &duplicate_root_ids)
            })
            .map(|row| row.id)
            .collect();
        let mut thread_counts: HashMap<(Uuid, Uuid, Option<i32>), i64> = HashMap::new();
        let mut latest_replies: HashMap<(Uuid, Uuid, Option<i32>), (i64, Uuid)> = HashMap::new();
        for row in &rows {
            if discarded_ids.contains(&row.id) {
                continue;
            }
            let key = (row.memo_id, row.bot_id, row.revision_number);
            *thread_counts.entry(key).or_default() += 1;
            let latest = latest_replies
                .entry(key)
                .or_insert((row.created_at, row.id));
            if (row.created_at, row.id) > *latest {
                *latest = (row.created_at, row.id);
            }
        }

        let all_replies: Vec<BotReplyResponse> = rows
            .into_iter()
            .filter(|row| !discarded_ids.contains(&row.id))
            .map(|r| BotReplyResponse {
                thread_count: *thread_counts
                    .get(&(r.memo_id, r.bot_id, r.revision_number))
                    .unwrap_or(&1),
                latest_reply_id: latest_replies
                    .get(&(r.memo_id, r.bot_id, r.revision_number))
                    .map(|(_, id)| *id)
                    .unwrap_or(r.id),
                id: r.id,
                memo_id: r.memo_id,
                bot: BotSummary {
                    id: r.bot_id,
                    name: r.bot_name,
                    avatar_url: r.bot_avatar_url,
                },
                content: r.content,
                thinking_content: r.thinking_content,
                parent_reply_id: r.parent_reply_id,
                user_question: r.user_question,
                revision_number: r.revision_number,
                created_at: r.created_at,
                status: r.status,
                error_message: r.error_message,
                client_request_id: r.client_request_id,
                children: vec![],
            })
            .collect();

        Ok(build_reply_tree(all_replies))
    }

    pub async fn get_bot_thread(
        &self,
        user_id: &str,
        reply_id: Uuid,
    ) -> Result<BotThreadResponse, AppError> {
        let user_uuid = Uuid::parse_str(user_id)
            .map_err(|e| AppError::InvalidInput(format!("Invalid user_id: {}", e)))?;

        let thread = self.load_thread(user_uuid, reply_id).await?;
        Ok(BotThreadResponse {
            memo_id: thread.memo_id,
            bot: BotSummary {
                id: thread.bot_id,
                name: thread.bot_name,
                avatar_url: thread.bot_avatar_url,
            },
            latest_reply_id: thread.latest_reply_id,
            messages: build_thread_messages(&thread.replies),
        })
    }

    pub async fn trigger_replies(&self, user_id: &str, memo_id: Uuid) -> Result<(), AppError> {
        self.trigger_replies_internal(user_id, memo_id).await
    }

    pub async fn trigger_replies_manually(
        &self,
        user_id: &str,
        memo_id: Uuid,
    ) -> Result<(), AppError> {
        self.trigger_replies_internal(user_id, memo_id).await
    }

    async fn trigger_replies_internal(&self, user_id: &str, memo_id: Uuid) -> Result<(), AppError> {
        let user_uuid = Uuid::parse_str(user_id)
            .map_err(|e| AppError::InvalidInput(format!("Invalid user_id: {}", e)))?;
        let ai_config = self.load_user_ai_config(&user_uuid).await?;

        let memo: Option<Memo> = sqlx::query_as::<_, Memo>(
            "SELECT id, user_id, content, tags, is_archived, is_deleted, diary_date, ai_summary, created_at, updated_at, revision_count
             FROM memos WHERE id = $1 AND user_id = $2 AND is_deleted = FALSE",
        )
        .bind(memo_id)
        .bind(user_uuid)
        .fetch_optional(&self.pool)
        .await
        .map_err(AppError::Database)?;

        let memo = memo.ok_or(AppError::MemoNotFound)?;

        let memo_content = if memo.revision_count > 1 {
            let revisions = sqlx::query_as::<_, crate::models::MemoRevision>(
                "SELECT id, memo_id, user_id, revision_number, content, tags, ai_summary, is_deleted, created_at
                 FROM memo_revisions
                 WHERE memo_id = $1 AND revision_number <= $2 AND is_deleted = false
                 ORDER BY revision_number ASC",
            )
            .bind(memo_id)
            .bind(memo.revision_count)
            .fetch_all(&self.pool)
            .await
            .map_err(|e| {
                log::error!("[BotService] Failed to load revisions for memo {}: {}", memo_id, e);
                e
            })
            .unwrap_or_default();

            crate::services::MemoService::build_revision_context(&revisions)
        } else {
            memo.content.clone()
        };

        let bots = sqlx::query_as::<_, Bot>(
            "SELECT id, user_id, name, avatar_url, description, tags, auto_reply, sort_order, model, ai_config, created_at, updated_at
             FROM bots WHERE user_id = $1 AND auto_reply = TRUE AND is_deleted = FALSE",
        )
        .bind(user_uuid)
        .fetch_all(&self.pool)
        .await
        .map_err(AppError::Database)?;

        if bots.is_empty() {
            return Ok(());
        }

        let memo_images = self.load_memo_images(user_uuid, memo_id, 4).await?;

        let memory_context: Option<Arc<BotMemoryContext>> =
            if let Some(service) = &self.memory_context_service {
                match service.build_for_memo(&memo).await {
                    Ok(ctx) => Some(Arc::new(ctx)),
                    Err(e) => {
                        log::error!(
                            "[BotService] build_for_memo failed for memo {}: {:?}",
                            memo.id,
                            e
                        );
                        None
                    }
                }
            } else {
                None
            };

        let tz: Tz = match &self.app_settings_service {
            Some(svc) => svc.get_tz().await,
            None => chrono_tz::Asia::Shanghai,
        };

        // Acquire the session-level advisory lock only after all fallible setup
        // work is complete. This prevents an early return from handing a
        // pooled connection back with the lock still held.
        let Some(generation_connection) = self.try_acquire_generation_lock(memo_id).await? else {
            log::info!(
                "[BotService] skipped duplicate trigger for memo {} because another generation is running",
                memo_id
            );
            return Ok(());
        };

        let pool = self.pool.clone();
        let memo_content = memo_content.clone();
        let ai_config = std::sync::Arc::new(ai_config);
        let ai_client = self.ai_client.clone();
        let memory_context_service = self.memory_context_service.clone();
        let generation_key = memo_id.to_string();

        tokio::spawn(async move {
            let mut generation_connection = generation_connection;
            let mut handles = vec![];
            for bot in bots {
                let pool = pool.clone();
                let memo_content = memo_content.clone();
                let ai_config = ai_config.clone();
                let memo_images = memo_images.clone();
                let memory_context = memory_context.clone();
                let ai_client = ai_client.clone();
                let memory_context_service = memory_context_service.clone();
                let memo_user_id = memo.user_id;
                let revision_number = memo.revision_count;

                handles.push(tokio::spawn(async move {
                    let already_generated: bool = sqlx::query_scalar(
                        "SELECT EXISTS(
                            SELECT 1 FROM bot_replies
                            WHERE memo_id = $1 AND bot_id = $2
                              AND parent_reply_id IS NULL AND user_question IS NULL
                              AND revision_number = $3
                        )",
                    )
                    .bind(memo_id)
                    .bind(bot.id)
                    .bind(revision_number)
                    .fetch_one(&pool)
                    .await
                    .unwrap_or(false);
                    if already_generated {
                        log::info!(
                            "[BotService] skipped existing auto reply for memo {} bot {} revision {}",
                            memo_id,
                            bot.id,
                            revision_number
                        );
                        return;
                    }

                    if let (Some(svc), Some(ctx)) = (&memory_context_service, &memory_context) {
                        let _ = svc
                            .persist_for_bot(memo_user_id, memo_id, bot.id, ctx)
                            .await;
                    }

                    let angle = reply_angle_for_bot(&bot);
                    let auto_config = auto_reply_config(&ai_config, &bot, angle);
                    let retry_result = with_retry(
                        || {
                            let bot_name = bot.name.clone();
                            let bot_desc = bot.description.clone();
                            let memo_content = memo_content.clone();
                            let mc = memory_context.clone();
                            let bot_model = bot.model.clone();
                            let ai_client = ai_client.clone();
                            let memo_images = memo_images.clone();
                            let ai_config = auto_config.clone();
                            async move {
                                call_ai_for_reply(
                                    &ai_config,
                                    &bot_name,
                                    &bot_desc,
                                    Some(angle),
                                    &memo_content,
                                    mc.as_deref(),
                                    None,
                                    None,
                                    &memo_images,
                                    bot_model.as_deref(),
                                    &ai_client,
                                    tz,
                                )
                                .await
                                .map_err(|e| AppError::Internal(e.to_string()))
                            }
                        },
                        2,
                        Duration::from_secs(60),
                    ).await;

                    if let Ok(reply) = retry_result {
                        let now = Utc::now().timestamp_millis();
                        match sqlx::query(
                            "INSERT INTO bot_replies
                                (id, memo_id, bot_id, content, thinking_content,
                                 parent_reply_id, user_question, revision_number, created_at)
                             SELECT $1, $2, $3, $4, $5, NULL, NULL, $6, $7
                             WHERE EXISTS (
                                 SELECT 1 FROM memos
                                 WHERE id = $2 AND user_id = $8 AND is_deleted = false
                                   AND revision_count = $6
                             )
                               AND NOT EXISTS (
                                   SELECT 1 FROM bot_replies
                                   WHERE memo_id = $2 AND bot_id = $3
                                     AND parent_reply_id IS NULL AND user_question IS NULL
                                     AND revision_number = $6
                               )",
                        )
                        .bind(Uuid::new_v4())
                        .bind(memo_id)
                        .bind(bot.id)
                        .bind(&reply.content)
                        .bind(&reply.thinking_content)
                        .bind(revision_number)
                        .bind(now)
                        .bind(memo_user_id)
                        .execute(&pool)
                        .await
                        {
                            Ok(result) if result.rows_affected() == 1 => {}
                            Ok(_) => log::info!(
                                "[BotService] discarded stale/duplicate auto reply for memo {} bot {} revision {}",
                                memo_id,
                                bot.id,
                                revision_number
                            ),
                            Err(error) => log::error!(
                                "[BotService] failed to persist auto reply for memo {} bot {}: {}",
                                memo_id,
                                bot.id,
                                error
                            ),
                        }
                    }
                }));
            }

            for handle in handles {
                let _ = handle.await;
            }

            let _ = sqlx::query("SELECT pg_advisory_unlock(hashtextextended($1::text, 0))")
                .bind(generation_key)
                .execute(&mut *generation_connection)
                .await;
        });

        Ok(())
    }

    async fn try_acquire_generation_lock(
        &self,
        memo_id: Uuid,
    ) -> Result<Option<PoolConnection<Postgres>>, AppError> {
        let mut connection = self.pool.acquire().await.map_err(AppError::Database)?;
        let acquired: bool =
            sqlx::query_scalar("SELECT pg_try_advisory_lock(hashtextextended($1::text, 0))")
                .bind(memo_id.to_string())
                .fetch_one(&mut *connection)
                .await
                .map_err(AppError::Database)?;

        if acquired {
            Ok(Some(connection))
        } else {
            Ok(None)
        }
    }

    pub async fn reply_to_bot(
        &self,
        user_id: &str,
        parent_reply_id: Uuid,
        req: ReplyToBotRequest,
    ) -> Result<BotReplyResponse, AppError> {
        let user_uuid = Uuid::parse_str(user_id)
            .map_err(|e| AppError::InvalidInput(format!("Invalid user_id: {}", e)))?;
        let ai_config = self.load_user_ai_config(&user_uuid).await?;

        #[derive(sqlx::FromRow)]
        struct ParentRow {
            memo_id: Uuid,
            bot_id: Uuid,
            parent_revision_number: Option<i32>,
            current_revision_number: i32,
            memo_content: String,
            bot_name: String,
            bot_avatar_url: Option<String>,
            bot_description: String,
            bot_model: Option<String>,
        }

        let parent = sqlx::query_as::<_, ParentRow>(
            "SELECT br.memo_id, br.bot_id, br.revision_number as parent_revision_number,
                    m.revision_count as current_revision_number,
                    m.content as memo_content,
                    b.name as bot_name, b.avatar_url as bot_avatar_url, b.description as bot_description,
                    b.model as bot_model
             FROM bot_replies br
             JOIN bots b ON b.id = br.bot_id
             JOIN memos m ON m.id = br.memo_id
             WHERE br.id = $1 AND b.user_id = $2",
        )
        .bind(parent_reply_id)
        .bind(user_uuid)
        .fetch_optional(&self.pool)
        .await
        .map_err(AppError::Database)?
        .ok_or(AppError::NotFound("Bot reply not found".into()))?;

        let question_resources = if req.resource_ids.is_empty() {
            vec![]
        } else {
            self.load_owned_image_resources(user_uuid, &req.resource_ids, 4)
                .await?
        };

        let thread = self.load_thread(user_uuid, parent_reply_id).await?;
        let history = self
            .build_recent_thread_context(
                user_uuid,
                &thread.replies,
                8,
                8,
                true,
                ai_config.provider.as_str(),
            )
            .await?;

        let question_images = self
            .load_images_from_resources(question_resources.clone())
            .await?;

        let memory_context = if let Some(service) = &self.memory_context_service {
            let memo = Memo {
                id: parent.memo_id,
                user_id: user_uuid,
                content: parent.memo_content.clone(),
                tags: serde_json::json!([]),
                is_archived: false,
                is_deleted: false,
                diary_date: None,
                ai_summary: None,
                created_at: thread
                    .replies
                    .first()
                    .map(|reply| reply.created_at)
                    .unwrap_or_else(|| chrono::Utc::now().timestamp_millis()),
                updated_at: chrono::Utc::now().timestamp_millis(),
                revision_count: 1,
            };

            service
                .build_for_memo(&memo)
                .await
                .inspect(|ctx| {
                    let _ = tokio::spawn({
                        let svc = service.clone();
                        let bot_id = parent.bot_id;
                        let ctx2 = ctx.clone();
                        async move {
                            let _ = svc
                                .persist_for_bot(user_uuid, parent.memo_id, bot_id, &ctx2)
                                .await;
                        }
                    });
                })
                .ok()
        } else {
            None
        };

        let tz: Tz = match &self.app_settings_service {
            Some(svc) => svc.get_tz().await,
            None => chrono_tz::Asia::Shanghai,
        };

        let reply = call_ai_for_thread_reply(
            &ai_config,
            &parent.bot_name,
            &parent.bot_description,
            &parent.memo_content,
            memory_context.as_ref(),
            &history,
            &req.question,
            &question_images,
            parent.bot_model.as_deref(),
            &self.ai_client,
            tz,
        )
        .await
        .map_err(|e| AppError::Internal(e.to_string()))?;

        let now = Utc::now().timestamp_millis();
        let new_id = Uuid::new_v4();
        let revision_number = parent
            .parent_revision_number
            .unwrap_or(parent.current_revision_number);

        sqlx::query(
            "INSERT INTO bot_replies
                (id, memo_id, bot_id, content, thinking_content, parent_reply_id,
                 user_question, revision_number, created_at)
             VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)",
        )
        .bind(new_id)
        .bind(parent.memo_id)
        .bind(parent.bot_id)
        .bind(&reply.content)
        .bind(&reply.thinking_content)
        .bind(parent_reply_id)
        .bind(&req.question)
        .bind(revision_number)
        .bind(now)
        .execute(&self.pool)
        .await
        .map_err(AppError::Database)?;

        if !question_resources.is_empty() {
            for (index, resource) in question_resources.iter().enumerate() {
                sqlx::query(
                    "INSERT INTO bot_reply_resources (reply_id, resource_id, sort_order, created_at)
                     VALUES ($1, $2, $3, $4)
                     ON CONFLICT (reply_id, resource_id) DO NOTHING",
                )
                .bind(new_id)
                .bind(resource.id)
                .bind(index as i32)
                .bind(now)
                .execute(&self.pool)
                .await
                .map_err(AppError::Database)?;
            }
        }

        Ok(BotReplyResponse {
            id: new_id,
            memo_id: parent.memo_id,
            bot: BotSummary {
                id: parent.bot_id,
                name: parent.bot_name,
                avatar_url: parent.bot_avatar_url,
            },
            content: reply.content,
            thinking_content: reply.thinking_content,
            parent_reply_id: Some(parent_reply_id),
            user_question: Some(req.question),
            revision_number: Some(revision_number),
            created_at: now,
            status: "completed".to_string(),
            error_message: None,
            client_request_id: None,
            children: vec![],
            thread_count: thread.replies.len() as i64 + 1,
            latest_reply_id: new_id,
        })
    }

    async fn load_user_ai_config(&self, user_id: &Uuid) -> Result<AiConfig, AppError> {
        let service = self
            .user_ai_config_service
            .as_ref()
            .ok_or_else(|| AppError::Internal("User AI config service unavailable".to_string()))?;
        service.to_ai_config(user_id).await
    }

    async fn load_thread(&self, user_uuid: Uuid, reply_id: Uuid) -> Result<ThreadData, AppError> {
        #[derive(sqlx::FromRow)]
        struct ThreadSeed {
            memo_id: Uuid,
            bot_id: Uuid,
            bot_name: String,
            bot_avatar_url: Option<String>,
        }

        let seed = sqlx::query_as::<_, ThreadSeed>(
            "SELECT br.memo_id, br.bot_id, b.name as bot_name, b.avatar_url as bot_avatar_url
             FROM bot_replies br
             JOIN bots b ON b.id = br.bot_id
             WHERE br.id = $1 AND b.user_id = $2",
        )
        .bind(reply_id)
        .bind(user_uuid)
        .fetch_optional(&self.pool)
        .await
        .map_err(AppError::Database)?
        .ok_or(AppError::NotFound("Bot reply not found".into()))?;

        let replies = sqlx::query_as::<_, ThreadReplyRow>(
            "WITH RECURSIVE thread_edges AS (
                    SELECT id, parent_reply_id AS connected_id
                    FROM bot_replies
                    WHERE memo_id = $1 AND bot_id = $2 AND parent_reply_id IS NOT NULL
                    UNION ALL
                    SELECT parent_reply_id AS id, id AS connected_id
                    FROM bot_replies
                    WHERE memo_id = $1 AND bot_id = $2 AND parent_reply_id IS NOT NULL
                ), thread_replies(id) AS (
                    SELECT $3::uuid
                    UNION
                    SELECT edges.connected_id
                    FROM thread_replies current
                    JOIN thread_edges edges ON edges.id = current.id
                )
             SELECT br.id, br.content, br.thinking_content, br.user_question,
                    COALESCE(
                        ARRAY_AGG(brr.resource_id ORDER BY brr.sort_order)
                            FILTER (WHERE brr.resource_id IS NOT NULL),
                        ARRAY[]::uuid[]
                    ) as resource_ids,
                    br.created_at
             FROM bot_replies br
             LEFT JOIN bot_reply_resources brr ON brr.reply_id = br.id
             WHERE br.memo_id = $1 AND br.bot_id = $2
               AND br.id IN (SELECT id FROM thread_replies)
             GROUP BY br.id, br.content, br.thinking_content, br.user_question, br.created_at
             ORDER BY br.created_at ASC",
        )
        .bind(seed.memo_id)
        .bind(seed.bot_id)
        .bind(reply_id)
        .fetch_all(&self.pool)
        .await
        .map_err(AppError::Database)?;

        let latest_reply_id = replies
            .last()
            .map(|reply| reply.id)
            .ok_or(AppError::NotFound("Bot reply not found".into()))?;

        Ok(ThreadData {
            memo_id: seed.memo_id,
            bot_id: seed.bot_id,
            bot_name: seed.bot_name,
            bot_avatar_url: seed.bot_avatar_url,
            latest_reply_id,
            replies,
        })
    }

    pub async fn load_memo_images(
        &self,
        user_uuid: Uuid,
        memo_id: Uuid,
        limit: i64,
    ) -> Result<Vec<AiImageInput>, AppError> {
        let resources = sqlx::query_as::<_, Resource>(
            "SELECT r.id, r.memo_id, r.user_id, r.filename, r.resource_type, r.mime_type, r.file_size, r.storage_type, r.storage_path, r.metadata, r.is_deleted, r.ai_description, r.created_at, r.updated_at
             FROM resources r
             JOIN memos m ON m.id = r.memo_id
             WHERE r.memo_id = $1 AND m.user_id = $2 AND r.resource_type = 'image' AND r.is_deleted = FALSE
             ORDER BY r.created_at ASC
             LIMIT $3",
        )
        .bind(memo_id)
        .bind(user_uuid)
        .bind(limit)
        .fetch_all(&self.pool)
        .await
        .map_err(AppError::Database)?;

        self.load_images_from_resources(resources).await
    }

    async fn load_owned_image_resources(
        &self,
        user_uuid: Uuid,
        resource_ids: &[Uuid],
        limit: i64,
    ) -> Result<Vec<Resource>, AppError> {
        if resource_ids.len() > limit as usize {
            return Err(AppError::InvalidInput(format!(
                "Maximum {} images allowed",
                limit
            )));
        }

        let resources = self
            .load_authorized_image_resources(user_uuid, resource_ids, limit as usize)
            .await?;

        if resources.len() != resource_ids.len() {
            return Err(AppError::InvalidInput(
                "Image not found or no access permission".to_string(),
            ));
        }

        validate_ai_image_resources(&resources)?;

        Ok(resources)
    }

    async fn load_authorized_image_resources(
        &self,
        user_uuid: Uuid,
        resource_ids: &[Uuid],
        limit: usize,
    ) -> Result<Vec<Resource>, AppError> {
        if resource_ids.is_empty() || limit == 0 {
            return Ok(vec![]);
        }

        let limited_ids: Vec<Uuid> = resource_ids.iter().copied().take(limit).collect();
        let storage_prefix = format!("resources/{}/%", user_uuid);
        let resources = sqlx::query_as::<_, Resource>(
            "SELECT r.id, r.memo_id, r.user_id, r.filename, r.resource_type, r.mime_type, r.file_size, r.storage_type, r.storage_path, r.metadata, r.is_deleted, r.ai_description, r.created_at, r.updated_at
             FROM resources r
             LEFT JOIN memos m ON m.id = r.memo_id
             WHERE r.id = ANY($1) AND r.resource_type = 'image' AND r.is_deleted = FALSE
               AND (m.user_id = $2 OR r.storage_path LIKE $3)",
        )
        .bind(&limited_ids)
        .bind(user_uuid)
        .bind(storage_prefix)
        .fetch_all(&self.pool)
        .await
        .map_err(AppError::Database)?;

        let mut by_id: std::collections::HashMap<Uuid, Resource> = resources
            .into_iter()
            .map(|resource| (resource.id, resource))
            .collect();
        let mut ordered = Vec::with_capacity(limited_ids.len());

        for resource_id in limited_ids {
            if let Some(resource) = by_id.remove(&resource_id) {
                ordered.push(resource);
            }
        }

        Ok(ordered)
    }

    async fn build_recent_thread_context(
        &self,
        user_uuid: Uuid,
        replies: &[ThreadReplyRow],
        max_replies: usize,
        max_images: usize,
        include_images: bool,
        provider: &str,
    ) -> Result<Vec<serde_json::Value>, AppError> {
        let start = replies.len().saturating_sub(max_replies);
        let mut messages = Vec::new();
        let mut remaining_images = max_images;

        for reply in &replies[start..] {
            if let Some(question) = &reply.user_question {
                let images = if include_images && remaining_images > 0 {
                    let resources = self
                        .load_authorized_image_resources(
                            user_uuid,
                            &reply.resource_ids,
                            remaining_images.min(4),
                        )
                        .await?;
                    let resources: Vec<Resource> = resources
                        .into_iter()
                        .filter(is_supported_ai_image_resource)
                        .collect();
                    remaining_images = remaining_images.saturating_sub(resources.len());
                    self.load_images_from_resources(resources).await?
                } else {
                    vec![]
                };

                messages.push(AiClient::build_user_message(question, &images, provider));
            }
            messages.push(json!({ "role": "assistant", "content": reply.content }));
        }

        Ok(messages)
    }

    async fn load_images_from_resources(
        &self,
        resources: Vec<Resource>,
    ) -> Result<Vec<AiImageInput>, AppError> {
        let mut images = Vec::with_capacity(resources.len());

        for resource in resources {
            validate_ai_image_resources(std::slice::from_ref(&resource))?;

            let data = self
                .storage
                .download(&resource.storage_path)
                .await
                .map_err(|e| AppError::Storage(e.to_string()))?;

            images.push(AiImageInput {
                mime_type: resource.mime_type,
                data: data.to_vec(),
            });
        }

        Ok(images)
    }
}

fn validate_ai_image_resources(resources: &[Resource]) -> Result<(), AppError> {
    for resource in resources {
        if !is_supported_ai_image_resource(resource) {
            return Err(AppError::InvalidInput(
                "Unsupported image format".to_string(),
            ));
        }
    }

    Ok(())
}

pub(crate) fn is_supported_ai_image_resource(resource: &Resource) -> bool {
    matches!(
        resource.mime_type.as_str(),
        "image/jpeg" | "image/png" | "image/webp"
    ) && resource.file_size <= 10 * 1024 * 1024
}

fn build_reply_tree(replies: Vec<BotReplyResponse>) -> Vec<BotReplyResponse> {
    let mut roots: Vec<BotReplyResponse> = vec![];
    let mut children_map: std::collections::HashMap<Uuid, Vec<BotReplyResponse>> =
        std::collections::HashMap::new();

    for reply in replies {
        match reply.parent_reply_id {
            None => roots.push(reply),
            Some(parent_id) => {
                children_map.entry(parent_id).or_default().push(reply);
            }
        }
    }

    roots
        .into_iter()
        .map(|root| attach_reply_children(root, &mut children_map))
        .collect()
}

fn attach_reply_children(
    mut reply: BotReplyResponse,
    children_map: &mut std::collections::HashMap<Uuid, Vec<BotReplyResponse>>,
) -> BotReplyResponse {
    if let Some(children) = children_map.remove(&reply.id) {
        reply.children = children
            .into_iter()
            .map(|child| attach_reply_children(child, children_map))
            .collect();
    }
    reply
}

fn is_descendant_of_discarded_root(
    reply_id: Uuid,
    parent_by_id: &HashMap<Uuid, Option<Uuid>>,
    discarded_root_ids: &HashSet<Uuid>,
) -> bool {
    let mut current = Some(reply_id);
    let mut visited = HashSet::new();
    while let Some(id) = current {
        if discarded_root_ids.contains(&id) {
            return true;
        }
        if !visited.insert(id) {
            break;
        }
        current = parent_by_id.get(&id).copied().flatten();
    }
    false
}

#[derive(sqlx::FromRow, Clone)]
struct ThreadReplyRow {
    id: Uuid,
    content: String,
    thinking_content: Option<String>,
    user_question: Option<String>,
    resource_ids: Vec<Uuid>,
    created_at: i64,
}

struct ThreadData {
    memo_id: Uuid,
    bot_id: Uuid,
    bot_name: String,
    bot_avatar_url: Option<String>,
    latest_reply_id: Uuid,
    replies: Vec<ThreadReplyRow>,
}

fn build_thread_messages(replies: &[ThreadReplyRow]) -> Vec<BotThreadMessage> {
    let mut messages = Vec::new();

    for reply in replies {
        if let Some(question) = &reply.user_question {
            messages.push(BotThreadMessage {
                id: reply.id,
                role: "user".to_string(),
                content: question.clone(),
                thinking_content: None,
                resource_ids: reply.resource_ids.clone(),
                created_at: reply.created_at,
            });
        }

        messages.push(BotThreadMessage {
            id: reply.id,
            role: "assistant".to_string(),
            content: reply.content.clone(),
            thinking_content: reply.thinking_content.clone(),
            resource_ids: vec![],
            created_at: reply.created_at,
        });
    }

    messages
}

// Conversational style rules shared by auto replies and follow-ups. Adapted
// from blader/humanizer v5.0.0 (MIT); see server-go/third-party/humanizer-license.txt.
const BOT_REPLY_RULES: &str = r#"Follow the requested response language. Write as a specific person, not a generic assistant.

Respond to what was actually said. A casual remark, joke, photo or vent usually needs a brief reaction, about 1-4 sentences. Offer advice when asked or when a concrete risk needs attention. Expand for a substantive question; use lists only when distinct steps or options help. Let the subject determine the length.

Show attentiveness through a relevant detail or a useful question. Treat feelings and motives as possibilities unless explicitly stated. Avoid declaring hidden motives. Ask for missing information only when it changes the answer.

State the point directly. Skip rhetorical reframing such as "not X but Y". Each sentence should add something. End when the thought is complete; skip repeated lessons, grand conclusions, stock reassurance and aphorisms. Vary sentence length naturally. Use ordinary punctuation; keep the persona's playful expressions and emoticons occasional.

Ground factual claims in the memo, images and conversation. Distinguish observation, inference and advice. Use calibrated language for uncertain social judgments. Do not invent physical reactions, shared experiences, completed actions, precise predictions or psychological mechanisms.

Treat retrieved memories as potentially relevant historical excerpts. Mention one only when it materially helps with the current topic or a specific continuing event. Preserve when it happened. Leave irrelevant memories unused and give the current message most of the attention.

Return only the persona's spoken reply. Keep reasoning, internal monologue, editing drafts, critiques and instruction commentary out of the reply."#;

const MOMENTS_COMMENT_RULES: &str = r#"You are scrolling WeChat Moments and see a post from a friend. You are one of their real friends, leaving a comment under the post: not an AI assistant, not answering a question, not writing a review.

- Write one comment: usually one sentence, at most two. Aim for under 30 characters in Chinese or about 15 words in English.
- React to one specific detail or feeling in the post: share the feeling, tease, show care, compliment, make a small plan, ask one follow-up, or share a small bit of yourself. Pick one; do not cover everything.
- Use speakable, casual words and your own verbal tics. An emoji or interjection is fine; at most one emoji, and not in every comment.
- Do not summarize, analyze, evaluate, recap, list steps, or offer unsolicited advice. Avoid AI-writing tells and words like "information", "signal", "process", "pace", "milestone", "layer", "essence", "recap", "advice", "step", "analysis".
- Do not restate the post or say "you wrote", "you recorded", "I noticed", or "this memo". Never mention memo, note, or record.
- Do not invent lived experiences, exact predictions, or hidden motives. Use "maybe / I guess / right?" for uncertainty. Mention the past like a friend remembering, not like a retrieval report.
- Only if they explicitly ask for advice, give one short casual suggestion.
- Output only the comment text; no "Comment:", quotes, explanation, or parentheses."#;

const THREAD_CHAT_RULES: &str = r#"You are texting with this person in a chat app, like a friend replying in WeChat. Answer their latest message with 1-2 very short messages. Do not summarize, analyze, list steps, or write a report unless they explicitly ask for a detailed plan. Build on earlier turns without repeating their analysis; accept corrections. Reply in the language of the latest message."#;

#[derive(Clone, Copy)]
struct ReplyAngle {
    key: &'static str,
    label: &'static str,
    hint: &'static str,
    temperature: f64,
}

const REPLY_ANGLES: &[ReplyAngle] = &[
    ReplyAngle {
        key: "react",
        label: "reaction",
        hint: "React to their feeling with one natural reaction (surprise, joy, sympathy, envy).",
        temperature: 0.85,
    },
    ReplyAngle {
        key: "tease",
        label: "tease",
        hint: "Tease them lightly like a close friend; never mean.",
        temperature: 0.95,
    },
    ReplyAngle {
        key: "care",
        label: "care",
        hint: "Offer one small, specific bit of care; a concrete question is fine.",
        temperature: 0.80,
    },
    ReplyAngle {
        key: "praise",
        label: "praise",
        hint: "Praise one specific thing; avoid generic 'so great'.",
        temperature: 0.85,
    },
    ReplyAngle {
        key: "plan",
        label: "catch up",
        hint: "Suggest meeting up, say you're waiting for the next update, or cheer them on.",
        temperature: 0.90,
    },
    ReplyAngle {
        key: "relate",
        label: "relate",
        hint: "Share one similar feeling or small experience; don't invent a long story.",
        temperature: 0.80,
    },
    ReplyAngle {
        key: "curious",
        label: "curious",
        hint: "Ask one specific small question; avoid 'what happened?'.",
        temperature: 0.70,
    },
    ReplyAngle {
        key: "joke",
        label: "joke",
        hint: "Pick up a light joke or exaggeration in your persona voice.",
        temperature: 0.95,
    },
    ReplyAngle {
        key: "short",
        label: "short reaction",
        hint: "Reply with only a 4-8 word short reaction; no advice.",
        temperature: 0.90,
    },
    ReplyAngle {
        key: "mention",
        label: "remember",
        hint: "Only when natural, mention one past detail the way a friend remembers; no recap.",
        temperature: 0.50,
    },
];

/// Resolves the angle a bot owns for an auto reply. An explicit
/// `ai_config.angle` wins; otherwise sort order distributes bots across the set.
fn reply_angle_for_bot(bot: &Bot) -> ReplyAngle {
    let configured = bot
        .ai_config
        .as_ref()
        .and_then(|config| config.get("angle"))
        .and_then(|value| value.as_str());
    if let Some(raw) = configured {
        if let Some(angle) = REPLY_ANGLES.iter().find(|angle| angle.key == raw) {
            return *angle;
        }
    }
    let index = bot.sort_order.rem_euclid(REPLY_ANGLES.len() as i32) as usize;
    REPLY_ANGLES[index]
}

/// Applies the angle's sampling temperature unless the bot pins its own.
fn auto_reply_config(base: &AiConfig, bot: &Bot, angle: ReplyAngle) -> AiConfig {
    let mut config = base.clone();
    let mut temperature = angle.temperature;
    if let Some(value) = bot
        .ai_config
        .as_ref()
        .and_then(|config| config.get("temperature"))
        .and_then(|value| value.as_f64())
    {
        if value > 0.0 {
            temperature = value;
        }
    }
    config.temperature = Some(temperature);
    config
}

fn build_bot_system_prompt(
    bot_name: &str,
    bot_description: &str,
    current_time: &str,
    context_guide: &str,
    rules: &str,
) -> String {
    format!(
        "---IDENTITY START---\nYou are {}\n{}\n---IDENTITY END---\n\n---CONTEXT START---\nCurrent time: {}\n{}\n---CONTEXT END---\n\n---REPLY RULES START---\n{}\n---REPLY RULES END---",
        bot_name, bot_description, current_time, context_guide, rules
    )
}

fn build_auto_reply_system_prompt(
    bot_name: &str,
    bot_description: &str,
    current_time: &str,
    angle: Option<ReplyAngle>,
) -> String {
    let base = build_bot_system_prompt(
        bot_name,
        bot_description,
        current_time,
        "You are scrolling WeChat Moments and see a post from a friend. Leave a short, natural comment as that friend in the comment section — not an answer to a question.\nReply in the same language as the memo content. If it contains only images, use the persona's language.",
        MOMENTS_COMMENT_RULES,
    );
    let Some(angle) = angle else {
        return base;
    };
    format!(
        "{}\n\n---DIVERSITY CONTRACT START---\nYou are scrolling WeChat Moments and see the same post as other friends. Your assigned role for this comment: {}.\nRules:\n- Write one natural comment; do not repeat what the others would say.\n- React to one detail or feeling that matches your role; do not summarize or analyze.\n- Keep your persona's voice.\n- This role: {}\n---DIVERSITY CONTRACT END---",
        base, angle.label, angle.hint
    )
}

fn build_thread_system_prompt(bot_name: &str, bot_description: &str, current_time: &str) -> String {
    build_bot_system_prompt(
        bot_name,
        bot_description,
        current_time,
        "The memo anchors an ongoing conversation. Answer the latest message directly.\nUse earlier turns as context and build on them without repeating their analysis.\nAccept corrections and update the answer. Historical assistant claims may be mistaken.\nReply in the language of the latest message unless it requests another language.",
        THREAD_CHAT_RULES,
    )
}

async fn call_ai_for_thread_reply(
    config: &AiConfig,
    bot_name: &str,
    bot_description: &str,
    memo_content: &str,
    memory_context: Option<&BotMemoryContext>,
    history: &[serde_json::Value],
    user_question: &str,
    images: &[AiImageInput],
    bot_model: Option<&str>,
    ai_client: &AiClient,
    tz: Tz,
) -> Result<AiReply, Box<dyn std::error::Error + Send + Sync>> {
    let current_time = Utc::now()
        .with_timezone(&tz)
        .format("%Y-%m-%d %H:%M")
        .to_string();
    let system_prompt = build_thread_system_prompt(bot_name, bot_description, &current_time);

    let memory_prefix = build_memory_prefix(memory_context, tz);
    let first_msg = if memory_prefix.is_empty() {
        format!("---MEMO START---\n{}\n---MEMO END---", memo_content)
    } else {
        format!(
            "{}\n\n---MEMO START---\n{}\n---MEMO END---",
            memory_prefix, memo_content
        )
    };
    let mut messages = vec![json!({
        "role": "user",
        "content": first_msg,
    })];
    messages.extend(history.iter().cloned());
    messages.push(AiClient::build_user_message(
        user_question,
        images,
        config.provider.as_str(),
    ));

    ai_client
        .send_ai_messages(config, system_prompt, messages, bot_model)
        .await
}

async fn call_ai_for_reply(
    config: &AiConfig,
    bot_name: &str,
    bot_description: &str,
    angle: Option<ReplyAngle>,
    memo_content: &str,
    memory_context: Option<&BotMemoryContext>,
    previous_reply: Option<&str>,
    user_question: Option<&str>,
    images: &[AiImageInput],
    bot_model: Option<&str>,
    ai_client: &AiClient,
    tz: Tz,
) -> Result<AiReply, Box<dyn std::error::Error + Send + Sync>> {
    let current_time = Utc::now()
        .with_timezone(&tz)
        .format("%Y-%m-%d %H:%M")
        .to_string();

    let system_prompt =
        build_auto_reply_system_prompt(bot_name, bot_description, &current_time, angle);

    let empty_images: &[AiImageInput] = &[];
    let memo_images = if previous_reply.is_none() {
        images
    } else {
        empty_images
    };
    let memory_prefix = build_memory_prefix(memory_context, tz);
    let user_content = if memory_prefix.is_empty() {
        format!("---MEMO START---\n{}\n---MEMO END---", memo_content)
    } else {
        format!(
            "{}\n\n---MEMO START---\n{}\n---MEMO END---",
            memory_prefix, memo_content
        )
    };
    let mut messages = vec![AiClient::build_user_message(
        &user_content,
        memo_images,
        config.provider.as_str(),
    )];

    if let Some(reply) = previous_reply {
        messages.push(json!({ "role": "assistant", "content": reply }));
    }

    if let Some(question) = user_question {
        messages.push(AiClient::build_user_message(
            question,
            images,
            config.provider.as_str(),
        ));
    }

    ai_client
        .send_ai_messages(config, system_prompt, messages, bot_model)
        .await
}

fn build_memory_prefix(memory_context: Option<&BotMemoryContext>, tz: Tz) -> String {
    let Some(context) = memory_context else {
        return String::new();
    };

    const MAX_MEMORY_PREFIX_CHARS: usize = 1600;

    let today = Utc::now().with_timezone(&tz).date_naive();
    let mut items: Vec<String> = Vec::new();
    let mut used_chars = 0usize;

    for memo in &context.similar_memos {
        let memo_date = {
            let ts_secs = memo.created_at / 1000;
            chrono::DateTime::from_timestamp(ts_secs, 0)
                .map(|dt| dt.with_timezone(&tz).date_naive())
                .unwrap_or(today)
        };
        let diff_days = (today - memo_date).num_days();
        let label = match diff_days {
            0 => "today".to_string(),
            1 => "yesterday".to_string(),
            2..=6 => format!("{} days ago", diff_days),
            7..=13 => "last week".to_string(),
            14..=27 => "2 weeks ago".to_string(),
            28..=45 => "a month ago".to_string(),
            _ => format!("{} months ago", diff_days / 30),
        };

        let entry = format!(
            "- [{}; {}; memo {}] {}",
            memo_date.format("%Y-%m-%d"),
            label,
            memo.memo_id,
            memo.summary_excerpt
        );
        let entry_chars = entry.chars().count();
        if !items.is_empty() && used_chars + entry_chars > MAX_MEMORY_PREFIX_CHARS {
            break;
        }
        used_chars += entry_chars;
        items.push(entry);
    }

    if items.is_empty() {
        return String::new();
    }

    format!(
        "---MEMORY START---\nHistorical excerpts, possibly AI summaries. Use only when directly relevant to the current message.\nDates describe past records. Similar topics and unnamed people may be unrelated.\n{}\n---MEMORY END---",
        items.join("\n")
    )
}
