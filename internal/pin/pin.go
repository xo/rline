// Package pin holds the commit of isocline that every corpus of the C is
// recorded from, and checks that a program built from isocline/ was built
// from that commit (D160).
//
// The commit is in the file isocline.commit beside this one. The scripts in
// tools/ that build from isocline/ read the same file, through tools/pin.sh.
// Each script writes the commit that isocline/ was at into a file beside the
// program that it builds, with the name of the program and ".commit" after
// it. A test calls Check before it records a corpus with -update, so that a
// corpus cannot come from another commit of the C.
package pin

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// Error is an error.
//
// These are constants rather than variables so that nothing can reassign
// one, as in the rline package itself, and the text of each is its own name
// with the Err prefix taken off. Context belongs in the wrapping where the
// error is returned.
type Error string

// Error satisfies the error interface.
func (err Error) Error() string {
	return string(err)
}

// Error values.
const (
	// ErrUnknownCommit is returned when nothing records the commit of
	// isocline that a program was built from. The script that built it
	// found no .git in isocline/, or no git.
	ErrUnknownCommit Error = "unknown commit"

	// ErrOtherCommit is returned when a program was built from another
	// commit of isocline than the pinned one.
	ErrOtherCommit Error = "other commit"
)

// Suffix is added to the name of a program to name the file that records
// the commit of isocline that the program was built from.
const Suffix = ".commit"

//go:embed isocline.commit
var commit string

// Commit returns the full hash of the commit of isocline that every corpus
// of the C is recorded from.
func Commit() string {
	return strings.TrimSpace(commit)
}

// Check returns nil when the program at path was built from isocline at
// Commit. It reads the file that the script in tools/ wrote beside the
// program, and it needs neither git nor isocline/.
func Check(path string) error {
	b, err := os.ReadFile(path + Suffix)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w of isocline for %s: build it again with its script in tools/, "+
			"from a git clone of isocline in isocline/ at commit %s", ErrUnknownCommit, path, Commit())
	}
	if err != nil {
		return fmt.Errorf("reading the commit of isocline that %s was built from: %w", path, err)
	}
	if got := strings.TrimSpace(string(b)); got != Commit() {
		return fmt.Errorf("%w of isocline for %s: it was built from commit %s, and the corpora are recorded from %s. "+
			"Run git -C isocline checkout %s, and build it again", ErrOtherCommit, path, got, Commit(), Commit())
	}
	return nil
}
