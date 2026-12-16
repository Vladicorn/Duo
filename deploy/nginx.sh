#!/bin/sh
set -eu
cat >/tmp/nginx.conf <<'NGINX'
pid /tmp/nginx.pid;
error_log /dev/stderr warn;
worker_processes 1;
events {worker_connections 512;}
http {
 access_log off;
 server_tokens off;
 client_body_temp_path /tmp/body;
 proxy_temp_path /tmp/proxy;
 fastcgi_temp_path /tmp/fastcgi;
 uwsgi_temp_path /tmp/uwsgi;
 scgi_temp_path /tmp/scgi;
 limit_req_zone $binary_remote_addr zone=login:1m rate=10r/m;
 server {
 listen 8080;
 server_name DOMAIN;
 location ^~ /.well-known/acme-challenge/ {root /challenge;}
 location / {return 301 https://DOMAIN$request_uri;}
 }
 include /tmp/secure.conf;
}
NGINX
sed -i "s/DOMAIN/$DOMAIN/g" /tmp/nginx.conf
: >/tmp/secure.conf
configure(){
cat >/tmp/secure.conf <<'TLS'
server {
 listen 8443 ssl;
 server_name DOMAIN;
 ssl_certificate /tls/fullchain.pem;
 ssl_certificate_key /tls/privkey.pem;
 ssl_protocols TLSv1.2 TLSv1.3;
 add_header Strict-Transport-Security "max-age=31536000" always;
 client_max_body_size 150k;
 if ($host != DOMAIN) {return 444;}
 resolver 127.0.0.11 valid=10s ipv6=off;
 set $backend http://server:8090;
 proxy_set_header Host $host;
 proxy_set_header X-Real-IP $remote_addr;
 proxy_set_header X-Forwarded-Proto https;
 proxy_http_version 1.1;
 proxy_set_header Connection "";
 proxy_buffering off;
 proxy_read_timeout 3600s;
 location = /session {limit_req zone=login burst=5 nodelay;limit_req_status 429;proxy_pass $backend;}
 location / {proxy_pass $backend;}
}
TLS
sed -i "s/DOMAIN/$DOMAIN/g" /tmp/secure.conf
}
stamp=''
if [ -s /tls/version ];then stamp=$(cat /tls/version); configure;fi
(while sleep 20;do
 [ -s /tls/version ] || continue
 new=$(cat /tls/version);[ "$new" != "$stamp" ] || continue
 configure
 if nginx -e stderr -t -c /tmp/nginx.conf && nginx -e stderr -c /tmp/nginx.conf -s reload;then stamp=$new;fi
done)&
# -e stderr: иначе nginx пытается открыть /var/log/nginx/error.log на read-only ФС.
exec nginx -e stderr -c /tmp/nginx.conf -g 'daemon off;'
