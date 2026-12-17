package cmd

import (
	"bytes"
	"embed"
	"os"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/pick"
	"github.com/s12chung/ccbox/pkg/models/cli"
	"github.com/s12chung/ccbox/pkg/models/modelset"
	"github.com/s12chung/ccbox/pkg/prompt"
	"github.com/s12chung/ccbox/pkg/util/must"
)

func TestMain(m *testing.M) {
	// ignore any user clis on this machine: tests pin the embedded set
	dir := must.Get(os.MkdirTemp("", "ccbox-cmd-test"))
	modelset.SetUserConfigDir(dir)
	cli.Load()
	code := m.Run()
	must.Do(os.RemoveAll(dir))
	os.Exit(code)
}

func TestRootExecute_CompletionScriptIsHeadless(t *testing.T) {
	t.Cleanup(removeCompletionCmd)
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetArgs([]string{"completion", "bash"})
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetArgs(nil)
	})

	require.NoError(t, rootCmd.Execute())
	assert.Contains(t, out.String(), "bash completion V2 for ccbox")
}

func TestExecute_ChosenExitIsNil(t *testing.T) {
	t.Cleanup(removeCompletionCmd)
	persistentPreRunE := rootCmd.PersistentPreRunE
	t.Cleanup(func() { rootCmd.PersistentPreRunE = persistentPreRunE })

	tests := []struct {
		name    string
		err     error
		wantErr error
	}{
		{name: "CanceledPrompt", err: pick.ErrCanceled},
		{name: "DeclinedGate", err: prompt.ErrDeclined},
		{name: "OtherErrorIs", err: assert.AnError, wantErr: assert.AnError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rootCmd.PersistentPreRunE = func(*cobra.Command, []string) error { return tt.err }
			rootCmd.SetArgs([]string{"completion", "bash"}) // runnable, but its RunE never runs: the stub aborts first
			t.Cleanup(func() { rootCmd.SetArgs(nil) })

			err := Execute(embed.FS{}, "test")
			if tt.wantErr == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tt.wantErr)
			}
		})
	}
}

// Cobra's generated completion command captures the output writer on first execution.
func removeCompletionCmd() {
	for _, cmd := range rootCmd.Commands() {
		if cmd.Name() == "completion" {
			rootCmd.RemoveCommand(cmd)
			return
		}
	}
}
