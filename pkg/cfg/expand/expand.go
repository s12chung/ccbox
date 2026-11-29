// Package expand holds the config's alias expansions: a listed alias expands to its
// expansion, the rest keep as-is
package expand

// Slice expands each entry found in expansions to its expansion, keeping the other
// entries as-is — order kept, repeats dropped
func Slice(entries []string, expansions map[string][]string) []string {
	var out []string
	seen := map[string]bool{}
	for _, entry := range entries {
		expanded, ok := expansions[entry]
		if !ok {
			expanded = []string{entry}
		}
		for _, e := range expanded {
			if seen[e] {
				continue
			}
			seen[e] = true
			out = append(out, e)
		}
	}
	return out
}
