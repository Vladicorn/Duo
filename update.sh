#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
[[ -s .env && -s /var/lib/duo2/data/access.json ]] || exit 1
bash backup.sh
bash install.sh
bash verify.sh
