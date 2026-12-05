#!/usr/bin/env bash
# Bir düğümün yaptığı sistem çağrılarını, verilen komut çalıştığı sürece saymaktadır (M3).
#
# Kullanım (bilgisayarınızda, repo klasöründe):
#
#   bash scripts/strace-dugum.sh <düğüm_no> <komut...>
#
#   bash scripts/strace-dugum.sh 1 yuk ekle -n 1000 -es 1
#   bash scripts/strace-dugum.sh 1 yuk sor -n 100 -k 10
#
# Komut koordinatör konteynerinde çalıştırılmaktadır. strace düğümün bütün thread'lerine
# (-f) bağlanmakta, komut bitince ayrılmakta ve özet tabloyu (-c) basmaktadır. Tablo ayrıca
# strace-dugum-<no>.txt dosyasına yazılmaktadır.
#
# Tek bir çağrı türünü ayrıntılı (zaman damgalı) görmek için strace'i elle çalıştırınız:
#   docker compose exec --index 1 dugum sh -c 'strace -f -tt -e trace=write,fsync -p $(pidof dugum)'
set -euo pipefail
cd "$(dirname "$0")/.."

no=${1:?kullanım: strace-dugum.sh <düğüm_no> <komut...>}
shift
[[ $# -gt 0 ]] || { echo "kullanım: strace-dugum.sh <düğüm_no> <komut...>" >&2; exit 2; }

# Koordinatör bütün kayıtları bütün düğümlere göndermemektedir; seçilen düğümün bu komutta
# iş alıp almadığı STATS'taki kayıt sayısının değişiminden görülebilmektedir.
docker compose exec -T --index "$no" dugum sh -c \
    'strace -q -c -f -o /tmp/strace.txt -p "$(pidof dugum)"' &
strace_pid=$!
sleep 1 # strace'in bağlanması beklenmektedir

docker compose exec -T koordinator "$@" || true

docker compose exec -T --index "$no" dugum sh -c 'kill -INT "$(pidof strace)"'
wait "$strace_pid" 2>/dev/null || true
docker compose exec -T --index "$no" dugum cat /tmp/strace.txt | tee "strace-dugum-$no.txt"
