#!/bin/sh
# The gofmt of the Go toolchain backend/go.mod names, as CI uses. A newer Go on
# the Mac wins over go.mod's `toolchain` line, and its gofmt formats some code
# differently (a multi-value return of composite literals), so the gofmt on PATH
# can pass what CI rejects. Sourced by scripts/gofmt-check.sh and
# scripts/hooks/gofmt-edited.sh.
#
#   . scripts/lib/pinned-gofmt.sh; pinned_gofmt <backend dir> || exit 1
#
# Sets gofmt_bin to the binary's path. On failure it prints why to stderr and
# returns 1; it never falls back to the gofmt on PATH. A GOTOOLCHAIN set in the
# environment or with `go env -w` is kept. `go mod tidy` drops the toolchain line
# when it matches the go line, and Go then uses the go line, so this does too
# (scripts/govulncheck.sh does the same).

pinned_gofmt() {
	_pg_dir=$1
	gofmt_bin=
	if [ "$(cd "$_pg_dir" && go env GOTOOLCHAIN)" = auto ]; then
		_pg_tc=$(awk '$1 == "toolchain" { print $2 }' "$_pg_dir/go.mod")
		[ -n "$_pg_tc" ] || _pg_tc=go$(awk '$1 == "go" { print $2 }' "$_pg_dir/go.mod")
		if [ "$_pg_tc" = go ]; then
			echo "gofmt: no go line in $_pg_dir/go.mod" >&2
			return 1
		fi
		GOTOOLCHAIN=$_pg_tc
		export GOTOOLCHAIN
	fi
	_pg_root=$(cd "$_pg_dir" && go env GOROOT) || {
		echo "gofmt: cannot select Go toolchain ${GOTOOLCHAIN:-from go.mod}. It needs a one-time download while online." >&2
		return 1
	}
	gofmt_bin="$_pg_root/bin/gofmt"
	[ -x "$gofmt_bin" ] || {
		echo "gofmt: $gofmt_bin not found for toolchain ${GOTOOLCHAIN:-from go.mod}. It may need a one-time download while online." >&2
		return 1
	}
}
