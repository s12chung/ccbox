package pick

// YesNo is the confirm's two answers as Models
type YesNo bool

// Name is the answer's label
func (y YesNo) Name() string {
	if y {
		return "Yes"
	}
	return "No"
}

// Hint is always empty
func (y YesNo) Hint() string { return "" }

// ConfirmRunner is the yes/no confirm's Runner — the question over the two
// answers, No under the cursor; either answer closes the run
func ConfirmRunner(question string, subtext ...string) Runner {
	return NewRunner(RunnerOptions{Header: question, Subtext: subtext},
		NewPicker([]YesNo{false, true}))
}
