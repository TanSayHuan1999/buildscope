
## Stage 4 — DEPLOYED 2026-12-01 ~20:04 SGT

Live at https://buildscope.eveningstack.com (5th VPS tenant, 127.0.0.1:8084,
Caddy automatic HTTPS). No-rebuild route per DEPLOY.md; DNS added by Say Huan
from his phone earlier the same day. First sync: 32 runs across the 5 real
repos (settle 5, slotwise 6, relayhook 3, doclens 8, pg-lens-mcp 10),
0 log errors; SAMPLE demo/webshop seeded with its 7 classified failures.

### Bug found during deploy: compose password merge
First `up` left the app in a restart loop — "password authentication failed
for user buildscope". Server-side diagnosis (lengths/verdicts only, never the
secret): merged `docker compose config` resolved the app's DATABASE_URL
password to the 48-char .env value, but the db's POSTGRES_PASSWORD to the
base file's 10-char local-dev value — the override's db `environment:` entry
did not win the merge on the server's compose (v5.8.1). Fix (commit fe7551b):
POSTGRES_PASSWORD now has a single definition in the base compose as
${DB_PASSWORD:-buildscope} (local default preserved); the override's db
environment block was removed. Verified CONFIG_OK on the server before
recreating the stack (down -v; the DB held no real data yet).

### Remaining (optional, Say Huan's steps)
- Fine-grained read-only GitHub PAT into /srv/buildscope/env (sync currently
  runs unauthenticated — fine for a daily sync of 5 small repos).
- GitHub pin trade if he wants buildscope on the profile (pins are full 6/6).
- Demo video: record against the live site (his call on 1 Dec: wait until live).
