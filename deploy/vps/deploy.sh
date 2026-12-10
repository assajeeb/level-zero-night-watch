#!/bin/sh
# Build and roll out a new binary to the VPS (ssh host alias as $1, default <ssh-host>).
# Sessions survive the restart: they are restored from Postgres on startup.
set -eu
HOST=${1:-<ssh-host>}
cd "$(dirname "$0")/../.."
go test ./... >/dev/null
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /tmp/nightwatch-linux ./cmd/server
scp -q /tmp/nightwatch-linux "$HOST":/root/nightwatch.new
ssh "$HOST" 'set -e
install -m 755 /root/nightwatch.new /opt/nightwatch/bin/nightwatch && rm /root/nightwatch.new
systemctl restart nightwatch
for i in 1 2 3 4 5 6 7 8 9 10; do curl -sf http://127.0.0.1:9470/health >/dev/null && break; sleep 1; done
systemctl is-active nightwatch; curl -s http://127.0.0.1:9470/health; echo'
