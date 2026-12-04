package dmap

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExecMap_Cmd(t *testing.T) {
	config := loadConfig(t, "cli: pi@latest\n")
	em := NewExecMap(config.CLI())

	assert.Equal(t, execArgv("pi"), em.cmd(ExecMode{}))
	assert.Equal(t, execArgv("bash"), em.cmd(ExecMode{Shell: true}), "bare exec drops into the image's shell")
	assert.Equal(t, execArgv("make", "test"),
		em.cmd(ExecMode{Shell: true, Args: []string{"make", "test"}}), "exec execs the args")
}

func execArgv(argv ...string) []string {
	return append([]string{"ccboxtools", "entrypoint", "exec", "--"}, argv...)
}
