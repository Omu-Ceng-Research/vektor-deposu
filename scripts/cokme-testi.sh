#!/usr/bin/env bash
# T2 ve T3 çökme senaryolarını çalıştırmakta, her biri için GECTI ya da KALDI basmaktadır.
#
#   bash scripts/cokme-testi.sh           Docker Compose kümesi (docker compose up --build -d)
#   bash scripts/cokme-testi.sh yerel     Docker'sız küme (bash scripts/yerel-kume.sh 5 disk)
#
# Küme önceden çalışıyor olmalıdır: EMBEDDER=sahte-embedder, DEPO=disk, YERLESIM=shard,
# KOPYA=2. Var olan kayıtlar silinmemektedir; her çalıştırma yeni id'ler kullanmaktadır.
# Biri bile KALDI ise script 1 ile çıkmaktadır.
set -euo pipefail
cd "$(dirname "$0")/.."

ortam=${1:-docker}
T2_ADET=${T2_ADET:-10000}          # T2'de eklenen kayıt sayısı
ES=4                               # eşzamanlı bağlantı sayısı
ILK=$(( $(date +%s) * 1000000 ))   # bu çalıştırmanın ilk id'si
gecici=$(mktemp -d)
trap 'touch "$gecici/dur"; wait; rm -rf "$gecici"' EXIT

# ------------------------------------------------------------ kümeyle konuşma

# stdin'deki komutları tek bağlantıdan gönderir, cevapları stdout'a yazar.
gonder() {
    if [[ $ortam == yerel ]]; then
        nc -N 127.0.0.1 7000
    else
        docker compose exec -T koordinator nc -N 127.0.0.1 7000
    fi
}

oldur() { # oldur <düğüm no>: kill -9
    if [[ $ortam == yerel ]]; then
        kill -9 "$(cat "veri/log/dugum-$1.pid")"
    else
        docker kill -s KILL "vektor-deposu-dugum-$1" >/dev/null
    fi
}

baslat() { # baslat <düğüm no>: aynı veri klasörüyle yeniden
    if [[ $ortam == yerel ]]; then
        bin/dugum -ad "dugum-$1" -koordinator 127.0.0.1:7001 -dinle "127.0.0.1:$((7100 + $1))" \
            -veri "veri/dugum-$1" -depo disk >>"veri/log/dugum-$1.log" 2>&1 &
        echo $! >"veri/log/dugum-$1.pid"
        disown
    else
        docker start "vektor-deposu-dugum-$1" >/dev/null
    fi
}

canli_mi() { echo STATS | gonder | grep -q "^DUGUM $1 .* CANLI "; }

canli_bekle() { # en fazla 30 saniye
    for _ in $(seq 30); do
        canli_mi "$1" && return 0
        sleep 1
    done
    echo "  dugum-$1 30 saniyede CANLI olmadı" >&2
    return 1
}

# ------------------------------------------------------------ kayıt ekleme ve doğrulama

# cumleler <ilk id> <adet>: her id için hep aynı metni üretir: "<id> <metin>"
cumleler() {
    awk -v ilk="$1" -v n="$2" 'BEGIN {
        split("çoban demirci kraliçe tüccar kayıkçı muhafız şarkıcı değirmenci", kim, " ")
        split("nehirde kulede pazarda limanda ormanda handa köprüde", yer, " ")
        split("yüzük harita mektup kazan kılıç altın şal", ne, " ")
        for (i = 0; i < n; i++)
            printf "%.0f Kayıt %d: %s %s bir %s buldu.\n", ilk + i, i, kim[i % 8 + 1], yer[i % 7 + 1], ne[int(i / 7) % 7 + 1]
    }'
}

# ekle <ilk id> <adet> <dosya>: kayıtları ekler, yalnızca OK alanları dosyaya yazar.
# Cevaplar komutlarla aynı sırada geldiği için paste ile yan yana konabilmektedir.
ekle() {
    cumleler "$1" "$2" >"$3.istek"
    sed 's/^/ADD /' "$3.istek" | gonder >"$3.cevap" || true
    paste -d '|' "$3.cevap" "$3.istek" | sed -n 's/^OK|\(.\)/\1/p' >>"$3"
}

# dogrula <OK almış kayıtların dosyası>: hepsini GET ile okur, yanlış olan id'leri basar.
dogrula() {
    sed 's/ .*//; s/^/GET /' "$1" | gonder >"$gecici/okunan" || true
    paste -d '|' "$1" "$gecici/okunan" | awk -F '|' '{
        id = $1; sub(/ .*/, "", id)
        metin = $1; sub(/^[^ ]* /, "", metin)
        if ($2 != "TEXT " metin) print id
    }'
}

# sorgular: 20 sabit ASK; yalnızca sonuç satırları (4/5 gibi başlıklar atılır).
sorgular() {
    for i in $(seq 1 20); do
        kim=(çoban demirci kraliçe tüccar kayıkçı)
        ne=(yüzük harita mektup kazan)
        echo "ASK 10 ${kim[i % 5]} $i numaralı ${ne[i % 4]} nerede?"
    done | gonder | grep -v '^RESULTS '
}

kaldi=0
sonuc() { # sonuc <ad> <hata metni>: hata metni boşsa GECTI
    if [[ -z $2 ]]; then
        echo "$1: GECTI"
    else
        echo "$1: KALDI  ($2)"
        kaldi=1
    fi
}

# ------------------------------------------------------------ T2

t2() {
    local ok="$gecici/t2.ok" hata="" kurban=$((RANDOM % DUGUM + 1)) parca=$((T2_ADET / ES))
    echo "T2: $T2_ADET ADD gönderiliyor" >&2
    for w in $(seq 0 $((ES - 1))); do
        ekle $((ILK + w * parca)) "$parca" "$ok.$w" &
    done
    wait
    cat "$ok".[0-9] >"$ok"
    local adet; adet=$(wc -l <"$ok")
    (( adet == parca * ES )) || hata+="yalnızca $adet ADD OK aldı; "

    sorgular >"$gecici/once"
    echo "T2: dugum-$kurban kill -9 ile öldürülüyor, $adet GET ve 20 ASK" >&2
    oldur "$kurban"
    local eksik; eksik=$(dogrula "$ok")
    [[ -z $eksik ]] || hata+="$(wc -l <<<"$eksik") id okunamadı: $(head -5 <<<"$eksik" | tr '\n' ' '); "
    sorgular >"$gecici/sonra"
    [[ -s $gecici/once ]] || hata+="ASK hiç sonuç döndürmedi; "
    cmp -s "$gecici/once" "$gecici/sonra" || hata+="ASK sonuçları değişti; "

    baslat "$kurban"
    canli_bekle "$kurban" || hata+="dugum-$kurban geri dönmedi; "
    sonuc "T2 (1 düğüm kill -9, $adet GET + 20 ASK)" "$hata"
}

# ------------------------------------------------------------ T3

# yuk_isci <no> <dosya>: "dur" dosyası oluşana kadar 100'erli gruplarla ADD gönderir.
yuk_isci() {
    local ilk=$((ILK + 500000 + $1 * 100000)) tur=0
    : >"$2"
    while [[ ! -e $gecici/dur ]]; do
        ekle $((ilk + tur * 100)) 100 "$2"
        tur=$((tur + 1))
    done
}

t3() {
    local ok="$gecici/t3.ok" hata="" kurban=$((RANDOM % DUGUM + 1))
    for w in $(seq 0 $((ES - 1))); do
        yuk_isci "$w" "$ok.$w" &
    done
    sleep 3
    echo "T3: yük sürerken dugum-$kurban kill -9 ile öldürülüyor" >&2
    oldur "$kurban"
    sleep 8 # 6 saniyede OLU sayılır; yedek düğümler de denenmiş olur
    echo "T3: dugum-$kurban yeniden başlatılıyor" >&2
    baslat "$kurban"
    canli_bekle "$kurban" || hata+="dugum-$kurban kurtarma sonrası açılmadı; "
    sleep 2
    touch "$gecici/dur"
    wait
    rm "$gecici/dur"
    cat "$ok".[0-9] >"$ok"
    local adet; adet=$(wc -l <"$ok")
    (( adet > 0 )) || hata+="hiç OK alınmadı; "

    echo "T3: OK almış $adet id okunuyor" >&2
    local eksik; eksik=$(dogrula "$ok")
    [[ -z $eksik ]] || hata+="OK almış $(wc -l <<<"$eksik") id okunamadı: $(head -5 <<<"$eksik" | tr '\n' ' '); "

    # Kurtarılan düğüm kayıt kaybetmiş olsa bile yukarıdaki GET'ler öbür kopyadan
    # okunabilirdi. Başka bir düğüm öldürülünce, ikisinin ortak kayıtları için tek
    # kaynak kurtarılan düğümdür.
    local ikinci=$((kurban % DUGUM + 1))
    echo "T3: kurtarılan düğümü denemek için dugum-$ikinci öldürülüyor" >&2
    oldur "$ikinci"
    eksik=$(dogrula "$ok")
    [[ -z $eksik ]] || hata+="kurtarılan dugum-$kurban'de eksik var, $(wc -l <<<"$eksik") id: $(head -5 <<<"$eksik" | tr '\n' ' '); "
    baslat "$ikinci"
    canli_bekle "$ikinci" || hata+="dugum-$ikinci geri dönmedi; "
    sonuc "T3 (yük altında kill -9 ve yeniden başlatma, $adet OK)" "$hata"
}

# ------------------------------------------------------------

DUGUM=$(echo STATS | gonder | grep -c ' CANLI ' || true)
if (( DUGUM < 3 )); then
    echo "en az 3 CANLI düğüm gerekiyor, bulunan: $DUGUM (küme çalışıyor mu?)" >&2
    exit 2
fi
t2
t3
exit $kaldi
