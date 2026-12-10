#!/bin/sh
# Removes Night Watch from this host without touching anything else.
set -eu
systemctl disable --now nightwatch.service || true
rm -f /etc/systemd/system/nightwatch.service
systemctl daemon-reload
if grep -q '^import /etc/caddy/nightwatch.caddy$' /etc/caddy/Caddyfile; then
	sed -i '\#^import /etc/caddy/nightwatch.caddy$#d' /etc/caddy/Caddyfile
fi
rm -f /etc/caddy/nightwatch.caddy
caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile && systemctl reload caddy
sudo -u postgres psql -qc 'DROP DATABASE IF EXISTS nightwatch' || true
sudo -u postgres psql -qc 'DROP ROLE IF EXISTS nightwatch' || true
rm -f /etc/postgresql/16/main/conf.d/nightwatch.conf
userdel nightwatch 2>/dev/null || true
rm -rf /opt/nightwatch
echo "Night Watch removed. To remove PostgreSQL too: apt purge postgresql-16 postgresql-common"
