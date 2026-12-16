#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")"
tmp=$(mktemp -d)
mkdir -p "$tmp/tls"
openssl req -x509 -newkey rsa:2048 -keyout "$tmp/tls/privkey.pem" -out "$tmp/tls/fullchain.pem" -days 1 -nodes -subj '/CN=localhost' 2>/dev/null
echo 1 >"$tmp/tls/version"
sed -e "s|/tmp/|$tmp/|g;s|/tls/|$tmp/tls/|g;s|http://server:8090|http://127.0.0.1:8090|g;s|8080|18080|g;s|8443|18443|g;s|/dev/stderr|stderr|;s|^exec nginx |exec nginx -e stderr |" deploy/nginx.sh >"$tmp/start"
DOMAIN=localhost sh "$tmp/start" &
pid=$!
trap 'kill "$pid" || true; rm -rf "$tmp"' EXIT
sleep 1
kill -0 "$pid"
python3 browser_test.py
