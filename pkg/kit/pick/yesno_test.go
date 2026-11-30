package pick

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestYesNo_Name(t *testing.T) {
	assert.Equal(t, "No", YesNo(false).Name())
	assert.Equal(t, "Yes", YesNo(true).Name())
}

func TestYesNoRunner_View(t *testing.T) {
	view := YesNoRunner("reseed?").View()

	assert.Equal(t, []string{
		"  reseed?",
		"",
		"  ❯ Yes",
		"    No",
		"",
		"  ↑/↓ move • enter select • esc quit",
	}, trimmedLines(view))

	// a subtext note renders gray under the question
	view = YesNoRunner("reseed?", "your selections are at ~/.ccbox/mise.toml to review").View()

	assert.Equal(t, []string{
		"  reseed?",
		"  your selections are at ~/.ccbox/mise.toml to review",
		"",
		"  ❯ Yes",
		"    No",
		"",
		"  ↑/↓ move • enter select • esc quit",
	}, trimmedLines(view))
}
