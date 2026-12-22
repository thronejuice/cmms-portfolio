package jobs

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"
)

func TestRun(t *testing.T) {
	slog.SetDefault(slog.New(slog.DiscardHandler))
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithTimeout(t.Context(), 95*time.Second)
		defer stop()
		rounds, stuck := 0, 0
		Run(ctx, Job{"alerts", 30 * time.Second, func(context.Context) (int64, error) {
			switch rounds++; rounds {
			case 1:
				return 0, errors.New("database away")
			case 2:
				panic("bug")
			}
			return 1, nil
		}}, Job{"stuck", 30 * time.Second, func(ctx context.Context) (int64, error) {
			stuck++
			<-ctx.Done() // given up after its interval
			return 0, ctx.Err()
		}})
		if rounds != 4 || stuck < 3 {
			t.Errorf("%d rounds, %d stuck", rounds, stuck)
		}
	})
}
