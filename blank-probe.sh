#!/usr/bin/env bash
# Starts the packed Meld once per setting and counts the colours of a screen capture.
set -uo pipefail
mkdir -p shots bin && tar -xzf meld-linux-x86_64.tar.gz -C bin
export MELD="$PWD/bin/Meld" SHOTS="$PWD/shots" LIBGL_ALWAYS_SOFTWARE=1 MELD_DEBUG_LOG=1
cat >run-one.sh <<'ONE'
name=$1 shot=$2; shift 2
env "$@" "$MELD" >"$SHOTS/$name.log" 2>&1 & pid=$!
sleep 30
timeout 20 $shot "$SHOTS/$name.png"
alive=yes; kill -0 $pid 2>/dev/null || alive=no
kill $pid 2>/dev/null; sleep 1; kill -9 $pid 2>/dev/null; pkill -9 WebKit
welcome=no; grep -qs 'Welcome!' "$XDG_CACHE_HOME"/Meld/logs/*.log && welcome=yes
colours=$(magick "$SHOTS/$name.png" -format %k info: 2>/dev/null || echo none)
echo "RESULT $name colours=$colours welcome=$welcome alive=$alive"
ONE
cat >sway.conf <<'CONF'
output HEADLESS-1 mode 1600x928
default_border none
CONF
one() {
  local where=$1 name=$1-$2; shift 2
  export HOME=$(mktemp -d); export XDG_CONFIG_HOME=$HOME/c XDG_CACHE_HOME=$HOME/k XDG_DATA_HOME=$HOME/d XDG_RUNTIME_DIR=$HOME/r
  mkdir -m 700 "$XDG_RUNTIME_DIR"
  if [[ $where == x11 ]]; then
    dbus-run-session -- xvfb-run -a -s '-screen 0 1600x928x24' bash run-one.sh "$name" 'magick import -window root' "$@"
  else
    dbus-run-session -- bash -c '
      WLR_BACKENDS=headless WLR_LIBINPUT_NO_DEVICES=1 WLR_RENDERER_ALLOW_SOFTWARE=1 sway --unsupported-gpu -c sway.conf >"$SHOTS/$1.sway.log" 2>&1 & s=$!
      sleep 4; export WAYLAND_DISPLAY=$(cd "$XDG_RUNTIME_DIR"; ls -d wayland-? | head -1) XDG_SESSION_TYPE=wayland
      bash run-one.sh "$1" grim "${@:2}"; kill $s' _ "$name" "$@"
  fi 2>&1 | grep RESULT || echo "RESULT $name did not run"
}
D=WEBKIT_DISABLE_DMABUF_RENDERER
for w in wayland; do
  one $w asreleased NOTHING=1
  one $w dmabufon $D=0
  one $w forceshm $D=0 WEBKIT_DMABUF_RENDERER_FORCE_SHM=1
  one $w wowdebug WAYLAND_DEBUG=1
  one $w gdkgl $D=0 GDK_GL=always
  one $w nocomp $D=1 WEBKIT_DISABLE_COMPOSITING_MODE=1
done
