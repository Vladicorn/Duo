#!/usr/bin/env bash
set -Eeuo pipefail
cd "$(dirname "$0")"
umask 077
[[ $EUID == 0 ]] || { echo "Запустите установку через root"; exit 1; }
for bin in docker python3 curl openssl;do command -v "$bin" >/dev/null || { echo "Установите $bin";exit 1; };done
docker compose version
docker info >/dev/null
[[ $(uname -m) == x86_64 ]] || { echo "Сборка x86_64";exit 1; }
[[ -f .env ]] || {
 read -rp "Домен [duo.apeyron-cad.com]: " domain
 read -rp "Email для Let's Encrypt: " email
 [[ ${domain:-duo.apeyron-cad.com} =~ ^[a-z0-9.-]+$ && $email =~ ^[a-zA-Z0-9+_.-]+@[a-zA-Z0-9.-]+$ ]] || exit 1
 printf 'DOMAIN=%s\nEMAIL=%s\nPROJECTS=sandbox\nDUO_GO_TESTS=\n' "${domain:-duo.apeyron-cad.com}" "$email" > .env
}
# Read only recognised settings, never source a shell file.
while IFS='=' read -r k v;do case "$k" in DOMAIN|EMAIL|PROJECTS|DUO_GO_TESTS)export "$k=$v";;esac;done <.env
D=/var/lib/duo2
export DUO_DIR="$D"
python3 deploy/generate.py > compose.yaml.tmp
mv compose.yaml.tmp compose.yaml
docker compose config -q
docker compose config --format json | python3 verify-compose.py
install -d -m 0700 "$D" "$D/projects"
for dir in data acme challenge tls;do install -d -m 0700 -o 10001 -g 10001 "$D/$dir";done
IFS=, read -ra list <<< "$PROJECTS"
for project in "${list[@]}";do
 root="$D/projects/$project"
 install -d -m 0700 "$root"
 for sub in work claude git codex claude-ipc git-ipc codex-ipc test-ipc;do
 install -d -m 0700 -o 10001 -g 10001 "$root/$sub"
 done
done
export COMPOSE_PARALLEL_LIMIT=1
docker compose pull nginx certbot
docker compose build
for project in "${list[@]}";do
 root="$D/projects/$project"
 if [[ ! -d "$root/work/.git" ]];then
 docker run --rm --network none --cap-drop ALL --read-only --security-opt no-new-privileges -v "$root/work:/work" --entrypoint git duo-local:git init -b main /work
 fi
done
if [[ ! -f "$D/data/access.json" ]];then
 read -rsp 'Новый пароль Duo (16+ символов): ' pw; echo
 read -rsp 'Повторите пароль: ' pw2; echo
 [[ "$pw" == "$pw2" && ${#pw} -ge 16 ]] || { echo "Ошибка пароля";exit 1; }
 printf '%s\n' "$pw" | docker compose run --rm -T --no-deps server init
 unset pw pw2
 echo "Сохраните ключ TOTP в приложении-аутентификаторе. Не отправляйте QR/секрет другим."
fi
if [[ "${1:-}" == prepare ]];then echo 'Подготовка завершена. Для перехода запустите bash install.sh migrate';exit;fi
if [[ "${1:-}" == migrate ]];then
 export XDG_RUNTIME_DIR=/run/user/0 DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/0/bus
 OLD=/root/.local/share/duo
 LIVE=/etc/letsencrypt/live/$DOMAIN
 [[ -f "$OLD/duo.db" && ! -e "$D/data/duo.db" && -e "$LIVE/fullchain.pem" && -e "$LIVE/privkey.pem" ]] || { echo "Проверьте старую БД, сертификат и отсутствие новой БД";exit 1; }
 openssl x509 -in "$LIVE/fullchain.pem" -checkhost "$DOMAIN" -noout |grep -q 'does match'
 openssl x509 -in "$LIVE/fullchain.pem" -checkend 86400 -noout
 systemctl --user is-active --quiet duo
 systemctl is-active --quiet nginx
 echo "Будут остановлены прежний Duo, весь nginx хоста и certbot.timer. Предназначено для отдельной VPS."
 read -rp "Задачи завершены, TOTP сохранён? Введите MIGRATE: " answer
 [[ "$answer" == MIGRATE ]] || exit 1
 for f in fullchain.pem privkey.pem;do install -o 10001 -g 10001 -m600 "$LIVE/$f" "$D/tls/$f";done
 date +%s > "$D/tls/version"
 chown 10001:10001 "$D/tls/version"
 copied=
 # При сбое возвращаем старые службы и убираем всё, что создал этот запуск,
 # чтобы migrate можно было повторить. Ничего не удаляется: файлы переносятся в failed-*.
 fail(){
  echo "Сбой. Возвращаю предыдущие службы"
  bash rollback.sh || echo "rollback.sh завершился с ошибкой, проверьте службы вручную"
  failed="$D/failed-migration-$(date +%Y%m%d-%H%M%S)"
  mkdir -p "$failed"
  for f in duo.db duo.db-wal duo.db-shm old.db old.db-wal old.db-shm;do
   if [[ -e "$D/data/$f" ]];then mv "$D/data/$f" "$failed/";fi
  done
  if [[ -n "$copied" ]];then mv "$D/projects/sandbox/work" "$failed/work";fi
  echo "Снимок перенесён в $failed. После исправления причины migrate можно запустить повторно."
 }
 trap fail ERR
 systemctl --user stop duo
 install -o 10001 -g 10001 -m600 "$OLD/duo.db" "$D/data/old.db"
 if [[ -s "$OLD/duo.db-wal" ]];then install -o 10001 -g 10001 -m600 "$OLD/duo.db-wal" "$D/data/old.db-wal";fi
 docker compose run --rm -T --no-deps server snapshot
 rm -f "$D/data/old.db" "$D/data/old.db-wal" "$D/data/old.db-shm"
 if [[ -d /root/projects/sandbox/.git && -d "$D/projects/sandbox/work" ]];then
 read -rp 'Перенести доверенный /root/projects/sandbox вместе с .git? Введите COPY, иначе Enter: ' answer
 if [[ "$answer" == COPY ]];then
 dest="$D/projects/sandbox/work"
 if [[ -n "$(find "$dest" -mindepth 1 -maxdepth 1 ! -name .git -print -quit)" || -f "$dest/.git/config.lock" ]];then echo "Целевой каталог занят"; false;fi
 if [[ -L /root/projects/sandbox/.git ]];then echo ".git является ссылкой. Подключите проект заново";false;fi
 copied=1
 cp -a /root/projects/sandbox/. "$dest/"
 # Старый .git/config не переносится: фильтры, include.path, gpg.program, core.pager и т.п.
 # могли бы запускать команды в git-воркере. Сохраняются только origin и отслеживание веток.
 mv "$dest/.git/config" "$dest/.git/config.old"
 rm -rf "$dest/.git/hooks" "$dest/.git/config.worktree"
 chown -hR 10001:10001 "$dest"
 docker run --rm --network none --cap-drop ALL --read-only --security-opt no-new-privileges -v "$dest:/work" -w /work --entrypoint sh duo-local:git -ec '
  old=.git/config.old
  git init -q
  url=$(git config --file "$old" --get remote.origin.url || :)
  case "$url" in http*://*@*) echo "В origin встроены учётные данные. Удалите их или подключите проект заново" >&2; exit 1;; esac
  if [ -n "$url" ];then git remote add origin "$url";fi
  git config --file "$old" --get-regexp "^branch\..*\.(remote|merge)$" | while read -r k v;do git config "$k" "$v";done
  rm -f "$old"'
 fi
 fi
 systemctl stop nginx
 if systemctl is-active --quiet certbot.timer;then systemctl stop certbot.timer;touch "$D/old-timer";fi
fi
docker compose up -d --no-build --pull never
if [[ "${1:-}" == migrate ]];then
 bash verify.sh
 systemctl --user disable duo
 systemctl disable nginx
 if [[ -e "$D/old-timer" ]];then systemctl disable certbot.timer;fi
 trap - ERR
fi
echo "https://$DOMAIN · пользователь duo. При новой установке дождитесь сертификата, затем bash verify.sh"
