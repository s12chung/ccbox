package sandbox

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateChild_ProxyFails(t *testing.T) {
	t.Setenv("http_proxy", "http://proxy")
	wantErr := errors.New("validate proxy")
	originalValidateProxy := validateProxy
	validateProxy = func(context.Context) error { return wantErr }
	t.Cleanup(func() { validateProxy = originalValidateProxy })

	err := ValidateChild(t.Context())

	require.ErrorIs(t, err, wantErr)
}
