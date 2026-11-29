package prompt

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/s12chung/ccbox/pkg/kit/pick"
	"github.com/s12chung/ccbox/pkg/mise"
	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/osutil"
)

// The build gate's asks, one per session flow. Each is nil on Yes, ErrDeclined on a No or a quit.
// Asked only after a fresh mise seed, before the huge first build — a rerun builds unasked.

// ErrDeclined is a No at the gate
var ErrDeclined = errors.New("declined")

// ConfirmExec is the ask on the way to an exec session
func ConfirmExec(isFreshSeed bool) error {
	return confirmAsk(isFreshSeed, "Build and exec the devbox now?")
}

// ConfirmRun is the ask on the way to a run session
func ConfirmRun(isFreshSeed bool) error {
	return confirmAsk(isFreshSeed, "Build and run the devbox now?")
}

// ConfirmBuild is the ask on the way to a plain build
func ConfirmBuild(isFreshSeed bool) error { return confirmAsk(isFreshSeed, "Build the devbox now?") }

// confirmAsk asks the confirm through the run; a quit reads as No
func confirmAsk(isFreshSeed bool, question string) error {
	if !isFreshSeed {
		return nil
	}
	answer := pick.YesNo(true) // Run leaves it unwritten without a terminal — headless proceeds
	note := "Your mise selections are at " + userdir.Tilde(mise.UserConfigPath()) + " to review"
	err := runFn(pick.ConfirmRunner(question, note), &answer)
	if errors.Is(err, pick.ErrCanceled) || (err == nil && !bool(answer)) {
		return ErrDeclined
	}
	return err
}

var confirmFileName = "confirm.json"

// confirmPath is confirm.json's path
func confirmPath() string { return filepath.Join(userdir.ConfigDir(), confirmFileName) }

// confirm is confirm.json's shape
type confirm struct {
	ProjectDirs []string `json:"project_dirs"`
}

// loadConfirm reads confirm.json; a missing file is nothing confirmed yet
func loadConfirm() (confirm, error) {
	body, err := os.ReadFile(confirmPath()) // #nosec G304 -- the package's own file
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return confirm{}, nil
	case err != nil:
		return confirm{}, err
	}
	var c confirm
	if err := json.Unmarshal(body, &c); err != nil {
		return confirm{}, fmt.Errorf("%s: %w", confirmPath(), err)
	}
	return c, nil
}

// save appends dir to the recorded dirs and writes confirm.json
func (c *confirm) saveProjectDir(dir string) error {
	c.ProjectDirs = append(c.ProjectDirs, dir)
	body, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return osutil.AtomicWriteFile(confirmPath(), append(body, '\n'))
}
