package prompt

import (
	"errors"

	"github.com/s12chung/ccbox/pkg/kit/pick"
	"github.com/s12chung/ccbox/pkg/mise"
	"github.com/s12chung/ccbox/pkg/userdir"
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

// confirmAsk asks for the build gate; a quit reads as No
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
