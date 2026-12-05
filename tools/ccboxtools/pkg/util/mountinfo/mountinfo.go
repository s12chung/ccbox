// Package mountinfo inspects the current process's mount table.
package mountinfo

// IsReadOnly reports whether the most-specific mount covering path is read-only.
func IsReadOnly(path string) (bool, error) {
	return isReadOnly(path)
}
