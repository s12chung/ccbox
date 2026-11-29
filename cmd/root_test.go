package cmd

import (
	"bytes"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/models/cli"
	"github.com/s12chung/ccbox/pkg/models/modelset"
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
