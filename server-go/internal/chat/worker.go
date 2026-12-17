package chat

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
)

// QueueName is the River queue chat runs execute on.
const QueueName = "chat"

// JobTimeout bounds one run. RescueStuckJobsAfter must be larger.
const JobTimeout = 10 * time.Minute

// RunArgs is the River job for one chat run.
type RunArgs struct {
	RunID uuid.UUID `json:"run_id"`
}

func (RunArgs) Kind() string { return "chat_run" }

// InsertOpts allows one rescue attempt, which only finalises the run, and makes
// a run's job unique.
func (RunArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       QueueName,
		MaxAttempts: 2,
		UniqueOpts:  river.UniqueOpts{ByArgs: true},
	}
}

// Worker executes chat runs for River.
type Worker struct {
	river.WorkerDefaults[RunArgs]
	runner *Runner
}

func NewWorker(runner *Runner) *Worker {
	return &Worker{runner: runner}
}

func (w *Worker) Timeout(*river.Job[RunArgs]) time.Duration { return JobTimeout }

func (w *Worker) Work(ctx context.Context, job *river.Job[RunArgs]) error {
	return w.runner.Execute(ctx, job.Args.RunID, job.Attempt)
}
