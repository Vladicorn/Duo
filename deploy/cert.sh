#!/bin/sh
set -eu
umask 077
live=/etc/letsencrypt/live/$DOMAIN
publish(){
 [ -s "$live/fullchain.pem" ] && [ -s "$live/privkey.pem" ] || return 1
 for f in privkey.pem fullchain.pem; do
 cp -L "$live/$f" "/tls/$f.new"
 chmod 600 "/tls/$f.new"
 mv "/tls/$f.new" "/tls/$f"
 done
 sha256sum /tls/fullchain.pem >/tls/version.new
 mv /tls/version.new /tls/version
}
mkdir -p /etc/letsencrypt/work /etc/letsencrypt/log
while :;do
 if publish;then sleep 43200;else sleep 8;fi
 until certbot certonly -n --agree-tos --email "$EMAIL" --webroot -w /challenge --cert-name "$DOMAIN" -d "$DOMAIN" --keep-until-expiring --work-dir /etc/letsencrypt/work --logs-dir /etc/letsencrypt/log;do sleep 3600;done
done
