#!/usr/bin/env bash
# Run only on an isolated test display. X11 uses Openbox. Wayland uses a
# nested Weston compositor with Xvfb acting solely as the virtual monitor.
set -euo pipefail
cd "$(dirname "$0")/.."

backend=${1:-x11}
scale=${2:-1}
target=${3:-src-tauri/target/release/ar-observer}
case "$backend/$scale" in
  x11/1|x11/2|wayland/1|wayland/2) ;;
  *) echo 'Usage: desktop.sh {x11|wayland} {1|2} [probe|EXECUTABLE]' >&2; exit 2 ;;
esac

# Optional unprivileged extraction of the distribution's desktop tools.
if [[ -d .tools/desktop/usr ]]; then
  export LOCAL="$PWD/.tools/desktop/usr"
  lib="$LOCAL/lib/x86_64-linux-gnu"
  export LD_LIBRARY_PATH="$lib:$lib/weston"
  export PATH="$LOCAL/bin:$PATH"
  export XDG_DATA_DIRS="$LOCAL/share:/usr/local/share:/usr/share"
  export WESTON_DATA_DIR="$LOCAL/share/weston"
  export WESTON_MODULE_MAP="x11-backend.so=$lib/libweston-13/x11-backend.so;desktop-shell.so=$lib/weston/desktop-shell.so;weston-desktop-shell=$LOCAL/libexec/weston-desktop-shell;weston-keyboard=$LOCAL/libexec/weston-keyboard"
else
  export LOCAL=/usr
fi

export AUDIT_SCALE="$scale" WEBKIT_DISABLE_DMABUF_RENDERER=1
export CARGO_BUILD_JOBS=${CARGO_BUILD_JOBS:-4}
exec xvfb-run -a -s "-screen 0 $((1920*scale))x$((1250*scale))x24" \
  dbus-run-session -- node audit/windows.mjs "$backend" "$target"
