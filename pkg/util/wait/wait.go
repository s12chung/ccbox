// Package wait polls conditions with a bounded context.
package wait

import (
	"context"
	"time"
)

// Condition returns false, nil to retry. An error ends the wait.
type Condition func(context.Context) (bool, error)

// PollUntilContextTimeout waits one interval before the first check, then polls
// until condition succeeds, returns an error, or the context expires.
func PollUntilContextTimeout(ctx context.Context, interval, timeout time.Duration, condition Condition) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tick := time.NewTicker(interval)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if done, err := condition(ctx); done || err != nil {
			return err
		}
	}
}
