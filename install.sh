#!/bin/sh
# Helmcentral installer.
#
#   curl -fsSL https://raw.githubusercontent.com/gterrill/helmcentral/main/install.sh | sh
#
# Downloads the release archive for this machine and the reference WASM plugin
# bundle, verifies both against the published checksums, installs them, and (on
# Linux with systemd) installs and restarts a systemd service.
#
# Everything executable sits in functions, with `main "$@"` as the last line, so
# a download cut short runs nothing.
#
# Environment overrides:
#   HELMCENTRAL_VERSION   tag to install, e.g. v0.9.1 (default: latest release)
#   HELMCENTRAL_REPO      owner/name to install from
#   HELMCENTRAL_PREFIX    binary install dir (default: /usr/local/bin, or the
#                         one the installed service already uses)
#   HELMCENTRAL_STATE_DIR state dir (default: /var/lib/helmcentral, or the one
#                         the installed service already uses). On Linux the
#                         service user owns all of it, so it must be new,
#                         empty or already Helmcentral's, not a shared
#                         folder such as /opt or /srv.
#   HELMCENTRAL_UNIT_DIR  systemd unit dir (default: /etc/systemd/system). For
#                         tests, so they never touch the real one.
#   HELMCENTRAL_EXTRA_PATH
#                         folders added to the end of PATH (default:
#                         /usr/sbin:/sbin, where a normal user on Debian finds
#                         useradd). For tests, so they can set it empty and
#                         never reach the machine's own tools.

set -eu

info() { printf '\033[1;34m==>\033[0m %s\n' "$1"; }
warn() { printf '\033[1;33mwarning:\033[0m %s\n' "$1" >&2; }
die() { printf '\033[1;31merror:\033[0m %s\n' "$1" >&2; exit 1; }

NL='
'
TAB=$(printf '\t')
# The one uncommented Environment line that holds the state dir.
STATE_LINE='^[[:space:]]*Environment[[:space:]]*=.*HELMCENTRAL_STATE_DIR'

need() { command -v "$1" >/dev/null 2>&1 || die "'$1' is required but not installed"; }

fetch() {
  case $FETCHER in
    curl) curl -fsSL "$1" -o "$2" ;;
    wget) wget -qO "$2" "$1" ;;
  esac
}

fetch_stdout() {
  case $FETCHER in
    curl) curl -fsSL "$1" ;;
    wget) wget -qO- "$1" ;;
  esac
}

cleanup() { [ -z "${TMP:-}" ] || rm -rf "$TMP"; }

# The last release whose checksums.txt did not list the plugin bundle.
LAST_UNLISTED_BUNDLE=0.70.0
# The last release that runs on macOS before 13.
LAST_BEFORE_MACOS_13=0.71.0

check_tools() {
  need uname
  need tar
  if command -v curl >/dev/null 2>&1; then
    FETCHER=curl
  elif command -v wget >/dev/null 2>&1; then
    FETCHER=wget
  else
    die "either curl or wget is required"
  fi
}

detect_platform() {
  os=$(uname -s)
  case "$os" in
    Linux) GOOS=linux ;;
    Darwin) GOOS=darwin ;;
    *) die "unsupported OS '$os'. Windows users: download the .zip from https://github.com/$REPO/releases" ;;
  esac

  machine=$(uname -m)
  case "$machine" in
    x86_64 | amd64) GOARCH=amd64 ;;
    aarch64 | arm64) GOARCH=arm64 ;;
    # A 64-bit Pi running the 32-bit Pi OS reports armv7l even though the CPU
    # is arm64; that is genuinely the right binary to install.
    armv7l) GOARCH=armv7 ;;
    armv6l | arm) die "unsupported architecture '$machine': Helmcentral does not run on the older ARMv6 boards (Pi 1, Pi Zero, Zero W, Compute Module 1). A Pi 2 or later, including the Zero 2 W, works." ;;
    *) die "unsupported architecture '$machine'" ;;
  esac

  if [ "$GOOS" = darwin ] && [ "$GOARCH" = armv7 ]; then
    die "unsupported architecture '$machine' on macOS"
  fi

  # A service is installed on Linux machines that run systemd.
  WITH_SERVICE=no
  if [ "$GOOS" = linux ] && command -v systemctl >/dev/null 2>&1; then
    WITH_SERVICE=yes
  fi
}

# strip_slashes <path>: the path without trailing slashes (but "/" stays).
strip_slashes() {
  p=$1
  while [ "$p" != / ] && [ "${p%/}" != "$p" ]; do
    p=${p%/}
  done
  printf '%s\n' "$p"
}

# check_path_shape <variable name> <path>: dies unless the path is plain enough
# to be written into the unit.
check_path_shape() {
  label=$1
  p=$2
  case $p in
    /) die "$label cannot be / (it is where the service keeps its files)" ;;
    /*) ;;
    *) die "$label must be an absolute path, got '$p'" ;;
  esac
  case $p in
    *[!A-Za-z0-9/._-]*) die "$label ($p) may use only letters, digits and / . _ - because it is written into the service unit" ;;
  esac
  case $p in
    *//*) die "$label ($p) has a doubled slash" ;;
  esac
  case "$p/" in
    */./* | */../*) die "$label ($p) must not contain . or .. parts" ;;
  esac
}

# suggest_state, suggest_prefix: places to offer in an error, as "A or B". They
# leave out the path just refused, a state folder that is or holds the program
# folder, a program folder that is or sits inside the state folder, and /opt
# when it is a link (a state dir may not go through one). A state folder inside
# the program folder is fine.
suggest_state() {
  ss_out=
  for ss_c in /var/lib/helmcentral /opt/helmcentral; do
    [ "$ss_c" != "$STATE_DIR" ] || continue
    case $PREFIX/ in "$ss_c"/*) continue ;; esac
    [ "$ss_c" != "${PREFIX%/}/helmcentral" ] || continue
    case $ss_c in /opt/*) ! $SUDO test -L /opt || continue ;; esac
    ss_out=${ss_out:+$ss_out or }$ss_c
  done
  printf '%s\n' "${ss_out:-a new folder}"
}

suggest_prefix() {
  ss_out=
  for ss_c in /usr/local/bin /opt/helmcentral-bin; do
    [ "$ss_c" != "$PREFIX" ] || continue
    case $ss_c/ in "$STATE_DIR"/*) continue ;; esac
    case $ss_c in /opt/*) ! $SUDO test -L /opt || continue ;; esac
    ss_out=${ss_out:+$ss_out or }$ss_c
  done
  printf '%s\n' "${ss_out:-a new folder}"
}

# check_hidden <variable name> <path>: dies when the service's unit hides the path.
check_hidden() {
  for d in /home /root /run/user /var/run/user /tmp /var/tmp /var/home /var/roothome; do
    case $2 in
      "$d" | "$d"/*)
        case $1 in
          HELMCENTRAL_PREFIX) ch_try=$(suggest_prefix) ;;
          *) ch_try=$(suggest_state) ;;
        esac
        die "$1 ($2) is under $d, which the service cannot reach: its unit hides /home, /root and /run/user (ProtectHome) and gives it a private /tmp and /var/tmp (PrivateTmp). Choose a place such as $ch_try." ;;
    esac
  done
}

# no_links <variable name> <path>: dies when a part of the path that exists is
# a link. The service user is made the owner of the state dir, and a link could
# aim that at anything.
no_links() {
  nl_rest=${2#/}
  nl_path=
  while [ -n "$nl_rest" ]; do
    nl_path=$nl_path/${nl_rest%%/*}
    case $nl_rest in
      */*) nl_rest=${nl_rest#*/} ;;
      *) nl_rest= ;;
    esac
    ! $SUDO test -L "$nl_path" || die "$1 ($2) goes through a link ($nl_path). Use the real path."
  done
}

# check_state_dir: on Linux the service user is made the owner of everything in
# the state dir, so it must be new, empty (a lost+found left by a new
# filesystem does not count), the one the installed unit names, or already
# Helmcentral's: data, cache and plugins together, or a restored backup, a data
# folder holding helmcentral.sqlite or secrets.key. Looks with $SUDO so a
# private folder is seen too.
check_state_dir() {
  [ "$GOOS" = linux ] || return 0
  no_links HELMCENTRAL_STATE_DIR "$STATE_DIR"
  $SUDO test -e "$STATE_DIR" || return 0
  if $SUDO test -d "$STATE_DIR"; then
    entries=$($SUDO ls -A "$STATE_DIR") || die "cannot look inside $STATE_DIR"
    [ -n "$entries" ] || return 0
    [ "$entries" != lost+found ] || return 0
    [ "$STATE_DIR" != "$UNIT_STATE" ] || return 0
    if $SUDO test -d "$STATE_DIR/data" && $SUDO test -d "$STATE_DIR/cache" && $SUDO test -d "$STATE_DIR/plugins"; then
      return 0
    fi
    if $SUDO test -f "$STATE_DIR/data/helmcentral.sqlite" || $SUDO test -f "$STATE_DIR/data/secrets.key"; then
      return 0
    fi
  fi
  die "HELMCENTRAL_STATE_DIR ($STATE_DIR) already exists, and is a file or a folder that doesn't look like Helmcentral's (one holding data, cache and plugins folders, or a data folder with helmcentral.sqlite or secrets.key in it). The service user is made the owner of everything in the state directory. Use a new folder, such as $(suggest_state)."
}

# check_prefix: on Linux the program folder must be absolute. When there is a
# service, or the service user is not root, REAL_PREFIX is where it really is: the
# nearest existing part of PREFIX resolved with $SUDO, then the rest. A link
# that leads nowhere stops the run. The service cannot see a hidden folder, and
# the service user is made the owner of everything in the state folder, so
# REAL_PREFIX cannot be the state folder or inside it (state is link-free, so
# check it first). A state folder inside the program folder is harmless, since
# the prefix is never chowned, unless it is where the program file goes. PREFIX
# becomes the real folder, so a link the service user can change is never used.
check_prefix() {
  [ "$GOOS" = linux ] || return 0
  case $PREFIX in
    /*) ;;
    *) die "HELMCENTRAL_PREFIX must be an absolute path, got '$PREFIX'" ;;
  esac
  [ "$WITH_SERVICE" = yes ] || [ "$SERVICE_USER" != root ] || return 0
  case $PREFIX in
    *//*) die "HELMCENTRAL_PREFIX ($PREFIX) has a doubled slash" ;;
  esac
  case $PREFIX/ in
    */./* | */../*) die "HELMCENTRAL_PREFIX ($PREFIX) must not contain . or .. parts" ;;
  esac
  rp_anc=$PREFIX
  while ! $SUDO test -e "$rp_anc"; do
    ! $SUDO test -L "$rp_anc" || die "HELMCENTRAL_PREFIX ($PREFIX) goes through a link to nowhere ($rp_anc)."
    rp_anc=${rp_anc%/*}
    [ -n "$rp_anc" ] || rp_anc=/
  done
  rp_real=$($SUDO readlink -f "$rp_anc") || rp_real=
  case $rp_real in
    /*) ;;
    *) die "cannot work out where HELMCENTRAL_PREFIX ($PREFIX) really is, because readlink -f failed on $rp_anc." ;;
  esac
  rp_rest=${PREFIX#"$rp_anc"}
  rp_rest=${rp_rest#/}
  rp_real=${rp_real%/}
  REAL_PREFIX=$rp_real${rp_rest:+/$rp_rest}
  REAL_PREFIX=${REAL_PREFIX:-/}
  if [ "$WITH_SERVICE" = yes ]; then
    check_path_shape HELMCENTRAL_PREFIX "$REAL_PREFIX"
    check_hidden HELMCENTRAL_PREFIX "$REAL_PREFIX"
  fi
  case $STATE_DIR in
    "${REAL_PREFIX%/}/helmcentral" | "${REAL_PREFIX%/}/helmcentral"/*)
      die "HELMCENTRAL_STATE_DIR ($STATE_DIR) is where the program file goes ($REAL_PREFIX/helmcentral) or under it. Use another folder, such as $(suggest_state)." ;;
  esac
  if [ "$SERVICE_USER" = root ]; then
    PREFIX=$REAL_PREFIX
    return 0
  fi
  case $REAL_PREFIX in
    "$STATE_DIR" | "$STATE_DIR"/*)
      die "HELMCENTRAL_PREFIX ($PREFIX, really $REAL_PREFIX) is the state folder ($STATE_DIR) or inside it. The service user is made the owner of everything in the state folder, so it would own its own program and could replace it. Run the script again with HELMCENTRAL_PREFIX set to another folder, such as $(suggest_prefix)." ;;
  esac
  PREFIX=$REAL_PREFIX
}

# list_unit_dir: UNIT_DIR_NAMES, what the unit folder holds, listed with $SUDO.
# Listing the folder, not testing for a file, is what tells a missing unit from
# a failed sudo. A folder that is not there holds nothing.
list_unit_dir() {
  UNIT_DIR_NAMES=
  # sudo is proved already, so a false test means the folder is not there.
  ! $SUDO test -e "$UNIT_DIR" || UNIT_DIR_NAMES=$($SUDO ls -A "$UNIT_DIR") || die "cannot look inside $UNIT_DIR, so the script cannot tell whether the service is installed or has a drop-in."
}

# has_entry <name>: whether the unit folder holds it.
has_entry() {
  case "$NL$UNIT_DIR_NAMES$NL" in
    *"$NL$1$NL"*) return 0 ;;
  esac
  return 1
}

# read_unit: the installed unit, read once with $SUDO into UNIT_TEXT, so a
# unit only root can read is seen. Dies when it exists and cannot be read.
read_unit() {
  HAVE_UNIT=no
  UNIT_TEXT=
  [ "$WITH_SERVICE" = yes ] || return 0
  if has_entry helmcentral.service; then
    if $SUDO test -L "$UNIT_FILE"; then
      $SUDO test -e "$UNIT_FILE" || die "the installed service's unit ($UNIT_FILE) is a link to nowhere. Delete it, then run the script again."
      case $($SUDO readlink -f "$UNIT_FILE") in
        /dev/null) die "the service is masked; run systemctl unmask helmcentral, then run the script again." ;;
      esac
    fi
    $SUDO test -f "$UNIT_FILE" || die "the installed service's unit ($UNIT_FILE) is not a regular file. Remove it, then run the script again."
    UNIT_TEXT=$($SUDO cat "$UNIT_FILE") || die "cannot read the installed service's unit ($UNIT_FILE), so the script cannot tell whether it was edited."
    HAVE_UNIT=yes
  fi
}

# unit_active: the installed unit without its commented lines.
unit_active() {
  printf '%s\n' "$UNIT_TEXT" | grep -v '^[[:space:]]*[#;]' || true
}

# check_dropins: a drop-in that sets any of these would override the unit this
# script writes, so the install would not do what it says. The port is fine.
# The folder and each file are read with $SUDO, and one that cannot be listed
# or read stops the install rather than passing unseen.
check_dropins() {
  has_entry helmcentral.service.d || return 0
  cd_dir=$UNIT_DIR/helmcentral.service.d
  cd_names=$($SUDO ls -A "$cd_dir") || die "cannot look inside $cd_dir, so the script cannot tell whether a drop-in overrides the unit."
  while IFS= read -r cd_name; do
    case $cd_name in
      .*) continue ;;
      *.conf) ;;
      *) continue ;;
    esac
    f=$cd_dir/$cd_name
    # systemd ignores what is not a regular file (sudo is proved already, so a
    # false test means it is not one). It must not read the here-document.
    $SUDO test -f "$f" </dev/null || continue
    # The here-document feeds this loop, so sudo must not read it.
    cd_text=$($SUDO cat "$f" </dev/null) || die "cannot read $f, so the script cannot tell whether it overrides the unit."
    if printf '%s\n' "$cd_text" | grep -v '^[[:space:]]*[#;]' | grep -Eq '^[[:space:]]*(ExecStart|User|Group|WorkingDirectory|EnvironmentFile)[[:space:]]*=|^[[:space:]]*Environment[[:space:]]*=[[:space:]]*$|HELMCENTRAL_STATE_DIR|SETTINGS_FILE'; then
      die "$f sets ExecStart, User, Group, WorkingDirectory, EnvironmentFile, HELMCENTRAL_STATE_DIR or SETTINGS_FILE, or clears Environment. A drop-in overrides the unit this script writes, so the install would not use the locations and user it chooses. Remove those settings from the file, then set HELMCENTRAL_STATE_DIR and HELMCENTRAL_PREFIX in the environment instead. A drop-in can still set the port."
    fi
  done <<EOF
$cd_names
EOF
}

# ltrim <variable name>: drops leading blanks.
ltrim() {
  eval "lt=\$$1"
  while :; do
    case $lt in
      ' '* | "$TAB"*) lt=${lt#?} ;;
      *) break ;;
    esac
  done
  eval "$1=\$lt"
}

# single_assign <line> <name>: succeeds when the line is an Environment= line
# holding that one assignment and nothing else (blanks before the line and
# around the first =, quotes and trailing blanks all allowed, no unquoted blank
# in the value), and sets SA_VALUE to the value.
single_assign() {
  sa_q='"'
  sa_rest=$1
  ltrim sa_rest
  case $sa_rest in
    Environment*) sa_rest=${sa_rest#Environment} ;;
    *) return 1 ;;
  esac
  ltrim sa_rest
  case $sa_rest in
    =*) sa_rest=${sa_rest#=} ;;
    *) return 1 ;;
  esac
  ltrim sa_rest
  while :; do
    case $sa_rest in
      *' ' | *"$TAB") sa_rest=${sa_rest%?} ;;
      *) break ;;
    esac
  done
  sa_quoted=no
  case $sa_rest in
    "$sa_q$2="*"$sa_q") sa_val=${sa_rest#"$sa_q$2="}; sa_val=${sa_val%"$sa_q"}; sa_quoted=yes ;;
    "$2=$sa_q"*"$sa_q") sa_val=${sa_rest#"$2=$sa_q"}; sa_val=${sa_val%"$sa_q"}; sa_quoted=yes ;;
    "$2="*) sa_val=${sa_rest#"$2="} ;;
    *) return 1 ;;
  esac
  # A backslash joins this line to the next, which is more than one assignment.
  case $sa_val in
    *"$sa_q"* | *'\'*) return 1 ;;
  esac
  if [ "$sa_quoted" = no ]; then
    case $sa_val in
      *' '* | *"$TAB"*) return 1 ;;
    esac
  fi
  SA_VALUE=$sa_val
}

# unit_line_ok <line>: whether the script would write this line itself. With
# HELMCENTRAL_STATE_DIR set, any single state assignment is accepted, which is
# how a malformed state line is repaired, and a single SETTINGS_FILE only when
# it is the settings.yaml of the old or the new state dir.
unit_line_ok() {
  case $1 in
    Environment=PORT=8080 | "User=$SERVICE_USER" | "Group=$SERVICE_USER") return 0 ;;
  esac
  for ul_s in "$UNIT_STATE" "$UNIT_STATE_RAW" "$STATE_DIR"; do
    [ -n "$ul_s" ] || continue
    # A state value with a blank or a quote is a second assignment, not a path.
    case $ul_s in *[!A-Za-z0-9/._-]*) continue ;; esac
    case $1 in
      "Environment=HELMCENTRAL_STATE_DIR=$ul_s" | "Environment=SETTINGS_FILE=$ul_s/settings.yaml") return 0 ;;
    esac
  done
  [ -n "${HELMCENTRAL_STATE_DIR:-}" ] || return 1
  single_assign "$1" HELMCENTRAL_STATE_DIR && return 0
  if single_assign "$1" SETTINGS_FILE; then
    for ul_s in "$UNIT_STATE" "$UNIT_STATE_RAW" "$STATE_DIR"; do
      [ -n "$ul_s" ] || continue
      case $ul_s in *[!A-Za-z0-9/._-]*) continue ;; esac
      [ "$SA_VALUE" != "$ul_s/settings.yaml" ] || return 0
    done
  fi
  return 1
}

# check_unit: a unit edited by hand would be overwritten, so stop first and
# name each line. With HELMCENTRAL_STATE_DIR set, a line holding only the state
# dir is not compared (which is how a broken state line gets fixed), and one
# holding only SETTINGS_FILE is accepted when it names the old or the new state
# dir's settings.yaml. User and Group must be the user this run would use. Root
# where this run would use helmcentral, or the other way round, is a different
# story from an edit: an earlier run on a machine without useradd, or v0.70.0
# (which wrote helmcentral whether or not it could exist), left it there.
check_unit() {
  [ "$HAVE_UNIT" = yes ] || return 0
  cu_lines=$(unit_active | grep -E '^[[:space:]]*(Environment|EnvironmentFile|User|Group)[[:space:]]*=' || true)
  edited=
  ed_user=
  while IFS= read -r cu_l; do
    [ -n "$cu_l" ] || continue
    unit_line_ok "$cu_l" && continue
    case $SERVICE_USER:$cu_l in
      helmcentral:User=root | helmcentral:Group=root | root:User=helmcentral | root:Group=helmcentral) ed_user="$ed_user$cu_l$NL" ;;
      *) edited="$edited$cu_l$NL" ;;
    esac
  done <<EOF
$cu_lines
EOF
  edited=${edited%"$NL"}
  ed_user=${ed_user%"$NL"}
  cu_where="HELMCENTRAL_PREFIX=$PREFIX and HELMCENTRAL_STATE_DIR=$STATE_DIR set"
  if [ -z "$edited" ]; then
    [ -n "$ed_user" ] || return 0
    if [ "$SERVICE_USER" = root ]; then
      die "the installed service's unit ($UNIT_FILE) runs as helmcentral ($ed_user), but this machine has no useradd or adduser and no helmcentral user, so this run would run it as root. v0.70.0 and earlier wrote helmcentral in that case, and that service could never start. Create the helmcentral user, or delete $UNIT_FILE and run the script again with $cu_where to run as root."
    fi
    die "the installed service's unit ($UNIT_FILE) runs as root ($ed_user), but this run would run it as $SERVICE_USER and hand it the state folder. An earlier run on a machine without useradd or adduser wrote root. To move to $SERVICE_USER, delete $UNIT_FILE and run the script again with $cu_where."
  fi
  edited=${ed_user:+$ed_user$NL}$edited
  msg="the installed service's unit ($UNIT_FILE) has been edited by hand, and this script would overwrite it. These lines differ from what it writes:
$edited"
  case $edited in
    *=PORT=* | *\"PORT=* | *" PORT="*) msg="$msg
To change the port, put these two lines in $UNIT_DIR/helmcentral.service.d/override.conf, put Environment=PORT=8080 back in the unit, and run the script again:
  [Service]
  Environment=PORT=<the port you want>" ;;
  esac
  case $edited in
    *SETTINGS_FILE=*) msg="$msg
SETTINGS_FILE must be the settings.yaml in the state folder. This script points the service at $STATE_DIR/settings.yaml, so a settings file kept somewhere else would stop being read." ;;
  esac
  case $edited in
    *EnvironmentFile*) msg="$msg
Remove the EnvironmentFile line, since the unit this script writes has none, and run it again." ;;
  esac
  if [ -n "$(printf '%s\n' "$edited" | grep -Ev '=[[:space:]]*"?PORT=|^[[:space:]]*EnvironmentFile' || true)" ]; then
    msg="$msg
Restore the other lines to what the script writes, and run it again."
  fi
  die "$msg"
}

# unit_line <pattern> <setting> <variable>: sets LINE to the one uncommented
# line of the installed unit that matches, and dies if there is none or more
# than one, saying which variable to set instead (or $4, for more than one).
unit_line() {
  found=$(unit_active | grep -E -e "$1" || true)
  case $found in
    '') die "the installed service's unit ($UNIT_FILE) has no $2 line, so the install location cannot be read from it. Set $3." ;;
    *"$NL"*) die "the installed service's unit ($UNIT_FILE) has more than one $2 line, so the install location cannot be read from it. ${4:-Set $3.}" ;;
  esac
  LINE=$found
}

# resolve_locations: PREFIX and STATE_DIR from the environment, else from the
# installed service's unit (so a plain re-run does not move an install to an
# empty state dir), else the defaults.
resolve_locations() {
  UNIT_DIR=${HELMCENTRAL_UNIT_DIR:-/etc/systemd/system}
  UNIT_FILE=$UNIT_DIR/helmcentral.service
  PREFIX=${HELMCENTRAL_PREFIX:-}
  STATE_DIR=${HELMCENTRAL_STATE_DIR:-}
  UNIT_STATE=
  UNIT_STATE_RAW=
  HAVE_UNIT=no

  if [ "$WITH_SERVICE" = yes ]; then
    list_unit_dir
    check_dropins
    read_unit
  fi

  if [ "$HAVE_UNIT" = yes ]; then
    # The old state dir, from the one line that mentions it, quoted or not.
    ru_line=$(unit_active | grep -E "$STATE_LINE" || true)
    case $ru_line in
      *"$NL"*) ;;
      *)
        if single_assign "$ru_line" HELMCENTRAL_STATE_DIR; then
          UNIT_STATE_RAW=$SA_VALUE
          UNIT_STATE=$(strip_slashes "$SA_VALUE")
        fi ;;
    esac
    if [ -z "$STATE_DIR" ]; then
      unit_line "$STATE_LINE" HELMCENTRAL_STATE_DIR "HELMCENTRAL_STATE_DIR to the state folder" "Leave only one HELMCENTRAL_STATE_DIR line in the unit, as Environment=HELMCENTRAL_STATE_DIR=/path."
      # Setting the variable repairs a line that holds that one assignment; a
      # line holding more would only meet the next check, so restore it instead.
      if single_assign "$LINE" HELMCENTRAL_STATE_DIR; then
        ru_fix="Set HELMCENTRAL_STATE_DIR to the state folder."
      else
        ru_fix="Restore the line to the plain form Environment=HELMCENTRAL_STATE_DIR=/path."
      fi
      case $LINE in
        Environment=HELMCENTRAL_STATE_DIR=?*) STATE_DIR=${LINE#Environment=HELMCENTRAL_STATE_DIR=} ;;
        *) die "the installed service's state directory line ($LINE) is not in the plain form Environment=HELMCENTRAL_STATE_DIR=/path, so the install location cannot be read from it. $ru_fix" ;;
      esac
      case $STATE_DIR in
        *[!A-Za-z0-9/._-]*) die "the installed service's state directory ($STATE_DIR) has a quote, a space or another odd character in it, so the install location cannot be read from it. $ru_fix" ;;
      esac
      info "Keeping the state directory of the installed service: $STATE_DIR"
    fi
    if [ -z "$PREFIX" ]; then
      unit_line '^[[:space:]]*ExecStart[[:space:]]*=' ExecStart "HELMCENTRAL_PREFIX to the folder holding the binary"
      case $LINE in
        ExecStart=/*/helmcentral) PREFIX=${LINE#ExecStart=}; PREFIX=${PREFIX%/helmcentral} ;;
        *) die "the installed service's ExecStart ($LINE) is not a plain path ending in /helmcentral, so the install location cannot be read from it. Set HELMCENTRAL_PREFIX to the folder holding the binary." ;;
      esac
      info "Keeping the install directory of the installed service: $PREFIX"
    fi
  fi

  PREFIX=$(strip_slashes "${PREFIX:-/usr/local/bin}")
  STATE_DIR=$(strip_slashes "${STATE_DIR:-/var/lib/helmcentral}")

  [ "$GOOS" != linux ] || check_path_shape HELMCENTRAL_STATE_DIR "$STATE_DIR"
  if [ "$WITH_SERVICE" = yes ]; then
    check_path_shape HELMCENTRAL_PREFIX "$PREFIX"
    # The unit names PREFIX as given, so the service must reach it that way too;
    # check_prefix checks where it really is.
    check_hidden HELMCENTRAL_PREFIX "$PREFIX"
    check_hidden HELMCENTRAL_STATE_DIR "$STATE_DIR"
  fi
}

# get_privileges: SUDO is empty for root and "sudo" for anyone else, proved
# before anything else runs through it. A failing sudo reads as "not there" in
# the checks, and the reads of the installed unit go through it too.
get_privileges() {
  SUDO=""
  if [ "$(id -u)" -ne 0 ]; then
    if command -v sudo >/dev/null 2>&1; then
      SUDO="sudo"
      if [ "$WITH_SERVICE" = yes ]; then
        info "Reading the installed service and installing needs sudo."
      else
        info "Installing needs sudo."
      fi
      sudo true || die "sudo did not work, so nothing was changed"
    else
      die "run as root, or install sudo"
    fi
  fi
}

resolve_version() {
  VERSION="${HELMCENTRAL_VERSION:-}"
  if [ -z "$VERSION" ]; then
    info "Resolving latest release of $REPO..."
    VERSION=$(fetch_stdout "https://api.github.com/repos/$REPO/releases/latest" \
      | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' \
      | head -n 1)
    [ -n "$VERSION" ] || die "could not determine the latest release; set HELMCENTRAL_VERSION"
  fi
  # Archive names carry the bare semver, tags carry the leading v.
  BARE_VERSION="${VERSION#v}"

  BASE_URL="https://github.com/$REPO/releases/download/$VERSION"
  ARCHIVE="helmcentral_${BARE_VERSION}_${GOOS}_${GOARCH}.tar.gz"
  PLUGIN_BUNDLE="helmcentral-plugins-${BARE_VERSION}.tar.gz"
}

# checksum_entry <file name>: the hash checksums.txt lists for exactly that name.
checksum_entry() {
  awk -v f="$1" '$2 == f || $2 == "*" f { print $1; exit }' "$TMP/checksums.txt"
}

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    die "neither sha256sum nor shasum available to verify the download"
  fi
}

# verify <file name>: the downloaded file must match its checksums.txt entry.
verify() {
  expected=$(checksum_entry "$1")
  [ -n "$expected" ] || die "$1 missing from checksums.txt"
  actual=$(sha256_of "$TMP/$1")
  [ "$actual" = "$expected" ] || die "checksum mismatch for $1 (expected $expected, got $actual)"
}

# version_at_most <max>: 0 when the version being installed is <max> or older,
# 1 when newer, 2 when it is not MAJOR.MINOR.PATCH.
version_at_most() {
  awk -v v="$BARE_VERSION" -v max="$1" 'BEGIN {
    re = "^[0-9]+\\.[0-9]+\\.[0-9]+$"
    if (v !~ re) exit 2
    split(v, a, "."); split(max, b, ".")
    for (i = 1; i <= 3; i++) {
      if (a[i] + 0 < b[i] + 0) exit 0
      if (a[i] + 0 > b[i] + 0) exit 1
    }
    exit 0
  }'
}

# check_macos: dies when this Mac is too old for the version being installed.
# A version that is not MAJOR.MINOR.PATCH counts as new.
check_macos() {
  [ "$GOOS" = darwin ] || return 0
  if version_at_most "$LAST_BEFORE_MACOS_13"; then return 0; fi
  need sw_vers
  macos=$(sw_vers -productVersion) || die "could not read this Mac's macOS version"
  major=${macos%%.*}
  case $major in
    '' | *[!0-9]*) die "could not read this Mac's macOS version: '$macos'" ;;
  esac
  [ "$major" -ge 13 ] || die "Helmcentral $VERSION needs macOS 13 or newer, and this Mac has $macos. Update macOS, or set HELMCENTRAL_VERSION=v$LAST_BEFORE_MACOS_13"
}

# bundle_unlisted_ok: succeeds when the version predates checksums that list
# the plugin bundle, dies when the version is not MAJOR.MINOR.PATCH.
bundle_unlisted_ok() {
  rc=0
  version_at_most "$LAST_UNLISTED_BUNDLE" || rc=$?
  case $rc in
    0) return 0 ;;
    1) return 1 ;;
    *) die "cannot read '$VERSION' as a version number, so cannot tell whether $PLUGIN_BUNDLE should be in checksums.txt" ;;
  esac
}

download_and_verify() {
  info "Downloading $ARCHIVE ($VERSION)..."
  fetch "$BASE_URL/$ARCHIVE" "$TMP/$ARCHIVE" \
    || die "no release asset $ARCHIVE — check https://github.com/$REPO/releases"
  fetch "$BASE_URL/checksums.txt" "$TMP/checksums.txt" \
    || die "could not download checksums.txt; refusing to install an unverified binary"
  info "Downloading $PLUGIN_BUNDLE..."
  fetch "$BASE_URL/$PLUGIN_BUNDLE" "$TMP/$PLUGIN_BUNDLE" \
    || die "no release asset $PLUGIN_BUNDLE — the tide, weather, wave and warning widgets need it. Check https://github.com/$REPO/releases"

  info "Verifying checksums..."
  verify "$ARCHIVE"
  if [ -n "$(checksum_entry "$PLUGIN_BUNDLE")" ]; then
    verify "$PLUGIN_BUNDLE"
  elif bundle_unlisted_ok; then
    warn "$VERSION does not list $PLUGIN_BUNDLE in checksums.txt, so the plugin bundle is unverified"
  else
    die "$PLUGIN_BUNDLE missing from checksums.txt"
  fi

  tar -xzf "$TMP/$ARCHIVE" -C "$TMP"
  [ -f "$TMP/helmcentral" ] || die "archive did not contain a helmcentral binary"
}

install_binary() {
  info "Installing helmcentral to $PREFIX..."
  $SUDO mkdir -p "$PREFIX"
  $SUDO install -m 0755 "$TMP/helmcentral" "$PREFIX/helmcentral"
}

# decide_service_user: who the service runs as, and how to get that user. It
# changes nothing, so a later check can still stop the install first.
decide_service_user() {
  SERVICE_USER=helmcentral
  USER_ACTION=none
  if [ "$GOOS" = linux ]; then
    if id "$SERVICE_USER" >/dev/null 2>&1; then
      USER_ACTION=none
    elif command -v useradd >/dev/null 2>&1; then
      USER_ACTION=useradd
    elif command -v adduser >/dev/null 2>&1; then
      USER_ACTION=adduser
    else
      warn "no useradd/adduser found; the service will run as root"
      SERVICE_USER=root
    fi
  fi
}

# group_exists <name>
group_exists() {
  if command -v getent >/dev/null 2>&1; then
    getent group "$1" >/dev/null 2>&1
  else
    grep -q "^$1:" /etc/group
  fi
}

# create_service_user: makes the user decide_service_user chose, and its group.
# The group is made whether or not the user is there, because the chown names
# one, and the user joins it with --gid and -G since useradd --user-group fails
# when the group exists.
create_service_user() {
  [ "$GOOS" = linux ] && [ "$SERVICE_USER" != root ] || return 0
  if ! group_exists "$SERVICE_USER"; then
    info "Creating group '$SERVICE_USER'..."
    if command -v groupadd >/dev/null 2>&1; then
      $SUDO groupadd --system "$SERVICE_USER"
    else
      $SUDO addgroup -S "$SERVICE_USER"
    fi
  fi
  case $USER_ACTION in
    useradd)
      info "Creating system user '$SERVICE_USER'..."
      $SUDO useradd --system --gid "$SERVICE_USER" --home-dir "$STATE_DIR" --shell /usr/sbin/nologin "$SERVICE_USER"
      ;;
    adduser)
      info "Creating system user '$SERVICE_USER'..."
      $SUDO adduser -S -D -H -G "$SERVICE_USER" -h "$STATE_DIR" -s /sbin/nologin "$SERVICE_USER"
      ;;
  esac
}

prepare_state() {
  info "Preparing state directory $STATE_DIR..."
  $SUDO mkdir -p "$STATE_DIR/data" "$STATE_DIR/cache" "$STATE_DIR/plugins"

  # Never clobber an existing config on upgrade.
  if ! $SUDO test -f "$STATE_DIR/settings.yaml" && [ -f "$TMP/settings.example.yaml" ]; then
    $SUDO cp "$TMP/settings.example.yaml" "$STATE_DIR/settings.yaml"
    info "Seeded $STATE_DIR/settings.yaml from the example."
  fi

  # WASM is architecture-independent, so one bundle serves every platform.
  # These are the tide/weather/wave/warning providers; without them those
  # widgets have no data source.
  info "Installing reference plugins..."
  $SUDO tar -xzf "$TMP/$PLUGIN_BUNDLE" -C "$STATE_DIR/plugins"

  if [ "$GOOS" = linux ] && [ "$SERVICE_USER" != root ]; then
    $SUDO chown -R "$SERVICE_USER:$SERVICE_USER" "$STATE_DIR"
  fi
}

# render_unit: a copy of the shipped unit with this install's user and
# locations. The shipped file stays as it is.
render_unit() {
  shipped=$TMP/packaging/helmcentral.service
  [ -f "$shipped" ] || die "archive did not contain packaging/helmcentral.service"
  RENDERED=$TMP/helmcentral.service
  sed \
    -e "s|^User=.*|User=$SERVICE_USER|" \
    -e "s|^Group=.*|Group=$SERVICE_USER|" \
    -e "s|^WorkingDirectory=.*|WorkingDirectory=$STATE_DIR|" \
    -e "s|^Environment=HELMCENTRAL_STATE_DIR=.*|Environment=HELMCENTRAL_STATE_DIR=$STATE_DIR|" \
    -e "s|^Environment=SETTINGS_FILE=.*|Environment=SETTINGS_FILE=$STATE_DIR/settings.yaml|" \
    -e "s|^ReadWritePaths=.*|ReadWritePaths=$STATE_DIR|" \
    -e "s|^ExecStart=.*|ExecStart=$PREFIX/helmcentral|" \
    "$shipped" >"$RENDERED"
  # The unit shipped in the archive changed shape if any line did not take.
  for line in "User=$SERVICE_USER" "Group=$SERVICE_USER" "WorkingDirectory=$STATE_DIR" \
    "Environment=HELMCENTRAL_STATE_DIR=$STATE_DIR" "Environment=SETTINGS_FILE=$STATE_DIR/settings.yaml" \
    "ReadWritePaths=$STATE_DIR" "ExecStart=$PREFIX/helmcentral"; do
    grep -qxF -- "$line" "$RENDERED" || die "the unit in the archive has no line to set for '$line'"
  done
}

not_running() {
  warn "the service was installed but is not running."
  echo "  Check:      journalctl -u helmcentral -n 50" >&2
  exit 1
}

# install_service: installs the unit render_unit made, and restarts the service.
install_service() {
  if [ "$WITH_SERVICE" != yes ]; then
    started=skipped
    return 0
  fi

  info "Installing systemd unit..."
  $SUDO mkdir -p "$UNIT_DIR"
  $SUDO install -m 0644 "$RENDERED" "$UNIT_FILE"
  $SUDO systemctl daemon-reload
  $SUDO systemctl enable helmcentral
  # A unit that failed too often stays failed and refuses a restart until it
  # is reset. Resetting a unit that was never loaded fails, which is expected
  # and fine, so the result is ignored.
  $SUDO systemctl reset-failed helmcentral 2>/dev/null || true
  # Restart, not start: on an upgrade the old binary is still running.
  $SUDO systemctl restart helmcentral || not_running

  # Give it a moment to fail fast on a broken state dir rather than reporting
  # success for a unit that is already restarting.
  sleep 2
  if $SUDO systemctl is-active --quiet helmcentral; then
    started=yes
  else
    not_running
  fi
}

# service_port: the port systemd gives the service, drop-ins included.
service_port() {
  port=$($SUDO systemctl show -p Environment --value helmcentral | tr ' ' '\n' | sed -n 's/^"\{0,1\}PORT=\([0-9][0-9]*\)"\{0,1\}$/\1/p' | tail -n 1)
  port=${port:-8080}
}

report() {
  if [ "$started" = yes ]; then
    service_port
  else
    port="${PORT:-8080}"
  fi
  host=$(hostname 2>/dev/null || echo localhost)

  echo
  info "Helmcentral $VERSION installed."
  echo

  case "$started" in
    yes)
      echo "  Dashboard:  http://${host}:${port}/  (or http://<this-machine-ip>:${port}/)"
      echo "  Service:    systemctl status helmcentral"
      echo "  Logs:       journalctl -u helmcentral -f"
      ;;
    skipped)
      echo "  Run it:     HELMCENTRAL_STATE_DIR=$STATE_DIR SETTINGS_FILE=$STATE_DIR/settings.yaml $PREFIX/helmcentral"
      echo "  Dashboard:  http://localhost:${port}/"
      ;;
  esac

  cat <<EOF

  State dir:  $STATE_DIR
              Back up $STATE_DIR/data/secrets.key — without it the stored
              credentials cannot be recovered.

  First run:  Helmcentral searches your network for a SignalK server and
              offers what it finds. Open the dashboard to finish setup.

  SECURITY:   Helmcentral has a login, but it is off by default
              (auth.mode: none). Until you turn it on in Settings → Security,
              anyone on your network can control connected equipment. Use it
              on a trusted boat network only, and do not port-forward it to
              the internet, even with login on.
EOF
}

main() {
  REPO="${HELMCENTRAL_REPO:-gterrill/helmcentral}"

  # A normal user on Debian lacks these, and useradd lives there.
  extra_path=${HELMCENTRAL_EXTRA_PATH-/usr/sbin:/sbin}
  [ -z "$extra_path" ] || PATH=$PATH:$extra_path
  check_tools
  detect_platform
  get_privileges
  resolve_locations
  decide_service_user
  check_state_dir
  check_prefix
  check_unit
  resolve_version
  check_macos

  TMP=""
  trap cleanup EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  trap 'exit 129' HUP
  TMP=$(mktemp -d)

  download_and_verify
  # Render and check the unit before anything is installed or created, so an
  # archive with a bad unit changes nothing.
  if [ "$WITH_SERVICE" = yes ]; then
    render_unit
  fi
  create_service_user
  install_binary
  prepare_state
  install_service
  report
}

main "$@"
