package pick

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// single unwraps the single-pick parts of its picker
func single(t *testing.T, p Picker) *picker[testModel] {
	t.Helper()
	pk, ok := p.(*picker[testModel])
	require.True(t, ok)
	return pk
}

func TestPicker_UpdateEnterSelects(t *testing.T) {
	p := NewPicker(testModels("pi", "claude"))
	s := stack(RunnerOptions{Header: "pick one", SubmitLabel: "Save"}, p)
	s.models[0].cursor = 1

	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.Nil(t, cmd, "marking doesn't quit; the submit row does")
	assert.Equal(t, 1, single(t, p).selected)

	var choice testModel
	require.NoError(t, p.respond(&choice))
	assert.Equal(t, testModel{name: "claude"}, choice)
}

func TestPicker_UpdateEnterOnSubmitRow(t *testing.T) {
	p := NewPicker(testModels("pi", "claude"))
	s := stack(RunnerOptions{Header: "pick one", SubmitLabel: "Save"}, p)
	key(t, s, tea.KeyEnter) // marking an item
	key(t, s, tea.KeyDown)
	key(t, s, tea.KeyDown) // onto the submit row

	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, cmd, "submitting quits the program")
	var choice testModel
	require.NoError(t, p.respond(&choice))
	assert.Equal(t, testModel{name: "pi"}, choice)
}

func TestPicker_UpdateSubmitNeedsSelection(t *testing.T) {
	s := stack(RunnerOptions{Header: "pick one", SubmitLabel: "Save", RequireSelected: true}, NewPicker(testModels("pi", "claude")))
	w := s.models[0]
	assert.False(t, s.isSubmitFocusable())

	// nothing marked: the submit row is out of the cursor's path
	key(t, s, tea.KeyDown)
	key(t, s, tea.KeyDown)
	assert.Equal(t, 0, w.cursor)

	key(t, s, tea.KeyEnter) // marking an item arms the submit row
	assert.True(t, s.isSubmitFocusable())

	key(t, s, tea.KeyDown)
	key(t, s, tea.KeyDown)
	assert.Equal(t, -1, s.focus, "the submit row takes the cursor once an item is marked")
}

func TestPicker_Respond(t *testing.T) {
	p := NewPicker(testModels("pi", "claude"))
	p.enter(1)

	var choice testModel
	require.NoError(t, p.respond(&choice))
	assert.Equal(t, testModel{name: "claude"}, choice)

	err := p.respond(new(string))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "want *pick.testModel")

	// nothing marked reads the zero model
	p = NewPicker(testModels("pi", "claude"))
	choice = testModel{}
	require.NoError(t, p.respond(&choice))
	assert.Empty(t, choice.name)
}

func TestPicker_View(t *testing.T) {
	header, subtext := "Select a harness CLI", "(set in ~/.ccbox/ccbox.yaml)"
	submitLabel := "Save to ~/.ccbox/ccbox.yaml"
	opts := RunnerOptions{Header: header, Subtext: []string{subtext}, SubmitLabel: submitLabel}

	p := NewPicker(testModels("pi", "claude"))
	s := stack(opts, p)
	s.models[0].cursor = 1

	key(t, s, tea.KeyEnter) // mark claude
	assert.Equal(t, []string{
		"  Select a harness CLI",
		"  (set in ~/.ccbox/ccbox.yaml)",
		"",
		"    ○ pi",
		"  ❯ ◉ claude",
		"",
		"    Save to ~/.ccbox/ccbox.yaml",
		"",
		"  ↑/↓ move • enter select • esc quit",
	}, trimmedLines(s.View().Content))

	// no subtext: the header flows straight into the blank line before the items
	p = NewPicker(testModels("pi", "claude"))
	assert.Equal(t, []string{
		"  Select a harness CLI",
		"",
		"  ❯ ○ pi",
		"    ○ claude",
		"",
		"    Save to ~/.ccbox/ccbox.yaml",
		"",
		"  ↑/↓ move • enter select • esc quit",
	}, trimmedLines(stack(RunnerOptions{Header: header, SubmitLabel: submitLabel}, p).View().Content))

	// a hinted model carries its gray note parenthesized after its name
	p = NewPicker([]testModel{{name: "pi", hint: "earendil"}})
	assert.Equal(t, []string{
		"  Select a harness CLI",
		"",
		"  ❯ ○ pi (earendil)",
		"",
		"    Save to ~/.ccbox/ccbox.yaml",
		"",
		"  ↑/↓ move • enter select • esc quit",
	}, trimmedLines(stack(RunnerOptions{Header: header, SubmitLabel: submitLabel}, p).View().Content))

	// the block is placed in the terminal's size, left-aligned: the run's
	// 2-space padding sits over every line's own indent — the rows' 2-space mark
	// column, the submit row's 2
	p = NewPicker(testModels("pi", "claude"))
	s = stack(opts, p)
	s.models[0].cursor = 1
	key(t, s, tea.KeyEnter) // mark claude
	s.width, s.height = 40, 10
	view := lipgloss.Sprint(s.View().Content)
	wantLeading := map[string]int{
		"Select a harness CLI":               2,
		"(set in ~/.ccbox/ccbox.yaml)":       2,
		"○ pi":                               4,
		"❯ ◉ claude":                         2,
		"Save to ~/.ccbox/ccbox.yaml":        4,
		"↑/↓ move • enter select • esc quit": 2,
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(view, "\n"), "\n") {
		assert.Equal(t, 40, lipgloss.Width(line), "each line spans the placed width")
		line = strings.TrimRight(line, " ")
		if line == "" {
			continue
		}
		content := strings.TrimLeft(line, " ")
		if assert.Contains(t, wantLeading, content) {
			assert.Equal(t, wantLeading[content], lipgloss.Width(line)-lipgloss.Width(content), "line %q is left-aligned", content)
			delete(wantLeading, content)
		}
	}
	assert.Empty(t, wantLeading, "every placed line was checked")
}

func TestNewPicker_NoItems(t *testing.T) {
	assert.Panics(t, func() { NewPicker[testModel](nil) })
	assert.Panics(t, func() { NewPicker([]testModel{}) })
}
