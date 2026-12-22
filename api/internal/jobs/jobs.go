// Package jobs runs the work that nobody asks for: SLA alerts and clean-up.
// Every API process runs it. The work itself is safe to run on several at once.
package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Job runs at once and then every interval, never twice at the same time in one process.
type Job struct {
	Name  string
	Every time.Duration
	Run   func(context.Context) (done int64, err error)
}

// Run keeps the jobs going until the context ends, and returns when all have stopped.
func Run(ctx context.Context, list ...Job) {
	var wg sync.WaitGroup
	for _, j := range list {
		wg.Go(func() {
			t := time.NewTicker(j.Every)
			defer t.Stop()
			for {
				j.once(ctx)
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		})
	}
	wg.Wait()
}

func (j Job) once(ctx context.Context) {
	run, cancel := context.WithTimeout(ctx, max(j.Every, time.Second))
	defer cancel()
	done, err := func() (n int64, err error) {
		defer func() { // a bug in one round must not end the alerts, or the API with them
			if p := recover(); p != nil {
				err = fmt.Errorf("panic: %v", p)
			}
		}()
		return j.Run(run)
	}()
	switch {
	case ctx.Err() != nil: // stopping
	case err != nil:
		slog.Error("job failed", "job", j.Name, "done", done, "error", err)
	case done > 0:
		slog.Info("job", "job", j.Name, "done", done)
	}
}
