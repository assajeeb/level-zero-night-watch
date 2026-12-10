# VPS deployment (no Docker)

Night Watch is fully self-contained on the host and easy to remove:

| Piece | Where | Remove with |
|---|---|---|
| Binary + env + uninstall script | `/opt/nightwatch/` | `uninstall.sh` |
| systemd unit (800 MB / 1.5 CPU cap, GOMEMLIMIT 600 MiB, hardened) | `/etc/systemd/system/nightwatch.service` | `uninstall.sh` |
| Caddy site (imported) | `/etc/caddy/nightwatch.caddy` + one `import` line | `uninstall.sh` |
| PostgreSQL 16 (localhost only) DB `nightwatch` | `/etc/postgresql/16/main/conf.d/nightwatch.conf` | `uninstall.sh`, then `apt purge postgresql-16 postgresql-common` |

- App listens on `127.0.0.1:9470` only; Caddy terminates HTTPS and strips `Server` headers.
- Redeploy: `deploy/vps/deploy.sh <ssh-host>` (tests, build, upload, restart, health check).
- Remove everything: `ssh <host> /opt/nightwatch/uninstall.sh`.
