#!/usr/bin/env bash
set -euo pipefail

# xvfb-run owns the display. This subshell owns the actual Meld PID.
if [[ ${1:-} == desktop ]]; then
    build/bin/Meld >"$smoke_out/desktop.log" 2>&1 &
    pid=$!
    trap 'kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true' EXIT

    loaded=false
    for ((attempt = 0; attempt < 30; attempt++)); do
        if ! kill -0 "$pid"; then
            break
        fi
        if grep -Fqs 'Welcome! RMB orbit' "$XDG_CACHE_HOME"/Meld/logs/*.log; then
            loaded=true
            break
        fi
        sleep 1
    done

    # Capture the desktop even if the loading assertion fails. WebKit's pixels
    # are diagnostic, since software GL may load the page without painting it.
    sleep 6
    timeout 10s import -window root "$smoke_out/desktop.png"
    if ! "$loaded"; then
        echo 'Meld did not log that its frontend mounted' >&2
        exit 1
    fi
    kill -0 "$pid"
    echo 'Meld desktop mounted its frontend and stayed alive'
    exit
fi

export smoke_out="$PWD/build/linux-smoke"
mkdir -p "$smoke_out"
scratch=$(mktemp -d)
server_pid=
trap '
    if [[ -n $server_pid ]]; then
        kill "$server_pid" 2>/dev/null || true
        wait "$server_pid" 2>/dev/null || true
    fi
    rm -rf "$scratch"
' EXIT

export HOME="$scratch/home" XDG_CONFIG_HOME="$scratch/config" XDG_CACHE_HOME="$scratch/cache"
export XDG_DATA_HOME="$scratch/data" XDG_STATE_HOME="$scratch/state" XDG_RUNTIME_DIR="$scratch/runtime"
mkdir -p "$HOME"
mkdir -m 700 "$XDG_RUNTIME_DIR"
export MELD_DEBUG_LOG=1 LIBGL_ALWAYS_SOFTWARE=1
export MELD_LYRACORE_URL=http://127.0.0.1:1 MELD_LYRACORE_DATABASE=lyracore
export MELD_LYRACORE_TOKEN_FILE="$scratch/realm.token"
printf '%s\n' 'smoke-test-token' >"$MELD_LYRACORE_TOKEN_FILE"
python3 - <<'PY'
import errno
import socket

with socket.socket() as sock:
    sock.settimeout(1)
    if sock.connect_ex(("127.0.0.1", 1)) != errno.ECONNREFUSED:
        raise SystemExit("Expected the Realm port to refuse connections")
PY

desktop_status=0
WEBKIT_DISABLE_DMABUF_RENDERER=1 dbus-run-session -- xvfb-run -a -s '-screen 0 1600x900x24' bash "$0" desktop || desktop_status=$?
for log in "$XDG_CACHE_HOME"/Meld/logs/*.log; do
    if [[ -f $log ]]; then
        cp "$log" "$smoke_out/desktop-session.log"
    fi
done

# The Wails server defaults to localhost. Run the probe against this binary
# explicitly so the runner cannot start a Vite dev server as a fallback.
export WAILS_SERVER_HOST=localhost
export MELD_URL='http://localhost:34115/?nosave&nosession&defaults'
build/bin/Meld-page >"$smoke_out/server.log" 2>&1 &
server_pid=$!
for ((attempt = 0; attempt < 20; attempt++)); do
    kill -0 "$server_pid"
    if curl --fail --silent --max-time 1 http://localhost:34115/meld/backend.js >"$scratch/backend.js"; then
        break
    fi
    sleep 1
done
grep -Fx 'window.__meldServerMode = true' "$scratch/backend.js"
# The probe gives Chrome 10 seconds to start. In a new home folder its first start also builds the font cache.
timeout 60s google-chrome --headless=new --user-data-dir="$scratch/warm-chrome" --dump-dom about:blank >/dev/null 2>&1 || true
probe_status=0
PROBE_TIMEOUT=60 timeout 120s bun frontend/probes/run.mjs --page-only scripts/linux-server-smoke.js --shot "$smoke_out" \
    2>&1 | tee "$smoke_out/probe.log" || probe_status=$?
if [[ ! -s $smoke_out/linux-server-smoke.png ]]; then
    # If the runner lost Chrome, capture the page in a fresh headless instance.
    timeout 20s google-chrome --headless=new --use-angle=swiftshader --enable-unsafe-swiftshader \
        --user-data-dir="$scratch/diagnostic-chrome" --window-size=1400,900 \
        --timeout=10000 --screenshot="$smoke_out/browser-diagnostic.png" "$MELD_URL" \
        >"$smoke_out/browser-diagnostic.log" 2>&1 || true
fi
# The picture is for people. A slow runner must not fail the build over it.
if ((probe_status != 0)) || [[ ! -s $smoke_out/linux-server-smoke.png ]]; then
    echo "::warning::The browser probe took no picture (status $probe_status)"
fi
kill -0 "$server_pid"
exit "$desktop_status"
