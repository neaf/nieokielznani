#!/bin/bash
# Paste into EC2 "User data" when launching an Amazon Linux 2023 instance (x86_64 or arm64).
set -euo pipefail
useradd -r -s /sbin/nologin booking || true
useradd -r -d /var/lib/caddy -s /sbin/nologin caddy || true
ARCH=$(uname -m | sed "s/x86_64/amd64/; s/aarch64/arm64/")
curl -fsSL "https://caddyserver.com/api/download?os=linux&arch=$ARCH" -o /usr/local/bin/caddy
chmod 755 /usr/local/bin/caddy
mkdir -p /etc/caddy
mkdir -p /opt/booking
chown booking:booking /opt/booking

cat > /etc/systemd/system/booking.service <<'UNIT'
[Unit]
Description=Nieokielznani booking
After=network-online.target
Wants=network-online.target

[Service]
User=booking
WorkingDirectory=/opt/booking
EnvironmentFile=/opt/booking/.env
ExecStart=/opt/booking/booking
Restart=always
RestartSec=2
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
UNIT

cat > /etc/caddy/Caddyfile <<'CADDY'
booking.nieokielznani.pl {
	encode gzip
	reverse_proxy 127.0.0.1:8080
}
CADDY

cat > /etc/systemd/system/caddy.service <<'UNIT'
[Unit]
Description=Caddy
After=network-online.target
Wants=network-online.target

[Service]
User=caddy
StateDirectory=caddy
Environment=XDG_DATA_HOME=/var/lib/caddy XDG_CONFIG_HOME=/var/lib/caddy/config
ExecStart=/usr/local/bin/caddy run --config /etc/caddy/Caddyfile
ExecReload=/usr/local/bin/caddy reload --config /etc/caddy/Caddyfile
AmbientCapabilities=CAP_NET_BIND_SERVICE
Restart=on-failure
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
UNIT

systemctl daemon-reload
systemctl enable booking
systemctl enable --now caddy
