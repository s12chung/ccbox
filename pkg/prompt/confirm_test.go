package prompt

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/pick"
)

func TestConfirmExec(t *testing.T) {
	t.Run("headless or yes proceeds", func(t *testing.T) {
		require.NoError(t, ConfirmExec(true))
		stubRun(t, pick.YesNo(true), nil)
		require.NoError(t, ConfirmExec(true))
	})

	t.Run("no fresh seed skips the ask", func(t *testing.T) {
		stubRun(t, pick.YesNo(false), assert.AnError) // would error if asked
		require.NoError(t, ConfirmExec(false))
	})

	tests := []struct {
		name    string
		err     error
		wantErr error
	}{
		{name: "no is declined", wantErr: ErrDeclined},
		{name: "quit is declined", err: pick.ErrCanceled, wantErr: ErrDeclined},
		{name: "run error is", err: os.ErrPermission, wantErr: os.ErrPermission},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stubRun(t, pick.YesNo(false), tt.err)
			require.ErrorIs(t, ConfirmExec(true), tt.wantErr)
		})
	}
}
