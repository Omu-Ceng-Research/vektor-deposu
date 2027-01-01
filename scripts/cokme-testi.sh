#!/usr/bin/env bash
# Kart 11 — T2 ve T3 çökme testleri (Efe Can Turan).
#
# Kullanım (WSL Ubuntu ya da Linux, repo klasöründe):
#
#   bash scripts/cokme-testi.sh          T2 ve T3
#   bash scripts/cokme-testi.sh t2       yalnızca T2
#   bash scripts/cokme-testi.sh t3       yalnızca T3
#
# Her senaryo kendi Docker Compose projesinde (efe-cokme-t2-..., efe-cokme-t3-...) ve
# boş birimlerle çalışır. Başka bir kümeye dokunulmaz, bilgisayarda port açılmaz.
# Ayarlar repo dışındaki bir Compose ek dosyasıyla verilir: 5 disk düğümü, KOPYA=2,
# YERLESIM=shard, EMBEDDER=sahte-embedder. Dil modeli başlatılmaz. İş bitince yalnızca
# bu projeler verileriyle birlikte silinir.
#
# Ortam değişkenleri:
#   HEDEF=3            öldürülecek düğüm (boş: rastgele)
#   T2_SORULAR=dosya   T2'nin 20 sorusu (satır başına bir soru; "#" ile başlayan ve boş
#                      satırlar atlanır, TAB'dan sonrası yok sayılır).
#                      Boş: betiğin ürettiği 20 sabit soru.
#   KANIT_DIZINI=yol   kanıt klasörü (varsayılan ~/odev-kanit/efe/cokme-<zaman>)
#   KORU=1             kümeleri silme (inceleme için; sonra elle kapatınız)
#
# Çıkış kodu: istenen senaryoların hepsi GECTI ise 0, biri KALDI ise 1,
# yanlış kullanımda 2.
set -uo pipefail
export LC_ALL=C

KOK=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
SENARYO=${1:-hepsi}
case $SENARYO in
t2 | t3 | hepsi) ;;
-h | --help)
    sed -n '2,27p' "${BASH_SOURCE[0]}"
    exit 0
    ;;
*)
    echo "kullanım: bash scripts/cokme-testi.sh [t2|t3|hepsi]" >&2
    exit 2
    ;;
esac

DUGUM_SAYISI=5
KOPYA=2
T2_KAYIT=${T2_KAYIT:-10000} # ödevdeki sayı 10.000'dir; başka bir değer yalnızca provadır
T2_AKIS=8                   # T2'de eşzamanlı bağlantı
T3_KAYIT=${T3_KAYIT:-8000}
T3_AKIS=4                   # T3'te eşzamanlı bağlantı
HEDEF=${HEDEF:-}
T2_SORULAR=${T2_SORULAR:-}
KORU=${KORU:-0}
HAZIR_SN=180                # küme hazır olana kadar en çok bekleme
ZAMAN=$(date +%Y%m%d-%H%M%S)
KANIT=${KANIT_DIZINI:-$HOME/odev-kanit/efe/cokme-$ZAMAN}

T2_SONUC=KALDI T2_NEDEN="çalıştırılmadı"
T3_SONUC=KALDI T3_NEDEN="çalıştırılmadı"

# ------------------------------------------------------------------ yardımcılar

log() { printf '[%s] %s\n' "$(date +%H:%M:%S)" "$*" | tee -a "$KANIT/akis.log" >&2; }

sonuc_bas() {
    local kod=0
    [[ $SENARYO == t3 || $T2_SONUC == GECTI ]] || kod=1
    [[ $SENARYO == t2 || $T3_SONUC == GECTI ]] || kod=1
    {
        echo
        [[ $SENARYO == t3 ]] ||
            printf 'T2 (1 düğüm kill -9, %d GET + 20 ASK):  %s  (%s)\n' "$T2_KAYIT" "$T2_SONUC" "$T2_NEDEN"
        [[ $SENARYO == t2 ]] ||
            printf 'T3 (yük altında kill -9 ve yeniden başlatma): %s  (%s)\n' "$T3_SONUC" "$T3_NEDEN"
        echo "Kanıtlar: $KANIT"
    } | tee -a "$KANIT/ozet.txt"
    return $kod
}

# Kanıt klasörü ve geçici klasör. Geçici klasör çıkışta silinir; kanıtlar kalır.
if ! mkdir -p "$KANIT" 2>/dev/null; then
    echo "KALDI: kanıt klasörü oluşturulamadı: $KANIT" >&2
    exit 1
fi
IS=$(mktemp -d "${TMPDIR:-/tmp}/cokme-testi.XXXXXX") || {
    echo "KALDI: geçici klasör oluşturulamadı" >&2
    exit 1
}
EK=$KANIT/compose-ek.yml
PROJELER=()
PROJE=""

temizle() {
    local p
    for p in "${PROJELER[@]}"; do
        if [[ $KORU == 1 ]]; then
            log "KORU=1: $p bırakıldı. Kapatmak için:"
            log "  docker compose -p $p -f '$KOK/docker-compose.yml' -f '$EK' down -v"
            continue
        fi
        log "$p kapatılıyor (yalnızca bu projenin konteynerleri ve birimleri)"
        timeout 120 docker compose -p "$p" -f "$KOK/docker-compose.yml" -f "$EK" \
            down -v --remove-orphans -t 5 >>"$KANIT/temizlik.log" 2>&1 ||
            log "UYARI: $p kapatılamadı, ayrıntı: $KANIT/temizlik.log"
    done
    rm -rf -- "$IS"
}
trap temizle EXIT
trap 'log "kesildi"; exit 130' INT TERM

dc() { docker compose -p "$PROJE" -f "$KOK/docker-compose.yml" -f "$EK" "$@"; }

# komut: koordinatöre tek komut gönderip cevabını basar (BYE hariç).
komut() {
    printf '%s\nQUIT\n' "$1" |
        timeout 30 docker compose -p "$PROJE" -f "$KOK/docker-compose.yml" -f "$EK" \
            exec -T koordinator nc -N 127.0.0.1 7000 2>>"$KANIT/hata.log" | grep -v '^BYE$'
}

# stats: STATS çıktısını $IS/stats dosyasına yazar. TOPLAM satırı yoksa başarısızdır.
stats() { komut STATS >"$IS/stats" && grep -q '^TOPLAM ' "$IS/stats"; }
stats_durum() { awk -v id="$1" '$1=="DUGUM" && $2==id {print $4}' "$IS/stats"; }
stats_sayi() { awk -v id="$1" '$1=="DUGUM" && $2==id {print $5}' "$IS/stats"; }
stats_satir() { grep -c '^DUGUM ' "$IS/stats"; }
stats_canli() { awk '$1=="DUGUM" && $4=="CANLI"' "$IS/stats" | wc -l; }
stats_toplam() { awk '$1=="TOPLAM" {print $2}' "$IS/stats"; }
stats_kopya() { awk '$1=="DUGUM" {t+=$5} END {print t+0}' "$IS/stats"; }

# bekle_kosul <saniye> <açıklama> <komut...>: koşul sağlanana kadar yarım saniyede bir dener.
bekle_kosul() {
    local sure=$1 aciklama=$2 bitis
    shift 2
    bitis=$((SECONDS + sure))
    while ((SECONDS < bitis)); do
        "$@" && return 0
        sleep "${YOKLAMA_SN:-0.5}"
    done
    log "zaman aşımı (${sure} sn): $aciklama"
    return 1
}

# ------------------------------------------------------------------ önkoşullar

onkosul() {
    local k eksik=() surum
    for k in docker awk timeout mktemp paste grep sed wc sort diff cut seq head uniq; do
        command -v "$k" >/dev/null || eksik+=("$k")
    done
    ((${#eksik[@]} == 0)) || {
        echo "gerekli program yok: ${eksik[*]}"
        return 1
    }
    [[ $(timeout 20 docker info --format '{{.OSType}}' 2>/dev/null) == linux ]] || {
        echo "Docker'a ulaşılamıyor ya da Linux konteynerleri kapalı (Docker Desktop açık ve WSL Integration etkin mi?)"
        return 1
    }
    surum=$(timeout 20 docker compose version --short 2>/dev/null) || {
        echo "docker compose bulunamadı"
        return 1
    }
    surum=${surum#v}
    IFS=. read -r ana alt _ <<<"$surum"
    ((ana > 2 || (ana == 2 && alt >= 24))) || {
        echo "docker compose $surum eski; en az 2.24 gerekir (!reset)"
        return 1
    }
    [[ -f $KOK/docker-compose.yml ]] || {
        echo "$KOK/docker-compose.yml yok"
        return 1
    }
    if [[ -n $T2_SORULAR && ! -r $T2_SORULAR ]]; then
        echo "T2_SORULAR okunamıyor: $T2_SORULAR"
        return 1
    fi
    if [[ -n $HEDEF ]] && ! [[ $HEDEF =~ ^[1-5]$ ]]; then
        echo "HEDEF 1 ile $DUGUM_SAYISI arasında olmalıdır: $HEDEF"
        return 1
    fi
    return 0
}

ek_dosya_yaz() {
    cat >"$EK" <<EOF
# cokme-testi.sh tarafından üretildi; repoya eklenmez.
services:
  koordinator:
    image: efe-cokme-koordinator:yerel
    environment:
      EMBEDDER: sahte-embedder
      URETICI: ""
      KOPYA: "$KOPYA"
      YERLESIM: shard
    ports: !reset []
  dugum:
    image: efe-cokme-dugum:yerel
    command: ["dugum", "-koordinator", "koordinator:7001", "-dinle", "0.0.0.0:7100",
              "-veri", "/veri/{ad}", "-depo", "disk"]
    deploy:
      replicas: $DUGUM_SAYISI
EOF
}

DERLENDI=0
# kume_kur <ad>: yeni projeyi kurar, hazır olmasını ve ayarların uygulandığını doğrular.
# Başarısızsa nedeni KURULUM_NEDEN değişkenine yazar. Proje adını ve derleme durumunu
# değiştirdiği için alt kabukta ($(...)) çağrılmamalıdır.
KURULUM_NEDEN=""
kume_kur() {
    PROJE=$1
    KURULUM_NEDEN=""
    if [[ -n $(docker ps -aq --filter "label=com.docker.compose.project=$PROJE") ||
        -n $(docker volume ls -q --filter "label=com.docker.compose.project=$PROJE") ]]; then
        KURULUM_NEDEN="$PROJE adlı proje zaten var; dokunulmadı"
        return 1
    fi
    PROJELER+=("$PROJE")
    dc config -q 2>>"$KANIT/hata.log" || {
        KURULUM_NEDEN="Compose yapılandırması geçersiz (ayrıntı: hata.log)"
        return 1
    }
    if ((DERLENDI == 0)); then
        log "imajlar derleniyor (ilk çalıştırmada ~2,5 GB indirilir): derleme.log"
        timeout 1800 docker compose -p "$PROJE" -f "$KOK/docker-compose.yml" -f "$EK" \
            build koordinator dugum >"$KANIT/derleme.log" 2>&1 || {
            KURULUM_NEDEN="imaj derlenemedi (ayrıntı: derleme.log)"
            return 1
        }
        DERLENDI=1
    fi
    log "$PROJE başlatılıyor: 1 koordinatör + $DUGUM_SAYISI disk düğümü"
    timeout 300 docker compose -p "$PROJE" -f "$KOK/docker-compose.yml" -f "$EK" \
        up -d --no-build koordinator dugum >>"$KANIT/$PROJE-up.log" 2>&1 || {
        KURULUM_NEDEN="küme başlatılamadı (ayrıntı: $PROJE-up.log)"
        return 1
    }
    hazir() { stats && (($(stats_satir) == DUGUM_SAYISI && $(stats_canli) == DUGUM_SAYISI)); }
    bekle_kosul "$HAZIR_SN" "$DUGUM_SAYISI düğüm CANLI" hazir || {
        KURULUM_NEDEN="küme hazır olmadı ($(stats_canli 2>/dev/null) CANLI)"
        return 1
    }
    cp "$IS/stats" "$KANIT/$PROJE-stats-baslangic.txt"
    if [[ $(stats_toplam) != 0 || $(stats_kopya) != 0 ]]; then
        KURULUM_NEDEN="küme boş başlamadı (TOPLAM $(stats_toplam), kopya $(stats_kopya))"
        return 1
    fi
    local ayar disk
    ayar=$(dc logs --no-color koordinator 2>/dev/null | grep -m1 'ayarlar:')
    echo "$ayar" >"$KANIT/$PROJE-ayarlar.txt"
    if [[ $ayar != *"KOPYA=$KOPYA "* || $ayar != *'EMBEDDER="sahte-embedder"'* ||
        $ayar != *"YERLESIM=shard "* ]]; then
        KURULUM_NEDEN="koordinatör ayarları beklenen gibi değil: ${ayar#*ayarlar: }"
        return 1
    fi
    disk=$(dc logs --no-color dugum 2>/dev/null | grep -c 'depo: disk')
    if ((disk != DUGUM_SAYISI)); then
        KURULUM_NEDEN="disk deposuyla açılan düğüm sayısı $disk (beklenen $DUGUM_SAYISI)"
        return 1
    fi
    log "hazır: $DUGUM_SAYISI düğüm CANLI, TOPLAM 0; ${ayar#*ayarlar: }"
}

# konteyner <no>: projedeki n. dugum konteynerinin kimliği (Compose sıra numarasından).
konteyner() {
    docker ps -aq --filter "label=com.docker.compose.project=$PROJE" \
        --filter "label=com.docker.compose.service=dugum" \
        --filter "label=com.docker.compose.container-number=$1"
}

# dugum_kimligi <konteyner>: düğümün kümedeki kimliği (son "kümeye katıldı" satırından).
dugum_kimligi() {
    docker logs "$1" 2>&1 | grep -o 'kümeye katıldı: dugum-[0-9]*' | tail -1 | grep -o '[0-9]*$'
}

# ------------------------------------------------------------------ veri

# veri_uret <ilk_id> <adet> <etiket> <dosya>: "id<TAB>metin" satırları.
# Aynı parametrelerle her çalıştırmada aynı metinler üretilir.
veri_uret() {
    awk -v ilk="$1" -v n="$2" -v et="$3" 'BEGIN {
        no = split("Yaşlı değirmenci|Genç çoban|Kuzeyli tüccar|Demirci|Kraliçenin elçisi|Köyün ebesi|Gezgin şarkıcı|Kayıkçı|Kalenin muhafızı|Küçük kız", O, "|")
        ny = split("nehrin kıyısında|pazar yerinde|dağ yolunda|eski kulede|ormanın içinde|limanda|kervansarayda|bağ evinde|köprünün altında|han avlusunda", Y, "|")
        nn = split("gümüş bir yüzük|kırmızı bir at|eski bir harita|bir torba buğday|mühürlü bir mektup|bakır bir kazan|üç altın|yeşil bir şal|kırık bir kılıç|bir kafes güvercin", N, "|")
        nf = split("buldu|sattı|sakladı|kaybetti|hediye etti|onardı|çaldı|taşıdı", F, "|")
        for (i = 0; i < n; i++)
            printf "%d\t%s %d. gün %s %s %s. %s-%d\n", ilk + i, O[i % no + 1], (i * 37) % 365 + 1,
                Y[int(i / no) % ny + 1], N[int(i / (no * ny)) % nn + 1], F[(i * 3 + int(i / 1000)) % nf + 1], et, i
    }' >"$4"
}

# sorular_uret <dosya>: 20 soru. T2_SORULAR verildiyse ondan alınır.
sorular_uret() {
    if [[ -n $T2_SORULAR ]]; then
        sed 's/\r$//' "$T2_SORULAR" | awk -F'\t' '$1 != "" && $1 !~ /^#/ {print $1}' | head -20 >"$1"
    else
        awk 'BEGIN {
            split("Yaşlı değirmenci|Genç çoban|Kuzeyli tüccar|Demirci|Kraliçenin elçisi|Köyün ebesi|Gezgin şarkıcı|Kayıkçı|Kalenin muhafızı|Küçük kız", O, "|")
            split("nehrin kıyısında|pazar yerinde|dağ yolunda|eski kulede|ormanın içinde|limanda|kervansarayda|bağ evinde|köprünün altında|han avlusunda", Y, "|")
            split("buldu|sattı|sakladı|kaybetti|hediye etti|onardı|çaldı|taşıdı", F, "|")
            for (i = 0; i < 20; i++)
                printf "%s %s ne %s?\n", O[i % 10 + 1], Y[(i * 3) % 10 + 1], F[(i * 5) % 8 + 1]
        }' >"$1"
    fi
}

# akislara_bol <veri> <ADD|GET> <akış> <önek>: önek.k.in (komutlar) ve önek.k.id (id'ler).
akislara_bol() {
    rm -f "$4".*.in "$4".*.id
    awk -F'\t' -v a="$3" -v t="$2" -v on="$4" '{
        k = (NR - 1) % a
        print $1 > (on "." k ".id")
        if (t == "ADD") print "ADD " $1 " " $2 > (on "." k ".in")
        else print "GET " $1 > (on "." k ".in")
    }' "$1"
}

# gonder <girdi> <çıktı> <saniye>: girdideki komutları tek bağlantıdan gönderir.
gonder() {
    { cat "$1"; printf 'QUIT\n'; } |
        timeout "$3" docker compose -p "$PROJE" -f "$KOK/docker-compose.yml" -f "$EK" \
            exec -T koordinator nc -N 127.0.0.1 7000 >"$2" 2>"$2.err"
}

# paralel_gonder <önek> <akış> <saniye>: akışları aynı anda gönderir, hepsi bitince döner.
# Çıkış kodu sıfırdan farklı olan bağlantı sayısını yazar.
paralel_gonder() {
    local k p hata=0 pids=()
    for ((k = 0; k < $2; k++)); do
        gonder "$1.$k.in" "$1.$k.out" "$3" &
        pids+=($!)
    done
    for p in "${pids[@]}"; do wait "$p" || hata=$((hata + 1)); done
    echo "$hata"
}

# eslestir <önek> <akış> <çıktı>: "id<TAB>cevap". Cevabı gelmeyen istek "YANITSIZ" olur.
# Her bağlantıda cevaplar istek sırasıyla geldiği için satır sırası eşleştirmeye yeter.
eslestir() {
    local k
    : >"$3"
    for ((k = 0; k < $2; k++)); do
        awk 'NR == FNR { if ($0 != "BYE") r[++n] = $0; next }
             { i++; print $0 "\t" (i <= n ? r[i] : "YANITSIZ") }
             END { if (n > i) print "FAZLA_CEVAP\t" n - i }' "$1.$k.out" "$1.$k.id" >>"$3"
    done
}

# add_ozet <eşleşme>: "OK=.. ERROR=.. YANITSIZ=.." ve hata türleri.
add_ozet() {
    awk -F'\t' '$1 == "FAZLA_CEVAP" {f += $2; next}
        $2 == "OK" {ok++; next} $2 == "YANITSIZ" {y++; next}
        {e++; tur[$2]++}
        END {
            printf "OK=%d ERROR=%d YANITSIZ=%d FAZLA=%d", ok, e, y, f
            for (t in tur) printf " [%s: %d]", t, tur[t]
            print ""
        }' "$1"
}

# get_dogrula <beklenen id<TAB>metin> <eşleşme> <hatalı>: "DOGRU=.. YANLIS=.. NOT_FOUND=.. ..."
get_dogrula() {
    awk -F'\t' -v hatali="$3" 'NR == FNR {b[$1] = $2; next}
        $1 == "FAZLA_CEVAP" {f += $2; next}
        {
            if ($2 == "TEXT " b[$1]) {d++; next}
            if ($2 ~ /^TEXT /) y++
            else if ($2 == "NOT_FOUND") nf++
            else if ($2 == "YANITSIZ") ys++
            else e++
            print $1 "\t" $2 > hatali
        }
        END {printf "DOGRU=%d YANLIS=%d NOT_FOUND=%d ERROR=%d YANITSIZ=%d FAZLA=%d\n", d, y, nf, e, ys, f}' "$1" "$2"
}
alan() { sed -n "s/.*$1=\([0-9]*\).*/\1/p" <<<"$2"; }

# toplu_get <beklenen> <akış> <önek> → özet satırı; hatalılar <önek>.hatali
toplu_get() {
    : >"$3.hatali"
    akislara_bol "$1" GET "$2" "$3"
    local h
    h=$(paralel_gonder "$3" "$2" 600)
    ((h == 0)) || log "UYARI: $h GET bağlantısı hatayla bitti ($3.*.out.err)"
    eslestir "$3" "$2" "$3.eslesme"
    get_dogrula "$1" "$3.eslesme" "$3.hatali"
}

ornek() { head -"${2:-5}" "$1" | awk -F'\t' '{printf "%s%s → %.60s", (NR > 1 ? "; " : ""), $1, $2}'; }

# ask_calistir <sorular> <çıktı>: her soru için "q<TAB>H<TAB>başlık" ve "q<TAB>R<TAB>satır".
ask_calistir() {
    sed 's/^/ASK 10 /' "$1" >"$IS/ask.in"
    gonder "$IS/ask.in" "$IS/ask.out" 120 || log "UYARI: ASK bağlantısı hatayla bitti"
    awk 'rem > 0 {print q "\tR\t" $0; rem--; next}
         $0 == "BYE" {next}
         {q++; print q "\tH\t" $0; rem = ($1 == "RESULTS") ? $2 + 0 : 0}' "$IS/ask.out" >"$2"
}

# ask_kontrol <ayrışmış> <beklenen başlık>: 20 sorgu, her biri başlıkla ve 10 sonuçla mı?
ask_kontrol() {
    awk -F'\t' -v bas="$2" '$2 == "H" {q++; if ($3 != bas) {kotu++; if (!m) m = q ": " $3}}
        $2 == "R" {r[$1]++}
        END {
            for (i = 1; i <= q; i++) if (r[i] != 10) {eksik++; if (!m) m = i ": " r[i] + 0 " sonuç"}
            if (q != 20) {print "sorgu sayısı " q + 0; exit 1}
            if (kotu || eksik) {print kotu + 0 " başlık farklı, " eksik + 0 " sorguda 10 sonuç yok (ilk: " m ")"; exit 1}
        }' "$1"
}

# ------------------------------------------------------------------ T2

t2() {
    local sebep hedef cid id ozet p
    T2_NEDEN=""
    kume_kur "efe-cokme-t2-$ZAMAN-$$" || {
        T2_NEDEN="kurulum: $KURULUM_NEDEN"
        return 1
    }
    ((T2_KAYIT == 10000)) || log "UYARI: T2_KAYIT=$T2_KAYIT; ödevdeki sayı 10.000 (bu bir provadır)"

    # 1. T1 önkoşulu: 10.000 benzersiz ADD, hepsi OK.
    veri_uret 1 "$T2_KAYIT" T2 "$IS/t2.veri"
    akislara_bol "$IS/t2.veri" ADD "$T2_AKIS" "$IS/t2add"
    log "T2: $T2_KAYIT ADD gönderiliyor ($T2_AKIS bağlantı)"
    local bas=$SECONDS h
    h=$(paralel_gonder "$IS/t2add" "$T2_AKIS" 900)
    eslestir "$IS/t2add" "$T2_AKIS" "$IS/t2add.eslesme"
    ozet=$(add_ozet "$IS/t2add.eslesme")
    log "T2 ADD: $ozet, $((SECONDS - bas)) sn, hatalı bağlantı $h"
    echo "ADD: $ozet" >"$KANIT/t2-ozet.txt"
    if [[ $(alan OK "$ozet") != "$T2_KAYIT" ]]; then
        grep -v $'\tOK$' "$IS/t2add.eslesme" | head -20 >"$KANIT/t2-add-hatali.txt"
        T2_NEDEN="T1 önkoşulu: $ozet"
        return 1
    fi

    # STATS kalp atışıyla (2 sn) güncellenir; toplam kopya 2×N olana kadar beklenir.
    local kopya=$((T2_KAYIT * KOPYA))
    dagilim_tamam() { stats && (($(stats_kopya) == kopya)) && [[ $(stats_toplam) == "$T2_KAYIT" ]]; }
    bekle_kosul 30 "STATS toplamı $kopya" dagilim_tamam || {
        T2_NEDEN="T1 önkoşulu: STATS toplamı $(stats_kopya)/$kopya, TOPLAM $(stats_toplam)"
        return 1
    }
    cp "$IS/stats" "$KANIT/t2-stats-t1.txt"
    local dagilim
    dagilim=$(awk -v n="$T2_KAYIT" -v r="$KOPYA" -v d="$DUGUM_SAYISI" '$1 == "DUGUM" {
            ort = n * r / d; alt = ort * 0.8; ust = ort * 1.2
            printf "%s%s=%d", (c++ ? " " : ""), $2, $5
            if ($5 < alt || $5 > ust) kotu = 1
        } END {printf " (aralık %d–%d)\n", n * r / d * 0.8, n * r / d * 1.2; exit kotu}' "$IS/stats") || {
        T2_NEDEN="T1 dağılımı ölçüt dışında: $dagilim"
        return 1
    }
    log "T1 dağılımı: $dagilim, TOPLAM $(stats_toplam)"
    echo "T1 dağılımı: $dagilim, TOPLAM $(stats_toplam)" >>"$KANIT/t2-ozet.txt"

    # 2–3. 20 sorgunun ASK 10 sonuçları çökmeden önce saklanır.
    sorular_uret "$IS/t2.sorular"
    cp "$IS/t2.sorular" "$KANIT/t2-sorular.txt"
    if (($(wc -l <"$IS/t2.sorular") != 20)); then
        T2_NEDEN="20 soru yok ($(wc -l <"$IS/t2.sorular"))"
        return 1
    fi
    if [[ -z $T2_SORULAR ]]; then
        log "NOT: hocanın 20 sabit sorgusu ve beklenen ID listesi repoda yok; betiğin ürettiği 20 soru kullanılıyor"
        echo "Sorular: betiğin ürettiği 20 soru (resmi liste değil)" >>"$KANIT/t2-ozet.txt"
    fi
    ask_calistir "$IS/t2.sorular" "$IS/t2.ask-once"
    cp "$IS/t2.ask-once" "$KANIT/t2-ask-once.txt"
    sebep=$(ask_kontrol "$IS/t2.ask-once" "RESULTS 10 $DUGUM_SAYISI/$DUGUM_SAYISI") || {
        T2_NEDEN="çökme öncesi ASK: $sebep"
        return 1
    }

    # 4. Bir depolama düğümü SIGKILL ile durdurulur ve OLU olması beklenir.
    hedef=${HEDEF:-$((RANDOM % DUGUM_SAYISI + 1))}
    cid=$(konteyner "$hedef")
    id=$(dugum_kimligi "$cid")
    if [[ -z $cid || -z $id || $(stats_durum "$id") != CANLI ]]; then
        T2_NEDEN="hedef düğüm bulunamadı (sıra $hedef, konteyner '${cid:0:12}', kimlik '$id')"
        return 1
    fi
    log "T2: dugum-$id (Compose sırası $hedef, konteyner ${cid:0:12}) SIGKILL ile durduruluyor"
    docker kill -s KILL "$cid" >/dev/null || {
        T2_NEDEN="docker kill başarısız"
        return 1
    }
    olu() { stats && [[ $(stats_durum "$id") == OLU ]]; }
    bekle_kosul 30 "dugum-$id OLU" olu || {
        T2_NEDEN="dugum-$id OLU görünmedi"
        return 1
    }
    cp "$IS/stats" "$KANIT/t2-stats-olu.txt"
    log "T2: dugum-$id OLU; $(docker inspect -f 'çalışıyor={{.State.Running}} çıkış={{.State.ExitCode}}' "$cid")"

    # 5. 10.000 GET birebir, aynı 20 ASK 10, katılım 4/4.
    log "T2: $T2_KAYIT GET (düğüm kapalı)"
    ozet=$(toplu_get "$IS/t2.veri" "$T2_AKIS" "$IS/t2get")
    log "T2 GET: $ozet"
    echo "GET (dugum-$id kapalı): $ozet" >>"$KANIT/t2-ozet.txt"
    head -50 "$IS/t2get.hatali" >"$KANIT/t2-get-hatali.txt"

    ask_calistir "$IS/t2.sorular" "$IS/t2.ask-sonra"
    cp "$IS/t2.ask-sonra" "$KANIT/t2-ask-sonra.txt"
    local canli=$((DUGUM_SAYISI - 1)) ask_sebep="" fark
    ask_sebep=$(ask_kontrol "$IS/t2.ask-sonra" "RESULTS 10 $canli/$canli") || ask_sebep="katılım: $ask_sebep"
    fark=$(diff <(awk -F'\t' '$2 == "R"' "$IS/t2.ask-once") <(awk -F'\t' '$2 == "R"' "$IS/t2.ask-sonra"))
    if [[ -n $fark ]]; then
        printf '%s\n' "$fark" >"$KANIT/t2-ask-fark.txt"
        ask_sebep+="${ask_sebep:+; }sonuçlar farklı (sorgular: $(grep -E '^[<>]' <<<"$fark" | cut -f1 | cut -c3- | sort -un | head -5 | paste -sd,))"
    fi
    log "T2 ASK: ${ask_sebep:-20 sorgunun 10 sonucu aynı, katılım $DUGUM_SAYISI/$DUGUM_SAYISI → $canli/$canli}"

    # 6. Sonuç.
    local dogru
    dogru=$(alan DOGRU "$ozet")
    if [[ $dogru != "$T2_KAYIT" ]]; then
        T2_NEDEN="GET: $dogru/$T2_KAYIT doğru; örnek: $(ornek "$IS/t2get.hatali" 3)"
    fi
    if [[ -n $ask_sebep ]]; then
        T2_NEDEN+="${T2_NEDEN:+; }ASK: $ask_sebep"
    fi
    [[ -n $T2_NEDEN ]] && return 1
    echo "ASK: 20 sorgu × 10 sonuç aynı; başlık $DUGUM_SAYISI/$DUGUM_SAYISI → $canli/$canli" >>"$KANIT/t2-ozet.txt"
    T2_SONUC=GECTI
    T2_NEDEN="$dogru/$T2_KAYIT GET doğru, 20/20 ASK aynı, dugum-$id kapalı"
    ((T2_KAYIT == 10000)) || T2_NEDEN+=", prova: $T2_KAYIT kayıt"
}

# ------------------------------------------------------------------ T3

t3() {
    local sebep hedef cid id
    T3_NEDEN=""
    kume_kur "efe-cokme-t3-$ZAMAN-$$" || {
        T3_NEDEN="kurulum: $KURULUM_NEDEN"
        return 1
    }
    veri_uret 3000001 "$T3_KAYIT" T3 "$IS/t3.veri"
    akislara_bol "$IS/t3.veri" ADD "$T3_AKIS" "$IS/t3add"

    # 1. Yük başlar; her bağlantının cevapları kendi dosyasına yazılır.
    local k pids=() bas=$SECONDS
    log "T3: $T3_KAYIT ADD arka planda başlıyor ($T3_AKIS bağlantı)"
    for ((k = 0; k < T3_AKIS; k++)); do
        gonder "$IS/t3add.$k.in" "$IS/t3add.$k.out" 900 &
        pids+=($!)
    done
    yanit_sayisi() { cat "$IS"/t3add.*.out 2>/dev/null | grep -vc '^BYE$'; }
    suren() {
        local p n=0
        for p in "${pids[@]}"; do kill -0 "$p" 2>/dev/null && n=$((n + 1)); done
        echo "$n"
    }

    # 2. Yük gerçekten sürerken hedef seçilir: önce en az %5 yanıt gelmiş olmalı.
    local esik=$((T3_KAYIT * 5 / 100))
    yeterli() { (($(yanit_sayisi) >= esik)) || (($(suren) < T3_AKIS)); }
    YOKLAMA_SN=0.1 bekle_kosul 300 "ilk $esik yanıt" yeterli
    local once_suren once_yanit
    once_suren=$(suren)
    once_yanit=$(yanit_sayisi)
    if ((once_suren < T3_AKIS)); then
        T3_NEDEN="yük öldürmeden önce bitti ya da koptu ($once_suren/$T3_AKIS bağlantı sürüyor)"
        wait
        return 1
    fi
    stats || true
    hedef=${HEDEF:-$((RANDOM % DUGUM_SAYISI + 1))}
    cid=$(konteyner "$hedef")
    id=$(dugum_kimligi "$cid")
    if [[ -z $cid || -z $id || $(stats_durum "$id") != CANLI ]]; then
        T3_NEDEN="hedef düğüm bulunamadı (sıra $hedef, kimlik '$id')"
        wait
        return 1
    fi
    cp "$IS/stats" "$KANIT/t3-stats-oldurme-oncesi.txt"

    # 3. SIGKILL. Öldürme anında her bağlantıda kaç cevap geldiği saklanır.
    declare -A anlik=()
    for ((k = 0; k < T3_AKIS; k++)); do anlik[$k]=$(grep -vc '^BYE$' "$IS/t3add.$k.out"); done
    docker kill -s KILL "$cid" >/dev/null || {
        T3_NEDEN="docker kill başarısız"
        wait
        return 1
    }
    local oldurme_yanit=0 sonra_suren
    for ((k = 0; k < T3_AKIS; k++)); do oldurme_yanit=$((oldurme_yanit + anlik[$k])); done
    sonra_suren=$(suren)
    log "T3: dugum-$id (Compose sırası $hedef) SIGKILL; o anda $oldurme_yanit/$T3_KAYIT yanıt, $sonra_suren/$T3_AKIS bağlantı sürüyor"
    echo "Öldürme: dugum-$id, $((SECONDS - bas)). sn, $oldurme_yanit yanıt alınmıştı, $sonra_suren/$T3_AKIS bağlantı sürüyordu" >"$KANIT/t3-ozet.txt"

    # 4. OLU beklenir. Aynı konteyner (aynı kimlik dosyası ve veri birimi) yeniden başlatılır.
    # OLU görülmeden başlatılırsa koordinatör kimliği başka bir canlı adreste sanıp yeni kimlik verebilir.
    olu() { stats && [[ $(stats_durum "$id") == OLU ]]; }
    bekle_kosul 30 "dugum-$id OLU" olu || {
        T3_NEDEN="dugum-$id OLU görünmedi"
        wait
        return 1
    }
    local olu_yanit
    olu_yanit=$(yanit_sayisi)
    log "T3: dugum-$id OLU; yanıt $oldurme_yanit → $olu_yanit (yük sürüyor: $(suren)/$T3_AKIS); yeniden başlatılıyor"
    docker start "$cid" >/dev/null || {
        T3_NEDEN="docker start başarısız"
        wait
        return 1
    }
    geri() { stats && [[ $(stats_durum "$id") == CANLI ]] && (($(stats_satir) == DUGUM_SAYISI)); }
    bekle_kosul 60 "dugum-$id yeniden CANLI" geri || {
        T3_NEDEN="dugum-$id aynı kimlikle geri dönmedi ($(stats_satir) düğüm satırı)"
        wait
        return 1
    }
    local geri_yanit geri_suren
    geri_yanit=$(yanit_sayisi)
    geri_suren=$(suren)
    log "T3: dugum-$id yeniden CANLI; yanıt $geri_yanit, yük sürüyor: $geri_suren/$T3_AKIS"
    echo "Yanıt sayısı: öldürmede $oldurme_yanit, OLU'da $olu_yanit, geri dönüşte $geri_yanit (o anda $geri_suren bağlantı sürüyor)" >>"$KANIT/t3-ozet.txt"

    # 5. Yükün bitmesi beklenir.
    local p hata=0
    for p in "${pids[@]}"; do wait "$p" || hata=$((hata + 1)); done
    eslestir "$IS/t3add" "$T3_AKIS" "$IS/t3add.eslesme"
    local ozet
    ozet=$(add_ozet "$IS/t3add.eslesme")
    log "T3 ADD: $ozet, $((SECONDS - bas)) sn, hatayla biten bağlantı $hata"
    echo "ADD: $ozet" >>"$KANIT/t3-ozet.txt"
    if (($(alan OK "$ozet") == 0)); then
        T3_NEDEN="hiç OK alınmadı ($ozet)"
        return 1
    fi
    if (($(alan FAZLA "$ozet") > 0)); then
        T3_NEDEN="cevap sayısı istek sayısından fazla; eşleştirme güvenilmez"
        return 1
    fi

    # 6. OK almış her id okunur. ERROR ve yanıtsızlar ayrıca raporlanır.
    awk -F'\t' 'NR == FNR {if ($2 == "OK") ok[$1]; next} $1 in ok' "$IS/t3add.eslesme" "$IS/t3.veri" >"$IS/t3.ok"
    awk -F'\t' 'NR == FNR {if ($2 != "OK" && $1 != "FAZLA_CEVAP") d[$1]; next} $1 in d' "$IS/t3add.eslesme" "$IS/t3.veri" >"$IS/t3.diger"
    local ok_sayi ok_ozet diger_ozet=""
    ok_sayi=$(wc -l <"$IS/t3.ok")
    ok_ozet=$(toplu_get "$IS/t3.ok" "$T3_AKIS" "$IS/t3getok")
    log "T3 GET (OK almış $ok_sayi id): $ok_ozet"
    echo "GET, OK almış $ok_sayi id: $ok_ozet" >>"$KANIT/t3-ozet.txt"
    head -50 "$IS/t3getok.hatali" >"$KANIT/t3-get-hatali.txt"
    if [[ -s $IS/t3.diger ]]; then
        diger_ozet=$(toplu_get "$IS/t3.diger" 1 "$IS/t3getdiger")
        log "T3 GET (OK almamış $(wc -l <"$IS/t3.diger") id, bilgi amaçlı): $diger_ozet"
        echo "GET, OK almamış $(wc -l <"$IS/t3.diger") id (bilgi): $diger_ozet" >>"$KANIT/t3-ozet.txt"
    fi

    # 7. Yeniden açılan düğüm: günlük, kimlik ve kendi kopyasındaki eski kayıtlar.
    local gunluk katilma acilis_hata calisiyor
    gunluk=$(docker logs "$cid" 2>&1)
    printf '%s\n' "$gunluk" >"$KANIT/t3-dugum-$id.log"
    katilma=$(grep -c "kümeye katıldı: dugum-$id," <<<"$gunluk")
    acilis_hata=$(grep -cE 'disk deposu açılamadı|panic:|fatal error' <<<"$gunluk")
    calisiyor=$(docker inspect -f '{{.State.Running}}' "$cid")
    dc exec -T koordinator cat /veri/katalog.log >"$IS/t3.katalog" 2>>"$KANIT/hata.log"
    local katalog_n dugum_n
    katalog_n=$(awk -v d="$id" '{for (i = 4; i <= 3 + $3; i++) if ($i == d) n++} END {print n + 0}' "$IS/t3.katalog")
    # STATS'taki kayıt sayısı düğümün 2 sn'lik kalp atışıyla gelir; güncellenmesi beklenir.
    sayi_tamam() { stats && (($(stats_sayi "$id") >= katalog_n)); }
    bekle_kosul 20 "dugum-$id kayıt sayısı ≥ $katalog_n" sayi_tamam || true
    cp "$IS/stats" "$KANIT/t3-stats-son.txt"
    dugum_n=$(stats_sayi "$id")
    log "T3: dugum-$id katılma $katilma kez, açılış hatası $acilis_hata, çalışıyor=$calisiyor, kayıt $dugum_n (katalogda bu düğümde $katalog_n)"
    echo "dugum-$id: 'kümeye katıldı' $katilma kez, açılış hatası $acilis_hata, kayıt $dugum_n, katalogda $katalog_n" >>"$KANIT/t3-ozet.txt"

    # Öldürmeden önce OK almış ve kopyası bu düğümde olan kayıtlar, diğer kopya da
    # durdurulup yalnızca bu düğümden okunur.
    for ((k = 0; k < T3_AKIS; k++)); do
        paste "$IS/t3add.$k.id" <(grep -v '^BYE$' "$IS/t3add.$k.out") | head -"${anlik[$k]}"
    done | awk -F'\t' '$2 == "OK" {print $1}' >"$IS/t3.once-ok"
    local es
    es=$(awk -v d="$id" 'NR == FNR {o[$1]; next}
        ($1 in o) && $3 == 2 && ($4 == d || $5 == d) {print ($4 == d ? $5 : $4)}' \
        "$IS/t3.once-ok" "$IS/t3.katalog" | sort | uniq -c | sort -rn | awk 'NR == 1 {print $2}')
    local eski_ozet="" eski_n=0
    if [[ -n $es ]]; then
        awk -v d="$id" -v e="$es" 'NR == FNR {o[$1]; next}
            ($1 in o) && $3 == 2 && (($4 == d && $5 == e) || ($4 == e && $5 == d)) {print $1}' \
            "$IS/t3.once-ok" "$IS/t3.katalog" | head -500 >"$IS/t3.eski-id"
        awk -F'\t' 'NR == FNR {s[$1]; next} $1 in s' "$IS/t3.eski-id" "$IS/t3.veri" >"$IS/t3.eski"
        eski_n=$(wc -l <"$IS/t3.eski")
        local ecid=""
        local n
        for n in $(seq 1 "$DUGUM_SAYISI"); do
            [[ $(dugum_kimligi "$(konteyner "$n")") == "$es" ]] && ecid=$(konteyner "$n")
        done
        if [[ -n $ecid ]] && ((eski_n > 0)); then
            log "T3: diğer kopya dugum-$es durduruluyor; $eski_n eski kayıt yalnızca dugum-$id'den okunacak"
            docker kill -s KILL "$ecid" >/dev/null
            olu_es() { stats && [[ $(stats_durum "$es") == OLU ]]; }
            if bekle_kosul 30 "dugum-$es OLU" olu_es; then
                eski_ozet=$(toplu_get "$IS/t3.eski" 1 "$IS/t3geteski")
                log "T3 GET (yalnız dugum-$id'de, öldürmeden önceki $eski_n kayıt): $eski_ozet"
                echo "GET, öldürmeden önce OK almış ve yalnız dugum-$id'de kalan $eski_n kayıt: $eski_ozet" >>"$KANIT/t3-ozet.txt"
            fi
        fi
    fi

    # 8. Sonuç.
    local dogru
    dogru=$(alan DOGRU "$ok_ozet")
    ((dogru == ok_sayi)) || T3_NEDEN="OK almış $ok_sayi id'den $dogru doğru; örnek: $(ornek "$IS/t3getok.hatali" 3)"
    if [[ -n $diger_ozet ]] && (($(alan YANLIS "$diger_ozet") > 0)); then
        T3_NEDEN+="${T3_NEDEN:+; }OK almamış kayıtlarda yanlış metin"
    fi
    ((katilma >= 2)) || T3_NEDEN+="${T3_NEDEN:+; }dugum-$id aynı kimlikle yeniden katılmadı"
    ((acilis_hata == 0)) || T3_NEDEN+="${T3_NEDEN:+; }dugum-$id günlüğünde açılış hatası"
    [[ $calisiyor == true ]] || T3_NEDEN+="${T3_NEDEN:+; }dugum-$id çalışmıyor"
    [[ -n $dugum_n ]] && ((dugum_n >= katalog_n)) || T3_NEDEN+="${T3_NEDEN:+; }dugum-$id kayıt sayısı katalogdan az ($dugum_n < $katalog_n)"
    if [[ -z $eski_ozet ]]; then
        T3_NEDEN+="${T3_NEDEN:+; }yeniden açılan düğümdeki eski kayıtlar doğrulanamadı"
    elif (($(alan DOGRU "$eski_ozet") != eski_n)); then
        T3_NEDEN+="${T3_NEDEN:+; }yeniden açılan düğümden $(alan DOGRU "$eski_ozet")/$eski_n eski kayıt doğru"
    fi
    [[ -n $T3_NEDEN ]] && return 1
    T3_SONUC=GECTI
    T3_NEDEN="OK almış $dogru/$ok_sayi id doğru, $(alan ERROR "$ozet") ERROR, $(alan YANITSIZ "$ozet") yanıtsız; dugum-$id geri döndü, eski $eski_n kaydı doğru"
}

# ------------------------------------------------------------------ ana akış

log "cokme-testi.sh başladı: $SENARYO, repo $KOK, kanıt $KANIT"
( cd "$KOK" && git rev-parse --short HEAD 2>/dev/null && git status --short 2>/dev/null ) >"$KANIT/kaynak.txt"
if ! sebep=$(onkosul); then
    sebep=${sebep:-beklenmeyen hata}
    T2_NEDEN="önkoşul: $sebep"
    T3_NEDEN="önkoşul: $sebep"
    log "önkoşul sağlanmadı: $sebep"
    sonuc_bas
    exit 1
fi
ek_dosya_yaz
[[ $SENARYO == t3 ]] || t2 || log "T2 KALDI: $T2_NEDEN"
[[ $SENARYO == t2 ]] || t3 || log "T3 KALDI: $T3_NEDEN"
sonuc_bas
exit $?
