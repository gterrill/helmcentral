#!/bin/sh
# Cases for install.sh: `sh scripts/install-test.sh` (also under dash). The
# installer runs the way users run it, `sh < install.sh`, with PATH holding only
# stubs (uname, id, sudo, curl, systemctl, useradd, chown, hostname, sleep) and
# symlinks to the real tools it needs. The curl stub serves fake release
# archives and checksums from a temp dir, and every stub appends its call to a
# log. Nothing here reaches the network or writes outside the temp dir.
#
# The work dir sits under backend/tmp (gitignored), not under the system temp
# dir: the installer refuses /tmp, /var/tmp, /home, /root and /run/user for a
# service, and on Linux the system temp dir is /tmp. A checkout under /home
# would be refused the same way, so this test is meant for a local checkout on
# a Mac.
set -u
root=$(cd "$(dirname "$0")/.." && pwd)
script=$root/install.sh
mkdir -p "$root/backend/tmp"
work=$(mktemp -d "$root/backend/tmp/install-test.XXXXXX")
trap 'rm -rf "$work"' EXIT
fail=0

bad() {
	echo "FAIL: $1"
	fail=1
}

# The shell running this test also runs the installer.
shell=$(ps -p $$ -o comm= 2>/dev/null | tr -d ' ')
case $shell in
-*) shell=${shell#-} ;;
esac
case $shell in
/*) ;;
*) shell=$(command -v "$shell" 2>/dev/null || echo /bin/sh) ;;
esac

sum() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | awk '{print $1}'
	else
		shasum -a 256 "$1" | awk '{print $1}'
	fi
}

# ── PATH stubs ───────────────────────────────────────────────────────────────
bin=$work/bin
ubin=$work/ubin
sbin=$work/sbin
mkdir "$bin" "$ubin" "$sbin" "$work/tmp"
for t in tar gzip sed awk grep mktemp install mkdir rm cp head tr cat dirname wc cut mv chmod ln basename ls tail sha256sum shasum; do
	p=$(command -v "$t" 2>/dev/null) || continue
	case $p in
	/*) ln -s "$p" "$bin/$t" ;;
	esac
done
stub() {
	# stub <dir> <name> <body>: logs its call, then runs the body.
	printf '#!/bin/sh\necho "%s $*" >>"$LOG"\n%s\n' "$2" "$3" >"$1/$2"
	chmod +x "$1/$2"
}
stub "$bin" uname 'case $1 in -s) echo "$STUB_UNAME_S" ;; -m) echo "$STUB_UNAME_M" ;; esac'
stub "$bin" id 'case $1 in -u) echo "$STUB_ID_U" ;; *) [ "$STUB_USER_EXISTS" = 1 ] ;; esac'
stub "$bin" sudo '[ -z "${STUB_SUDO_FAIL:-}" ] || exit 1
exec "$@"'
stub "$bin" curl 'url=$2
case $url in
https://api.github.com/*) echo "{\"tag_name\": \"$STUB_LATEST\"}"; exit 0 ;;
esac
f=$STUB_REL/${url#https://github.com/*/releases/download/}
[ -f "$f" ] || exit 22
if [ -n "${4:-}" ]; then cp "$f" "$4"; else cat "$f"; fi'
stub "$bin" chown ':'
stub "$bin" hostname 'echo testhost'
stub "$bin" sleep ':'
stub "$ubin" useradd ':'
stub "$sbin" systemctl 'if [ "$1" = is-active ]; then exit "$STUB_ACTIVE"; fi'

# ── fake releases ────────────────────────────────────────────────────────────
# mkrelease <tag> <bundle>: bundle is listed (in checksums.txt), unlisted,
# mismatch (listed with the wrong hash), missing (listed but not served),
# dotted (only a name that matches the real one as a regex) or badarchive.
mkrelease() {
	tag=$1
	mode=${2:-listed}
	bare=${tag#v}
	d=$work/rel/$tag
	st=$work/stage/$tag
	rm -rf "$d" "$st"
	mkdir -p "$d" "$st/packaging" "$work/plug/$tag"
	printf '#!/bin/sh\necho helmcentral\n' >"$st/helmcentral"
	chmod +x "$st/helmcentral"
	echo 'port: 8080' >"$st/settings.example.yaml"
	cp "$root/packaging/helmcentral.service" "$st/packaging/helmcentral.service"
	for t in linux_amd64 linux_arm64 linux_armv7 darwin_amd64 darwin_arm64; do
		f=helmcentral_${bare}_$t.tar.gz
		tar -czf "$d/$f" -C "$st" helmcentral settings.example.yaml packaging
		echo "$(sum "$d/$f")  $f" >>"$d/checksums.txt"
		[ "$mode" = badarchive ] && echo corrupt >>"$d/$f"
	done
	bundle=helmcentral-plugins-$bare.tar.gz
	echo wasm >"$work/plug/$tag/tide.wasm"
	tar -czf "$d/$bundle" -C "$work/plug/$tag" tide.wasm
	case $mode in
	listed | badarchive | missing) echo "$(sum "$d/$bundle")  $bundle" >>"$d/checksums.txt" ;;
	mismatch) echo "0000000000000000000000000000000000000000000000000000000000000000  $bundle" >>"$d/checksums.txt" ;;
	dotted) echo "$(sum "$d/$bundle")  $(printf %s "$bundle" | tr . x)" >>"$d/checksums.txt" ;;
	esac
	[ "$mode" = missing ] && rm -f "$d/$bundle"
	return 0
}

# ── running the installer ────────────────────────────────────────────────────
log=$work/log
out=$work/out
err=$work/err
rc=0
fresh() {
	rm -rf "$work/c"
	mkdir -p "$work/c/unit"
	unitdir=$work/c/unit
	P=$work/c/p
	S=$work/c/s
}
# inst [VAR=value...]: one run of $script on stdin in an empty environment.
# Later assignments win. Root on Linux, the helmcentral user present and active.
inst() {
	: >"$log"
	env -i PATH="$bin:$ubin:$sbin" HOME="$work" TMPDIR="$work/tmp" LOG="$log" \
		STUB_REL="$work/rel" STUB_LATEST=v0.71.0 STUB_UNAME_S=Linux STUB_UNAME_M=x86_64 \
		STUB_ID_U=0 STUB_USER_EXISTS=1 STUB_ACTIVE=0 \
		HELMCENTRAL_UNIT_DIR="$unitdir" HELMCENTRAL_VERSION=v0.71.0 \
		"$@" "$shell" <"$script" >"$out" 2>"$err"
	rc=$?
}
# A run that cannot change anything: not root, and sudo refuses.
inst_dry() {
	inst STUB_ID_U=1000 STUB_SUDO_FAIL=1 "$@"
}
logged() { grep -q "$1" "$log"; }
lineno() { grep -n "$1" "$log" | head -n1 | cut -d: -f1; }
expect_die() {
	# expect_die <label> <text in stderr>
	[ "$rc" -ne 0 ] || bad "$1: exited 0, want failure"
	grep -qF -- "$2" "$err" || bad "$1: stderr lacks '$2': $(cat "$err")"
}
nothing_changed() {
	for w in curl sudo systemctl useradd chown; do
		logged "^$w " && bad "$1: ran $w"
	done
	[ ! -e "$P/helmcentral" ] || bad "$1: installed the binary"
	return 0
}

mkrelease v0.71.0
shipped_before=$(sum "$root/packaging/helmcentral.service")

# 1. Upgrade: enable, then restart, so the new binary runs.
fresh
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "1 upgrade exited $rc: $(cat "$err")"
a=$(lineno '^systemctl daemon-reload')
b=$(lineno '^systemctl enable helmcentral$')
c=$(lineno '^systemctl restart helmcentral$')
[ -n "$a" ] && [ -n "$b" ] && [ -n "$c" ] && [ "$a" -lt "$b" ] && [ "$b" -lt "$c" ] || bad "1: want daemon-reload, enable, restart in order, log was: $(cat "$log")"
logged 'enable --now' && bad "1: used enable --now"
grep -q 'Helmcentral v0.71.0 installed' "$out" || bad "1: no installed line: $(cat "$out")"
[ -x "$P/helmcentral" ] || bad "1: binary not installed"
[ -f "$S/plugins/tide.wasm" ] || bad "1: plugin not installed"
[ -f "$S/settings.yaml" ] || bad "1: settings not seeded"

# 1b. Not active after the check: warn and exit 1, no plain "installed".
fresh
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S" STUB_ACTIVE=3
[ "$rc" -eq 1 ] || bad "1b: exited $rc, want 1"
grep -q 'not running' "$err" || bad "1b: no warning: $(cat "$err")"
grep -q 'installed\.' "$out" && bad "1b: printed installed as success: $(cat "$out")"

# 2. Custom locations reach the unit; the shipped unit file is untouched.
fresh
inst HELMCENTRAL_PREFIX="$P/" HELMCENTRAL_STATE_DIR="$S//"
[ "$rc" -eq 0 ] || bad "2 exited $rc: $(cat "$err")"
unit=$unitdir/helmcentral.service
for l in "WorkingDirectory=$S" "Environment=HELMCENTRAL_STATE_DIR=$S" "Environment=SETTINGS_FILE=$S/settings.yaml" "ReadWritePaths=$S" "ExecStart=$P/helmcentral" "User=helmcentral" "Group=helmcentral"; do
	grep -qxF -- "$l" "$unit" || bad "2: unit lacks '$l': $(cat "$unit" 2>&1)"
done
[ "$(sum "$root/packaging/helmcentral.service")" = "$shipped_before" ] || bad "2: shipped unit file changed"
[ -x "$P/helmcentral" ] || bad "2: binary not in the custom prefix"

# 2b. A plain re-run keeps the install's own locations.
rm -f "$P/helmcentral"
inst
[ "$rc" -eq 0 ] || bad "2b exited $rc: $(cat "$err")"
[ -x "$P/helmcentral" ] || bad "2b: re-run moved the binary"
grep -qxF "Environment=HELMCENTRAL_STATE_DIR=$S" "$unit" || bad "2b: state dir moved: $(cat "$unit")"
grep -qxF "ExecStart=$P/helmcentral" "$unit" || bad "2b: prefix moved: $(cat "$unit")"

# 2c. Explicit environment wins over the installed unit.
fresh
printf '[Service]\nEnvironment=HELMCENTRAL_STATE_DIR=/opt/old-state\nExecStart=/opt/old/helmcentral\n' >"$unitdir/helmcentral.service"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "2c exited $rc: $(cat "$err")"
grep -qxF "ExecStart=$P/helmcentral" "$unitdir/helmcentral.service" || bad "2c: env did not win: $(cat "$unitdir/helmcentral.service")"

# 2d. An unusable ExecStart dies before anything changes and names the setting.
fresh
printf '[Service]\nEnvironment=HELMCENTRAL_STATE_DIR=/opt/s\nExecStart=/opt/x/foo --flag\n' >"$unitdir/helmcentral.service"
inst_dry
expect_die "2d" "HELMCENTRAL_PREFIX"
nothing_changed "2d"

# 2e. A unit without the lines falls back to the defaults for the missing ones.
fresh
printf '[Service]\nExecStart=/opt/keep/helmcentral\n' >"$unitdir/helmcentral.service"
inst_dry
grep -qF "/opt/keep" "$out" || bad "2e: prefix not read from the unit: $(cat "$out")"
grep -qF "/var/lib/helmcentral" "$out" || bad "2e: default state dir not used: $(cat "$out")"
fresh
printf '[Service]\nEnvironment=HELMCENTRAL_STATE_DIR=/opt/keep-state\n' >"$unitdir/helmcentral.service"
inst_dry
grep -qF "/opt/keep-state" "$out" || bad "2e: state not read from the unit: $(cat "$out")"
grep -qF "/usr/local/bin" "$out" || bad "2e: default prefix not used: $(cat "$out")"

# 2f. Locations the service cannot use die before anything is changed or
# downloaded. Each is tried as the state dir and as the prefix.
for v in rel/dir / /a/../b /a/./b /a/.. '/a b' '/a;b' '/a$b' /a//b /home /home/x /root /root/y /run/user /run/user/1000/x /tmp /tmp/x /var/tmp /var/tmp/x; do
	fresh
	inst_dry HELMCENTRAL_STATE_DIR="$v" HELMCENTRAL_PREFIX=/opt/ok
	expect_die "2f state '$v'" "HELMCENTRAL_STATE_DIR"
	nothing_changed "2f state '$v'"
	inst_dry HELMCENTRAL_PREFIX="$v" HELMCENTRAL_STATE_DIR=/opt/ok
	expect_die "2f prefix '$v'" "HELMCENTRAL_PREFIX"
	nothing_changed "2f prefix '$v'"
done
fresh
inst_dry HELMCENTRAL_STATE_DIR=/tmp/x HELMCENTRAL_PREFIX=/opt/ok
grep -q 'PrivateTmp\|ProtectHome' "$err" || bad "2f: reason not given: $(cat "$err")"

# 2g. No service, no limits: macOS, and Linux without systemctl, accept paths
# the unit would hide, including spaces.
fresh
P="$work/c/with space/p"
S="$work/c/with space/s"
inst STUB_UNAME_S=Darwin STUB_UNAME_M=arm64 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "2g mac exited $rc: $(cat "$err")"
[ -x "$P/helmcentral" ] || bad "2g mac: binary missing"
logged '^systemctl' && bad "2g mac: ran systemctl"
[ -z "$(ls "$unitdir")" ] || bad "2g mac: wrote a unit"
grep -q 'Run it' "$out" || bad "2g mac: no run line"
inst PATH="$bin:$ubin" HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "2g linux without systemctl exited $rc: $(cat "$err")"
logged '^systemctl' && bad "2g linux: ran systemctl"

# 3. Root fallback: no useradd or adduser.
fresh
inst PATH="$bin:$sbin" STUB_USER_EXISTS=0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "3 exited $rc: $(cat "$err")"
grep -qxF 'User=root' "$unitdir/helmcentral.service" || bad "3: User=root missing"
grep -qxF 'Group=root' "$unitdir/helmcentral.service" || bad "3: Group=root missing"
logged '^chown' && bad "3: chowned to root"
# With useradd, the user is made and owns the state dir.
fresh
inst STUB_USER_EXISTS=0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
logged "^useradd --system --home-dir $S --shell /usr/sbin/nologin helmcentral" || bad "3: useradd not called: $(cat "$log")"
logged "^chown -R helmcentral:helmcentral $S" || bad "3: chown not called"

# 4. Only armv7l is a supported 32-bit ARM.
for m in armv6l arm; do
	fresh
	inst_dry STUB_UNAME_M=$m HELMCENTRAL_PREFIX=/opt/ok HELMCENTRAL_STATE_DIR=/opt/ok
	expect_die "4 $m" "Pi Zero"
	grep -q 'Compute Module 1' "$err" || bad "4 $m: boards not named"
	nothing_changed "4 $m"
done
fresh
inst STUB_UNAME_M=armv7l HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "4 armv7l exited $rc: $(cat "$err")"
logged 'helmcentral_0.71.0_linux_armv7.tar.gz' || bad "4: armv7 archive not fetched"

# 5. The plugin bundle is verified like the binary, and nothing installs first.
for mode in mismatch missing unlisted dotted badarchive; do
	mkrelease v0.71.0 $mode
	fresh
	inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
	[ "$rc" -ne 0 ] || bad "5 $mode: exited 0"
	[ ! -e "$P/helmcentral" ] || bad "5 $mode: installed the binary"
	[ ! -e "$S" ] || bad "5 $mode: touched the state dir"
	[ ! -e "$unitdir/helmcentral.service" ] || bad "5 $mode: wrote the unit"
done
# The older releases that never listed the bundle: v0.70.0 and below install
# with a warning, anything newer or unreadable dies. Numeric, not alphabetical.
for v in v0.70.0 v0.9.1 v0.8.0; do
	mkrelease $v unlisted
	fresh
	inst HELMCENTRAL_VERSION=$v HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
	[ "$rc" -eq 0 ] || bad "5 $v unlisted exited $rc: $(cat "$err")"
	grep -qi 'unverified' "$err" || bad "5 $v: no unverified warning: $(cat "$err")"
	[ -f "$S/plugins/tide.wasm" ] || bad "5 $v: plugin not installed"
done
for v in v0.70.1 v0.71.0 v0.100.0 v1.0.0 v0.70 vfoo; do
	mkrelease $v unlisted
	fresh
	inst HELMCENTRAL_VERSION=$v HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
	[ "$rc" -ne 0 ] || bad "5 $v unlisted: exited 0"
	[ ! -e "$P/helmcentral" ] || bad "5 $v unlisted: installed"
done
# A listed bundle is always verified, even for an old release.
mkrelease v0.70.0 mismatch
fresh
inst HELMCENTRAL_VERSION=v0.70.0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -ne 0 ] || bad "5: v0.70.0 with a bad listed hash exited 0"
mkrelease v0.71.0

# 6. A script cut off at any point runs no command: curl | sh can be
# interrupted, and the shell runs what it has read. The last line is
# `main "$@"`, so nothing runs before the whole file has arrived.
[ "$(tail -n 1 "$script")" = 'main "$@"' ] || bad '6: last line of install.sh is not main "$@"'
size=$(wc -c <"$script" | tr -d ' ')
lastlen=$(tail -n 1 "$script" | wc -c | tr -d ' ')
real=$script
n=0
for off in $(awk -v s="$size" -v l="$lastlen" 'BEGIN { for (i = 0; i < s - l; i += 200) print i; print s - l - 1 }'); do
	if [ "$off" -eq 0 ]; then : >"$work/cut.sh"; else head -c "$off" "$real" >"$work/cut.sh"; fi
	script=$work/cut.sh
	fresh
	inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
	if [ -s "$log" ]; then
		bad "6: cut at byte $off ran commands: $(head -n 3 "$log")"
		break
	fi
	n=$((n + 1))
done
script=$real
[ "$n" -gt 20 ] || bad "6: only $n cut points tried"

# 7. The closing notice says login exists, is off by default, and how to treat the network.
fresh
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
grep -q 'auth.mode: none' "$out" || bad "7: notice lacks auth.mode: none"
grep -q 'Settings' "$out" || bad "7: notice does not point to Settings"
grep -q 'port-forward' "$out" || bad "7: notice lacks the port-forward advice"
grep -q 'no authentication' "$out" && bad "7: old notice still printed"

[ "$fail" -eq 0 ] && echo "install: all cases passed"
exit "$fail"
