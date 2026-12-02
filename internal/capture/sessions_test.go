package capture

import "testing"

// TestSessionsAreWellFormed guards the session table, because a duplicate name
// silently overwrites a golden file.
func TestSessionsAreWellFormed(t *testing.T) {
	t.Parallel()
	seen := make(map[string]bool, len(Sessions))
	for i, s := range Sessions {
		switch {
		case s.Name == "":
			t.Errorf("session %d has no name", i)
		case s.About == "":
			t.Errorf("session %q says nothing about what it exercises", s.Name)
		case seen[s.Name]:
			t.Errorf("session %q appears twice", s.Name)
		case len(s.Steps) == 0:
			t.Errorf("session %q has no steps", s.Name)
		}
		seen[s.Name] = true
	}
}

// TestRecordedOn checks that a session with no systems is recorded on every
// system, and that a session with systems is recorded only on those.
func TestRecordedOn(t *testing.T) {
	t.Parallel()
	every := Session{Name: "every"}
	some := Session{Name: "some", Systems: []string{"linux", "darwin"}}
	for _, tc := range []struct {
		s    Session
		goos string
		want bool
	}{
		{every, "linux", true},
		{every, "windows", true},
		{some, "linux", true},
		{some, "darwin", true},
		{some, "windows", false},
	} {
		if got := tc.s.RecordedOn(tc.goos); got != tc.want {
			t.Errorf("the session %s recorded on %s is %v, want %v", tc.s.Name, tc.goos, got, tc.want)
		}
	}
}
