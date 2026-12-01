# Deploying buildscope on vps-1 — WITHOUT a rebuild

buildscope becomes the **fifth tenant** on vps-1 (Hetzner CX23,
5.222.0.70) at https://buildscope.eveningstack.com → 127.0.0.1:8084.

**Do NOT redeploy the cloud-init bootstrap for this.** A rebuild
wipes every tenant's database and deletes `/srv/doclens/env` (the
Gemini key, which exists nowhere else). This runbook adds the tenant
surgically over SSH instead: the other four apps, their data, and the
doclens key are untouched throughout.

Everything runs from Say Huan's Mac, in the same session as the
pending doclens fix deploy. The `deploy` user has NOPASSWD sudo and
docker access (both granted by cloud-init v7), so every step below
works over the one SSH connection.

## Steps reserved for Say Huan (before or during the session)

1. **Porkbun**: add A record `buildscope` → `5.222.0.70`, TTL 600
   (same as the existing five subdomains).
2. **GitHub**: create a fine-grained personal access token —
   public-repo read only (Contents: read is enough for the Actions
   API on public repos) — named e.g. `buildscope-vps`. It is written
   to `/srv/buildscope/env` during the session by file transfer,
   never typed into a terminal prompt and never sent through chat.
   (Optional at first: without it, sync runs unauthenticated at
   60 requests/hour — enough for a daily sync of five small repos.)

## Runbook (SSH session from the Mac)

```bash
ssh -i ~/Downloads/vps-deploy-key deploy@5.222.0.70

# 1. Clone the stack (public repo, anonymous clone is fine)
git clone https://github.com/TanSayHuan1999/buildscope.git /srv/buildscope
cd /srv/buildscope

# 2. Secrets: random DB password + the (initially empty) token file
printf 'DB_PASSWORD=%s\n' "$(openssl rand -hex 24)" > .env
chmod 600 .env
touch env && chmod 600 env        # GITHUB_TOKEN lands here, step 5

# 3. Bring the stack up (db + app on 127.0.0.1:8084)
docker compose -f docker-compose.yml -f docker-compose.server.yml up -d --build
curl -s localhost:8084/healthz    # {"ok":true}

# 4. Route the subdomain (Caddy picks up a certificate automatically
#    once DNS resolves)
sudo tee -a /etc/caddy/Caddyfile > /dev/null <<'EOF'

buildscope.eveningstack.com {
    reverse_proxy 127.0.0.1:8084
}
EOF
sudo caddy validate --config /etc/caddy/Caddyfile
sudo systemctl reload caddy

# 5. (Say Huan) drop the PAT into /srv/buildscope/env as
#    GITHUB_TOKEN=... using the file-transfer route, then:
docker compose -f docker-compose.yml -f docker-compose.server.yml up -d

# 6. First data: seed the SAMPLE dataset, then sync the real repos
docker compose -f docker-compose.yml -f docker-compose.server.yml exec app /buildscope seed-sample
curl -s -X POST localhost:8084/api/sync

# 7. Verify from the outside (after DNS propagates)
curl -s https://buildscope.eveningstack.com/healthz
# Open https://buildscope.eveningstack.com — dashboard lists the five
# real repos plus demo/webshop badged SAMPLE.
```

## Rollback

```bash
cd /srv/buildscope
docker compose -f docker-compose.yml -f docker-compose.server.yml down
# remove the buildscope block from /etc/caddy/Caddyfile, then
sudo systemctl reload caddy
```

Removing the tenant touches nothing else on the box.

## Notes

- The eval corpus is embedded in the binary (`//go:embed`), which is
  why `seed-sample` works inside the container with no repo checkout.
- Updates after deploy: `cd /srv/buildscope && git pull && docker
  compose -f docker-compose.yml -f docker-compose.server.yml up -d
  --build` — the DB volume and both secret files persist.
- The landing page at eveningstack.com lists the portfolio projects;
  adding a buildscope card there is a separate small edit (static
  file in /srv/landing) — optional, same session.
