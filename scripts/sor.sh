#!/usr/bin/env bash
# Kümeye tek bir komut göndermekte ve cevabını basmaktadır.
#
# Kullanım:  bash scripts/sor.sh "<komut>" [sunucu] [port]
#
#   docker compose exec koordinator bash /kod/scripts/sor.sh "ASK 3 Kahramanın atının adı neydi?"
#   docker compose exec koordinator bash /kod/scripts/sor.sh "ANSWER 5 Kahramanın atının adı neydi?"
#   docker compose exec koordinator bash /kod/scripts/sor.sh STATS
set -euo pipefail
printf '%s\nQUIT\n' "${1:?kullanım: sor.sh \"<komut>\" [sunucu] [port]}" |
    nc -N "${2:-127.0.0.1}" "${3:-7000}" | grep -v '^BYE$'
