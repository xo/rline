//go:build !windows

package capture

import (
	"context"
	"fmt"
)

// RecordScreens reports that this platform records the bytes of a session,
// or nothing, and not the screen.
//
// Windows records the screen of a console after each step, because the bytes
// that its console passes on change with timing (D135). Linux and macOS
// record bytes with Record, and their tests read those bytes as a screen
// where they need one.
func RecordScreens(_ context.Context, _ string, _ Session) (*Screens, error) {
	return nil, fmt.Errorf("recording the screens of a session on this platform: %w", ErrUnsupported)
}
