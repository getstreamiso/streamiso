# StreamISO helpers.
#
#   make env            ask for each setting of .env.example and write .env
#   make env YES=1      same, without questions: take every default
#   make env KEY=value  use value as the default of that setting (e.g. SERVER_IP=10.0.0.5)
#
# Defaults, from first to last choice: KEY=value given to make, the value already in .env,
# a value detected on this machine (IP, Tailscale, free ports, CPU cores, Intel GPU, locale,
# time zone, media folders), the value in .env.example.
# Needs a POSIX shell: Linux, macOS, WSL, or Git Bash on Windows.

SHELL := /bin/sh
.DEFAULT_GOAL := help

# Settings named on the command line (make env SERVER_IP=...) become defaults.
ENV_KEYS := $(shell sed -n 's/^#\{0,1\}\([A-Z][A-Z0-9_]*\)=.*/\1/p' .env.example 2>/dev/null)
export CLI_KEYS := $(foreach k,$(ENV_KEYS),$(if $(filter command line,$(origin $(k))),$(k)))
$(foreach k,$(CLI_KEYS),$(eval export $(k)))
export YES

.PHONY: help env config

help:
	@echo "make env            ask for the settings and write .env (alias: make config)"
	@echo "make env YES=1      same, taking every default without asking"
	@echo "make env KEY=value  give a default, e.g. make env SERVER_IP=192.168.0.10 CATALOG_PORT=9000"

env config:
	@sh -c "$$CONFIGURE_SH"

# The script is kept with single "$" and handed to sh unexpanded.
define CONFIGURE
set -eu
EXAMPLE=.env.example
OUT=.env
[ -f "$EXAMPLE" ] || { echo "error: $EXAMPLE not found (run make from the project folder)" >&2; exit 1; }

interactive=1
if [ -n "${YES:-}" ] || [ ! -t 0 ]; then interactive=0; fi
if [ -t 1 ]; then
  B=$(printf '\033[1m'); D=$(printf '\033[2m'); Y=$(printf '\033[33m'); R=$(printf '\033[0m')
else
  B=; D=; Y=; R=
fi
CR=$(printf '\r')

case $(uname -s 2>/dev/null || echo unknown) in
  MINGW*|MSYS*|CYGWIN*) windows=1 ;;
  *) windows=0 ;;
esac
darwin=0; [ "$(uname -s 2>/dev/null)" = Darwin ] && darwin=1

note() { printf '  %s> %s%s\n' "$Y" "$*" "$R" >&2; }
has() { command -v "$1" >/dev/null 2>&1; }
in_list() { case " $2 " in *" $1 "*) return 0 ;; *) return 1 ;; esac; }

# --- Helpers for the defaults --------------------------------------------------

randpw() { LC_ALL=C tr -dc 'A-Za-z0-9' </dev/urandom 2>/dev/null | head -c "${1:-20}"; }

# Value of KEY in the current .env, quotes removed; fails if absent.
prev() {
  [ -f "$OUT" ] && grep -Eq "^$1=" "$OUT" || return 1
  v=$(grep -E "^$1=" "$OUT" | tail -n 1 | tr -d '\r')
  v=${v#*=}
  case $v in
    \'*\') v=${v#\'}; v=${v%\'} ;;
    \"*\") v=${v#\"}; v=${v%\"} ;;
  esac
  printf '%s' "$v"
}

# A folder as Docker on this OS wants it (D:/Media on Windows).
hostpath() { if [ $windows = 1 ] && has cygpath; then cygpath -m "$1"; else printf '%s' "$1"; fi; }

first_dir() {
  for d in "$@"; do
    if [ -d "$d" ]; then hostpath "$d"; return 0; fi
  done
  return 1
}

# netstat before lsof: BusyBox's lsof (Alpine) ignores its options and lists every open file, so every port
# looked taken.
port_busy() {
  if has ss; then ss -ltn "sport = :$1" 2>/dev/null | tail -n +2 | grep -q .
  elif has netstat; then netstat -an 2>/dev/null | grep -Eq "[.:]$1[[:space:]].*LISTEN"
  elif has lsof; then lsof -nP -iTCP:"$1" -sTCP:LISTEN -t 2>/dev/null | grep -q .
  else return 1
  fi
}

# The first free port from $1 on, other than $2. After 100 taken ports, $1 itself: the check is wrong somewhere.
free_port() {
  p=$1
  while port_busy "$p" || [ "$p" = "${2:-}" ]; do
    p=$((p + 1))
    if [ $((p - $1)) -gt 100 ]; then p=$1; [ "$p" != "${2:-}" ] || p=$((p + 1)); break; fi
  done
  [ "$p" = "$1" ] || note "port $1 is taken here, so $p is suggested"
  printf '%s' "$p"
}

cpus() { nproc 2>/dev/null || getconf _NPROCESSORS_ONLN 2>/dev/null || sysctl -n hw.ncpu 2>/dev/null || echo 0; }

timezone() {
  if [ -n "${TZ:-}" ]; then printf '%s' "${TZ#:}"
  elif [ -f /etc/timezone ]; then cat /etc/timezone
  else readlink /etc/localtime 2>/dev/null | sed 's|.*zoneinfo/||'
  fi
}

# Locale as xx_YY or xx, e.g. pt_BR; fails for C/POSIX.
locale_id() {
  l=${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}
  if [ -z "$l" ] && [ $darwin = 1 ]; then l=$(defaults read -g AppleLocale 2>/dev/null || true); fi
  l=${l%%.*}; l=${l%%@*}
  case $l in
    [a-z][a-z]_[A-Z][A-Z]|[a-z][a-z]) printf '%s' "$l" ;;
    *) return 1 ;;
  esac
}

# --- Detected defaults: detect_KEY prints the value; failing means "use .env.example" ---

detect_SERVER_IP() {
  ip=
  if [ $windows = 1 ]; then
    ip=127.0.0.1
    note "Windows: 127.0.0.1 serves this PC only; for a phone or TV see \"Running on Windows\" in the README"
  elif has ip; then
    ip=$(ip -4 route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -n 1)
  elif [ $darwin = 1 ]; then
    dev=$(route -n get default 2>/dev/null | awk '/interface:/ { print $2 }')
    ip=$(ipconfig getifaddr "${dev:-en0}" 2>/dev/null || true)
  fi
  [ -n "$ip" ] || ip=$(hostname -I 2>/dev/null | awk '{ print $1 }')
  ts=$(tailscale ip -4 2>/dev/null | head -n 1) || ts=
  if [ -n "$ts" ] && [ "$ts" != "$ip" ]; then
    note "Tailscale found ($ts): added so you can watch away from home"
    ip=${ip:+$ip,}$ts
  fi
  [ -n "$ip" ] && printf '%s' "$ip"
}

detect_DVD_DIR() {
  first_dir /srv/dvds /srv/dvd "$HOME/DVDs" "$HOME/Videos/DVDs" "$HOME/Movies/DVDs" /media/dvds /mnt/dvds || true
}
detect_CD_DIR() {
  first_dir /srv/cds /srv/cd "$HOME/CDs" "$HOME/Music/CDs" /media/cds /mnt/cds || true
}
detect_BLURAY_DIR() {
  first_dir /srv/blurays /srv/bluray "$HOME/Blu-ray" "$HOME/Videos/Blu-ray" "$HOME/Movies/Blu-ray" /media/blurays /mnt/blurays || true
}

detect_NEKO_PASSWORD() { randpw 20; }
detect_NEKO_ADMIN_PASSWORD() { randpw 24; }

detect_CATALOG_PORT() { free_port 8080; }
detect_NEKO_PORT() { free_port 8081 "$chosen_CATALOG_PORT"; }

# NTSC (30) in the Americas and East Asia, PAL (25) elsewhere.
detect_STREAM_FPS() {
  case $(timezone) in
    America/Argentina/*|America/Buenos_Aires|America/Montevideo|America/Asuncion) printf 25 ;;
    America/*|US/*|Canada/*|Brazil/*|Mexico/*|Asia/Tokyo|Japan|Asia/Seoul|ROK|Asia/Taipei|Asia/Manila|Pacific/Guam) printf 30 ;;
    ?*) printf 25 ;;
    *) return 1 ;;
  esac
}

# 1080p costs far more CPU than 720p (see .env.example).
detect_BLURAY_RESOLUTION() {
  n=$(cpus)
  if [ "$n" -ge 8 ]; then printf 1920x1080
  elif [ "$n" -ge 4 ]; then note "$n CPU threads here: 1280x720 for Blu-ray"; printf 1280x720
  else note "$n CPU threads here: Blu-ray kept at STREAM_RESOLUTION"; printf ''
  fi
}

# x264 gains little past 4 threads at these sizes; fewer on a smaller CPU.
detect_ENCODER_THREADS() {
  n=$(cpus)
  [ "$n" -ge 1 ] 2>/dev/null || return 1
  if [ "$n" -lt 4 ]; then note "$n CPU threads here: the encoder gets $n"; printf '%s' "$n"; else printf 4; fi
}

detect_DVD_MENU_LANGUAGE() { l=$(locale_id) && printf '%s' "${l%%_*}"; }

detect_TMDB_LANGUAGE() {
  l=$(locale_id) || return 1
  case $l in *_*) printf '%s-%s' "${l%%_*}" "${l#*_}" ;; *) return 1 ;; esac
}

# --- Checks --------------------------------------------------------------------

bad() { printf '  %s%s%s\n' "$Y" "$*" "$R" >&2; return 1; }
is_uint() { case $1 in ''|*[!0-9]*) return 1 ;; *) return 0 ;; esac; }
is_size() { case $1 in [1-9]*x[1-9]*) is_uint "${1%%x*}" && is_uint "${1#*x}" ;; *) return 1 ;; esac; }

valid() {
  key=$1; val=$2
  case $val in *\'*) bad "a value cannot contain a single quote (')"; return 1 ;; esac
  case $key in
    SERVER_IP)
      [ -n "$val" ] || { bad "required"; return 1; }
      case $val in *[[:space:]]*) bad "no spaces; separate several IPs with commas"; return 1 ;; esac ;;
    DVD_DIR|CD_DIR|BLURAY_DIR)
      [ -z "$val" ] || [ -d "$val" ] || { bad "folder not found: $val (leave it empty if you don't use it)"; return 1; } ;;
    NEKO_PASSWORD|NEKO_ADMIN_PASSWORD)
      [ -n "$val" ] || { bad "required"; return 1; } ;;
    CATALOG_PORT|NEKO_PORT)
      is_uint "$val" && [ "$val" -ge 1 ] && [ "$val" -le 65535 ] || { bad "a port from 1 to 65535"; return 1; }
      [ "$key" = CATALOG_PORT ] || [ "$val" != "$chosen_CATALOG_PORT" ] || { bad "must differ from CATALOG_PORT"; return 1; } ;;
    NEKO_PUBLIC_URL)
      case $val in ''|http://?*|https://?*) ;; *) bad "empty or an http(s):// URL"; return 1 ;; esac ;;
    STREAM_RESOLUTION)
      is_size "$val" || { bad "WIDTHxHEIGHT, e.g. 1024x576"; return 1; } ;;
    BLURAY_RESOLUTION)
      [ -z "$val" ] || is_size "$val" || { bad "empty or WIDTHxHEIGHT, e.g. 1920x1080"; return 1; } ;;
    STREAM_FPS)
      is_uint "$val" && [ "$val" -ge 1 ] && [ "$val" -le 120 ] || { bad "frames per second, e.g. 25 or 30"; return 1; } ;;
    *_BITRATE)
      is_uint "$val" && [ "$val" -gt 0 ] || { bad "kbit/s, a whole number"; return 1; } ;;
    ENCODER_THREADS)
      is_uint "$val" && [ "$val" -ge 1 ] && [ "$val" -le 64 ] || { bad "a number of threads, e.g. 4"; return 1; } ;;
    STREAM_KEYINT)
      [ -z "$val" ] || { is_uint "$val" && [ "$val" -ge 1 ]; } || { bad "empty or frames between keyframes, e.g. 60"; return 1; } ;;
    STREAM_H264_PROFILE)
      case $val in ''|constrained-baseline|main|high) ;; *) bad "empty, constrained-baseline, main or high"; return 1 ;; esac ;;
    DVD_DEINTERLACE)
      case $val in yadif|yadif2x|blend|bob|off) ;; *) bad "yadif, yadif2x, blend, bob or off"; return 1 ;; esac ;;
    DVD_*_LANGUAGE)
      case $val in ''|[a-z][a-z]) ;; *) bad "two lowercase letters (pt, en, es...) or empty"; return 1 ;; esac ;;
  esac
}

# Quoted when the value would otherwise be cut or interpolated by Compose.
fmt() {
  case $1 in
    *[[:space:]#\$\"\\]*) printf "'%s'" "$1" ;;
    *) printf '%s' "$1" ;;
  esac
}

# --- Main ------------------------------------------------------------------------

if [ $interactive = 1 ]; then
  printf '%sStreamISO settings%s\n' "$B" "$R"
  printf 'Enter keeps the value in [brackets], "-" leaves it empty, Ctrl+C quits without saving.\n'
  [ -f "$OUT" ] && printf 'The current %s gives the defaults; it is kept as %s.bak.\n' "$OUT" "$OUT"
fi

tmp=$(mktemp "./.env.XXXXXX")
trap 'rm -f "$tmp"' EXIT
trap 'echo; echo "Nothing saved." >&2; exit 130' INT TERM

started=0
done_keys=
while IFS= read -r line <&3 || [ -n "$line" ]; do
  line=${line%"$CR"}
  commented=0
  case $line in
    '# ---'*)
      started=1
      title=$(printf '%s' "$line" | sed 's/^# *-* *//; s/ *-*$//')
      [ $interactive = 1 ] && printf '\n%s== %s ==%s\n' "$B" "$title" "$R"
      printf '%s\n' "$line" >>"$tmp"; continue ;;
    '#'[A-Z]*=*) commented=1; line=${line#\#} ;;
    '#'*|'')
      [ $interactive = 1 ] && [ $started = 1 ] && [ -n "$line" ] && printf '%s%s%s\n' "$D" "$line" "$R"
      printf '%s\n' "$line" >>"$tmp"; continue ;;
    [A-Z]*=*) ;;
    *) printf '%s\n' "$line" >>"$tmp"; continue ;;
  esac

  key=${line%%=*}
  example=${line#*=}
  origin=
  if in_list "$key" "${CLI_KEYS:-}"; then
    eval "def=\${$key}"; origin="given to make"
  elif def=$(prev "$key"); then
    origin="from $OUT"
  elif has "detect_$key" && def=$("detect_$key"); then
    [ "$def" = "$example" ] || origin=detected
  else
    def=$example
  fi

  secret=0
  case $key in NEKO_PASSWORD|NEKO_ADMIN_PASSWORD|API_KEY) secret=1 ;; esac

  while :; do
    ans=
    if [ $interactive = 1 ]; then
      hint=
      [ -n "$origin" ] && hint=" $D($origin)$R"
      [ $secret = 1 ] && hint="$hint $D(\"random\" makes one)$R"
      printf '%s%s%s [%s]%s: ' "$B" "$key" "$R" "$def" "$hint"
      IFS= read -r ans || { echo; echo "Nothing saved." >&2; exit 1; }
      ans=$(printf '%s' "$ans" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')
    fi
    case $ans in
      '') val=$def ;;
      -) val= ;;
      random) if [ $secret = 1 ]; then val=$(randpw 24); else val=$ans; fi ;;
      *) val=$ans ;;
    esac
    valid "$key" "$val" && break
    [ $interactive = 1 ] || { echo "error: $key: invalid value '$val' (give it as make env $key=...)" >&2; exit 1; }
  done

  eval "chosen_$key=\$val"
  done_keys="$done_keys $key"
  [ $interactive = 1 ] || printf '%s=%s\n' "$key" "$val"
  if [ $commented = 1 ] && [ -z "$val" ]; then
    printf '#%s=\n' "$key" >>"$tmp"
  else
    printf '%s=%s\n' "$key" "$(fmt "$val")" >>"$tmp"
  fi
done 3<"$EXAMPLE"

# Settings of the old .env that .env.example does not have are kept.
if [ -f "$OUT" ]; then
  extra=$(grep -E '^[A-Za-z_][A-Za-z0-9_]*=' "$OUT" | tr -d '\r' | while IFS= read -r l; do
    in_list "${l%%=*}" "$done_keys" || printf '%s\n' "$l"
  done)
  if [ -n "$extra" ]; then
    printf '\n# --- Kept from the previous .env ----------------------------------------\n\n%s\n' "$extra" >>"$tmp"
    printf '\nKept from the previous %s (not in %s): %s\n' "$OUT" "$EXAMPLE" "$(printf '%s\n' "$extra" | cut -d= -f1 | tr '\n' ' ')"
  fi
  cp -p "$OUT" "$OUT.bak"
fi

chmod 600 "$tmp" 2>/dev/null || true
mv "$tmp" "$OUT"
trap - EXIT

ip=${chosen_SERVER_IP%%,*}
printf '\n%s%s written.%s Start (or apply changes) with:\n' "$B" "$OUT" "$R"
printf '  docker compose up -d --build\n'
printf 'then open http://%s:%s\n' "$ip" "$chosen_CATALOG_PORT"
endef
export CONFIGURE_SH = $(value CONFIGURE)
