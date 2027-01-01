#!/usr/bin/env bash
# ★ BU SCRIPT SİZİN YAZACAĞINIZ KISIMDIR.
#
# Ödev dokümanındaki T2 ve T3 senaryolarını otomatik çalıştırmalı ve her biri
# için sonucu GECTI ya da KALDI olarak basmalıdır. Örnek çıktı:
#
#   T2 (1 düğüm kill -9, 10.000 GET + 20 ASK):  GECTI
#   T3 (yük altında kill -9 ve yeniden başlatma): KALDI  (OK almış 3 id okunamadı: 4411 4412 4415)
#
# İpuçları:
#   - Kümeyi sahte-embedder ile başlatınız (EMBEDDER=sahte-embedder).
#   - Düğüm öldürmek:   docker kill -s KILL vektor-deposu-dugum-3
#     başlatmak:        docker start vektor-deposu-dugum-3
#   - Komut göndermek:  scripts/yukle.sh, scripts/sor.sh ya da doğrudan nc
#   - OK almış id'lerin listesini bir dosyada tutunuz; sonra hepsini GET ile doğrulayınız.

set -uo pipefail
cd "$(dirname "$0")/.."

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# Koordinatörün 7000 portuna tek bir TCP bağlantısı üzerinden toplu komut gönderir.
koordinatore_gonder() {
    docker compose exec -T koordinator nc -N 127.0.0.1 7000
}

# Verilen id aralığı [bas..bit] için deterministik ADD komutları üretir.
add_uret() {
    local bas=$1 bit=$2
    awk -v bas="$bas" -v bit="$bit" '
    BEGIN {
        split("Yasli_degirmenci|Genc_coban|Kuzeyli_tuccar|Demirci|Kralicenin_elcisi|Koyun_ebesi|Gezgin_sarkici|Kayikci|Kalenin_muhafizi|Kucuk_kiz", o, "|")
        split("nehrin_kiyisinda|pazar_yerinde|dag_yolunda|eski_kulede|ormanin_icinde|limanda|kervansarayda|bag_evinde|koprunun_altinda|han_avlusunda", y, "|")
        split("gumus_yuzuk|kirmizi_at|eski_harita|bir_torba_bugday|muhurlu_mektup|bakir_kazan|uc_altin|yesil_sal|kirik_kilic|bir_kafes_guvercin", n, "|")
        split("buldu|satti|sakladi|kaybetti|hediye_etti|onardi|caldi|tasidi", f, "|")
        for (id = bas; id <= bit; id++) {
            oi = ((id * 7) % 10) + 1
            yi = ((id * 13) % 10) + 1
            ni = ((id * 17) % 10) + 1
            fi = ((id * 23) % 8) + 1
            printf "ADD %d Kayit %d: %s %s %s %s.\n", id, id, o[oi], y[yi], n[ni], f[fi]
        }
        print "QUIT"
    }'
}

# Verilen id listesindeki (dosyadan) her id için GET gönderir ve beklenen metinle doğrular.
# Okunamayan veya metni yanlış gelen id-leri standart çıktıya basar.
get_dogrula() {
    local id_dosyasi=$1
    local cevap_dosyasi="$TMP/get_cevaplar.txt"

    awk '{ printf "GET %s\n", $1 } END { print "QUIT" }' "$id_dosyasi" |
        koordinatore_gonder > "$cevap_dosyasi"

    awk '
    BEGIN {
        split("Yasli_degirmenci|Genc_coban|Kuzeyli_tuccar|Demirci|Kralicenin_elcisi|Koyun_ebesi|Gezgin_sarkici|Kayikci|Kalenin_muhafizi|Kucuk_kiz", o, "|")
        split("nehrin_kiyisinda|pazar_yerinde|dag_yolunda|eski_kulede|ormanin_icinde|limanda|kervansarayda|bag_evinde|koprunun_altinda|han_avlusunda", y, "|")
        split("gumus_yuzuk|kirmizi_at|eski_harita|bir_torba_bugday|muhurlu_mektup|bakir_kazan|uc_altin|yesil_sal|kirik_kilic|bir_kafes_guvercin", n, "|")
        split("buldu|satti|sakladi|kaybetti|hediye_etti|onardi|caldi|tasidi", f, "|")
    }
    NR == FNR {
        idler[++toplam] = $1 + 0
        next
    }
    {
        sub(/\r$/, "")
        if ($0 == "BYE") next
        satir++
        cevap[satir] = $0
    }
    END {
        for (i = 1; i <= toplam; i++) {
            id = idler[i]
            oi = ((id * 7) % 10) + 1
            yi = ((id * 13) % 10) + 1
            ni = ((id * 17) % 10) + 1
            fi = ((id * 23) % 8) + 1
            beklenen = sprintf("TEXT Kayit %d: %s %s %s %s.", id, o[oi], y[yi], n[ni], f[fi])
            if (cevap[i] != beklenen) {
                print id
            }
        }
    }' "$id_dosyasi" "$cevap_dosyasi"
}

# 20 sabit ASK 10 sorgusunu çalıştırır.
# RESULTS başlığındaki canlı düğüm oranı (5/5 -> 4/4) düğüm öldüğünde doğal olarak
# değiştiği için başlığı "RESULTS <adet>" biçiminde normalize ederek sonuç satırlarını saklar.
yirmi_ask_calistir() {
    cat << 'EOF' | koordinatore_gonder | tr -d '\r' | grep -v '^BYE$' | sed -E 's/^RESULTS ([0-9]+) [0-9]+\/[0-9]+$/RESULTS \1/'
ASK 10 Yasli_degirmenci nehrin_kiyisinda ne buldu?
ASK 10 Genc_coban pazar_yerinde ne satti?
ASK 10 Kuzeyli_tuccar dag_yolunda ne sakladi?
ASK 10 Demirci eski_kulede ne kaybetti?
ASK 10 Kralicenin_elcisi ormanin_icinde ne hediye_etti?
ASK 10 Koyun_ebesi limanda ne onardi?
ASK 10 Gezgin_sarkici kervansarayda ne caldi?
ASK 10 Kayikci bag_evinde ne tasidi?
ASK 10 Kalenin_muhafizi koprunun_altinda gumus_yuzuk buldu mu?
ASK 10 Kucuk_kiz han_avlusunda kirmizi_at gordu mu?
ASK 10 Eski_harita hangi kulede saklandi?
ASK 10 Bir_torba_bugday pazar_yerinde kim satti?
ASK 10 Muhurlu_mektup ormanin_icinde kime verildi?
ASK 10 Bakir_kazan limanda kim tarafindan onarildi?
ASK 10 Uc_altin kervansarayda kim caldi?
ASK 10 Yesil_sal bag_evinde kim tasidi?
ASK 10 Kirik_kilic dag_yolunda kim kaybetti?
ASK 10 Bir_kafes_guvercin han_avlusunda kime hediye_etti?
ASK 10 Nehrin_kiyisinda uc_altin bulan kimdi?
ASK 10 Koprunun_altinda eski_harita saklayan kimdi?
QUIT
EOF
}

# Temiz bir 5 düğümlü kümeyi sahte-embedder ile başlatır ve 5 düğümün CANLI olmasını bekler.
kume_hazirla() {
    docker compose down -v >/dev/null 2>&1 || true
    EMBEDDER=sahte-embedder DUGUM_SAYISI=5 docker compose up --build -d koordinator dugum >/dev/null

    local deneme=0
    while (( deneme < 30 )); do
        local canli
        canli=$(printf 'STATS\nQUIT\n' | koordinatore_gonder 2>/dev/null | grep -c ' CANLI ' || true)
        if [[ "$canli" -eq 5 ]]; then
            sleep 2
            return 0
        fi
        sleep 1
        ((deneme++))
    done
    echo "HATA: 5 düğüm 30 saniye içinde CANLI duruma geçemedi." >&2
    return 1
}

# Verilen düğüm numarasının STATS çıktısındaki kayıt sayısını döndürür.
dugum_kayit_sayisi() {
    local no=$1
    printf 'STATS\nQUIT\n' | koordinatore_gonder 2>/dev/null | tr -d '\r' |
        awk -v no="$no" '$1 == "DUGUM" && $2 == no { print $5 }'
}

# Verilen düğüm numarasının STATS çıktısında CANLI olup olmadığını kontrol eder.
dugum_canli_mi() {
    local no=$1
    printf 'STATS\nQUIT\n' | koordinatore_gonder 2>/dev/null | tr -d '\r' |
        awk -v no="$no" '$1 == "DUGUM" && $2 == no && $4 == "CANLI" { bulundu=1 } END { exit !bulundu }'
}

genel_sonuc=0

# ==============================================================================
# SENARYO T2: 10.000 ADD -> 20 ASK -> 1 düğüm kill -9 -> 10.000 GET + 20 ASK
# ==============================================================================
t2_calistir() {
    if ! kume_hazirla; then
        echo "T2 (1 düğüm kill -9, 10.000 GET + 20 ASK):  KALDI  (küme başlatılamadı)"
        genel_sonuc=1
        return
    fi

    # 1) 8 paralel bağlantıyla toplam 10.000 ADD (id: 1..10000)
    local parca=1250
    for w in $(seq 0 7); do
        local bas=$(( w * parca + 1 ))
        local bit=$(( (w + 1) * parca ))
        (
            add_uret "$bas" "$bit" | koordinatore_gonder | tr -d '\r' | grep -c '^OK$' > "$TMP/t2_ok_$w.txt"
        ) &
    done
    wait

    local toplam_ok=0
    for w in $(seq 0 7); do
        local adet=0
        [[ -f "$TMP/t2_ok_$w.txt" ]] && adet=$(cat "$TMP/t2_ok_$w.txt")
        toplam_ok=$(( toplam_ok + adet ))
    done

    if [[ "$toplam_ok" -ne 10000 ]]; then
        echo "T2 (1 düğüm kill -9, 10.000 GET + 20 ASK):  KALDI  (10.000 ADD'den yalnızca $toplam_ok tanesi OK aldı)"
        genel_sonuc=1
        return
    fi

    # 2) Çökmeden önce 20 sabit ASK 10 sorgusunun sonuçlarını kaydet
    yirmi_ask_calistir > "$TMP/t2_ask_once.txt"
    local ask_sayisi
    ask_sayisi=$(grep -c '^RESULTS 10$' "$TMP/t2_ask_once.txt" || true)
     if [[ "$ask_sayisi" -ne 20 ]]; then
        echo "T2 (1 düğüm kill -9, 10.000 GET + 20 ASK):  KALDI  (çökme öncesi 20 ASK sorgusundan $ask_sayisi tanesi 10 sonuç döndü)"
        genel_sonuc=1
        return
    fi

    # 3) 3. düğümü kill -9 ile öldür ve koordinatörün OLU sayması için 7 sn bekle
    docker kill -s KILL vektor-deposu-dugum-3 >/dev/null
    sleep 7

    # 4) 10.000 GET doğrulaması
    seq 1 10000 > "$TMP/t2_idler.txt"
    get_dogrula "$TMP/t2_idler.txt" > "$TMP/t2_eksik.txt"
    local eksik_sayisi
    eksik_sayisi=$(wc -l < "$TMP/t2_eksik.txt" | tr -d ' ')
    if [[ "$eksik_sayisi" -ne 0 ]]; then
        local ornekler
        ornekler=$(head -n 5 "$TMP/t2_eksik.txt" | tr '\n' ' ' | sed 's/ $//')
        echo "T2 (1 düğüm kill -9, 10.000 GET + 20 ASK):  KALDI  (10.000 GET içinden $eksik_sayisi kayıt okunamadı/hatalı, örn: $ornekler)"
        genel_sonuc=1
        return
    fi

    # 5) Çökmeden sonra 20 sabit ASK 10 sorgusunu tekrar çalıştır ve karşılaştır
    yirmi_ask_calistir > "$TMP/t2_ask_sonra.txt"
    if ! diff -q "$TMP/t2_ask_once.txt" "$TMP/t2_ask_sonra.txt" >/dev/null 2>&1; then
        echo "T2 (1 düğüm kill -9, 10.000 GET + 20 ASK):  KALDI  (çökme sonrası ASK 10 sonuçları çökme öncesiyle aynı değil)"
        genel_sonuc=1
        return
    fi

    echo "T2 (1 düğüm kill -9, 10.000 GET + 20 ASK):  GECTI"
}

# ==============================================================================
# SENARYO T3: ADD yükü sürerken rastgele bir düğüm kill -9, sonra yeniden başlat
# ==============================================================================
t3_yazici() {
    local isci=$1
    local sonraki=$(( 40000 + isci * 100000 + 1 ))
    local grup=25
    local ok_dosya="$TMP/t3_ok_$isci.txt"
    : > "$ok_dosya"

    while [[ ! -f "$TMP/t3_dur" ]]; do
        local bas=$sonraki
        local bit=$(( bas + grup - 1 ))
        sonraki=$(( bit + 1 ))

        add_uret "$bas" "$bit" | koordinatore_gonder 2>/dev/null | tr -d '\r' |
            awk -v bas="$bas" '
                $0 == "BYE" { next }
                $0 == "OK"  { print bas + NR - 1 }
            ' >> "$ok_dosya" || true
    done
}

t3_calistir() {
    if ! kume_hazirla; then
        echo "T3 (yük altında kill -9 ve yeniden başlatma): KALDI  (küme başlatılamadı)"
        genel_sonuc=1
        return
    fi

    # Önce 500 taban kayıt yükleyelim ki öldürülecek düğümün diskinde kurtarılacak veri bulunsun
    add_uret 30001 30500 | koordinatore_gonder 2>/dev/null | tr -d '\r' |
        awk '$0 == "BYE" { next } $0 == "OK" { print 30000 + NR }' > "$TMP/t3_taban_ok.txt"
    sleep 3 # kalp atışıyla kayıt sayılarının STATS-a yansımasını bekle

    local hedef=$(( (RANDOM % 5) + 1 ))
    local taban_kayit
    taban_kayit=$(dugum_kayit_sayisi "$hedef")
    taban_kayit=${taban_kayit:-0}

    # 1) 4 eşzamanlı yazıcıyı arka planda başlat
    rm -f "$TMP/t3_dur"
    local pidler=()
    for w in 1 2 3 4; do
        t3_yazici "$w" &
        pidler+=("$!")
    done

    # Yazma yükünün gerçekten başladığından emin ol (en az 100 yeni OK gelene kadar bekle)
    local bekle=0
    while (( bekle < 50 )); do
        local anlik_ok
        anlik_ok=$(cat "$TMP"/t3_ok_*.txt 2>/dev/null | wc -l | tr -d ' ')
        if (( anlik_ok >= 100 )); then
            break
        fi
        sleep 0.2
        ((bekle++))
    done

    # 2) Yük tam devam ederken rastgele seçilen düğümü kill -9 ile öldür
    docker kill -s KILL "vektor-deposu-dugum-$hedef" >/dev/null

    # Düğüm ölüyken yazma yükü 3 saniye devam etsin (yedek düğüme yönlendirme testi)
    sleep 3

    # 3) Yük hâlâ sürerken düğümü yeniden başlat (açılışta CRC + ftruncate kurtarması)
    docker start "vektor-deposu-dugum-$hedef" >/dev/null

    # Düğüm kurtarılıp kümeye dönerken 3 saniye daha yazma devam etsin
    sleep 3

    # 4) Yazıcıları durdur
    touch "$TMP/t3_dur"
    for p in "${pidler[@]}"; do
        wait "$p" 2>/dev/null || true
    done

    # 5) Öldürülen düğümün kurtarma sonrası tutarlı açılıp CANLI olduğunu doğrula
    local dondu=0
    for _ in $(seq 1 15); do
        if dugum_canli_mi "$hedef"; then
            dondu=1
            break
        fi
        sleep 1
    done
    if [[ "$dondu" -ne 1 ]]; then
        echo "T3 (yük altında kill -9 ve yeniden başlatma): KALDI  (dugum-$hedef yeniden başlatıldıktan sonra CANLI olmadı)"
        genel_sonuc=1
        return
    fi

    sleep 3 # güncel kayıt sayısı için bir kalp atışı bekle
    local kurtarilan_kayit
    kurtarilan_kayit=$(dugum_kayit_sayisi "$hedef")
    kurtarilan_kayit=${kurtarilan_kayit:-0}
    if (( taban_kayit > 0 && kurtarilan_kayit < taban_kayit )); then
        echo "T3 (yük altında kill -9 ve yeniden başlatma): KALDI  (dugum-$hedef çökme öncesi $taban_kayit kaydını koruyamadı, yeniden açılışta $kurtarilan_kayit kayıt var; DEPO=disk olmalı)"
        genel_sonuc=1
        return
    fi

    # 6) OK almış BÜTÜN id-lerin GET ile doğru okunduğunu doğrula
    cat "$TMP/t3_taban_ok.txt" "$TMP"/t3_ok_*.txt | sort -n -u > "$TMP/t3_tum_ok.txt"
    local ok_sayisi
    ok_sayisi=$(wc -l < "$TMP/t3_tum_ok.txt" | tr -d ' ')
    if [[ "$ok_sayisi" -eq 0 ]]; then
        echo "T3 (yük altında kill -9 ve yeniden başlatma): KALDI  (test boyunca hiç OK alınamadı)"
        genel_sonuc=1
        return
    fi

    get_dogrula "$TMP/t3_tum_ok.txt" > "$TMP/t3_eksik.txt"
    local eksik_sayisi
    eksik_sayisi=$(wc -l < "$TMP/t3_eksik.txt" | tr -d ' ')
    if [[ "$eksik_sayisi" -ne 0 ]]; then
        local ornekler
        ornekler=$(head -n 10 "$TMP/t3_eksik.txt" | tr '\n' ' ' | sed 's/ $//')
        echo "T3 (yük altında kill -9 ve yeniden başlatma): KALDI  (OK almış $eksik_sayisi id okunamadı: $ornekler)"
        genel_sonuc=1
        return
    fi

    echo "T3 (yük altında kill -9 ve yeniden başlatma): GECTI"
}

t2_calistir
t3_calistir
exit "$genel_sonuc"
