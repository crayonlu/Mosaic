mod admin;
mod config;
mod database;
mod error;
mod middleware;
mod models;
mod routes;
mod services;
mod storage;

use actix_files as fs;
use actix_web::{web, App, HttpRequest, HttpResponse, HttpServer};
use admin::{activity_log::ActivityLog, api::StartedAt};
use anyhow::anyhow;
use config::Config;
use database::{create_pool, run_migrations};
use middleware::{
    configure_cors, configure_logging, AuthMiddleware, RequireAdmin, RequirePasswordChanged,
};
use services::{
    AiClient, AiDiaryService, AppSettingsService, AuthService, BotMemoryContextService, BotService,
    ClipService, DiaryService, HybridSearchService, MemoService, MemoryEmbeddingService,
    MemoryRetrievalService, ResourceService, ServerAiConfigService, StatsService, SyncService,
    TimelineMemoryService, UserAiConfigService,
};
use storage::create_storage;

#[actix_web::main]
async fn main() -> anyhow::Result<()> {
    dotenv::dotenv().ok();
    env_logger::init_from_env(env_logger::Env::new().default_filter_or("info"));

    log::info!("========================================");
    log::info!("Mosaic Server starting...");
    log::info!("========================================");

    match Config::from_env() {
        Ok(config) => {
            log::info!("[OK] Configuration loaded");
            log::info!("  - Database URL: [HIDDEN]");
            log::info!("  - JWT Secret: [HIDDEN]");
            log::info!("  - Port: {}", config.port);
            log::info!("  - Storage Type: {:?}", config.storage_type);
            log::info!("  - Local Storage Path: {}", config.local_storage_path);
            log::info!("  - Admin User: {}", config.admin_username);
            log::info!("  - html2llm URL: {}", config.html2llm_url);
        }
        Err(e) => {
            log::error!("[FAILED] Configuration load failed: {}", e);
            log::error!("Please ensure the following environment variables are set:");
            log::error!("  - DATABASE_URL");
            log::error!("  - JWT_SECRET");
            return Err(e);
        }
    }

    let config = Config::from_env()?;

    log::info!("Connecting to database...");
    let pool = create_pool(&config.database_url).await?;
    log::info!("[OK] Database connected");

    log::info!("Running database migrations...");
    match run_migrations(&pool).await {
        Ok(_) => log::info!("[OK] Database migrations completed"),
        Err(e) => {
            log::error!("[FAILED] Database migrations failed: {}", e);
            return Err(e);
        }
    }

    log::info!("Initializing storage service...");
    let storage = create_storage(&config).await?;
    log::info!(
        "[OK] Storage service initialized: {:?}",
        config.storage_type
    );

    let auth_service = AuthService::new(pool.clone(), config.jwt_secret.clone());
    log::info!("[OK] Auth service initialized");

    let server_ai_config_service = ServerAiConfigService::new(pool.clone());
    let user_ai_config_service = UserAiConfigService::new(pool.clone());

    let memory_embedding_service =
        MemoryEmbeddingService::new(pool.clone(), server_ai_config_service.clone());
    let memory_retrieval_service = MemoryRetrievalService::new(pool.clone());
    let _timeline_memory_service = TimelineMemoryService::new();
    let bot_memory_context_service =
        BotMemoryContextService::new(pool.clone(), memory_retrieval_service.clone());

    let app_settings_service = AppSettingsService::new(pool.clone());
    let ai_client = AiClient::new();
    let ai_diary_service = AiDiaryService::new(
        pool.clone(),
        storage.clone(),
        server_ai_config_service.clone(),
        ai_client.clone(),
        app_settings_service.clone(),
    )
    .with_user_ai_config_service(user_ai_config_service.clone());

    let bot_service = BotService::new(pool.clone(), storage.clone())
        .with_memory_context_service(bot_memory_context_service.clone())
        .with_user_ai_config_service(user_ai_config_service.clone())
        .with_app_settings_service(app_settings_service.clone());
    let memo_service = MemoService::new(pool.clone())
        .with_memory_services(memory_embedding_service.clone())
        .with_bot_service(bot_service.clone())
        .with_server_ai_config_service(server_ai_config_service.clone())
        .with_user_ai_config_service(user_ai_config_service.clone())
        .with_ai_client(ai_client.clone())
        .with_app_settings_service(app_settings_service.clone())
        .with_ai_diary_service(ai_diary_service.clone());
    let resource_service = ResourceService::new(pool.clone(), storage.clone(), config.clone())
        .with_ai_client(ai_client.clone())
        .with_server_ai_config_service(server_ai_config_service.clone())
        .with_user_ai_config_service(user_ai_config_service.clone());
    let diary_service = DiaryService::new(pool.clone());
    let stats_service =
        StatsService::new(pool.clone()).with_app_settings_service(app_settings_service.clone());
    let sync_service = SyncService::new(pool.clone());
    let hybrid_search_service = HybridSearchService::new(pool.clone())
        .with_app_settings_service(app_settings_service.clone());
    let clip_service = ClipService::new(
        pool.clone(),
        storage.clone(),
        ai_client.clone(),
        config.html2llm_url.clone(),
    )
    .with_user_ai_config_service(user_ai_config_service.clone());
    ai_diary_service.spawn_job_sweeper();
    log::info!("[OK] Business services initialized");

    match auth_service
        .ensure_admin_user(&config.admin_username, &config.admin_password)
        .await
    {
        Ok(_) => log::info!("[OK] Admin user ensured"),
        Err(e) => {
            log::error!("[FAILED] Admin user initialization: {}", e);
            return Err(anyhow!(e.to_string()));
        }
    }

    let auth_middleware = AuthMiddleware::new(config.jwt_secret.clone());
    let bind_address = format!("0.0.0.0:{}", config.port);

    let activity_log = web::Data::new(ActivityLog::new(200));
    let started_at = web::Data::new(StartedAt(chrono::Utc::now().timestamp_millis()));
    log::info!("[OK] Admin dashboard initialized");
    log::info!("Binding to: {}", bind_address);

    log::info!("Starting HTTP server...");
    log::info!("========================================");

    HttpServer::new(move || {
        App::new()
            .wrap(configure_logging())
            .wrap(configure_cors())
            .app_data(web::Data::new(pool.clone()))
            .app_data(web::Data::new(config.clone()))
            .app_data(web::Data::new(auth_service.clone()))
            .app_data(web::Data::new(memo_service.clone()))
            .app_data(web::Data::new(resource_service.clone()))
            .app_data(web::Data::new(diary_service.clone()))
            .app_data(web::Data::new(stats_service.clone()))
            .app_data(web::Data::new(bot_service.clone()))
            .app_data(web::Data::new(bot_memory_context_service.clone()))
            .app_data(web::Data::new(sync_service.clone()))
            .app_data(web::Data::new(ai_client.clone()))
            .app_data(web::Data::new(server_ai_config_service.clone()))
            .app_data(web::Data::new(memory_embedding_service.clone()))
            .app_data(web::Data::new(hybrid_search_service.clone()))
            .app_data(web::Data::new(app_settings_service.clone()))
            .app_data(web::Data::new(clip_service.clone()))
            .app_data(web::Data::new(user_ai_config_service.clone()))
            .app_data(activity_log.clone())
            .app_data(started_at.clone())
            .route("/health", web::route().to(health_check))
            .route("/openapi.json", web::get().to(openapi_spec))
            .service(
                web::scope("/api/auth")
                    .service(web::resource("/login").route(web::post().to(routes::auth::login)))
                    .service(
                        web::resource("/refresh")
                            .route(web::post().to(routes::auth::refresh_token)),
                    )
                    .service(
                        web::scope("")
                            .wrap(auth_middleware.clone())
                            .service(
                                web::resource("/me").route(web::get().to(routes::auth::get_me)),
                            )
                            .service(
                                web::resource("/change-password")
                                    .route(web::post().to(routes::auth::change_password)),
                            )
                            .service(
                                web::scope("")
                                    .wrap(RequirePasswordChanged)
                                    .service(
                                        web::resource("/update-user")
                                            .route(web::put().to(routes::auth::update_user)),
                                    )
                                    .service(
                                        web::resource("/update-avatar")
                                            .route(web::post().to(routes::auth::update_avatar)),
                                    ),
                            ),
                    ),
            )
            .service(
                web::scope("/api")
                    .wrap(RequirePasswordChanged)
                    .wrap(auth_middleware.clone())
                    .configure(routes::configure_memo_routes)
                    .configure(routes::configure_diary_routes)
                    .configure(routes::configure_resource_routes)
                    .configure(routes::configure_stats_routes)
                    .configure(routes::configure_bot_routes)
                    .configure(routes::configure_memory_routes)
                    .configure(routes::configure_sync_routes)
                    .configure(routes::configure_ai_routes)
                    .configure(routes::configure_user_ai_config_routes),
            )
            .service(
                web::scope("/admin/api")
                    .wrap(RequireAdmin)
                    .wrap(auth_middleware.clone())
                    .route("/health", web::get().to(admin::api::health))
                    .route("/stats", web::get().to(admin::api::stats))
                    .route("/activity", web::get().to(admin::api::list_activity))
                    .route("/config", web::get().to(admin::api::config_endpoint))
                    .route("/ai-config", web::get().to(admin::api::get_ai_config))
                    .route(
                        "/ai-config/{key}",
                        web::put().to(admin::api::update_ai_config),
                    )
                    .route(
                        "/users/{userId}/ai-config",
                        web::get().to(admin::api::get_user_ai_config),
                    )
                    .route(
                        "/users/{userId}/ai-config",
                        web::put().to(admin::api::upsert_user_ai_config),
                    )
                    .route("/clear-cache", web::post().to(admin::api::clear_cache))
                    .route(
                        "/backfill-memory",
                        web::post().to(admin::api::backfill_memory),
                    )
                    .route("/settings", web::get().to(admin::api::get_settings))
                    .route("/settings", web::put().to(admin::api::update_settings))
                    .route(
                        "/users",
                        web::post().to(routes::user_management::create_user),
                    )
                    .route("/users", web::get().to(routes::user_management::list_users))
                    .route(
                        "/users/{id}",
                        web::patch().to(routes::user_management::update_user),
                    ),
            )
            .service(fs::Files::new("/admin/static", "static/admin").prefer_utf8(true))
            .route(
                "/admin",
                web::get().to(|| async {
                    HttpResponse::Found()
                        .append_header(("Location", "/admin/"))
                        .finish()
                }),
            )
            .route("/admin/{tail:.*}", web::get().to(admin_spa_fallback))
    })
    .bind(&bind_address)?
    .run()
    .await?;

    log::info!("Server stopped");
    Ok(())
}

async fn health_check() -> HttpResponse {
    HttpResponse::Ok().json(serde_json::json!({
        "status": "ok",
        "version": env!("CARGO_PKG_VERSION")
    }))
}

/// The published wire contract. Shared with the Go implementation so both
/// servers document the same endpoints.
const OPENAPI_SPEC: &str = include_str!("openapi.json");

async fn openapi_spec() -> HttpResponse {
    HttpResponse::Ok()
        .content_type("application/json")
        .insert_header(("Cache-Control", "no-cache"))
        .body(OPENAPI_SPEC)
}

async fn admin_spa_fallback(_req: HttpRequest) -> HttpResponse {
    match actix_files::NamedFile::open_async("static/admin/index.html").await {
        Ok(file) => file.into_response(&_req),
        Err(_) => HttpResponse::NotFound().json(serde_json::json!({
            "error": "Admin UI not found. Run `bun --filter admin-ui build` first."
        })),
    }
}
