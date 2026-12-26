#!/usr/bin/env bash
set -euo pipefail

DISPLAY_NUM="${DISPLAY_NUM:-1}"
export DISPLAY=":${DISPLAY_NUM}"
export XDG_RUNTIME_DIR="/run/user/1000"

# Wait for Xtigervnc to expose its X11 socket before launching D-Bus or XFCE.
for _ in $(seq 1 30); do
  if [ -e "/tmp/.X11-unix/X${DISPLAY_NUM}" ]; then
    break
  fi
  sleep 0.5
done

if [ ! -e "/tmp/.X11-unix/X${DISPLAY_NUM}" ]; then
  echo "[xfce] X11 socket /tmp/.X11-unix/X${DISPLAY_NUM} not ready" >&2
  exit 1
fi

# Run XFCE inside dbus-run-session so dbus-daemon shares the exact lifetime of
# xfce4-session and never leaks orphaned daemons across restarts.
exec dbus-run-session -- bash -c '
  xset -dpms s off s noblank 2>/dev/null || true

  (
    for _ in $(seq 1 30); do
      if xrandr -q >/dev/null 2>&1; then
        xfconf-query -c xfce4-desktop -p /backdrop/screen0/monitorVNC-0/workspace0/last-image -n -t string -s /usr/share/backgrounds/yummi/wallpaper.png 2>/dev/null || true
        xfconf-query -c xfce4-desktop -p /backdrop/screen0/monitorVNC-0/workspace0/image-style -n -t int -s 5 2>/dev/null || true
        xfconf-query -c xfce4-screensaver -p /saver/enabled -n -t bool -s false 2>/dev/null || true
        xfconf-query -c xfce4-screensaver -p /lock/enabled -n -t bool -s false 2>/dev/null || true
        xfconf-query -c xfce4-power-manager -p /xfce4-power-manager/blank-on-ac -n -t int -s 0 2>/dev/null || true
        xfconf-query -c xfce4-power-manager -p /xfce4-power-manager/dpms-enabled -n -t bool -s false 2>/dev/null || true
        xfdesktop --reload >/dev/null 2>&1 || true
        break
      fi
      sleep 1
    done
  ) &

  exec xfce4-session
'
