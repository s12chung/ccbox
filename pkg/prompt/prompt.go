// Package prompt collects the user decisions ccbox needs to continue.
package prompt

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/s12chung/ccbox/pkg/cfg"
	"github.com/s12chung/ccbox/pkg/kit/pick"
	"github.com/s12chung/ccbox/pkg/models/cli"
	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/pkg/util/size"
	"github.com/s12chung/ccbox/pkg/util/slicex"
	"github.com/s12chung/ccbox/pkg/util/term"
)

// ProjectDirLimit is the project dir size ProjectDirSize gates over: 1 GiB
const ProjectDirLimit = 1 << 30

var (
	runFn   = pick.Runner.Run // indirected so tests can stub out the prompt run.
	dirOver = size.DirOver    // indirected so tests can stub out the sizing.
)

// ProjectDirSize refuses an unrecorded project over ProjectDirLimit unless the
// user accepts it. Recorded projects skip sizing.
func ProjectDirSize(projectDir string) error {
	confirmed, err := confirmProjectDir()
	if err != nil {
		return err
	}
	if confirmed.ProjectDirs[projectDir] {
		return nil
	}
	over, err := dirOver(projectDir, ProjectDirLimit)
	if err != nil {
		return err
	}
	if !over {
		return confirmed.saveProjectDir(projectDir)
	}
	question := fmt.Sprintf("%s is over %d GB--proceed?", userdir.Tilde(projectDir), ProjectDirLimit>>30)
	if term.Confirm(question) {
		return confirmed.saveProjectDir(projectDir)
	}
	return fmt.Errorf("%s is over %d GB and wasn't confirmed: rerun to confirm it, or add it to %s",
		userdir.Tilde(projectDir), ProjectDirLimit>>30, userdir.Tilde(projectDirConfirmPath()))
}

// projectDirConfirmPath is the project directory confirmation record's path
func projectDirConfirmPath() string {
	return filepath.Join(userdir.Tmp(), "confirmed-project-dirs.json")
}

// projectDirConfirm is the project directory confirmation record's shape
type projectDirConfirm struct {
	ProjectDirs map[string]bool `json:"project_dirs"`
}

// confirmProjectDir reads the confirmation record; a missing file is nothing confirmed yet
func confirmProjectDir() (projectDirConfirm, error) {
	body, err := os.ReadFile(projectDirConfirmPath()) // #nosec G304 -- the package's own file
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return projectDirConfirm{}, nil
	case err != nil:
		return projectDirConfirm{}, err
	}
	var c projectDirConfirm
	if err := json.Unmarshal(body, &c); err != nil {
		return projectDirConfirm{}, fmt.Errorf("%s: %w", projectDirConfirmPath(), err)
	}
	return c, nil
}

func (c *projectDirConfirm) saveProjectDir(dir string) error {
	if c.ProjectDirs == nil {
		c.ProjectDirs = map[string]bool{}
	}
	c.ProjectDirs[dir] = true
	body, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return osutil.AtomicWriteFile(projectDirConfirmPath(), append(body, '\n'))
}

// HarnessCLI asks which harness CLI to seed the user config with. No terminal to
// show the picker errors out — a CLI has no default to keep.
func HarnessCLI(clis []cli.CLI) (string, error) {
	var picked cliModel
	err := runFn(pick.NewRunner(pick.RunnerOptions{
		Header:          "Select a harness CLI",
		SubmitLabel:     "Save to " + userdir.Tilde(cfg.UserConfigFile()),
		RequireSelected: true,
	}, pick.NewPicker(cliModels(clis))), &picked)
	if err != nil {
		return "", err
	}
	if picked.Name() == "" { // no terminal to show the picker
		return "", fmt.Errorf("no harness CLI selected: rerun in a terminal to pick one, or set cli in %s", cfg.UserConfigFile())
	}
	return picked.Name(), nil
}

// cliModel is the cli.CLI as a pick.Model
type cliModel struct{ cli.CLI }

func (m cliModel) Name() string { return m.CLI.Name }
func (m cliModel) Hint() string { return "" }

func cliModels(clis []cli.CLI) []cliModel {
	return slicex.Map(clis, func(c cli.CLI) cliModel { return cliModel{c} })
}
