#!/usr/bin/env bash
# Kümeyi Docker Compose olmadan, aynı makinede ayrı process'ler olarak başlatmaktadır.
# sysprog-go konteynerinin içinde ya da Go kurulu bir Linux/WSL'de çalışmaktadır.
# strace ve kill -9 denemeleri için en kolay yol budur.
#
# Kullanım:  bash scripts/yerel-kume.sh [dugum_sayisi] [depo]       (varsayılan: 3 bellek)
#            bash scripts/yerel-kume.sh durdur
#
#   Koordinatör: istemci 127.0.0.1:7000, küme 127.0.0.1:7001
#   Düğüm i:     127.0.0.1:710i, veri klasörü veri/dugum-i
#   Günlükler:   veri/log/*.log       PID'ler: veri/log/*.pid
#
#   kill -9 $(cat veri/log/dugum-2.pid)                 düğümü öldürmek
#   strace -f -p $(cat veri/log/dugum-2.pid)            düğümü izlemek
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p veri/log

if [[ ${1:-} == durdur ]]; then
    for f in veri/log/*.pid; do
        [[ -f $f ]] && kill "$(cat "$f")" 2>/dev/null || true
        rm -f "$f"
    done
    echo "küme durduruldu"
    exit 0
fi

n=${1:-3}
depo=${2:-bellek}

go build -o bin/ ./cmd/...
export PATH=$PWD/bin:$PATH # kume.conf'taki EMBEDDER=sahte-embedder bulunsun

koordinator -conf kume.conf -istemci 127.0.0.1:7000 -kume 127.0.0.1:7001 >veri/log/koordinator.log 2>&1 &
echo $! >veri/log/koordinator.pid
for i in $(seq 1 "$n"); do
    dugum -ad "dugum-$i" -koordinator 127.0.0.1:7001 -dinle "127.0.0.1:$((7100 + i))" \
        -veri "veri/dugum-$i" -depo "$depo" >"veri/log/dugum-$i.log" 2>&1 &
    echo $! >"veri/log/dugum-$i.pid"
done
sleep 3
printf 'STATS\nQUIT\n' | nc -N 127.0.0.1 7000 | grep -v '^BYE$'
echo "günlükler: veri/log/   durdurmak: bash scripts/yerel-kume.sh durdur"
