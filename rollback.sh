#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")"
export XDG_RUNTIME_DIR=/run/user/0 DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/0/bus
docker compose down
systemctl enable --now nginx
systemctl --user enable --now duo
if [[ -f /var/lib/duo2/old-timer ]];then systemctl enable --now certbot.timer;fi
echo 'Старый Duo запущен. Данные Duo 2.0 сохранены отдельно.'
