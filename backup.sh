#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
umask 077
out="/var/backups/duo2-$(date +%Y%m%d-%H%M%S).tar.gz"
mkdir -p /var/backups
# Wait for jobs to finish before invoking.
docker compose stop
trap 'docker compose start' EXIT
tar -czf "$out" -C /var/lib duo2 -C "$PWD" .env compose.yaml
echo "Конфиденциальная копия с ключами и сессиями: $out"
