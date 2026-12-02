package capture

import (
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode"
)

// update rewrites the golden files instead of comparing against them. Linux
// and macOS record bytes with it, and Windows records screens (D135).
var update = flag.Bool("update", false, "rewrite the golden files")

// goldenDir returns the directory holding the recordings for the system the
// test is running on.
//
// A recording is only comparable against one made on the same system, because
// isocline itself writes different bytes on each. term_update_ansi16 is
// guarded by "#if __APPLE__", so on macOS the demo asks the terminal for its
// color palette with an OSC 4 sequence and waits for an answer. A bare
// pseudo-terminal never answers, so the demo waits out its timeout, and the
// query is in the output. Record waits past it before the first step. On
// Linux the query is not compiled in at all.
//
// So each system keeps its own set. Linux and macOS check bytes, and Windows
// checks the screen after each step (D135). A set that is missing is a
// failure rather than a skip: a skip would put back the hole this layout
// exists to close.
func goldenDir() string {
	return filepath.Join("testdata", runtime.GOOS)
}

// TestGoldenSetIsPresent checks that this system has a recording for every
// session that it records, as Session.Systems says.
//
// This test carries no build tag on purpose. Recording is written for Linux,
// macOS and Windows, and every test that does the recording is tagged to
// those, so on any other system the whole comparison used to vanish from the
// build and the package reported success while checking nothing. A missing set
// has to be able to fail on the system that is missing it, which means the
// check has to compile there.
func TestGoldenSetIsPresent(t *testing.T) {
	t.Parallel()
	dir := goldenDir()
	missing := 0
	want := 0
	for _, s := range Sessions {
		if !s.RecordedOn(runtime.GOOS) {
			continue
		}
		want++
		if _, err := os.Stat(filepath.Join(dir, s.Name+".txt")); err != nil {
			missing++
		}
	}
	if missing == 0 {
		return
	}
	t.Errorf("%s has no recording for %d of the %d sessions.\n%s",
		dir, missing, want, howToRecord())
}

// TestEveryRecordingHasItsSession checks that each recording in testdata
// belongs to a session that its system records. A recording whose session
// went, or whose session no longer names its system, is left over and fits
// nothing that a test sends.
func TestEveryRecordingHasItsSession(t *testing.T) {
	t.Parallel()
	sessions := make(map[string]Session, len(Sessions))
	for _, s := range Sessions {
		sessions[s.Name] = s
	}
	for _, goos := range []string{"linux", "darwin", "windows"} {
		files, err := filepath.Glob(filepath.Join("testdata", goos, "*.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 0 {
			t.Errorf("testdata/%s holds no recording", goos)
		}
		for _, f := range files {
			name := strings.TrimSuffix(filepath.Base(f), ".txt")
			s, ok := sessions[name]
			switch {
			case !ok:
				t.Errorf("%s belongs to no session", f)
			case !s.RecordedOn(goos):
				t.Errorf("%s belongs to the session %s, which %s does not record", f, name, goos)
			}
		}
	}
}

// howToRecord says how to record the sessions on this system, or what
// writing a recorder for it would take. The answer is different on each, and
// a message that named only Windows was printed on FreeBSD once, which is how
// this came to be a function.
func howToRecord() string {
	switch runtime.GOOS {
	case "linux", "darwin":
		return "Record them on a " + runtime.GOOS + " machine with:\n" +
			"  ./tools/build-demo.sh && go test ./internal/capture -update"
	case "windows":
		return "Record them on Windows with RecordScreens (D135). Build the C demo " +
			"on Linux with CC=x86_64-w64-mingw32-gcc tools/build-demo.sh, and run " +
			"the test binary of this package with -test.run TestRecordScreens -update. " +
			"The section \"Recording on Windows\" in docs/PLATFORMS.md has the commands."
	}
	return "Nothing records on " + runtime.GOOS + ". Writing a recorder needs " + whyNotRecorded()
}

// whyNotRecorded says what writing Record on this system would take.
func whyNotRecorded() string {
	switch runtime.GOOS {
	case "freebsd", "netbsd", "openbsd", "dragonfly":
		return "a pseudo-terminal, which these systems open much as Linux and " +
			"macOS do, so OpenPTY is the piece to write."
	case "solaris", "illumos":
		return "a pseudo-terminal through the streams interface, which is not " +
			"what either of the two written here does."
	default:
		return "a way to open a pseudo-terminal on this system, which nobody " +
			"has looked into."
	}
}

// TestErrorTextMatchesTheName checks the rule the rline package follows: an
// error's text is its own name with the Err prefix taken off. Context belongs
// in the wrapping where the error is returned, not in the sentinel.
func TestErrorTextMatchesTheName(t *testing.T) {
	t.Parallel()
	for name, err := range map[string]Error{
		"ErrNoSteps":      ErrNoSteps,
		"ErrBadRecording": ErrBadRecording,
		"ErrUnknownKey":   ErrUnknownKey,
		"ErrUnsupported":  ErrUnsupported,
	} {
		want := strings.ToLower(strings.Join(splitWords(strings.TrimPrefix(name, "Err")), " "))
		if string(err) != want {
			t.Errorf("%s reads %q, want %q", name, string(err), want)
		}
	}
}

// splitWords cuts a name where each word starts. "NoSteps" becomes
// ["No", "Steps"].
func splitWords(name string) []string {
	var words []string
	start := 0
	for i, r := range name {
		if i > 0 && unicode.IsUpper(r) {
			words = append(words, name[start:i])
			start = i
		}
	}
	return append(words, name[start:])
}

// firstDiff returns the number of the first line that differs, and that line
// from each text. The number counts from one.
func firstDiff(got, want string) (int, string, string) {
	a, b := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range max(len(a), len(b)) {
		x, y := at(a, i), at(b, i)
		if x != y {
			return i + 1, x, y
		}
	}
	return 0, "", ""
}

// at returns the line at index i, or a marker when the text ended.
func at(lines []string, i int) string {
	if i >= len(lines) {
		return "<end of text>"
	}
	return lines[i]
}
