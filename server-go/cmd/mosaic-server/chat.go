package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/crayonlu/mosaic/server-go/internal/admin"
	"github.com/crayonlu/mosaic/server-go/internal/chat"
	"github.com/crayonlu/mosaic/server-go/internal/llm"
	"github.com/crayonlu/mosaic/server-go/internal/service"
	"github.com/crayonlu/mosaic/server-go/internal/store"
	"github.com/crayonlu/mosaic/server-go/internal/stream"
)

const (
	chatQueueWorkers  = 8
	runEventRetention = 24 * time.Hour
)

// chatRuntime is the streaming chat stack: the SSE hub, the River client that
// executes runs, and the service the HTTP handlers call.
type chatRuntime struct {
	hub     *stream.Hub
	service *chat.Service
	runner  *chat.Runner
	river   *river.Client[pgx.Tx]
}

type chatDeps struct {
	pool      *pgxpool.Pool
	bots      *store.BotStore
	memory    service.MemoryContextBuilder
	configs   service.ChatConfigProvider
	images    service.ImageProvider
	timezones service.TimezoneProvider
	activity  *admin.ActivityLog
	tools     chat.ToolProvider
}

// migrateRiver applies River's own schema. It runs after the goose migrations.
func migrateRiver(ctx context.Context, pool *pgxpool.Pool) error {
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("preparing job queue migrations: %w", err)
	}
	res, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		return fmt.Errorf("applying job queue migrations: %w", err)
	}
	for _, v := range res.Versions {
		slog.Info("job queue migration applied", "version", v.Version)
	}
	return nil
}

func buildChat(d chatDeps) (*chatRuntime, error) {
	events := store.NewRunEventStore(d.pool)
	chats := store.NewChatStore(d.pool)
	hub := stream.NewHub(events, stream.Options{})

	// Streams are long-lived; the LLM client bounds them with an idle timeout
	// instead of an overall request timeout.
	runner := chat.NewRunner(chat.Deps{
		Store:     chats,
		Hub:       hub,
		LLM:       llm.New(&http.Client{}),
		Bots:      d.bots,
		Memory:    d.memory,
		Configs:   d.configs,
		Images:    d.images,
		Timezones: d.timezones,
		Activity:  d.activity,
		Tools:     d.tools,
	})

	workers := river.NewWorkers()
	if err := river.AddWorkerSafely(workers, chat.NewWorker(runner)); err != nil {
		return nil, err
	}
	if err := river.AddWorkerSafely(workers, chat.NewEventCleanupWorker(events, runEventRetention)); err != nil {
		return nil, err
	}
	client, err := river.NewClient(riverpgxv5.New(d.pool), &river.Config{
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: 2},
			chat.QueueName:     {MaxWorkers: chatQueueWorkers},
		},
		Workers: workers,
		// A run lost to a crash is handed back once and finalised as interrupted.
		RescueStuckJobsAfter: chat.JobTimeout + 2*time.Minute,
		Logger:               slog.Default(),
		PeriodicJobs: []*river.PeriodicJob{
			river.NewPeriodicJob(
				river.PeriodicInterval(time.Hour),
				func() (river.JobArgs, *river.InsertOpts) { return chat.EventCleanupArgs{}, nil },
				&river.PeriodicJobOpts{ID: "chat_run_event_cleanup", RunOnStart: true},
			),
		},
	})
	if err != nil {
		return nil, fmt.Errorf("creating job queue client: %w", err)
	}

	return &chatRuntime{
		hub:     hub,
		service: chat.NewService(chats, d.bots, chat.RiverJobs{Client: client}, hub).WithConfigs(d.configs),
		runner:  runner,
		river:   client,
	}, nil
}

// start runs the hub loops and the job queue. ctx must outlive the shutdown
// signal: stop ends them in order.
func (c *chatRuntime) start(ctx context.Context) error {
	c.hub.Start(ctx)
	if err := c.river.Start(ctx); err != nil {
		return fmt.Errorf("starting job queue: %w", err)
	}
	slog.Info("chat job queue started", "workers", chatQueueWorkers)
	return nil
}

// stop marks in-flight runs as interrupted, cancels them (each one finishes its
// stream with [DONE]), then closes the remaining SSE subscriptions so the HTTP
// server can shut down without waiting on open streams.
func (c *chatRuntime) stop(ctx context.Context) {
	c.runner.BeginShutdown()
	if err := c.river.StopAndCancel(ctx); err != nil {
		slog.Warn("stopping the job queue", "err", err)
	}
	if err := c.hub.Shutdown(ctx); err != nil {
		slog.Warn("closing chat streams", "err", err)
	}
}
