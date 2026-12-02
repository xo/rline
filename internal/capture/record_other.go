//go:build !linux && !darwin

package capture

import (
	"context"
	"fmt"
)

// Record reports that this platform cannot record the bytes of a session.
//
// Linux and macOS both record bytes. Windows records the screen after each
// step with RecordScreens instead, because the bytes that a pseudo console
// passes on are conhost's own drawing, which changes with timing (D135).
func Record(_ context.Context, _ string, _ Session) (*Transcript, error) {
	return nil, fmt.Errorf("recording a session on this platform: %w", ErrUnsupported)
}
