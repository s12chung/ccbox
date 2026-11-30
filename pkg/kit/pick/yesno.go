package pick

// YesNo is a yes/no answer as a Model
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

// YesNoRunner is the question over Yes and No, with Yes under the cursor;
// either answer closes the run
func YesNoRunner(question string, subtext ...string) Runner {
	return NewRunner(RunnerOptions{Header: question, Subtext: subtext},
		NewPicker([]YesNo{true, false}))
}
