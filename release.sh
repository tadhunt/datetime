#!/bin/bash
#
# release.sh tags the versions the Makefile states, CORE_VERSION for the core
# and GORMKEY_VERSION for gormkey, whichever is not tagged yet, after checking
# everything a tag cannot be taken back from. Run it as make release, at HEAD of
# main as pushed. To release, change the versions in the Makefile, make tidy,
# then commit and push.
#
# A pushed tag is permanent in practice. The module proxy keeps what it first
# fetched under a version and the checksum database records its hash, so a bad
# release can be retracted and superseded but never fixed. So every check runs
# before the first tag is made, and nothing is pushed until asked.
#
# gormkey/go.mod builds against the core beside it through a replace that only
# this repository sees: a consumer of gormkey gets the core version its require
# names. make tidy sets that to CORE_VERSION, and the core is tagged first, so
# the require names a published release by the time gormkey is tagged. Every
# other build here tests gormkey against whatever core is beside it, so before
# tagging gormkey this builds and tests it as a consumer would, against that
# release, fetched like any other dependency.
#
# It can be run again after any refusal or failure. A version already tagged is
# skipped, so a run that tagged the core and then stopped resumes at gormkey.

set -euo pipefail

remote=origin
branch=main
core=github.com/tadhunt/datetime

cd "$(dirname "$0")"
log=$PWD/release.log

die() {
	echo "release: $*" >&2
	exit 1
}

# A version is vMAJOR.MINOR.PATCH, with an optional pre-release suffix.
semver='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$'

# stated reads a version from the Makefile as committed, which is the only place
# a version comes from.
stated() { # variable
	local v
	v=$(git show HEAD:Makefile | sed -n "s/^$1 *= *\([^ ]*\) *\$/\1/p")
	echo "$v" | grep -Eq "$semver" || die "$1 in the Makefile is \"$v\", not a version such as v1.2.3"
	echo "$v"
}

# ordinal reduces a version's major, minor and patch to one comparable number.
ordinal() { # version
	local v=${1#v}
	v=${v%%-*}
	local IFS=.
	set -- $v
	echo $(($1 * 1000000000000 + $2 * 1000000 + $3))
}

# latest prints the latest release with a tag prefix, or nothing.
latest() { # tag-prefix
	local v
	v=$(git tag -l "$1v*" --sort=-v:refname | sed -n 1p)
	echo "${v#"$1"}"
}

# on_remote reports whether the remote has a tag.
on_remote() { # tag
	git ls-remote --exit-code --tags "$remote" "refs/tags/$1" >/dev/null
}

# is_new reports whether a version is still to be tagged. It refuses a version
# below the latest release, as going backwards is a typo far more often than a
# decision, and a tag made here but never pushed.
is_new() { # tag-prefix version
	local last
	if git rev-parse -q --verify "refs/tags/$1$2" >/dev/null; then
		on_remote "$1$2" || die "$1$2 is tagged here but not on $remote; push it or delete it"
		return 1
	fi
	last=$(latest "$1")
	if [ -n "$last" ] && [ "$(ordinal "$2")" -lt "$(ordinal "$last")" ]; then
		die "$1$2 is older than $1$last, the latest release"
	fi
	return 0
}

# since describes a new version's place after the latest release.
since() { # tag-prefix
	local last
	last=$(latest "$1")
	if [ -n "$last" ]; then
		echo "new, after $last"
	else
		echo "new, the first release"
	fi
}

# untouched describes a version already tagged, noting whether the module has
# changed since. That can be deliberate, as when only the other module is being
# released, but it is also what a version nobody remembered to change looks
# like. A new CORE_VERSION alone changes gormkey, through its require.
untouched() { # tag pathspec...
	local tag=$1
	shift
	if git diff --quiet "$tag" HEAD -- "$@"; then
		echo "already tagged, unchanged since"
	else
		echo "already tagged; it has changed since, and the changes are NOT being released"
	fi
}

# committed refuses unless HEAD is the branch as the remote has it, with nothing
# uncommitted. A tag names a commit, which should be one everyone has, and the
# checks test the working tree, which should be that commit.
committed() {
	[ "$(git symbolic-ref --quiet --short HEAD)" = "$branch" ] || die "not on $branch"
	[ -z "$(git status --porcelain)" ] || die "there are uncommitted changes"
	[ "$(git rev-parse HEAD)" = "$(git rev-parse "$remote/$branch")" ] ||
		die "HEAD is not $remote/$branch; push or pull first"
}

# checks runs make all's checks in both modules. Regenerating the parser and
# tidying must leave the tree as committed, or what is tagged is not what the
# tests passed on.
checks() {
	echo "running make generate tidy vet test"
	if ! make --no-print-directory generate tidy vet test >"$log" 2>&1; then
		tail -n 30 "$log" >&2
		die "make failed; the whole output is in $log"
	fi
	[ -z "$(git status --porcelain)" ] ||
		die "make changed files, so what is committed is not what passed: $(git status --porcelain | tr '\n' ' ')"
}

# as_consumer builds and tests gormkey at HEAD as a module requiring it would:
# with the replace dropped, against the core version its require names, fetched
# like any other dependency.
as_consumer() { # core-version
	local dir=$work/gormkey
	mkdir "$dir"
	git archive HEAD:gormkey | tar -x -C "$dir"
	echo "building gormkey against $core $1, as a consumer would"
	# && throughout: set -e does not apply inside a subshell tested by if.
	if ! (cd "$dir" &&
		export GOWORK=off &&
		go mod edit -dropreplace="$core" &&
		go mod tidy &&
		go vet ./... &&
		go test -count=1 ./...) >"$log" 2>&1; then
		tail -n 30 "$log" >&2
		die "gormkey does not build and pass its tests against $core $1, so it is not tagged; the whole output is in $log"
	fi
}

# confirm asks before anything is pushed. Anything but y is no.
confirm() {
	local answer
	printf 'Tag these and push the tags to %s? [y/N] ' "$remote"
	read -r answer || true
	[ "$answer" = y ] || die "nothing tagged"
}

# tag tags HEAD and pushes that tag alone.
tag() { # tag message
	git tag -a "$1" -m "$2"
	git push --quiet "$remote" "refs/tags/$1"
	echo "pushed $1"
}

# published asks the go command for a version just pushed, as a consumer's
# would: through the module proxy unless GOPRIVATE says otherwise. Asking is what
# makes the proxy fetch it.
published() { # module version
	if (cd "$work" && GOWORK=off go list -m "$1@$2" >/dev/null 2>"$work/list.err"); then
		echo "the go command can fetch $1 $2"
	else
		echo "release: $2 is pushed, but the go command cannot fetch $1 $2 yet:" >&2
		cat "$work/list.err" >&2
		return 1
	fi
}

[ $# -eq 0 ] || die "it takes no arguments: the versions are CORE_VERSION and GORMKEY_VERSION in the Makefile"
case ${MAKEFLAGS:-} in
*CORE_VERSION=* | *GORMKEY_VERSION=*)
	die "the versions come from the Makefile as committed; change them there, not on the command line"
	;;
esac
# Nothing from the make that started this reaches the makes it starts.
unset MAKEFLAGS MAKEOVERRIDES MFLAGS MAKELEVEL

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

git fetch --quiet --tags "$remote" "$branch"
core_version=$(stated CORE_VERSION)
gormkey_version=$(stated GORMKEY_VERSION)

core_new=
gormkey_new=
if is_new "" "$core_version"; then
	core_new=1
	core_plan=$(since "")
else
	core_plan=$(untouched "$core_version" . ':(exclude)gormkey')
fi
if is_new gormkey/ "$gormkey_version"; then
	gormkey_new=1
	gormkey_plan="$(since gormkey/), requiring $core $core_version"
else
	gormkey_plan=$(untouched "gormkey/$gormkey_version" gormkey)
fi
[ -n "$core_new$gormkey_new" ] ||
	die "nothing to release: $core_version and gormkey/$gormkey_version are tagged. Change a version in the Makefile to release."

committed
required=$(cd gormkey && GOWORK=off go list -m -f '{{.Version}}' "$core")
[ "$required" = "$core_version" ] ||
	die "gormkey/go.mod requires $core $required, but CORE_VERSION is $core_version; run make tidy and commit"

echo "Release at $(git rev-parse --short HEAD), $branch as on $remote:"
echo "  $core $core_version: $core_plan"
echo "  $core/gormkey $gormkey_version: $gormkey_plan"
echo
checks
# Against a core already released, gormkey can be checked before anything is
# tagged. A new core has to be pushed first, and as it is the core beside
# gormkey in this commit, the core it has just passed its tests against, the
# check that follows the push can fail only on what publishing changes.
if [ -n "$gormkey_new" ] && [ -z "$core_new" ]; then
	as_consumer "$core_version"
fi
confirm

if [ -n "$core_new" ]; then
	tag "$core_version" "datetime $core_version"
	if ! published "$core" "$core_version" && [ -n "$gormkey_new" ]; then
		die "gormkey is not tagged. Run make release again once the core can be fetched; it will skip the core."
	fi
fi
if [ -n "$gormkey_new" ]; then
	if [ -n "$core_new" ]; then
		as_consumer "$core_version"
	fi
	tag "gormkey/$gormkey_version" "gormkey $gormkey_version, requiring datetime $core_version"
	published "$core/gormkey" "$gormkey_version" || true
fi
