#!/usr/bin/env bash
# Ödev dokümanındaki T2, T3 ve T4 çökme senaryolarını otomatik çalıştırır ve
# her biri için GECTI ya da KALDI basar.
#
# Kullanım (repo kök klasöründe):
#   bash scripts/cokme-testi.sh
set -euo pipefail
cd "$(dirname "$0")/.."

KOORD="vektor-deposu-koordinator-1"
DUGUM_ONEK="vektor-deposu-dugum-"

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

canli_sayisi() {
    docker compose exec -T koordinator bash /kod/scripts/sor.sh STATS 2>/dev/null \
        | grep -c ' CANLI ' || true
}

bekle_canli() {
    local hedef=$1
    local deneme=0
    while (( deneme < 60 )); do
        local c
        c=$(canli_sayisi)
        if [[ "$c" -eq "$hedef" ]]; then
            return 0
        fi
        sleep 1
        deneme=$((deneme + 1))
    done
    echo "HATA: ${hedef} canlı düğüm beklenirken zaman aşımı (mevcut: $(canli_sayisi))" >&2
    return 1
}

veri_uret() {
    local ilk=$1 adet=$2 cikti=$3
    awk -v ilk="$ilk" -v adet="$adet" 'BEGIN {
        split("Yasli degirmenci|Genc coban|Kuzeyli tuccar|Demirci usta|Kralicenin elcisi|Koyun ebesi|Gezgin sarkici|Kayikci|Kalenin muhafizi|Kucuk kiz", o, "|")
        split("nehrin kiyisinda|pazar yerinde|dag yolunda|eski kulede|ormanin icinde|limanda|kervansarayda|bag evinde|koprunun altinda|han avlusunda", y, "|")
        split("gumus bir yuzuk|kirmizi bir at|eski bir harita|bir torba bugday|muhurlu bir mektup|bakir bir kazan|uc altin|yesil bir sal|kirik bir kilic|bir kafes guvercin", n, "|")
        split("buldu|satti|sakladi|kaybetti|hediye etti|onardi|caldi|tasidi", f, "|")
        for (i = 0; i < adet; i++) {
            id = ilk + i
            printf "%d\t%s %d. gun %s %s %s (#%d).\n", id, o[(i%10)+1], (i%365)+1, y[(int(i/10)%10)+1], n[(int(i/100)%10)+1], f[(int(i/1000)%8)+1], id
        }
    }' > "$cikti"
}

soru_uret() {
    local cikti=$1
    awk 'BEGIN {
        split("Yasli degirmenci|Genc coban|Kuzeyli tuccar|Demirci usta|Kralicenin elcisi|Koyun ebesi|Gezgin sarkici|Kayikci|Kalenin muhafizi|Kucuk kiz", o, "|")
        split("nehrin kiyisinda|pazar yerinde|dag yolunda|eski kulede|ormanin icinde|limanda|kervansarayda|bag evinde|koprunun altinda|han avlusunda", y, "|")
        split("buldu|satti|sakladi|kaybetti|hediye etti|onardi|caldi|tasidi", f, "|")
        for (i = 0; i < 20; i++) {
            printf "ASK 10 %s %s ne %s?\n", o[(i%10)+1], y[((i*3)%10)+1], f[(i%8)+1]
        }
        print "QUIT"
    }' > "$cikti"
}

toplu_add() {
    local tsv=$1 cevap=$2
    awk -F'\t' '{ printf "ADD %s %s\n", $1, $2 } END { print "QUIT" }' "$tsv" \
        | docker compose exec -T koordinator nc -N 127.0.0.1 7000 \
        | tr -d '\r' | grep -v '^BYE$' > "$cevap"
}

toplu_get_dogrula() {
    local tsv=$1 hata_dosya=$2
    local get_cevap="$TMP/get_cevap_$$.txt"
    awk -F'\t' '{ printf "GET %s\n", $1 } END { print "QUIT" }' "$tsv" \
        | docker compose exec -T koordinator nc -N 127.0.0.1 7000 \
        | tr -d '\r' | grep -v '^BYE$' > "$get_cevap"

    paste "$tsv" "$get_cevap" | awk -F'\t' '
        $3 != ("TEXT " $2) { print $1 }
    ' > "$hata_dosya"

    local beklenen gelen
    beklenen=$(wc -l < "$tsv")
    gelen=$(wc -l < "$get_cevap")
    if [[ "$gelen" -ne "$beklenen" ]]; then
        echo "EKSIK_CEVAP($gelen/$beklenen)" >> "$hata_dosya"
    fi
}

echo "=== Küme temiz başlatılıyor (EMBEDDER=sahte-embedder, 5 düğüm) ==="
docker compose down -v >/dev/null 2>&1 || true
EMBEDDER=sahte-embedder DUGUM_SAYISI=5 docker compose up -d --build >/dev/null
bekle_canli 5

hatali=0

# ------------------------------------------------------------------
# T2: 10.000 ADD -> 20 ASK -> 1 düğüm kill -9 -> 10.000 GET + 20 ASK
# ------------------------------------------------------------------
echo "=== T2 çalışıyor: 10.000 ADD + düğüm kill -9 + 10.000 GET + 20 ASK ==="
t2_veri="$TMP/t2_veri.tsv"
t2_add="$TMP/t2_add.txt"
t2_sorular="$TMP/t2_sorular.txt"
t2_ask_once="$TMP/t2_ask_once.txt"
t2_ask_sonra="$TMP/t2_ask_sonra.txt"
t2_hatalar="$TMP/t2_hatalar.txt"

veri_uret 1 10000 "$t2_veri"
soru_uret "$t2_sorular"
toplu_add "$t2_veri" "$t2_add"

t2_ok=$(grep -c '^OK$' "$t2_add" || true)
t2_sebep=""

if [[ "$t2_ok" -ne 10000 ]]; then
    t2_sebep="10.000 ADD'den yalnızca ${t2_ok} tanesi OK aldı"
else
    docker compose exec -T koordinator nc -N 127.0.0.1 7000 < "$t2_sorular" \
        | tr -d '\r' | grep -v '^RESULTS ' | grep -v '^BYE$' > "$t2_ask_once"

    docker kill -s KILL "${DUGUM_ONEK}3" >/dev/null
    bekle_canli 4

    toplu_get_dogrula "$t2_veri" "$t2_hatalar"
    t2_get_hata=$(wc -l < "$t2_hatalar")

    docker compose exec -T koordinator nc -N 127.0.0.1 7000 < "$t2_sorular" \
        | tr -d '\r' | grep -v '^RESULTS ' | grep -v '^BYE$' > "$t2_ask_sonra"

    t2_ask_satir=$(wc -l < "$t2_ask_once")
    if [[ "$t2_get_hata" -ne 0 ]]; then
        ilk_hatalar=$(head -n 5 "$t2_hatalar" | tr '\n' ' ')
        t2_sebep="${t2_get_hata} GET başarısız (ör: ${ilk_hatalar})"
    elif [[ "$t2_ask_satir" -ne 200 ]]; then
        t2_sebep="ASK beklenen 200 sonuç satırı yerine ${t2_ask_satir} döndü"
    elif ! cmp -s "$t2_ask_once" "$t2_ask_sonra"; then
        t2_sebep="20 ASK 10 sonucu çökme öncesiyle uyuşmadı"
    fi
fi

if [[ -z "$t2_sebep" ]]; then
    t2_sonuc="T2 (1 düğüm kill -9, 10.000 GET + 20 ASK):  GECTI"
else
    t2_sonuc="T2 (1 düğüm kill -9, 10.000 GET + 20 ASK):  KALDI  (${t2_sebep})"
    hatali=1
fi

# ------------------------------------------------------------------
# T3: Yük altında rastgele düğüm kill -9 + yeniden başlatma
# ------------------------------------------------------------------
echo "=== T3 çalışıyor: ADD yükü altında rastgele düğüm kill -9 ve yeniden başlatma ==="
docker start "${DUGUM_ONEK}3" >/dev/null
bekle_canli 5

hedef=$(( (RANDOM % 5) + 1 ))
hedef_kont="${DUGUM_ONEK}${hedef}"
t3_ilerleme="$TMP/t3_ilerleme.txt"
: > "$t3_ilerleme"

isci_calistir() {
    local no=$1 ilk=$2 adet=$3
    local ok_dosya="$TMP/t3_ok_${no}.tsv"
    : > "$ok_dosya"
    local parca=25
    local i=0
    while (( i < adet )); do
        local p_veri="$TMP/t3_p_${no}_${i}.tsv"
        local p_cevap="$TMP/t3_c_${no}_${i}.txt"
        veri_uret $((ilk + i)) "$parca" "$p_veri"
        if toplu_add "$p_veri" "$p_cevap" 2>/dev/null; then
            paste "$p_veri" "$p_cevap" | awk -F'\t' '$3 == "OK" { printf "%s\t%s\n", $1, $2 }' >> "$ok_dosya"
        fi
        echo 1 >> "$t3_ilerleme"
        i=$((i + parca))
    done
}

# 4 paralel işçi x 500 = 2.000 ADD (id 20001..22000)
isci_calistir 1 20001 500 & p1=$!
isci_calistir 2 20501 500 & p2=$!
isci_calistir 3 21001 500 & p3=$!
isci_calistir 4 21501 500 & p4=$!

# Yük aktifleştiğinde (en az 4 paket = 100 ADD) hedef düğümü kill -9 ile öldür
bekle=0
while (( $(wc -l < "$t3_ilerleme") < 4 && bekle < 60 )); do
    sleep 0.2
    bekle=$((bekle + 1))
done

docker kill -s KILL "$hedef_kont" >/dev/null
sleep 2
docker start "$hedef_kont" >/dev/null

wait "$p1" "$p2" "$p3" "$p4"

t3_sebep=""
if ! bekle_canli 5; then
    t3_sebep="${hedef_kont} yeniden başlatma sonrası CANLI olamadı"
else
    durum=$(docker inspect -f '{{.State.Running}}' "$hedef_kont" 2>/dev/null || echo "false")
    cat "$TMP"/t3_ok_*.tsv > "$TMP/t3_ok_hepsi.tsv"
    t3_ok_sayi=$(wc -l < "$TMP/t3_ok_hepsi.tsv")
    if [[ "$durum" != "true" ]]; then
        t3_sebep="${hedef_kont} çalışmıyor"
    elif [[ "$t3_ok_sayi" -eq 0 ]]; then
        t3_sebep="yük sırasında hiç OK alınamadı"
    else
        t3_hatalar="$TMP/t3_hatalar.txt"
        toplu_get_dogrula "$TMP/t3_ok_hepsi.tsv" "$t3_hatalar"
        t3_hata_sayi=$(wc -l < "$t3_hatalar")
        if [[ "$t3_hata_sayi" -ne 0 ]]; then
            ilk_hata=$(head -n 5 "$t3_hatalar" | tr '\n' ' ')
            t3_sebep="OK almış ${t3_hata_sayi}/${t3_ok_sayi} id okunamadı: ${ilk_hata}"
        fi
    fi
fi

if [[ -z "$t3_sebep" ]]; then
    t3_sonuc="T3 (yük altında kill -9 ve yeniden başlatma, ${hedef_kont}):  GECTI"
else
    t3_sonuc="T3 (yük altında kill -9 ve yeniden başlatma, ${hedef_kont}):  KALDI  (${t3_sebep})"
    hatali=1
fi

# ------------------------------------------------------------------
# T4: 5.000 ADD -> koordinatör kill -9 -> yeniden başlat -> 5.000 GET + yeni ADD
# ------------------------------------------------------------------
echo "=== T4 çalışıyor: 5.000 ADD + koordinatör kill -9 + 5.000 GET + yeni ADD ==="
t4_veri="$TMP/t4_veri.tsv"
t4_add="$TMP/t4_add.txt"
t4_hatalar="$TMP/t4_hatalar.txt"
t4_yeni="$TMP/t4_yeni.tsv"
t4_yeni_add="$TMP/t4_yeni_add.txt"
t4_yeni_hata="$TMP/t4_yeni_hata.txt"

veri_uret 30001 5000 "$t4_veri"
toplu_add "$t4_veri" "$t4_add"
t4_ok=$(grep -c '^OK$' "$t4_add" || true)
t4_sebep=""

if [[ "$t4_ok" -ne 5000 ]]; then
    t4_sebep="5.000 ADD'den yalnızca ${t4_ok} tanesi OK aldı"
else
    docker kill -s KILL "$KOORD" >/dev/null
    docker start "$KOORD" >/dev/null

    if ! bekle_canli 5; then
        t4_sebep="koordinatör kurtarma sonrası 5 düğüm CANLI olamadı"
    else
        toplu_get_dogrula "$t4_veri" "$t4_hatalar"
        t4_hata_sayi=$(wc -l < "$t4_hatalar")
        if [[ "$t4_hata_sayi" -ne 0 ]]; then
            ilk_hata=$(head -n 5 "$t4_hatalar" | tr '\n' ' ')
            t4_sebep="kurtarma sonrası ${t4_hata_sayi}/5000 id okunamadı: ${ilk_hata}"
        else
            veri_uret 35001 10 "$t4_yeni"
            toplu_add "$t4_yeni" "$t4_yeni_add"
            t4_yeni_ok=$(grep -c '^OK$' "$t4_yeni_add" || true)
            toplu_get_dogrula "$t4_yeni" "$t4_yeni_hata"
            if [[ "$t4_yeni_ok" -ne 10 || $(wc -l < "$t4_yeni_hata") -ne 0 ]]; then
                t4_sebep="kurtarma sonrası yeni ADD/GET başarısız (OK=${t4_yeni_ok}/10)"
            fi
        fi
    fi
fi

if [[ -z "$t4_sebep" ]]; then
    t4_sonuc="T4 (koordinatör kill -9, 5.000 GET + yeni ADD):  GECTI"
else
    t4_sonuc="T4 (koordinatör kill -9, 5.000 GET + yeni ADD):  KALDI  (${t4_sebep})"
    hatali=1
fi

echo
echo "==================== ÖZET ===================="
echo "$t2_sonuc"
echo "$t3_sonuc"
echo "$t4_sonuc"
echo "=============================================="

exit "$hatali"