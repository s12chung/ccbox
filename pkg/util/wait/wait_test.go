package wait

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	pollInterval = 10 * time.Millisecond
	pollTimeout  = 100 * time.Millisecond
)

func TestPollUntilContextTimeout(t *testing.T) {
	failed := errors.New("condition failed")
	tests := []struct {
		name      string
		checkErr  error
		wantCalls int
	}{
		{"Success", nil, 2},
		{"Error", failed, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()

				calls := 0
				err := PollUntilContextTimeout(t.Context(), pollInterval, pollTimeout, func(context.Context) (bool, error) {
					calls++
					return calls == 2, tt.checkErr
				})
				require.ErrorIs(t, err, tt.checkErr)
				assert.Equal(t, tt.wantCalls, calls)
				assert.Equal(t, time.Duration(tt.wantCalls)*pollInterval, time.Since(start))
			})
		})
	}
}

func TestPollUntilContextTimeout_DeadlineBeforeFirstPoll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()

		err := PollUntilContextTimeout(t.Context(), pollInterval, pollInterval/2, func(context.Context) (bool, error) {
			t.Fatal("unexpected check after timeout")
			return false, nil
		})
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Equal(t, pollInterval/2, time.Since(start))
	})
}

func TestPollUntilContextTimeout_DeadlineDuringPoll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		err := PollUntilContextTimeout(t.Context(), pollInterval, pollTimeout, func(ctx context.Context) (bool, error) {
			<-ctx.Done()
			return false, nil
		})
		require.ErrorIs(t, err, context.DeadlineExceeded)
	})
}

func TestPollUntilContextTimeout_AlreadyCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := PollUntilContextTimeout(ctx, pollInterval, pollTimeout, func(context.Context) (bool, error) {
		t.Fatal("unexpected check after cancellation")
		return false, nil
	})
	require.ErrorIs(t, err, context.Canceled)
}
