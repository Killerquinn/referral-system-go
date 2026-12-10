#!/usr/bin/env bash

set -euo pipefail
source "$HOME/.otta-alerts.env"

send() {
    curl -sS --fail-with-body -m 10 -o /dev/null \
        "https://api.telegram.org/bot$TG_TOKEN/sendMessage" \
        -d chat_id="$TG_CHAT_ID" \
        --data-urlencode text="$1"
}


load=$(cut -d' ' -f2 /proc/loadavg)
cores=$(nproc)
mem=$(free | awk '/^Mem:/ {print int(($2-$7)*100/$2)}')
disk=$(df --output=pcent / |tail -1 | tr -dc '0-9')

problems=""

if [ "$mem" -ge 90 ]; then
    problems+="Memory: ${mem}%"$'\n'
fi

if [ "${load%.*}" -ge "$cores" ]; then
    problems+="Utilization: $load with $cores cores"$'\n'
fi

if [ "$disk" -ge 80 ]; then
    problems+="Percent of occupied disc: ${disk}%"$'\n'
fi

if [ -n "$problems" ]; then
  send "⚠️ otta prod"$'\n'"$problems"
fi