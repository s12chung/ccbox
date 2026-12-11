package pick

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/util/slicex"
)

// testModel is the Model tests pick with: a name with an optional hint
type testModel struct {
	name string
	hint string
}

func (m testModel) Name() string { return m.name }
func (m testModel) Hint() string { return m.hint }

// testModels builds the named Models, the plain no-hint kind
func testModels(names ...string) []testModel {
	return slicex.Map(names, func(name string) testModel { return testModel{name: name} })
}

func TestRunner_RunHeadless(t *testing.T) {
	// go test pipes stdin/stdout: no terminal, no prompt, no error, the zero read
	var choice testModel
	require.NoError(t, NewRunner(RunnerOptions{Header: "pick one", SubmitLabel: "Save"}, NewPicker(testModels("pi"))).Run(&choice))
	assert.Empty(t, choice.name)
}

func TestRunner_RunPtrCount(t *testing.T) {
	err := NewRunner(RunnerOptions{Header: "pick one", SubmitLabel: "Save"}, NewPicker(testModels("pi"))).Run()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not match picker count (1)")
}

func TestRunner_RunNoPrompts(t *testing.T) {
	require.Error(t, Runner{}.Run())
}

func TestRunner_View(t *testing.T) {
	view := NewRunner(RunnerOptions{Header: "pick one", SubmitLabel: "Save"}, NewPicker(testModels("pi", "claude"))).View()

	assert.Equal(t, []string{
		"  pick one",
		"",
		"  ❯ ○ pi",
		"    ○ claude",
		"",
		"    Save",
		"",
		"  ↑/↓ move • enter select • esc quit",
	}, trimmedLines(view))

	// no submit row: the run closes on the pick, the rows go bare
	view = NewRunner(RunnerOptions{Header: "pick one"}, NewPicker(testModels("pi", "claude"))).View()
	assert.Equal(t, []string{
		"  pick one",
		"",
		"  ❯ pi",
		"    claude",
		"",
		"  ↑/↓ move • enter select • esc quit",
	}, trimmedLines(view))
}

func key(t *testing.T, s *stackModel, k rune) {
	t.Helper()
	s.Update(tea.KeyPressMsg{Code: k})
}

// stack stacks the pickers under the chrome like a Runner, the top one taking the cursor
func stack(opts RunnerOptions, pickers ...Picker) *stackModel {
	r := NewRunner(opts, pickers...)
	return &stackModel{opts: r.opts, models: r.pickers, done: make(chan struct{}, 1)}
}

func TestStackModel_UpdateMovesCursor(t *testing.T) {
	s := stack(RunnerOptions{Header: "pick one", SubmitLabel: "Save"}, NewPicker(testModels("pi", "claude", "opencode")))
	w := s.models[0]
	assert.Equal(t, 0, w.cursor)

	key(t, s, tea.KeyDown)
	assert.Equal(t, 1, w.cursor)
	key(t, s, tea.KeyUp)
	assert.Equal(t, 0, w.cursor)

	key(t, s, tea.KeyUp)
	assert.Equal(t, -1, s.focus, "wraps up onto the submit row")

	key(t, s, tea.KeyDown)
	assert.Equal(t, 0, s.focus, "wraps down off the submit row")
	assert.Equal(t, 0, w.cursor)

	s = stack(RunnerOptions{Header: "pick one", SubmitLabel: "Save"}, NewPicker(testModels("pi", "claude", "opencode")))
	w = s.models[0]
	for range 4 {
		key(t, s, tea.KeyDown)
	}
	assert.Equal(t, 0, w.cursor, "wraps down past the submit row")
}

func TestStackModel_UpdateMovesAcrossModels(t *testing.T) {
	p1 := NewPicker(testModels("pi", "claude"))
	p2 := NewPicker(testModels("opencode", "gemini"))
	s := stack(RunnerOptions{Header: "pick two", SubmitLabel: "save"}, p1, p2)
	w1, w2 := s.models[0], s.models[1]

	// down past p1's last row crosses into p2's first
	key(t, s, tea.KeyDown)
	key(t, s, tea.KeyDown)
	assert.Equal(t, 1, s.focus)
	assert.Equal(t, 0, w2.cursor)

	// up back off p2's first row lands on p1's last
	key(t, s, tea.KeyUp)
	assert.Equal(t, 0, s.focus)
	assert.Equal(t, 1, w1.cursor)

	// down onto p2's last, once more: the submit row takes the cursor
	key(t, s, tea.KeyDown)
	key(t, s, tea.KeyDown)
	key(t, s, tea.KeyDown)
	assert.Equal(t, -1, s.focus)

	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, cmd, "submitting quits the program")
}

func TestStackModel_UpdateMovesOverGraySubmit(t *testing.T) {
	// nothing marked under RequireSelected: the submit row stays out of the
	// cursor's path, so both directions wrap over it
	s := stack(RunnerOptions{Header: "pick one", SubmitLabel: "Save", RequireSelected: true}, NewPicker(testModels("pi", "claude")))
	w := s.models[0]

	key(t, s, tea.KeyDown)
	key(t, s, tea.KeyDown)
	assert.Equal(t, 0, s.focus)
	assert.Equal(t, 0, w.cursor, "wraps down over the gray submit row")

	key(t, s, tea.KeyUp)
	assert.Equal(t, 0, s.focus)
	assert.Equal(t, 1, w.cursor, "wraps up over the gray submit row to the last row")
}

func TestStackModel_UpdateMovesWithoutSubmitRow(t *testing.T) {
	// no submit slot: the cursor wraps within the items alone
	s := stack(RunnerOptions{Header: "pick one"}, NewPicker(testModels("no", "yes")))
	w := s.models[0]

	key(t, s, tea.KeyDown)
	key(t, s, tea.KeyDown)
	assert.Equal(t, 0, s.focus)
	assert.Equal(t, 0, w.cursor, "wraps down to the first item")
}

func TestStackModel_UpdateEnterWithoutSubmitRow(t *testing.T) {
	p := NewPicker(testModels("no", "yes"))
	s := stack(RunnerOptions{Header: "pick one"}, p)

	// enter on the item itself closes the run, its mark read back
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, cmd, "the pick closes the run")
	var choice testModel
	require.NoError(t, p.respond(&choice))
	assert.Equal(t, testModel{name: "no"}, choice)

	s.models[0].cursor = 1
	_, cmd = s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, cmd)
	require.NoError(t, p.respond(&choice))
	assert.Equal(t, testModel{name: "yes"}, choice)
}

func TestStackModel_UpdateCancelKeys(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{{Code: tea.KeyEsc}, {Code: 'c', Mod: tea.ModCtrl}} {
		s := stack(RunnerOptions{Header: "pick one", SubmitLabel: "Save"}, NewPicker(testModels("pi")))
		_, cmd := s.Update(k)
		require.NotNil(t, cmd, k)
		cmd() // run the cancel's cmd
		assert.Len(t, s.done, 1, "%v: the cancel reaches Run through the cmd", k)
	}
}

func TestStackModel_UpdateTracksWindowSize(t *testing.T) {
	s := stack(RunnerOptions{Header: "pick one", SubmitLabel: "Save"}, NewPicker(testModels("pi")))
	next, cmd := s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	updated, ok := next.(*stackModel)
	require.True(t, ok)
	assert.Equal(t, 100, updated.width)
	assert.Equal(t, 30, updated.height)
	assert.Nil(t, cmd)
}

func TestStackModel_View(t *testing.T) {
	p1 := NewPicker(testModels("pi", "claude"))
	p2 := NewPicker(testModels("opencode"))
	view := stack(RunnerOptions{Header: "pick two", SubmitLabel: "save"}, p1, p2).View().Content

	// one chrome opens the run — the header over both pickers, a blank line
	// between them — and one submit row closes it; every row carries the run's
	// 2-space left padding
	assert.Equal(t, []string{
		"  pick two",
		"",
		"  ❯ ○ pi",
		"    ○ claude",
		"",
		"    ○ opencode",
		"",
		"    save",
		"",
		"  ↑/↓ move • enter select • esc quit",
	}, trimmedLines(view))
}

// trimmedLines splits a placed view's lines, right-trimming the placed width
func trimmedLines(view string) []string {
	view = lipgloss.Sprint(view)
	lines := strings.Split(strings.TrimSuffix(view, "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return lines
}
