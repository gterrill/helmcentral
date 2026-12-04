#!/bin/sh
# Cases for install.sh: `sh scripts/install-test.sh` (also under dash). The
# installer runs the way users run it, `sh < install.sh`, with PATH holding only
# stubs (uname, id, sudo, curl, systemctl, getent, groupadd, useradd, chown,
# hostname, sleep) and symlinks to the real tools it needs. The curl stub serves fake release
# archives and checksums from a temp dir, and every stub appends its call to a
# log. Nothing here reaches the network or writes outside the temp dir.
#
# The work dir sits under backend/tmp (gitignored), not under the system temp
# dir: the installer refuses /tmp, /var/tmp, /home, /root, /run/user and
# /var/run/user for a service, and on Linux the system temp dir is /tmp. A
# checkout under /home would be refused the same way. Set INSTALL_TEST_DIR to
# a folder elsewhere (such as /opt/install-test) to put the work dir there.
set -u
root=$(cd "$(dirname "$0")/.." && pwd)
script=$root/install.sh
base=${INSTALL_TEST_DIR:-$root/backend/tmp}
mkdir -p "$base" || {
	echo "install-test: failed because it cannot create the work directory $base. Set INSTALL_TEST_DIR to a folder you can write."
	exit 1
}
# The cleanup trap deletes this folder, so it is set only once mktemp has
# really made a new, non-empty, absolute path under $base.
work=$(mktemp -d "$base/install-test.XXXXXX") || {
	echo "install-test: failed because mktemp could not make a work directory under $base."
	exit 1
}
case $work in
"$base"/install-test.?*) ;;
*)
	echo "install-test: failed because mktemp gave '$work', not a new folder named $base/install-test.*."
	exit 1
	;;
esac
[ -d "$work" ] && [ ! -L "$work" ] && [ -z "$(ls -A "$work")" ] || {
	echo "install-test: failed because $work is not a new, empty directory."
	exit 1
}
# The installer refuses a state dir that goes through a link, so use the real path.
realwork=$(cd -P "$work" && pwd -P) || {
	echo "install-test: failed because it cannot enter $work."
	rmdir "$work"
	exit 1
}
case $realwork in
/?*) ;;
*)
	echo "install-test: failed because the real path of $work came back empty."
	rmdir "$work"
	exit 1
	;;
esac
work=$realwork
trap 'rm -rf "$work"' EXIT
for w in "$work" "$realwork"; do
	case $w in
	/home | /home/* | /root | /root/* | /run/user | /run/user/* | /var/run/user | /var/run/user/* | /tmp | /tmp/* | /var/tmp | /var/tmp/* | *[!A-Za-z0-9/._-]* | *//*)
		echo "install-test: failed because its work directory $w is somewhere install.sh refuses for a service (under /home, /root, /run/user, /var/run/user, /tmp or /var/tmp, or with a name that uses anything but letters, digits and / . _ -). Set INSTALL_TEST_DIR to a folder elsewhere, such as /opt/install-test."
		exit 1
		;;
	esac
done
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
for t in tar gzip sed awk grep mktemp install mkdir rm cp head tr cat dirname wc cut mv chmod ln basename ls tail true readlink sha256sum shasum test; do
	p=$(command -v "$t" 2>/dev/null) || continue
	case $p in
	/*) ln -s "$p" "$bin/$t" ;;
	esac
done
# `command -v` names the builtins, but sudo needs programs to exec.
for p in /usr/bin/test /bin/test /usr/bin/true /bin/true; do
	t=${p##*/}
	[ -x "$p" ] && [ ! -e "$bin/$t" ] && ln -s "$p" "$bin/$t"
done
stub() {
	# stub <dir> <name> <body>: logs its call, then runs the body.
	printf '#!/bin/sh\necho "%s $*" >>"$LOG"\n%s\n' "$2" "$3" >"$1/$2"
	chmod +x "$1/$2"
}
stub "$bin" uname 'case $1 in -s) echo "$STUB_UNAME_S" ;; -m) echo "$STUB_UNAME_M" ;; esac'
stub "$bin" id 'case $1 in -u) echo "$STUB_ID_U" ;; *) [ "$STUB_USER_EXISTS" = 1 ] ;; esac'
stub "$bin" sw_vers 'echo "${STUB_MACOS:-15.1}"'
stub "$bin" sudo '[ -z "${STUB_SUDO_LS_FAIL:-}" ] || [ "$1" != ls ] || exit 1
[ -z "${STUB_SUDO_CAT_FAIL:-}" ] || [ "$1" != cat ] || exit 1
[ -z "${STUB_SUDO_FAIL:-}" ] || exit 1
# STUB_SUDO_FIRST_FAIL=<file>: the first sudo call fails, the rest work.
if [ -n "${STUB_SUDO_FIRST_FAIL:-}" ] && [ ! -e "$STUB_SUDO_FIRST_FAIL" ]; then : >"$STUB_SUDO_FIRST_FAIL"; exit 1; fi
# STUB_SUDO_READONLY=1: only the commands that look.
[ -z "${STUB_SUDO_READONLY:-}" ] || case $1 in true | test | ls | cat | readlink) ;; *) exit 1 ;; esac
# STUB_SUDO_EAT_STDIN=1: sudo reads its standard input, as a real one may.
[ -z "${STUB_SUDO_EAT_STDIN:-}" ] || cat >/dev/null
exec "$@"'
stub "$bin" curl 'url=$2
[ -z "${STUB_CURL_SIG:-}" ] || kill -s "$STUB_CURL_SIG" "$PPID"
case $url in
https://api.github.com/*) echo "{\"tag_name\": \"$STUB_LATEST\"}"; exit 0 ;;
esac
f=$STUB_REL/${url#https://github.com/*/releases/download/}
[ -f "$f" ] || exit 22
if [ -n "${4:-}" ]; then cp "$f" "$4"; else cat "$f"; fi'
stub "$bin" chown ':'
stub "$bin" hostname 'echo testhost'
stub "$bin" sleep ':'
stub "$bin" getent '[ "$STUB_GROUP_EXISTS" = 1 ]'
stub "$ubin" useradd ':'
stub "$ubin" groupadd ':'
abin=$work/abin
mkdir "$abin"
stub "$abin" addgroup ':'
stub "$abin" adduser ':'
stub "$sbin" systemctl '[ "$1" != show ] || { echo "PORT=8080 ${STUB_SHOW_ENV:-}"; exit 0; }
if [ "$1" = is-active ]; then exit "$STUB_ACTIVE"; fi
[ "$1" != reset-failed ] || [ -z "${STUB_RESET_FAIL:-}" ] || { echo "Failed to reset: unit helmcentral is not loaded" >&2; exit 5; }
[ "$1" != restart ] || [ -z "${STUB_RESTART_FAIL:-}" ] || exit 1'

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
	[ "$mode" != badunit ] || printf '[Service]\nExecStart=/x\n' >"$st/packaging/helmcentral.service"
	[ "$mode" != nounit ] || rm -f "$st/packaging/helmcentral.service"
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
	listed | badarchive | missing | badunit | nounit) echo "$(sum "$d/$bundle")  $bundle" >>"$d/checksums.txt" ;;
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
		STUB_ID_U=0 STUB_USER_EXISTS=1 STUB_GROUP_EXISTS=1 STUB_ACTIVE=0 \
		HELMCENTRAL_UNIT_DIR="$unitdir" HELMCENTRAL_VERSION=v0.71.0 HELMCENTRAL_EXTRA_PATH= \
		"$@" "$shell" <"$script" >"$out" 2>"$err"
	rc=$?
}
# A run that is meant to die before it changes anything: not root, and sudo
# allows only the commands that look, so a check that regresses cannot write.
inst_bad() {
	inst STUB_ID_U=1000 STUB_SUDO_READONLY=1 "$@"
}
logged() { grep -q "$1" "$log"; }
lineno() { grep -n "$1" "$log" | head -n1 | cut -d: -f1; }
expect_die() {
	# expect_die <label> <text in stderr>
	[ "$rc" -ne 0 ] || bad "$1: exited 0, want failure"
	grep -qF -- "$2" "$err" || bad "$1: stderr lacks '$2': $(cat "$err")"
}
nothing_changed() {
	for w in curl systemctl useradd groupadd addgroup adduser chown; do
		logged "^$w " && bad "$1: ran $w"
	done
	# sudo may look (test, ls) but not change anything.
	grep -v '^sudo \(test\|ls\|cat\|readlink\|true\)' "$log" | grep -q '^sudo ' && bad "$1: ran sudo to change something"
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
inst_bad
expect_die "2d" "HELMCENTRAL_PREFIX"
nothing_changed "2d"

# 2e. An installed unit that does not hold the setting exactly once, in the
# plain form, dies and says which variable to set. No default is guessed.
fresh
printf '[Service]\nExecStart=/opt/keep/helmcentral\n' >"$unitdir/helmcentral.service"
inst_bad
expect_die "2e no state line" "HELMCENTRAL_STATE_DIR"
nothing_changed "2e no state line"
fresh
printf '[Service]\nEnvironment=HELMCENTRAL_STATE_DIR=/opt/keep-state\n' >"$unitdir/helmcentral.service"
inst_bad
expect_die "2e no ExecStart" "HELMCENTRAL_PREFIX"
nothing_changed "2e no ExecStart"
# State line: twice, quoted, with a space, in a longer Environment=, indented.
for sl in 'Environment=HELMCENTRAL_STATE_DIR=/opt/a\nEnvironment=HELMCENTRAL_STATE_DIR=/opt/b' \
	'Environment="HELMCENTRAL_STATE_DIR=/opt/a"' 'Environment=HELMCENTRAL_STATE_DIR="/opt/a"' \
	'Environment=HELMCENTRAL_STATE_DIR=/opt/a b' 'Environment=PORT=1 HELMCENTRAL_STATE_DIR=/opt/a' \
	' Environment=HELMCENTRAL_STATE_DIR=/opt/a' 'Environment=HELMCENTRAL_STATE_DIR='; do
	fresh
	printf "[Service]\\n$sl\\nExecStart=/opt/keep/helmcentral\\n" >"$unitdir/helmcentral.service"
	inst_bad
	expect_die "2e state line '$sl'" "HELMCENTRAL_STATE_DIR"
	nothing_changed "2e state line '$sl'"
done
for el in 'ExecStart=/opt/a/helmcentral\nExecStart=/opt/b/helmcentral' 'ExecStart =/opt/a/helmcentral' ' ExecStart=/opt/a/helmcentral'; do
	fresh
	printf "[Service]\\nEnvironment=HELMCENTRAL_STATE_DIR=/opt/s\\n$el\\n" >"$unitdir/helmcentral.service"
	inst_bad
	expect_die "2e exec line '$el'" "HELMCENTRAL_PREFIX"
	nothing_changed "2e exec line '$el'"
done
# Commented lines do not count, and the live line is read.
fresh
printf '[Service]\n# Environment=HELMCENTRAL_STATE_DIR=/opt/old\n;ExecStart=/opt/old/helmcentral\nEnvironment=HELMCENTRAL_STATE_DIR=%s\nExecStart=%s/helmcentral\n' "$S-keep" "$P-keep" >"$unitdir/helmcentral.service"
inst
grep -qF "$S-keep" "$out" || bad "2e: state not read from the unit: $(cat "$out")"
grep -qF "$P-keep" "$out" || bad "2e: prefix not read from the unit: $(cat "$out")"
[ -x "$P-keep/helmcentral" ] || bad "2e: installed to the wrong place"
# A drop-in that sets the state dir, the settings file, ExecStart, the user,
# the group or the working directory would override the rendered unit, so it
# dies naming the file, even when the environment is set.
for dl in 'Environment=HELMCENTRAL_STATE_DIR=/opt/x' 'ExecStart=' '[Service]\nExecStart=/opt/x/helmcentral' ' Environment="HELMCENTRAL_STATE_DIR=/opt/x"' \
	'Environment=SETTINGS_FILE=/opt/x/s.yaml' 'User=bob' 'Group=bob' 'WorkingDirectory=/opt/x'; do
	fresh
	mkdir "$unitdir/helmcentral.service.d"
	printf "$dl\\n" >"$unitdir/helmcentral.service.d/override.conf"
	inst_bad HELMCENTRAL_PREFIX="$work/c/ok" HELMCENTRAL_STATE_DIR="$work/c/ok"
	expect_die "2e drop-in '$dl'" "helmcentral.service.d/override.conf"
	grep -qF 'drop-in' "$err" || bad "2e drop-in: no explanation: $(cat "$err")"
	nothing_changed "2e drop-in '$dl'"
done
# Everything else in a drop-in may stay: the port, other settings, commented ones.
fresh
mkdir "$unitdir/helmcentral.service.d"
printf '[Service]\nEnvironment=PORT=9090\nEnvironment=TZ=UTC\n# ExecStart=/x\n; Environment=HELMCENTRAL_STATE_DIR=/x\n# User=bob\nExecStartPre=/bin/true\n' >"$unitdir/helmcentral.service.d/other.conf"
inst STUB_SHOW_ENV=PORT=9090 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "2e harmless drop-in exited $rc: $(cat "$err")"
# The report shows the drop-in's port. A PORT in the installer's own
# environment is not the service's, so it is ignored for a service.
grep -qF ':9090/' "$out" || bad "2e drop-in port: report lacks 9090: $(cat "$out")"
fresh
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S" PORT=1234
grep -qF ':8080/' "$out" || bad "2e service: report lacks 8080: $(cat "$out")"
grep -qF ':1234/' "$out" && bad "2e service: report used the installer's PORT: $(cat "$out")"
fresh
inst PATH="$bin:$ubin" HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S" PORT=1234
grep -qF ':1234/' "$out" || bad "2e no service: report lacks 1234: $(cat "$out")"

# 2f. Locations the service cannot use die before anything is changed or
# downloaded. Each is tried as the state dir and as the prefix.
for v in rel/dir / /a/../b /a/./b /a/.. '/a b' '/a;b' '/a$b' /a//b /home /home/x /root /root/y /run/user /run/user/1000/x /var/run/user /var/run/user/1000 /tmp /tmp/x /var/tmp /var/tmp/x; do
	fresh
	inst_bad HELMCENTRAL_STATE_DIR="$v" HELMCENTRAL_PREFIX="$work/c/ok"
	expect_die "2f state '$v'" "HELMCENTRAL_STATE_DIR"
	nothing_changed "2f state '$v'"
	inst_bad HELMCENTRAL_PREFIX="$v" HELMCENTRAL_STATE_DIR="$work/c/ok"
	expect_die "2f prefix '$v'" "HELMCENTRAL_PREFIX"
	nothing_changed "2f prefix '$v'"
done
fresh
inst_bad HELMCENTRAL_STATE_DIR=/tmp/x HELMCENTRAL_PREFIX="$work/c/ok"
grep -q 'PrivateTmp\|ProtectHome' "$err" || bad "2f: reason not given: $(cat "$err")"

# 2g. No service: macOS has no limits at all. Linux without systemctl still
# checks the shape of the state dir (it is chowned all the same), but accepts a
# prefix, and a state dir under a folder the unit would hide.
fresh
P="$work/c/with space/p"
S="$work/c/with space/s"
inst STUB_UNAME_S=Darwin STUB_UNAME_M=arm64 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "2g mac exited $rc: $(cat "$err")"
[ -x "$P/helmcentral" ] || bad "2g mac: binary missing"
logged '^systemctl' && bad "2g mac: ran systemctl"
[ -z "$(ls "$unitdir")" ] || bad "2g mac: wrote a unit"
grep -q 'Run it' "$out" || bad "2g mac: no run line"
fresh
P="$work/c/with space/p"
S=$work/c/s
inst PATH="$bin:$ubin" HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "2g linux without systemctl exited $rc: $(cat "$err")"
logged '^systemctl' && bad "2g linux: ran systemctl"
for v in rel/dir / /a/../b /a/./b '/a b' /a//b; do
	fresh
	inst_bad PATH="$bin:$ubin" HELMCENTRAL_STATE_DIR="$v" HELMCENTRAL_PREFIX="$work/c/ok"
	expect_die "2g linux state '$v'" "HELMCENTRAL_STATE_DIR"
	nothing_changed "2g linux state '$v'"
done

# 3. Root fallback: no useradd or adduser.
fresh
inst PATH="$bin:$sbin" STUB_USER_EXISTS=0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "3 exited $rc: $(cat "$err")"
grep -qxF 'User=root' "$unitdir/helmcentral.service" || bad "3: User=root missing"
grep -qxF 'Group=root' "$unitdir/helmcentral.service" || bad "3: Group=root missing"
logged '^chown' && bad "3: chowned to root"
# With useradd, the user is made and owns the state dir.
fresh
inst STUB_USER_EXISTS=0 STUB_GROUP_EXISTS=0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
logged "^groupadd --system helmcentral\$" || bad "3: no groupadd: $(cat "$log")"
logged "^useradd --system --gid helmcentral --home-dir $S --shell /usr/sbin/nologin helmcentral" || bad "3: useradd not called: $(cat "$log")"
logged 'user-group' && bad "3: useradd made its own group"
a=$(lineno '^groupadd')
b=$(lineno '^useradd')
[ -n "$a" ] && [ -n "$b" ] && [ "$a" -lt "$b" ] || bad "3: group not made before the user"
logged "^chown -R helmcentral:helmcentral $S" || bad "3: chown not called"
# A group that is already there is left alone and the user joins it.
fresh
inst STUB_USER_EXISTS=0 STUB_GROUP_EXISTS=1 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "3 group present exited $rc: $(cat "$err")"
logged '^groupadd' && bad "3 group present: made the group again"
logged "^useradd --system --gid helmcentral " || bad "3 group present: useradd lacks --gid: $(cat "$log")"
# The user is there but its group is not (an earlier half install): make the
# group, because the chown names one. No user is made.
fresh
inst STUB_USER_EXISTS=1 STUB_GROUP_EXISTS=0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "3 user without group exited $rc: $(cat "$err")"
logged '^groupadd --system helmcentral$' || bad "3 user without group: no groupadd: $(cat "$log")"
logged '^useradd' && bad "3 user without group: made the user again"
logged "^chown -R helmcentral:helmcentral $S" || bad "3 user without group: chown not called"
# Busybox (Alpine): no useradd or groupadd, so addgroup makes the group, and
# only when it is missing, even if the user is there already.
fresh
inst PATH="$bin:$abin:$sbin" STUB_USER_EXISTS=0 STUB_GROUP_EXISTS=0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "3 adduser exited $rc: $(cat "$err")"
logged '^addgroup -S helmcentral$' || bad "3 adduser: no addgroup: $(cat "$log")"
logged "^adduser -S -D -H -G helmcentral -h $S -s /sbin/nologin helmcentral\$" || bad "3 adduser: adduser call wrong: $(cat "$log")"
a=$(lineno '^addgroup')
b=$(lineno '^adduser')
[ -n "$a" ] && [ -n "$b" ] && [ "$a" -lt "$b" ] || bad "3 adduser: group not made first"
logged "^chown -R helmcentral:helmcentral $S" || bad "3 adduser: chown not called"
fresh
inst PATH="$bin:$abin:$sbin" STUB_USER_EXISTS=0 STUB_GROUP_EXISTS=1 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "3 adduser, group present exited $rc: $(cat "$err")"
logged '^addgroup' && bad "3 adduser, group present: ran addgroup"
logged "^adduser -S -D -H -G helmcentral " || bad "3 adduser, group present: adduser call wrong: $(cat "$log")"
fresh
inst PATH="$bin:$abin:$sbin" STUB_USER_EXISTS=1 STUB_GROUP_EXISTS=0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "3 alpine user without group exited $rc: $(cat "$err")"
logged '^addgroup -S helmcentral$' || bad "3 alpine user without group: no addgroup: $(cat "$log")"
logged '^adduser' && bad "3 alpine user without group: made the user again"

# 4. Only armv7l is a supported 32-bit ARM.
for m in armv6l arm; do
	fresh
	inst_bad STUB_UNAME_M=$m HELMCENTRAL_PREFIX="$work/c/ok" HELMCENTRAL_STATE_DIR="$work/c/ok"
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

# 8. The service user owns the whole state dir (chown -R), so on Linux the state
# dir must be new, empty, the one the installed unit names, or already a
# Helmcentral state dir (data, cache and plugins together). Anything else dies
# before a download. The prefix is not chowned and is left alone.
refused_state() {
	# refused_state <label> [inst args]: the run died on the state dir, said
	# what to use instead, and changed nothing.
	expect_die "$1" "HELMCENTRAL_STATE_DIR"
	grep -qF '/var/lib/helmcentral' "$err" || bad "$1: no /var/lib/helmcentral suggestion: $(cat "$err")"
	nothing_changed "$1"
}
# A folder with something else in it, such as /srv or /opt on a real machine.
fresh
mkdir -p "$S/other"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
refused_state "8 shared folder"
[ -d "$S/other" ] || bad "8 shared folder: touched it"
# A file where the folder should be.
fresh
mkdir -p "$work/c"
echo x >"$S"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
refused_state "8 file"
# Only some of data, cache and plugins is not Helmcentral's.
for some in data cache plugins "data cache" "cache plugins" "data plugins"; do
	fresh
	mkdir -p "$S"
	for d in $some; do mkdir "$S/$d"; done
	inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
	refused_state "8 only '$some'"
done
# data, cache and plugins as files, not folders.
fresh
mkdir -p "$S"
touch "$S/data" "$S/cache" "$S/plugins"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
refused_state "8 files named data, cache, plugins"
# Accepted: absent (every other case), empty, and a Helmcentral state dir with
# its contents kept.
fresh
mkdir -p "$S"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "8 empty dir exited $rc: $(cat "$err")"
fresh
mkdir -p "$S/data" "$S/cache" "$S/plugins"
echo keep >"$S/data/secrets.key"
echo keep >"$S/extra"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "8 state dir exited $rc: $(cat "$err")"
[ -f "$S/data/secrets.key" ] && [ -f "$S/extra" ] || bad "8 state dir: lost its files"
# The installed unit names it, so a plain re-run works whatever it holds.
fresh
mkdir -p "$S/other"
printf '[Service]\nEnvironment=HELMCENTRAL_STATE_DIR=%s\nEnvironment=SETTINGS_FILE=%s/settings.yaml\nEnvironment=PORT=8080\nExecStart=%s/helmcentral\n' "$S" "$S" "$P" >"$unitdir/helmcentral.service"
inst
[ "$rc" -eq 0 ] || bad "8 named by the unit exited $rc: $(cat "$err")"
# The same folder given in the environment while the unit names a different one is still refused.
fresh
mkdir -p "$S/other"
printf '[Service]\nEnvironment=HELMCENTRAL_STATE_DIR=%s/elsewhere\nExecStart=%s/helmcentral\n' "$work/c" "$P" >"$unitdir/helmcentral.service"
inst HELMCENTRAL_STATE_DIR="$S"
refused_state "8 unit names another folder"
# A private folder is inspected with sudo, so a user who cannot read it still
# gets the answer. A refused one is refused, a Helmcentral one is accepted.
fresh
mkdir -p "$S/other"
inst STUB_ID_U=1000 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
refused_state "8 sudo look"
logged "^sudo ls -A $S" || bad "8 sudo look: did not list the folder with sudo: $(cat "$log")"
# A sudo that fails, or a look that fails, is never read as "nothing there".
fresh
mkdir -p "$S/other"
inst STUB_ID_U=1000 STUB_SUDO_FAIL=1 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
expect_die "8 sudo fails" "sudo"
logged '^curl ' && bad "8 sudo fails: downloaded anyway"
inst STUB_ID_U=1000 STUB_SUDO_LS_FAIL=1 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
expect_die "8 ls fails" "cannot look inside"
nothing_changed "8 ls fails"
# A re-run as a user who cannot read the state dir must not reseed settings.
fresh
mkdir -p "$S/data" "$S/cache" "$S/plugins"
echo mine >"$S/settings.yaml"
inst STUB_ID_U=1000 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
logged "^sudo test -f $S/settings.yaml" || bad "8 settings: not looked for with sudo"
[ "$(cat "$S/settings.yaml")" = mine ] || bad "8 settings: overwritten"
# The same rules hold on Linux without systemd and when the service would run
# as root. macOS has no limits.
fresh
mkdir -p "$S/other"
inst PATH="$bin:$ubin" HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
refused_state "8 no service"
inst PATH="$bin:$sbin" STUB_USER_EXISTS=0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
refused_state "8 root fallback"
inst STUB_UNAME_S=Darwin STUB_UNAME_M=arm64 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "8 mac exited $rc: $(cat "$err")"
# A folder already in the prefix is nobody's business.
fresh
mkdir -p "$P"
echo x >"$P/other"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "8 busy prefix exited $rc: $(cat "$err")"

# 9. Restart: a unit left failed is reset first, and that failing (a unit never
# loaded) is ignored. A restart that fails takes the not-running path.
fresh
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
a=$(lineno '^systemctl enable helmcentral$')
b=$(lineno '^systemctl reset-failed helmcentral$')
c=$(lineno '^systemctl restart helmcentral$')
[ -n "$a" ] && [ -n "$b" ] && [ -n "$c" ] && [ "$a" -lt "$b" ] && [ "$b" -lt "$c" ] || bad "9: want enable, reset-failed, restart in order, log was: $(cat "$log")"
inst STUB_RESET_FAIL=1 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "9: a failing reset-failed stopped the install ($rc): $(cat "$err")"
grep -q 'not loaded' "$err" && bad "9: reset-failed's complaint reached the operator: $(cat "$err")"
logged '^systemctl restart helmcentral$' || bad "9: no restart after a failed reset-failed"
inst STUB_RESTART_FAIL=1 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 1 ] || bad "9 restart failure: exited $rc, want 1"
grep -q 'not running' "$err" || bad "9 restart failure: no warning: $(cat "$err")"
grep -q 'journalctl -u helmcentral' "$err" || bad "9 restart failure: no journalctl hint: $(cat "$err")"
grep -q 'installed\.' "$out" && bad "9 restart failure: printed installed as success"

# 10. Signals: the temp dir is removed on every exit, and INT, TERM and HUP
# exit with 130, 143 and 129.
fresh
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ -z "$(ls -A "$work/tmp")" ] || bad "10: temp dir left after a good run: $(ls -A "$work/tmp")"
mkrelease v0.71.0 mismatch
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ -z "$(ls -A "$work/tmp")" ] || bad "10: temp dir left after a die: $(ls -A "$work/tmp")"
mkrelease v0.71.0
for s in INT:130 TERM:143 HUP:129; do
	fresh
	inst STUB_CURL_SIG="${s%%:*}" HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
	[ "$rc" -eq "${s##*:}" ] || bad "10 ${s%%:*}: exited $rc, want ${s##*:}"
	[ -z "$(ls -A "$work/tmp")" ] || bad "10 ${s%%:*}: temp dir left: $(ls -A "$work/tmp")"
	[ ! -e "$P/helmcentral" ] || bad "10 ${s%%:*}: carried on and installed"
done

# 11. The unit is rendered and checked before anything is installed or created,
# so an archive with a bad or missing unit changes nothing.
for mode in badunit nounit; do
	mkrelease v0.71.0 $mode
	fresh
	inst STUB_USER_EXISTS=0 STUB_GROUP_EXISTS=0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
	[ "$rc" -ne 0 ] || bad "11 $mode: exited 0"
	for w in useradd groupadd chown systemctl; do
		logged "^$w " && bad "11 $mode: ran $w"
	done
	[ ! -e "$P/helmcentral" ] || bad "11 $mode: installed the binary"
	[ ! -e "$S" ] || bad "11 $mode: touched the state dir"
	[ ! -e "$unitdir/helmcentral.service" ] || bad "11 $mode: wrote the unit"
done
mkrelease v0.71.0

# 12. Links: a state dir whose existing path has a link in it is refused, and so
# is a prefix when a service is installed. These run as root on real folders,
# because the check looks with `test -L`.
refused_link() {
	# refused_link <label> <variable name>
	expect_die "$1" "$2"
	grep -qF 'link' "$err" || bad "$1: not refused as a link: $(cat "$err")"
	nothing_changed "$1"
}
fresh
mkdir "$work/c/real"
ln -s "$work/c/real" "$work/c/lnk"
# The state dir is a link, a link is above it, or a link leads nowhere.
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$work/c/lnk"
refused_link "12 state is a link" HELMCENTRAL_STATE_DIR
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$work/c/lnk/hc"
refused_link "12 link above state" HELMCENTRAL_STATE_DIR
ln -s "$work/c/nowhere" "$work/c/dangling"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$work/c/dangling"
refused_link "12 dangling link" HELMCENTRAL_STATE_DIR
[ ! -e "$work/c/real/hc" ] || bad "12: made the state dir through a link"
# Without a service and as the root fallback, the state dir is still checked.
inst PATH="$bin:$ubin" HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$work/c/lnk/hc"
refused_link "12 state link, no service" HELMCENTRAL_STATE_DIR
# Not on macOS.
inst STUB_UNAME_S=Darwin STUB_UNAME_M=arm64 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$work/c/lnk/hc"
[ "$rc" -eq 0 ] || bad "12 mac through a link exited $rc: $(cat "$err")"
# The prefix is judged by where it really is: a link is fine when its real place
# is allowed, and refused when that place is the state dir (or inside it), a
# folder the service cannot see, or nowhere. The links are real ones.
fresh
mkdir -p "$work/c/real" "$S"
ln -s "$work/c/real" "$work/c/lnk"
ln -s "$S" "$work/c/tostate"
ln -s "$work/c/nowhere" "$work/c/dangling"
ln -s /home "$work/c/l2"
ln -s "$work/c/l2" "$work/c/l1"
refused_prefix() {
	# refused_prefix <label> <text the error must hold>
	expect_die "$1" "HELMCENTRAL_PREFIX"
	grep -qF -- "$2" "$err" || bad "$1: stderr lacks '$2': $(cat "$err")"
	nothing_changed "$1"
}
inst HELMCENTRAL_PREFIX="$work/c/lnk/bin" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "12 prefix link elsewhere exited $rc: $(cat "$err")"
[ -x "$work/c/real/bin/helmcentral" ] || bad "12 prefix link elsewhere: binary not in the real folder"
inst
[ "$rc" -eq 0 ] || bad "12 prefix link elsewhere, plain re-run exited $rc: $(cat "$err")"
inst HELMCENTRAL_PREFIX="$work/c/tostate/bin" HELMCENTRAL_STATE_DIR="$S"
refused_prefix "12 prefix link into the state dir" "inside it"
inst HELMCENTRAL_PREFIX="$work/c/tostate" HELMCENTRAL_STATE_DIR="$S"
refused_prefix "12 prefix link to the state dir" "inside it"
# Where /home is itself a link (macOS), a stand-in readlink says it is /home.
mkdir -p "$work/hbin"
printf '#!/bin/sh\necho /home\n' >"$work/hbin/readlink"
chmod +x "$work/hbin/readlink"
hpath=$bin:$ubin:$sbin
[ "$(readlink -f /home 2>/dev/null)" = /home ] || hpath=$work/hbin:$hpath
inst PATH="$hpath" HELMCENTRAL_PREFIX="$work/c/l1/bin" HELMCENTRAL_STATE_DIR="$S"
refused_prefix "12 prefix link chain into /home" "/home"
inst HELMCENTRAL_PREFIX="$work/c/dangling" HELMCENTRAL_STATE_DIR="$S"
refused_prefix "12 prefix dangling link" "a link to nowhere"
inst HELMCENTRAL_PREFIX="$work/c/dangling/bin" HELMCENTRAL_STATE_DIR="$S"
refused_prefix "12 prefix below a dangling link" "a link to nowhere"
inst HELMCENTRAL_PREFIX="bin/x" HELMCENTRAL_STATE_DIR="$S"
refused_prefix "12 prefix relative" "absolute"
inst PATH="$bin" STUB_USER_EXISTS=0 HELMCENTRAL_PREFIX="bin/x" HELMCENTRAL_STATE_DIR="$S"
refused_prefix "12 prefix relative, root, no service" "absolute"
inst HELMCENTRAL_PREFIX="$work/c/real/../x" HELMCENTRAL_STATE_DIR="$S"
refused_prefix "12 prefix with .." "HELMCENTRAL_PREFIX"
# Without a service the prefix is still compared with the state dir, unless the
# program would run as root (or on macOS).
inst PATH="$bin:$ubin" HELMCENTRAL_PREFIX="$work/c/tostate/bin" HELMCENTRAL_STATE_DIR="$S"
refused_prefix "12 prefix link, no service" "inside it"
inst PATH="$bin" STUB_USER_EXISTS=0 HELMCENTRAL_PREFIX="$work/c/tostate/bin" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "12 prefix link, root, no service exited $rc: $(cat "$err")"
inst STUB_UNAME_S=Darwin STUB_UNAME_M=arm64 HELMCENTRAL_PREFIX="$work/c/tostate/bin" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "12 prefix link, mac exited $rc: $(cat "$err")"
# A readlink that fails or prints nothing stops the run.
mkdir "$work/rbin"
for body in 'exit 1' 'exit 0'; do
	printf '#!/bin/sh\n%s\n' "$body" >"$work/rbin/readlink"
	chmod +x "$work/rbin/readlink"
	inst PATH="$work/rbin:$bin:$ubin:$sbin" HELMCENTRAL_PREFIX="$work/c/lnk/bin" HELMCENTRAL_STATE_DIR="$S"
	refused_prefix "12 readlink '$body'" "where"
done
# A link in a non-existent part of the path cannot exist, and a plain path is fine.
fresh
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S/deeper/still"
[ "$rc" -eq 0 ] || bad "12 plain path exited $rc: $(cat "$err")"

# 13. A unit edited by hand is not overwritten. Before anything is downloaded,
# the run dies naming each offending line unless every uncommented Environment=
# line is PORT=8080, the state dir, or SETTINGS_FILE in that state dir, User and
# Group are the user this run would use, and there is no EnvironmentFile=.
mkdir_unit() {
	# mkdir_unit: a first good install, so the unit is the one the script writes.
	fresh
	inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
	[ "$rc" -eq 0 ] || bad "13 first install exited $rc: $(cat "$err")"
	unit=$unitdir/helmcentral.service
	rm -f "$P/helmcentral"
}
edit_unit() {
	# edit_unit <awk program>: rewrites the installed unit line by line.
	awk -v s="$S" "$1" "$unit" >"$work/unit.new" && cat "$work/unit.new" >"$unit"
}
rerun_refused() {
	# rerun_refused <label> <text the error must hold> [inst args]
	l=$1
	t=$2
	shift 2
	inst "$@"
	expect_die "$l" "$t"
	nothing_changed "$l"
}
mkdir_unit
edit_unit '/^Environment=PORT=/ { print "Environment=PORT=9090"; next } { print }'
rerun_refused "13 port" "Environment=PORT=9090"
for want in 'helmcentral.service.d/override.conf' '[Service]' 'Environment=PORT=' 'PORT=8080'; do
	grep -qF -- "$want" "$err" || bad "13 port: error lacks '$want': $(cat "$err")"
done
mkdir_unit
edit_unit '/^Environment=PORT=/ { print; print "Environment=TZ=UTC"; next } { print }'
rerun_refused "13 extra Environment" "Environment=TZ=UTC"
grep -qF 'Restore' "$err" || bad "13 extra Environment: no restore advice: $(cat "$err")"
grep -qF 'override.conf' "$err" && bad "13 extra Environment: gave the port advice: $(cat "$err")"
mkdir_unit
edit_unit '/^Environment=PORT=/ { print; print "EnvironmentFile=/etc/hc.env"; next } { print }'
rerun_refused "13 EnvironmentFile" "EnvironmentFile=/etc/hc.env"
grep -qF 'Remove the EnvironmentFile' "$err" || bad "13 EnvironmentFile: no advice to remove it: $(cat "$err")"
grep -qF ' back' "$err" && bad "13 EnvironmentFile: said to put it back: $(cat "$err")"
mkdir_unit
edit_unit '/^User=/ { print "User=bob"; next } { print }'
rerun_refused "13 user" "User=bob"
mkdir_unit
edit_unit '/^Group=/ { print "Group=bob"; next } { print }'
rerun_refused "13 group" "Group=bob"
mkdir_unit
edit_unit '/^Environment=SETTINGS_FILE=/ { print "Environment=SETTINGS_FILE=/etc/other.yaml"; next } { print }'
rerun_refused "13 settings file" "Environment=SETTINGS_FILE=/etc/other.yaml"
# Two bad lines are both named.
mkdir_unit
edit_unit '/^User=/ { print "User=bob"; next } /^Environment=PORT=/ { print "Environment=PORT=81"; next } { print }'
rerun_refused "13 two lines" "User=bob"
grep -qF 'Environment=PORT=81' "$err" || bad "13 two lines: second line not named: $(cat "$err")"
# Root is fine only when this run itself uses root: an install made without
# useradd can be run again the same way.
fresh
inst PATH="$bin:$sbin" STUB_USER_EXISTS=0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "13 root install exited $rc: $(cat "$err")"
inst PATH="$bin:$sbin" STUB_USER_EXISTS=0
[ "$rc" -eq 0 ] || bad "13 root unit, root again, exited $rc: $(cat "$err")"
# A different variable ending in PORT gets no port advice.
mkdir_unit
edit_unit '/^Environment=PORT=/ { print; print "Environment=SIGNALK_PORT=3000"; next } { print }'
rerun_refused "13 other port variable" "SIGNALK_PORT"
grep -qF 'override.conf' "$err" && bad "13 other port variable: gave the port advice"
# A trailing slash on the state dir is not a hand edit.
mkdir_unit
edit_unit '/^Environment=HELMCENTRAL_STATE_DIR=/ { print $0 "/"; next } { print }'
inst
[ "$rc" -eq 0 ] || bad "13 trailing slash exited $rc: $(cat "$err")"
# Drop-ins that could replace the rendered environment.
for line in 'Environment=' 'EnvironmentFile=/etc/hc.env'; do
	mkdir_unit
	mkdir "$unitdir/helmcentral.service.d"
	printf '[Service]\n%s\n' "$line" >"$unitdir/helmcentral.service.d/override.conf"
	rerun_refused "13 drop-in $line" "override.conf"
done
# Commented lines and a drop-in that holds the port are fine.
mkdir_unit
edit_unit '/^Environment=PORT=/ { print; print "# Environment=TZ=UTC"; print "; User=bob"; next } { print }'
mkdir "$unitdir/helmcentral.service.d"
printf '[Service]\nEnvironment=PORT=9090\n' >"$unitdir/helmcentral.service.d/override.conf"
inst STUB_SHOW_ENV=PORT=9090
[ "$rc" -eq 0 ] || bad "13 commented lines exited $rc: $(cat "$err")"
grep -qF ':9090/' "$out" || bad "13 drop-in port: report lacks 9090: $(cat "$out")"
# An explicit state dir fixes a broken state line: only the state and settings
# lines are skipped.
mkdir_unit
edit_unit '/^Environment=HELMCENTRAL_STATE_DIR=/ { print "Environment=\"HELMCENTRAL_STATE_DIR=" s "\""; next } /^Environment=SETTINGS_FILE=/ { print "Environment=SETTINGS_FILE=" s "/settings.yaml"; next } { print }'
inst
expect_die "13 broken state line, plain" "HELMCENTRAL_STATE_DIR"
inst HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "13 broken state line, explicit exited $rc: $(cat "$err")"
grep -qxF "Environment=SETTINGS_FILE=$S/settings.yaml" "$unit" || bad "13 broken state line: unit not rewritten: $(cat "$unit")"
mkdir_unit
edit_unit '/^Environment=SETTINGS_FILE=/ { print "Environment=SETTINGS_FILE=" s "/settings.yaml"; next } /^Environment=PORT=/ { print "Environment=PORT=81"; next } { print }'
rerun_refused "13 explicit state does not excuse the port" "Environment=PORT=81" HELMCENTRAL_STATE_DIR="$S"
grep -qF 'SETTINGS_FILE' "$err" && bad "13 explicit state: named SETTINGS_FILE: $(cat "$err")"

# 14. The test script itself: a mktemp that fails or prints nothing must stop it
# before anything is deleted. Run it in an empty folder, so a broken script can
# only hurt that folder.
mkdir "$work/fakebin" "$work/inner" "$work/nest"
printf '#!/bin/sh\nexit 1\n' >"$work/fakebin/mktemp"
chmod +x "$work/fakebin/mktemp"
for body in 'exit 1' 'echo; exit 0' 'echo /; exit 0' "echo $work/inner"; do
	printf '#!/bin/sh\n%s\n' "$body" >"$work/fakebin/mktemp"
	: >"$work/inner/keep"
	(cd "$work/inner" && env PATH="$work/fakebin:$PATH" INSTALL_TEST_DIR="$work/nest" "$shell" "$root/scripts/install-test.sh") >"$work/inner.out" 2>&1
	irc=$?
	[ "$irc" -eq 1 ] || bad "14 mktemp '$body': test script exited $irc, want 1: $(head -n 3 "$work/inner.out")"
	grep -q 'install-test: failed because' "$work/inner.out" || bad "14 mktemp '$body': stopped for another reason: $(head -n 3 "$work/inner.out")"
	[ -f "$work/inner/keep" ] && [ -f "$script" ] || bad "14 mktemp '$body': deleted something"
done

# 15. A program folder inside the state folder (Linux, service user not root):
# the service user would own its own program, so it dies before a download,
# comparing the program's real location with the state dir. The other way
# round, and root, are fine.
for pfx in "$S" "$S/" "$S/bin" "$S/a/b"; do
	fresh
	inst HELMCENTRAL_PREFIX="$pfx" HELMCENTRAL_STATE_DIR="$S"
	expect_die "15 prefix '$pfx'" "HELMCENTRAL_PREFIX"
	grep -qF 'inside it' "$err" || bad "15 prefix '$pfx': no reason: $(cat "$err")"
	nothing_changed "15 prefix '$pfx'"
done
fresh
inst PATH="$bin:$ubin" HELMCENTRAL_PREFIX="$work/c/x/../s/bin" HELMCENTRAL_STATE_DIR="$S"
expect_die "15 no service, dots" "HELMCENTRAL_PREFIX"
nothing_changed "15 no service, dots"
inst PATH="$bin:$ubin" HELMCENTRAL_PREFIX="$S//./bin" HELMCENTRAL_STATE_DIR="$S"
expect_die "15 no service, doubled" "HELMCENTRAL_PREFIX"
# A sibling with the same start is not inside it.
fresh
inst HELMCENTRAL_PREFIX="${S}bin" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "15 sibling exited $rc: $(cat "$err")"
fresh
inst HELMCENTRAL_PREFIX="$work/c" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "15 prefix above the state dir exited $rc: $(cat "$err")"
fresh
inst PATH="$bin:$sbin" STUB_USER_EXISTS=0 HELMCENTRAL_PREFIX="$S/bin" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "15 root service exited $rc: $(cat "$err")"
fresh
inst STUB_UNAME_S=Darwin STUB_UNAME_M=arm64 HELMCENTRAL_PREFIX="$S/bin" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "15 mac exited $rc: $(cat "$err")"
# The state folder can't be where the program file goes, or under it.
for st in "$work/c/helmcentral" "$work/c/helmcentral/state"; do
	fresh
	inst HELMCENTRAL_PREFIX="$work/c" HELMCENTRAL_STATE_DIR="$st"
	expect_die "15 state at the program file '$st'" "HELMCENTRAL_STATE_DIR"
	nothing_changed "15 state at the program file '$st'"
done
# A link inside the state folder is the service user's to change, so the real
# folder is what gets used from then on.
fresh
mkdir -p "$S/data" "$S/cache" "$S/plugins" "$work/c/real/bin"
ln -s "$work/c/real/bin" "$S/bin"
inst HELMCENTRAL_PREFIX="$S/bin" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "15 link out of the state dir exited $rc: $(cat "$err")"
grep -qxF "ExecStart=$work/c/real/bin/helmcentral" "$unitdir/helmcentral.service" || bad "15 link out of the state dir: the unit runs through it"
# An installed unit with that layout stops a plain re-run and says how out.
fresh
printf '[Service]\nUser=helmcentral\nGroup=helmcentral\nEnvironment=HELMCENTRAL_STATE_DIR=%s\nEnvironment=SETTINGS_FILE=%s/settings.yaml\nEnvironment=PORT=8080\nExecStart=%s/bin/helmcentral\n' "$S" "$S" "$S" >"$unitdir/helmcentral.service"
mkdir -p "$S/data" "$S/cache" "$S/plugins"
inst
expect_die "15 unit layout" "HELMCENTRAL_PREFIX"
nothing_changed "15 unit layout"
inst HELMCENTRAL_PREFIX="$P"
[ "$rc" -eq 0 ] || bad "15 unit layout, moved the program, exited $rc: $(cat "$err")"
# Error texts never offer one path for both locations.
fresh
inst_bad HELMCENTRAL_PREFIX=/home/x HELMCENTRAL_STATE_DIR="$work/c/ok"
expect_die "15 hidden prefix" "HELMCENTRAL_PREFIX"
grep -qF '/usr/local/bin' "$err" || bad "15 hidden prefix: no program suggestion: $(cat "$err")"
grep -qF '/var/lib/helmcentral' "$err" && bad "15 hidden prefix: offered the state folder: $(cat "$err")"
# A refused state folder is never suggested back.
sed '$d' "$script" >"$work/lib.sh"
# Silverblue's real home folders are hidden from the service too.
for h in /var/home /var/home/x /var/roothome /var/roothome/x; do
	"$shell" -c '. "$1"; SUDO=; PREFIX=/usr/local/bin; STATE_DIR=/var/lib/x; check_hidden HELMCENTRAL_PREFIX "$2"' sh "$work/lib.sh" "$h" >/dev/null 2>&1 && bad "15: $h was not refused"
done
"$shell" -c '. "$1"; SUDO=; PREFIX=/usr/local/bin; STATE_DIR=/var/lib/x; check_hidden HELMCENTRAL_PREFIX /var/homes/x' sh "$work/lib.sh" >/dev/null 2>&1 || bad "15: /var/homes/x was refused"
sug=$("$shell" -c '. "$1"; SUDO=; PREFIX=/usr/local/bin; STATE_DIR=/opt/helmcentral; suggest_state' sh "$work/lib.sh")
case $sug in
*/opt/helmcentral*) bad "15: suggested the refused /opt/helmcentral: $sug" ;;
*/var/lib/helmcentral*) ;;
*) bad "15: no suggestion: $sug" ;;
esac
sug=$("$shell" -c '. "$1"; SUDO=; PREFIX=/usr/local/bin; STATE_DIR=/var/lib/helmcentral; suggest_state' sh "$work/lib.sh")
case $sug in
*/var/lib/helmcentral*) bad "15: suggested the refused /var/lib/helmcentral: $sug" ;;
*/opt/helmcentral*) ;;
*) bad "15: no suggestion: $sug" ;;
esac
# Suggestions never hold the other location, and skip /opt when it is a link.
printf '#!/bin/sh\ncase $1 in test) case ":$LINKS:" in *":$3:"*) exit 0 ;; esac; exit 1 ;; readlink) echo "$LINKTO" ;; esac\n' >"$work/linkcheck"
chmod +x "$work/linkcheck"
suggest() {
	# suggest <links> <prefix> <state> <state|prefix>
	LINKS=$1 "$shell" -c '. "$1"; SUDO=$2; PREFIX=$3; STATE_DIR=$4; suggest_$5' sh "$work/lib.sh" "$work/linkcheck" "$2" "$3" "$4"
}
case $(suggest "" /opt/helmcentral/bin /var/lib/helmcentral state) in */opt/helmcentral*) bad "15: suggested a state dir that holds the program" ;; esac
case $(suggest "" /opt/helmcentral /var/lib/helmcentral state) in */opt/helmcentral*) bad "15: suggested the program's folder as the state dir" ;; esac
case $(suggest /opt /usr/local/bin /var/lib/x state) in */opt/*) bad "15: suggested a state dir under a linked /opt" ;; esac
case $(suggest "" /usr/local/bin /var/lib/x state) in */opt/helmcentral*) ;; *) bad "15: left /opt/helmcentral out for no reason" ;; esac
case $(suggest "" /opt /var/lib/x state) in */opt/helmcentral*) bad "15: suggested the program file as the state dir" ;; esac
case $(suggest "" /usr/local/bin /usr/local prefix) in */usr/local/bin*) bad "15: suggested a program folder inside the state dir" ;; esac
case $(suggest /opt /usr/local/bin /var/lib/x prefix) in */opt/*) bad "15: suggested a prefix under a linked /opt" ;; esac

# 16. A single assignment on its own line is skipped when the state dir is set;
# the same assignment sharing its line with others, or a settings file kept
# elsewhere, stops the install and is named.
fix_unit() {
	# fix_unit <awk program for the state line> <awk program for the settings line> [rest]
	mkdir_unit
	edit_unit "/^Environment=HELMCENTRAL_STATE_DIR=/ { $1; next } /^Environment=SETTINGS_FILE=/ { $2; next } { print }"
}
for sl in 'print "Environment=HELMCENTRAL_STATE_DIR=" s " TZ=UTC"' 'print "Environment=\"HELMCENTRAL_STATE_DIR=" s "\" \"TZ=UTC\""' \
	'print "Environment=HELMCENTRAL_STATE_DIR=" s " SETTINGS_FILE=/etc/x.yaml"'; do
	fix_unit "$sl" 'print'
	rerun_refused "16 shared line" "Environment=" HELMCENTRAL_STATE_DIR="$S"
	grep -q 'TZ=UTC\|SETTINGS_FILE=/etc/x.yaml' "$err" || bad "16 shared line: not named: $(cat "$err")"
done
for fl in 'print "Environment=SETTINGS_FILE=/etc/other.yaml"' 'print "Environment=\"SETTINGS_FILE=/etc/other.yaml\""' \
	'print "Environment=SETTINGS_FILE=" s "/settings.yaml TZ=UTC"' 'print "Environment=SETTINGS_FILE=" s "/elsewhere/settings.yaml"'; do
	fix_unit 'print' "$fl"
	rerun_refused "16 settings '$fl'" "SETTINGS_FILE" HELMCENTRAL_STATE_DIR="$S"
	[ ! -e "$P/helmcentral" ] || bad "16: installed"
done
# Quoted single assignments with trailing blanks are skipped.
fix_unit 'print "Environment=\"HELMCENTRAL_STATE_DIR=" s "\"  "' 'print "Environment=\"SETTINGS_FILE=" s "/settings.yaml\""'
inst HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "16 quoted single assignments exited $rc: $(cat "$err")"
# A malformed state line, so the old state dir cannot be read: the settings file
# must be the new state dir's, else it stops.
fix_unit 'next' 'print "Environment=SETTINGS_FILE=/old/state/settings.yaml"'
rerun_refused "16 old settings, no state line" "SETTINGS_FILE" HELMCENTRAL_STATE_DIR="$S"
# A quoted old state line is read, so its own settings file is fine.
fix_unit 'print "Environment=\"HELMCENTRAL_STATE_DIR=/old/state\" "' 'print "Environment=SETTINGS_FILE=/old/state/settings.yaml"'
inst HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "16 quoted old state exited $rc: $(cat "$err")"
# Blanks before the line and around the first = are fine too.
fix_unit 'print "   Environment = HELMCENTRAL_STATE_DIR=" s' 'print "\tEnvironment = SETTINGS_FILE=" s "/settings.yaml"'
inst HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "16 indented lines exited $rc: $(cat "$err")"
# The old state dir's own settings file is fine when its line can be read.
fix_unit 'print "Environment=HELMCENTRAL_STATE_DIR=/old/state/"' 'print "Environment=SETTINGS_FILE=/old/state/settings.yaml"'
inst HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "16 old state's settings exited $rc: $(cat "$err")"
# Without HELMCENTRAL_STATE_DIR nothing is skipped.
fix_unit 'print "Environment=\"HELMCENTRAL_STATE_DIR=" s "\""' 'print'
rerun_refused "16 not explicit" "HELMCENTRAL_STATE_DIR"

# 17. The unit and its drop-ins are read with sudo, and what cannot be read
# stops the install instead of passing.
fresh
mkdir "$unitdir/helmcentral.service.d"
printf '[Service]\nEnvironment=PORT=9090\n' >"$unitdir/helmcentral.service.d/o.conf"
printf '[Service]\nUser=helmcentral\nGroup=helmcentral\nEnvironment=HELMCENTRAL_STATE_DIR=%s\nEnvironment=SETTINGS_FILE=%s/settings.yaml\nEnvironment=PORT=8080\nExecStart=%s/helmcentral\n' "$S" "$S" "$P" >"$unitdir/helmcentral.service"
inst STUB_ID_U=1000
rm -f "$P/helmcentral"
logged "^sudo ls -A $unitdir\$" || bad "17: unit folder not listed with sudo: $(cat "$log")"
logged "^sudo ls -A $unitdir/helmcentral.service.d" || bad "17: drop-in folder not listed with sudo: $(cat "$log")"
logged "^sudo cat $unitdir/helmcentral.service.d/o.conf" || bad "17: drop-in not read with sudo: $(cat "$log")"
logged "^sudo cat $unitdir/helmcentral.service\$" || bad "17: unit not read with sudo: $(cat "$log")"
[ "$rc" -eq 0 ] || bad "17 exited $rc: $(cat "$err")"
# A sudo that reads stdin must not eat the list of drop-ins being walked.
printf '[Service]\nUser=bob\n' >"$unitdir/helmcentral.service.d/z.conf"
mv "$unitdir/helmcentral.service.d/o.conf" "$unitdir/helmcentral.service.d/a.conf"
inst STUB_ID_U=1000 STUB_SUDO_EAT_STDIN=1
expect_die "17 stdin" "z.conf"
mv "$unitdir/helmcentral.service.d/a.conf" "$unitdir/helmcentral.service.d/o.conf"
rm "$unitdir/helmcentral.service.d/z.conf"
inst STUB_ID_U=1000 STUB_SUDO_CAT_FAIL=1
expect_die "17 cat fails" "cannot read"
nothing_changed "17 cat fails"
rm "$unitdir/helmcentral.service"
inst STUB_ID_U=1000 STUB_SUDO_CAT_FAIL=1 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
expect_die "17 drop-in cat fails" "o.conf"
nothing_changed "17 drop-in cat fails"
inst STUB_ID_U=1000 STUB_SUDO_LS_FAIL=1 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
expect_die "17 drop-in folder cannot be listed" "cannot look inside"
nothing_changed "17 drop-in folder cannot be listed"
# A drop-in that overrides the unit is found when read through sudo too.
printf '[Service]\nUser=bob\n' >"$unitdir/helmcentral.service.d/o.conf"
inst STUB_ID_U=1000 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
expect_die "17 drop-in as user" "o.conf"
nothing_changed "17 drop-in as user"

# 17b. systemd ignores drop-ins whose names start with a dot and entries that
# are not regular files, so they do not stop the install.
fresh
mkdir "$unitdir/helmcentral.service.d"
printf '[Service]\nUser=bob\n' >"$unitdir/helmcentral.service.d/.hidden.conf"
mkdir "$unitdir/helmcentral.service.d/dir.conf"
ln -s "$work/c/nowhere" "$unitdir/helmcentral.service.d/dangling.conf"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "17b ignored drop-ins exited $rc: $(cat "$err")"
printf '[Service]\nUser=bob\n' >"$work/c/linked.conf"
ln -s "$work/c/linked.conf" "$unitdir/helmcentral.service.d/link.conf"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
expect_die "17b link to a real drop-in" "link.conf"

# 17c. A unit that exists by name but is not a plain file: masked (a link to
# /dev/null), dangling, or not a file. A link to a real unit works as before.
fresh
ln -s /dev/null "$unitdir/helmcentral.service"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
expect_die "17c masked" "the service is masked; run systemctl unmask helmcentral, then run the script again"
nothing_changed "17c masked"
fresh
ln -s "$work/c/nowhere" "$unitdir/helmcentral.service"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
expect_die "17c dangling" "$unitdir/helmcentral.service"
grep -qF 'masked' "$err" && bad "17c dangling: called it masked: $(cat "$err")"
nothing_changed "17c dangling"
fresh
mkdir "$unitdir/helmcentral.service"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
expect_die "17c folder" "$unitdir/helmcentral.service"
nothing_changed "17c folder"
mkdir_unit
mv "$unit" "$work/c/real.service"
ln -s "$work/c/real.service" "$unit"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "17c link to a real unit exited $rc: $(cat "$err")"

# 18. A restored backup (a data folder with its database or key) is accepted,
# and so is a folder holding only lost+found. Nothing else widens.
for marker in helmcentral.sqlite secrets.key; do
	fresh
	mkdir -p "$S/data"
	echo keep >"$S/data/$marker"
	echo keep >"$S/settings.yaml"
	inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
	[ "$rc" -eq 0 ] || bad "18 backup with $marker exited $rc: $(cat "$err")"
	[ "$(cat "$S/settings.yaml")" = keep ] || bad "18 backup with $marker: settings overwritten"
done
fresh
mkdir -p "$S/data"
echo x >"$S/data/notes.txt"
echo keep >"$S/settings.yaml"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
refused_state "18 data folder without a marker"
fresh
mkdir -p "$S/data/helmcentral.sqlite"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
refused_state "18 marker is a folder"
fresh
mkdir -p "$S/lost+found"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "18 lost+found only exited $rc: $(cat "$err")"
fresh
mkdir -p "$S/lost+found" "$S/other"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
refused_state "18 lost+found and another"

# 20. A user other than the one this run would use stops the install, root
# included: a unit written as root because there was no useradd is not quietly
# switched to helmcentral, and one written as helmcentral is not quietly
# switched to root.
fresh
inst PATH="$bin:$sbin" STUB_USER_EXISTS=0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "20 root install exited $rc: $(cat "$err")"
rm -f "$P/helmcentral"
for env in STUB_USER_EXISTS=0 STUB_USER_EXISTS=1; do
	inst "$env"
	expect_die "20 root unit, $env" "User=root"
	grep -qF 'delete' "$err" || bad "20 root unit, $env: no way out: $(cat "$err")"
	grep -qF "HELMCENTRAL_PREFIX=$P" "$err" || bad "20 root unit, $env: way out lacks the prefix: $(cat "$err")"
	nothing_changed "20 root unit, $env"
done
mkdir_unit
inst PATH="$bin:$sbin" STUB_USER_EXISTS=0
expect_die "20 helmcentral unit, root run" "User=helmcentral"
nothing_changed "20 helmcentral unit, root run"
# This is no hand edit and offers both ways out. v0.70.0 wrote this unit on a
# machine without useradd, so an untouched one gets this message.
for no in 'edited by hand' 'Restore'; do
	grep -qF "$no" "$err" && bad "20 helmcentral unit, root run: said '$no': $(cat "$err")"
done
for want in 'Create the helmcentral user' "HELMCENTRAL_PREFIX=$P" 'run as root'; do
	grep -qF "$want" "$err" || bad "20 helmcentral unit, root run: lacks '$want': $(cat "$err")"
done
# The same holds for the root unit: no contradictory advice.
fresh
inst PATH="$bin:$sbin" STUB_USER_EXISTS=0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
rm -f "$P/helmcentral"
inst
for no in 'edited by hand' 'Restore'; do
	grep -qF "$no" "$err" && bad "20 root unit: said '$no': $(cat "$err")"
done
# Following the way out works.
fresh
inst PATH="$bin:$sbin" STUB_USER_EXISTS=0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
rm "$unitdir/helmcentral.service"
inst HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "20 way out exited $rc: $(cat "$err")"
grep -qxF 'User=helmcentral' "$unitdir/helmcentral.service" || bad "20 way out: user not helmcentral"

# 22. The unit folder may not exist (a first install), and a unit that goes on
# over a line is never read as ours.
fresh
inst HELMCENTRAL_UNIT_DIR="$work/c/nodir" HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
[ "$rc" -eq 0 ] || bad "22 no unit folder exited $rc: $(cat "$err")"
[ -f "$work/c/nodir/helmcentral.service" ] || bad "22: unit not written"
for bs in 'Environment=PORT=8080 \\
SETTINGS_FILE=/etc/x.yaml' 'User=helmcentral \\
Group=bob' 'EnvironmentFile=/etc/a \\
/etc/b'; do
	for ex in "" "$S"; do
		mkdir_unit
		printf "$bs\n" "$S" >>"$unit"
		if [ -n "$ex" ]; then inst HELMCENTRAL_STATE_DIR="$ex"; else inst; fi
		[ "$rc" -ne 0 ] || bad "22 continuation '$bs' ($ex): exited 0"
		grep -qF '\' "$err" || bad "22 continuation '$bs' ($ex): line not named: $(cat "$err")"
		nothing_changed "22 continuation '$bs' ($ex)"
	done
done
# A drop-in setting split over a continuation line is matched by name.
fresh
mkdir "$unitdir/helmcentral.service.d"
printf '[Service]\nEnvironment=A=1 \\
SETTINGS_FILE=/etc/x.yaml\n' >"$unitdir/helmcentral.service.d/o.conf"
inst_bad HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
expect_die "22 drop-in continuation" "o.conf"
# Advice for a state line the script cannot read: setting the variable when the
# line holds that one assignment, restoring the line when it holds more, and
# leaving one line when there are several. Other lines that mention the name
# are not state lines.
mkdir_unit
edit_unit '/^Environment=HELMCENTRAL_STATE_DIR=/ { print "Environment=\"HELMCENTRAL_STATE_DIR=" s "\""; next } { print }'
inst
expect_die "22 quoted state line" "Set HELMCENTRAL_STATE_DIR"
mkdir_unit
edit_unit '/^Environment=HELMCENTRAL_STATE_DIR=/ { print "Environment=HELMCENTRAL_STATE_DIR=" s " TZ=UTC"; next } { print }'
inst
expect_die "22 shared state line" "Restore the line"
grep -qF 'Set HELMCENTRAL_STATE_DIR' "$err" && bad "22 shared state line: advised setting it: $(cat "$err")"
mkdir_unit
edit_unit '/^Environment=HELMCENTRAL_STATE_DIR=/ { print; print; next } { print }'
inst
expect_die "22 two state lines" "Leave only one"
mkdir_unit
printf 'ExecStartPre=/bin/true # HELMCENTRAL_STATE_DIR is %s\n' "$S" >>"$unit"
inst
[ "$rc" -eq 0 ] || bad "22 other line naming the state dir exited $rc: $(cat "$err")"
# The notice names the service only when there is one.
fresh
inst STUB_ID_U=1000 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
grep -qF 'Reading the installed service and installing needs sudo' "$out" || bad "22: sudo notice: $(cat "$out")"
fresh
inst STUB_ID_U=1000 PATH="$bin:$ubin" HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
grep -qF 'Installing needs sudo' "$out" || bad "22: no-service sudo notice: $(cat "$out")"
grep -qF 'installed service' "$out" && bad "22: no-service notice names the service"

# 21a. sudo is proved before anything else goes through it: when the first sudo
# call fails and the rest would work, the run dies and changes nothing.
fresh
mkdir "$unitdir/helmcentral.service.d"
printf '[Service]\nEnvironment=PORT=9090\n' >"$unitdir/helmcentral.service.d/o.conf"
inst STUB_ID_U=1000 STUB_SUDO_FIRST_FAIL="$work/first" HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
expect_die "21a first sudo fails" "sudo"
nothing_changed "21a first sudo fails"
[ "$(grep -c '^sudo ' "$log")" -eq 1 ] || bad "21a: more than the one failing sudo call ran: $(cat "$log")"
grep -qF 'needs sudo' "$out" || bad "21a: no notice before the prompt: $(cat "$out")"
rm -f "$work/first"

# 21. The installer's own PATH addition can be set, so the tests never reach
# the machine's useradd, groupadd or systemctl (inst sets it empty).
fresh
mkdir "$work/extra"
stub "$work/extra" systemctl ':'
inst PATH="$bin:$ubin" HELMCENTRAL_EXTRA_PATH="$work/extra" HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
logged '^systemctl' || bad "21: HELMCENTRAL_EXTRA_PATH was not added to PATH: $(cat "$log")"
fresh
inst PATH="$bin:$ubin" HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
logged '^systemctl' && bad "21: reached a systemctl outside the stubs"

# 22. Releases after v0.71.0 need macOS 13. An older Mac is refused before the
# download, and can still install v0.71.0.
mkrelease v0.72.0
for v in 10.15.7 11.7.10 12.7.6; do
	fresh
	inst STUB_UNAME_S=Darwin STUB_UNAME_M=arm64 STUB_MACOS=$v HELMCENTRAL_VERSION=v0.72.0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
	expect_die "22 macOS $v" "macOS 13"
	[ ! -e "$P/helmcentral" ] || bad "22 macOS $v: installed the binary"
	logged 'curl.*tar.gz' && bad "22 macOS $v: downloaded the archive"
	fresh
	inst STUB_UNAME_S=Darwin STUB_UNAME_M=arm64 STUB_MACOS=$v HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
	[ "$rc" -eq 0 ] || bad "22 macOS $v, v0.71.0 exited $rc: $(cat "$err")"
done
for v in 13.0 14.6.1 26.1; do
	fresh
	inst STUB_UNAME_S=Darwin STUB_UNAME_M=arm64 STUB_MACOS=$v HELMCENTRAL_VERSION=v0.72.0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
	[ "$rc" -eq 0 ] || bad "22 macOS $v exited $rc: $(cat "$err")"
done
fresh
inst STUB_UNAME_S=Darwin STUB_UNAME_M=arm64 STUB_MACOS=unknown HELMCENTRAL_VERSION=v0.72.0 HELMCENTRAL_PREFIX="$P" HELMCENTRAL_STATE_DIR="$S"
expect_die "22 unreadable macOS version" "macOS version"

[ "$fail" -eq 0 ] && echo "install: all cases passed"
exit "$fail"
