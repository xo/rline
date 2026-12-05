# Record the commit of isocline that a program was built from (D160).
#
# Each tools/build-*.sh that builds from isocline/ sources this file after it
# sets $root and $src, and calls pin_stamp with the path of each program that
# it builds. go test -update reads the record through internal/pin, and
# refuses to record a corpus with a program that was built from another
# commit, or from a commit that nothing recorded.

# pin is the full hash of the commit that every corpus of the C is recorded
# from. internal/pin embeds the same file.
pin=$(cat "$root/internal/pin/isocline.commit")

# pin_stamp writes the commit of isocline/ to the file $1.commit. It warns
# when that commit is not $pin. When isocline/ has no .git, or git is not
# installed, the commit is unknown: it warns and removes $1.commit, so that
# an old record does not vouch for the new program.
#
# git gets --git-dir. With -C, a copy of isocline/ that has no .git would
# give the commit of rline, because git looks in the folders above.
pin_stamp() {
  commit=$(git --git-dir="$src/.git" rev-parse --verify --quiet 'HEAD^{commit}' 2>/dev/null) || commit=
  if [ -z "$commit" ]; then
    rm -f "$1.commit"
    echo "warning: the commit of $src is unknown, because it has no .git or git is not installed" >&2
    echo "go test -update refuses to record a corpus with $1" >&2
    echo "clone isocline with git, and run git -C isocline checkout $pin" >&2
    return 0
  fi
  printf '%s\n' "$commit" >"$1.commit"
  if [ "$commit" != "$pin" ]; then
    echo "warning: $src is at commit $commit, and the corpora are recorded from $pin" >&2
    echo "go test -update refuses to record a corpus with $1" >&2
    echo "run git -C isocline checkout $pin, and build it again" >&2
  fi
}
