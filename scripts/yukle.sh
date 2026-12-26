#!/usr/bin/env bash
# Bir metin dosyasının her satırını ADD komutuyla kümeye yüklemektedir.
#
# Kullanım:  bash scripts/yukle.sh <dosya> [ilk_id] [sunucu] [port]
#
#   docker compose exec koordinator bash /kod/scripts/yukle.sh /kod/veri/ornek-masal.txt
#   bash scripts/yukle.sh veri/grup-07.txt 1000 127.0.0.1 7000
#
# Satırlar id sırasıyla (ilk_id, ilk_id+1, ...) gönderilmektedir. Boş satırlar atlanmaktadır.
set -euo pipefail

dosya=${1:?kullanım: yukle.sh <dosya> [ilk_id] [sunucu] [port]}
ilk=${2:-1}
sunucu=${3:-127.0.0.1}
port=${4:-7000}

basla=$(date +%s.%N)
awk -v id="$ilk" 'NF { sub(/\r$/, ""); printf "ADD %d %s\n", id++, $0 } END { print "QUIT" }' "$dosya" |
    nc -N "$sunucu" "$port" |
    awk -v basla="$basla" '
        /^OK$/    { ok++ }
        /^ERROR / { hata[$0]++; h++ }
        END {
            printf "OK: %d   ERROR: %d\n", ok, h
            for (e in hata) printf "  %s: %d\n", e, hata[e]
        }'
awk -v a="$basla" -v b="$(date +%s.%N)" 'BEGIN { printf "Süre: %.2f sn\n", b - a }'
