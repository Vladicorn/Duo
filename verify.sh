#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")"
domain=$(sed -n 's/^DOMAIN=//p' .env)
docker compose config -q
docker compose ps
ready=no
for i in {1..25};do
 code=$(curl --noproxy '*' -sS --max-time 4 --resolve "$domain:443:127.0.0.1" -o /dev/null -w '%{http_code}' "https://$domain/state" 2>/dev/null || :)
 if [[ "$code" == 401 ]] && curl --noproxy '*' -fsS --max-time 5 --resolve "$domain:443:127.0.0.1" "https://$domain/" | grep -q 'id="app"';then ready=yes;break;fi
 sleep 3
done
[[ $ready == yes ]] || { echo "Нет ответа Duo через TLS";exit 1; }
for name in $(docker compose config --services);do
 docker compose exec -T "$name" sh -ec 'test "$(id -u)" = 10001 && test ! -e /var/run/docker.sock'
 case "$name" in
 *-claude) docker compose exec -T "$name" sh -ec 'test -S /run/duo/worker.sock && test -w /work && test ! -w /work/.git && test ! -e /data/duo.db && claude --version';;
 *-codex) docker compose exec -T "$name" sh -ec 'test -S /run/duo/worker.sock && test ! -w /work && test ! -e /data/duo.db && codex --version';;
 *-git|*-test) docker compose exec -T "$name" sh -ec 'test -S /run/duo/worker.sock';;
 esac
done
echo "Duo HTTP, TLS, UID, mounts OK"
