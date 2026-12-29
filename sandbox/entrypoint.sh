#!/usr/bin/env bash
# sandbox entrypoint — fail-closed routing through gateway, prepares the
# pentester workspace and desktop shortcuts, then hands off to supervisord to
# keep Xtigervnc, XFCE, and websockify alive with automatic restart and clean
# signal propagation. Runs as root for route/filesystem setup; supervisord
# drops all desktop/VNC processes to UID 1000 (pentester).
set -euo pipefail
IFS=$'\n\t'

GATEWAY_GW="172.20.0.2"

echo "[sandbox] routing external traffic through gateway (${GATEWAY_GW})..."
ip route replace default via "${GATEWAY_GW}"
echo "[sandbox] default gateway → ${GATEWAY_GW} (fail-closed)"

# Ensure /dev/net/tun exists so openvpn can open a TUN device for VPN tunnels.
# Non-fatal when CAP_MKNOD is not granted.
if [ ! -c /dev/net/tun ]; then
  mkdir -p /dev/net
  if mknod /dev/net/tun c 10 200 2>/dev/null; then
    chmod 0666 /dev/net/tun
    echo "[sandbox] /dev/net/tun created (VPN-ready)"
  else
    echo "[sandbox] WARNING: /dev/net/tun unavailable (no CAP_MKNOD) — openvpn tunnels disabled" >&2
  fi
else
  echo "[sandbox] /dev/net/tun already exists (VPN-ready)"
fi

# XDG_RUNTIME_DIR is required by dbus/XFCE for session runtime sockets.
mkdir -p /run/user/1000
chown 1000:1000 /run/user/1000
chmod 0700 /run/user/1000

echo "[sandbox] preparing workspace and host bridge..."
mkdir -p /workspace
chown -R 1000:1000 /workspace 2>/dev/null || true
chmod 775 /workspace 2>/dev/null || true
ln -sfn /workspace /home/pentester/workspace

mkdir -p /home/pentester/.vnc /home/pentester/Desktop
touch /home/pentester/.hushlogin

# Symlink wordlists, seclists, exploits, webshells, payloads, and toolkits into user home.
if [ -d /usr/share/seclists ]; then ln -sfn /usr/share/seclists /home/pentester/seclists; fi
if [ -d /usr/share/wordlists ]; then ln -sfn /usr/share/wordlists /home/pentester/wordlists_system; fi
if [ -d /usr/share/exploitdb ]; then ln -sfn /usr/share/exploitdb /home/pentester/exploitdb; fi
if [ -d /usr/share/webshells ]; then ln -sfn /usr/share/webshells /home/pentester/webshells; fi
if [ -d /opt/PayloadsAllTheThings ]; then ln -sfn /opt/PayloadsAllTheThings /home/pentester/payloadsallthethings; fi
if [ -d /usr/share/peass ]; then ln -sfn /usr/share/peass /home/pentester/privesc_peass; fi
if [ -d /usr/share/windows-resources ]; then ln -sfn /usr/share/windows-resources /home/pentester/windows_resources; fi
if [ -d /usr/share/nishang ]; then ln -sfn /usr/share/nishang /home/pentester/nishang; fi
if [ -d /usr/share/metasploit-framework ]; then ln -sfn /usr/share/metasploit-framework /home/pentester/metasploit; fi
if [ -d /payloads ]; then ln -sfn /payloads /home/pentester/payloads_mounted; fi
if [ -d /wordlists ]; then ln -sfn /wordlists /home/pentester/wordlists_mounted; fi

echo "[sandbox] setting up desktop launchers & resource shortcuts..."
if [ -d /usr/share/yummi/desktop ]; then
  cp -f /usr/share/yummi/desktop/*.desktop /home/pentester/Desktop/ 2>/dev/null || true
fi
chmod +x /home/pentester/Desktop/*.desktop 2>/dev/null || true

if [ -d /workspace ]; then ln -sfn /workspace /home/pentester/Desktop/Workspace; fi
if [ -d /opt/PayloadsAllTheThings ]; then ln -sfn /opt/PayloadsAllTheThings /home/pentester/Desktop/PayloadsAllTheThings; fi
if [ -d /usr/share/seclists ]; then ln -sfn /usr/share/seclists /home/pentester/Desktop/SecLists; fi
if [ -d /usr/share/wordlists ]; then ln -sfn /usr/share/wordlists /home/pentester/Desktop/Wordlists; fi
if [ -d /usr/share/exploitdb ]; then ln -sfn /usr/share/exploitdb /home/pentester/Desktop/ExploitDB; fi
if [ -d /usr/share/nishang ]; then ln -sfn /usr/share/nishang /home/pentester/Desktop/Nishang; fi

# Pre-populate default XFCE panel configuration to suppress the first-run prompt.
mkdir -p /home/pentester/.config/xfce4/xfconf/xfce-perchannel-xml
if [ -f /etc/xdg/xfce4/panel/default.xml ] && [ ! -f /home/pentester/.config/xfce4/xfconf/xfce-perchannel-xml/xfce4-panel.xml ]; then
  cp /etc/xdg/xfce4/panel/default.xml /home/pentester/.config/xfce4/xfconf/xfce-perchannel-xml/xfce4-panel.xml 2>/dev/null || true
fi

chown -R 1000:1000 /home/pentester

echo "[sandbox] starting supervised desktop stack (Xtigervnc + XFCE + websockify)..."
echo "[sandbox] ready — $(nmap --version 2>&1 | head -1)"

# Strip web-search credentials from the desktop/supervisord process tree so
# operator desktop shells and GUI apps do not inherit provider keys.
unset YUMMI_WEB_SEARCH_API_KEY

exec /usr/bin/supervisord -n -c /etc/supervisor/conf.d/yummi-desktop.conf
