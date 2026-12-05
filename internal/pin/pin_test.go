package pin

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// TestCommitIsAFullHash holds that the pin names one commit and not a branch
// or a short hash, which could name another commit later.
func TestCommitIsAFullHash(t *testing.T) {
	t.Parallel()
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(Commit()) {
		t.Fatalf("internal/pin/isocline.commit holds %q, not the full hash of a commit", Commit())
	}
}

// TestContributingChecksOutTheCommit holds that the clone step in
// CONTRIBUTING.md checks out the pinned commit, so that the two cannot
// drift apart.
func TestContributingChecksOutTheCommit(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", "CONTRIBUTING.md"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "git -C isocline checkout " + Commit(); !strings.Contains(string(b), want) {
		t.Fatalf("CONTRIBUTING.md does not say %q", want)
	}
}

// TestCheck holds what Check answers for each record beside a program.
func TestCheck(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		record *string
		want   error
	}{
		{"the pinned commit", ptr(Commit() + "\n"), nil},
		{"the pinned commit with no newline", ptr(Commit()), nil},
		{"another commit", ptr("0123456789abcdef0123456789abcdef01234567\n"), ErrOtherCommit},
		{"an empty record", ptr(""), ErrOtherCommit},
		{"no record", nil, ErrUnknownCommit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			probe := filepath.Join(t.TempDir(), "probe")
			if tt.record != nil {
				if err := os.WriteFile(probe+Suffix, []byte(*tt.record), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			err := Check(probe)
			if !errors.Is(err, tt.want) || (tt.want == nil) != (err == nil) {
				t.Fatalf("Check gave %v, want %v", err, tt.want)
			}
			if err != nil && !strings.Contains(err.Error(), Commit()) {
				t.Errorf("the error does not name the pinned commit: %v", err)
			}
		})
	}
}

func ptr(s string) *string {
	return &s
}

// probeRun and demoRun find where a test runs a program built from
// isocline/: a probe whose whole output it reads, and the demo that
// internal/capture records.
var (
	probeRun = regexp.MustCompile(`exec\.Command\((\w+)\)\.Output\(\)`)
	demoRun  = regexp.MustCompile(`Record(?:Screens)?\(context\.Background\(\), (\*?\w+),`)
)

// TestEveryRecordingChecksThePin holds that each test function that runs a
// probe, or records the demo under -update, calls Check on the same program
// first, and stops when Check fails. Nothing else catches a missing call, because -update runs only by
// hand.
func TestEveryRecordingChecksThePin(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	found := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "isocline" || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("reading %s: %w", path, err)
		}
		for _, fn := range strings.Split(string(b), "\nfunc ") {
			var programs []string
			for _, m := range probeRun.FindAllStringSubmatch(fn, -1) {
				programs = append(programs, m[1])
			}
			if strings.Contains(fn, "*update") {
				for _, m := range demoRun.FindAllStringSubmatch(fn, -1) {
					programs = append(programs, m[1])
				}
			}
			for _, program := range programs {
				found++
				check := regexp.MustCompile(`if err := pin\.Check\(` + regexp.QuoteMeta(program) + `\); err != nil \{\s*t\.Fatal\(err\)`)
				if !check.MatchString(fn) {
					name, _, _ := strings.Cut(fn, "(")
					t.Errorf("%s: %s runs %s, and does not stop first when pin.Check(%s) fails", path, name, program, program)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found == 0 {
		t.Fatal("no test runs a probe or records the demo, so the search is wrong")
	}
	t.Logf("%d programs are run, and each is checked", found)
}

// fakeCC is a C compiler that makes an empty file at the path after -o, so
// that the scripts run with no compiler and no real isocline.
const fakeCC = `#!/bin/sh
while [ $# -gt 0 ]; do
  if [ "$1" = -o ]; then
    shift
    : >"$1"
  fi
  shift
done
`

// TestTheScriptsRecordTheCommit runs every script in tools/ that builds from
// isocline/ against a fake isocline/ in a temporary folder, and holds what
// tools/pin.sh writes beside each program, and what Check then answers. The
// fake root is itself a git repository, as rline is, so that a script that
// asks git about an isocline/ with no .git would find the commit of the root.
func TestTheScriptsRecordTheCommit(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("SKIPPED, NOT CHECKED: tools/pin.sh and the build scripts were not run, because they build on Linux and macOS only")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("SKIPPED, NOT CHECKED: tools/pin.sh and the build scripts were not run, because there is no sh")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("SKIPPED, NOT CHECKED: tools/pin.sh and the build scripts were not run, because there is no git")
	}
	scripts := buildScripts(t)

	tests := []struct {
		name string
		// pinIsHead pins the fake root to the commit of the fake isocline/.
		// Otherwise it is pinned to Commit, which the fake is not at.
		pinIsHead bool
		noDotGit  bool
		noGit     bool
		// wantRecord says whether the script records the commit beside
		// each program, and want is what Check then answers.
		wantRecord  bool
		wantWarning bool
		want        error
	}{
		// Check compares with Commit, which the fake isocline/ is never
		// at, so it gives ErrOtherCommit even where the script pinned it.
		{name: "the pinned commit", pinIsHead: true, wantRecord: true, want: ErrOtherCommit},
		{name: "another commit", wantRecord: true, wantWarning: true, want: ErrOtherCommit},
		{name: "no .git", pinIsHead: true, noDotGit: true, wantWarning: true, want: ErrUnknownCommit},
		{name: "no git", pinIsHead: true, noGit: true, wantWarning: true, want: ErrUnknownCommit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, head := fakeRoot(t, scripts)
			pinned := Commit()
			if tt.pinIsHead {
				pinned = head
			}
			writeFile(t, filepath.Join(root, "internal", "pin", "isocline.commit"), pinned+"\n", 0o644)
			if tt.noDotGit {
				if err := os.RemoveAll(filepath.Join(root, "isocline", ".git")); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(root, "bin") + string(os.PathListSeparator) + os.Getenv("PATH")
			if tt.noGit {
				path = noGitPath(t, root)
			}
			out := filepath.Join(root, ".build")
			for _, script := range scripts {
				t.Run(script, func(t *testing.T) {
					if err := os.RemoveAll(out); err != nil {
						t.Fatal(err)
					}
					run := func() string {
						cmd := exec.Command(sh, filepath.Join(root, "tools", script))
						cmd.Env = append(os.Environ(), "PATH="+path, "CC=cc")
						b, err := cmd.CombinedOutput()
						if err != nil {
							t.Fatalf("%s: %v\n%s", script, err, b)
						}
						return string(b)
					}
					run()
					programs := builtPrograms(t, out)
					if len(programs) == 0 {
						t.Fatalf("%s built nothing", script)
					}
					// A record of Commit, left from an earlier build, must
					// not vouch for a build from another commit or from an
					// unknown one.
					for _, program := range programs {
						writeFile(t, program+Suffix, Commit()+"\n", 0o644)
					}
					output := run()
					if got := strings.Contains(output, "warning:"); got != tt.wantWarning {
						t.Errorf("%s warned %v, want %v:\n%s", script, got, tt.wantWarning, output)
					}
					for _, program := range programs {
						record, err := os.ReadFile(program + Suffix)
						switch {
						case !tt.wantRecord && err == nil:
							t.Errorf("%s left the record %q beside %s, where it did not know the commit", script, record, program)
						case tt.wantRecord && err != nil:
							t.Errorf("%s left no record beside %s: %v", script, program, err)
						case tt.wantRecord && strings.TrimSpace(string(record)) != head:
							t.Errorf("%s recorded %q beside %s, want %s", script, record, program, head)
						}
						if err := Check(program); !errors.Is(err, tt.want) {
							t.Errorf("Check(%s) gave %v, want %v", program, err, tt.want)
						}
					}
				})
			}
		})
	}

	t.Run("no isocline", func(t *testing.T) {
		t.Parallel()
		root, _ := fakeRoot(t, scripts)
		if err := os.RemoveAll(filepath.Join(root, "isocline")); err != nil {
			t.Fatal(err)
		}
		for _, script := range scripts {
			cmd := exec.Command(sh, filepath.Join(root, "tools", script))
			cmd.Env = append(os.Environ(), "PATH="+filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"), "CC=cc")
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "no isocline source") {
				t.Errorf("%s with no isocline/ gave %v:\n%s", script, err, out)
			}
		}
	})
}

// buildScripts returns the scripts in tools/ that build from isocline/, and
// fails when one of them does not source tools/pin.sh.
func buildScripts(t *testing.T) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "..", "tools", "build-*.sh"))
	if err != nil {
		t.Fatal(err)
	}
	var scripts []string
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `src="$root/isocline"`) {
			continue
		}
		if !strings.Contains(string(b), `. "$root/tools/pin.sh"`) {
			t.Errorf("%s builds from isocline/ and does not source tools/pin.sh", path)
		}
		scripts = append(scripts, filepath.Base(path))
	}
	if len(scripts) == 0 {
		t.Fatal("no script in tools/ builds from isocline/")
	}
	return scripts
}

// fakeRoot makes a copy of the parts of rline that the scripts read, with a
// fake isocline/ that is a git repository of one commit. It returns the root
// and the hash of that commit.
func fakeRoot(t *testing.T, scripts []string) (string, string) {
	t.Helper()
	root := t.TempDir()
	git(t, root, "init", "-q")
	for _, script := range append([]string{"pin.sh"}, scripts...) {
		b, err := os.ReadFile(filepath.Join("..", "..", "tools", script))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(root, "tools", script), string(b), 0o755)
	}
	writeFile(t, filepath.Join(root, "bin", "cc"), fakeCC, 0o755)
	for _, name := range []string{"src/isocline.c", "include/isocline.h", "test/example.c"} {
		writeFile(t, filepath.Join(root, "isocline", filepath.FromSlash(name)), "", 0o644)
	}
	git(t, root, "add", ".")
	git(t, root, "commit", "-q", "-m", "rline")
	src := filepath.Join(root, "isocline")
	git(t, src, "init", "-q")
	git(t, src, "add", ".")
	git(t, src, "commit", "-q", "-m", "isocline")
	return root, strings.TrimSpace(git(t, src, "rev-parse", "HEAD"))
}

// noGitPath makes a folder that holds the fake compiler and the commands
// that the scripts run, and no git.
func noGitPath(t *testing.T, root string) string {
	t.Helper()
	dir := filepath.Join(root, "nogit")
	writeFile(t, filepath.Join(dir, "cc"), fakeCC, 0o755)
	for _, name := range []string{"cat", "dirname", "mkdir", "rm", "uname"} {
		target, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// builtPrograms returns the programs in out, which are the files that are
// not records.
func builtPrograms(t *testing.T, out string) []string {
	t.Helper()
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	var programs []string
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), Suffix) {
			programs = append(programs, filepath.Join(out, e.Name()))
		}
	}
	slices.Sort(programs)
	return programs
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	args = append([]string{"-C", dir, "-c", "user.name=rline", "-c", "user.email=rline@example.com", "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}
