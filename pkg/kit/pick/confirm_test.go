package pick

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestYesNo_Name(t *testing.T) {
	assert.Equal(t, "No", YesNo(false).Name())
	assert.Equal(t, "Yes", YesNo(true).Name())
}

func TestConfirmRunner_View(t *testing.T) {
	view := ConfirmRunner("reseed?").View()

	assert.Equal(t, []string{
		"  reseed?",
		"",
		"  ❯ No",
		"    Yes",
		"",
		"  ↑/↓ move • enter select • esc quit",
	}, trimmedLines(view))

	// a subtext note renders gray under the question
	view = ConfirmRunner("reseed?", "your selections are at ~/.ccbox/mise.toml to review").View()

	assert.Equal(t, []string{
		"  reseed?",
		"  your selections are at ~/.ccbox/mise.toml to review",
		"",
		"  ❯ No",
		"    Yes",
		"",
		"  ↑/↓ move • enter select • esc quit",
	}, trimmedLines(view))
}
