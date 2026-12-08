#!/usr/bin/env bash
# Runs ON the VPS (called by CI's SSH deploy step). Zero-downtime: caddy+web up, then one-shot scraper.
set -euo pipefail
cd /opt/video-aggregator
TAG="${TAG:-latest}"
[ -f .env ] || cp .env.example .env
sed -i "s/^TAG=.*/TAG=${TAG}/" .env
# load .env vars for compose
set -a; . ./.env; set +a
docker compose pull || true
docker compose up -d caddy web
# one-shot scraper (profile), then destroyed to free memory
docker compose run --rm scraper || echo "scraper run logged"
docker image prune -f || true
echo "deploy complete: TAG=${TAG}"
