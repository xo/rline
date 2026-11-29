//go:build (!unix || aix || wasip2) && !windows

package rline

import (
	"errors"
	"testing"
)

// TestOpenTTYIsUnsupported checks what a platform with no terminal support
// answers.
func TestOpenTTYIsUnsupported(t *testing.T) {
	t.Parallel()
	if _, err := openDecoder(0); !errors.Is(err, errUnsupported) {
		t.Errorf("openDecoder gave %v, want %v", err, errUnsupported)
	}
	if isTerminal(0) {
		t.Error("isTerminal said yes on a platform that cannot tell")
	}
}
