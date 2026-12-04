#!/bin/bash
# Break the code on purpose and check that a test says so.
#
# Usage: tools/mutate.sh <file> <find> <replace> [test pattern]
#
# MUTATE_MODULE names the folder of another module whose tests run instead,
# such as MUTATE_MODULE=test for the tests that drive rline in ghostty-web
# (D151). That module replaces rline with the code beside it, so its tests
# see the broken file.
#
# It answers one of three things, and the third is the point of it. "caught"
# means the test failed, which is what a mutation is for. "NOT CAUGHT" means
# the test passed with the code broken, which names either a missing case or a
# line nothing reads. "DID NOT COMPILE" means nothing was tested at all: go
# test returns non-zero for a build failure exactly as it does for a test
# failure, so a harness that only reads the return code reports a mutation as
# caught when the test never ran. That answer was found by the macOS session,
# seconding a mutation run from this one that had exactly that fault.
#
# Every step is asserted rather than assumed: that the patch applied, that the
# file changed, that it still builds, and that the file came back.
set -u
file=$1 find=$2 replace=$3 pattern=${4:-}
[ -f "$file" ] || { echo "no such file: $file"; exit 2; }
file=$(cd "$(dirname "$file")" && pwd)/$(basename "$file") || exit 2

# The tests that run are those of the module that holds the file. config/ and
# _examples/transit are modules of their own, and `go test ./...` in the root
# does not reach into them, so a mutation there was once reported NOT CAUGHT
# while the tests of config caught it. The nearest go.mod above the file names
# the module. The lock stays in the root of the repository, so that a run in
# one module still owns the whole tree.
root=$(cd "$(dirname "$0")/.." && pwd) || exit 2
module=$(dirname "$file")
while [ ! -f "$module/go.mod" ]; do
    [ "$module" = / ] && { echo "no go.mod above $file"; exit 2; }
    module=$(dirname "$module")
done
if [ -n "${MUTATE_MODULE:-}" ]; then
    module=$root/$MUTATE_MODULE
    [ -f "$module/go.mod" ] || { echo "no go.mod in $module"; exit 2; }
fi
cd "$module" || exit 2

# A run owns the tree while it lasts. Anything else reading the tree meanwhile
# reads mutated code and reports failures that belong to neither test, which
# has now happened once here and twice to the Windows session with its own
# harness. A lock says so rather than leaving it to convention.
lock=$root/.mutate.lock
if ! mkdir "$lock" 2>/dev/null; then
    echo "another mutation run holds $lock: wait for it, or remove the directory if it is stale"
    exit 2
fi
orig=$(mktemp) || exit 2
trap 'cp "$orig" "$file"; rm -f "$orig"; rmdir "$lock" 2>/dev/null' EXIT
cp "$file" "$orig" || exit 2

python3 - "$file" "$find" "$replace" <<'PY' || { echo "the text to replace is not in $file"; exit 2; }
import sys
path, find, replace = sys.argv[1], sys.argv[2], sys.argv[3]
s = open(path).read()
if find not in s:
    sys.exit(1)
open(path, 'w').write(s.replace(find, replace, 1))
PY
cmp -s "$file" "$orig" && { echo "the patch changed nothing"; exit 2; }

# Everything must compile, tests included. This used to be `go build ./...`,
# which does not read _test.go files, so a mutation that broke only the test
# files left the build green, made `go test` fail to compile, and was
# reported as caught although nothing ran. That is the answer this check
# exists to separate out, leaking back in through the one door it did not
# cover. Found renaming a method that only tests call.
#
# `go test -run` with a pattern that matches nothing compiles every package
# and its tests and runs none of them, and the test binaries it builds are
# the ones the real run reuses, so it costs almost nothing.
if ! go test -run '^$' -count=1 ./... >/dev/null 2>&1; then
    echo "DID NOT COMPILE: nothing was tested, so this says nothing about the test"
    exit 1
fi
# No pattern means the whole package, which is the honest default: a mutation
# only the rest of the suite catches says the test under defence is narrower
# than it looks, but it is not a hole.
#
# A pattern narrows it, and a narrow run that answers NOT CAUGHT is the
# answer most likely to be wrong, because the test that would have caught it
# may simply not have been asked. So that answer is never reported on its
# own: the whole package runs before anything is said. The rule used to be a
# paragraph in what is now docs/LESSONS.md and it caught both sessions, so it
# is a step here now.
wide=
if [ -n "$pattern" ]; then
    go test -count=1 -run "$pattern" ./... >/dev/null 2>&1
    rc=$?
    if [ $rc -eq 0 ]; then
        go test -count=1 ./... >/dev/null 2>&1
        wide=$?
    fi
else
    go test -count=1 ./... >/dev/null 2>&1
    rc=$?
fi
cp "$orig" "$file" || { echo "RESTORE FAILED"; exit 2; }
cmp -s "$file" "$orig" || { echo "RESTORE FAILED"; exit 2; }
if [ $rc -ne 0 ]; then
    echo "caught"
elif [ -n "$wide" ] && [ "$wide" -ne 0 ]; then
    echo "NOT CAUGHT by $pattern, but caught by the rest of the package: the test under defence is narrower than it looks, and this is not a hole"
else
    echo "NOT CAUGHT"
fi
