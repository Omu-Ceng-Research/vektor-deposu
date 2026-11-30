#!/usr/bin/env bash
# KÜME MAKİNESİ
#
# Grubun dil modeline ayrılmayan makinelerinde dağıtık sistem çalışmaktadır.
# Makinelerden biri koordinatörü, hepsi (koordinatör makinesi dahil) istedikleri
# kadar depolama düğümünü çalıştırmaktadır. Her düğüm ayrı bir terminalde
# başlatılmaktadır; günlükleri o terminalde görülmekte, Ctrl+C ile durdurulmaktadır.
#
# Kullanım:
#   bash scripts/kume-makinesi.sh koordinator <dil-modeli-IP|yok>
#   bash scripts/kume-makinesi.sh dugum <koordinator-IP> [no]       (no: 1-9, varsayılan 1)
#   bash scripts/kume-makinesi.sh durdur
#
# Örnek (dil modeli 10.0.0.7'de, koordinatör 10.0.0.5'te):
#   10.0.0.5, 1. terminal:   bash scripts/kume-makinesi.sh koordinator 10.0.0.7
#   10.0.0.5, 2. terminal:   bash scripts/kume-makinesi.sh dugum 10.0.0.5 1
#   10.0.0.12, 1. terminal:  bash scripts/kume-makinesi.sh dugum 10.0.0.5 1
#   10.0.0.12, 2. terminal:  bash scripts/kume-makinesi.sh dugum 10.0.0.5 2
#
# Düğümün adı makinenin IP'sinin son sayısından ve düğüm numarasından oluşmaktadır:
# 10.0.0.12 makinesindeki 2. düğüm "dugum-122" olmakta, 7102 portunu dinlemekte ve
# her açılışta aynı kimliği ve aynı veri klasörünü kullanmaktadır.
#
# Depo türü .env dosyasındaki DEPO değişkeninden alınmaktadır (bellek | disk).
# IP kendiliğinden bulunamazsa (Windows/WSL) IP değişkeniyle verilmelidir:
#   IP=10.0.0.12 bash scripts/kume-makinesi.sh dugum 10.0.0.5 1
set -euo pipefail
cd "$(dirname "$0")/.."

ip_bul() {
    if [[ -n ${IP:-} ]]; then echo "$IP"; return; fi
    if grep -qi microsoft /proc/version 2>/dev/null; then return; fi
    if command -v ip >/dev/null; then
        ip -4 route get 1.1.1.1 2>/dev/null | awk '{for (i = 1; i < NF; i++) if ($i == "src") print $(i + 1)}'
    elif command -v ipconfig >/dev/null; then
        ipconfig getifaddr en0 2>/dev/null || true
    fi
}

ip_gerekli() {
    local ip
    ip=$(ip_bul)
    if [[ -z $ip ]]; then
        echo "HATA: bu makinenin laboratuvar IP'si bulunamadı. Windows'ta 'ipconfig' ile" >&2
        echo "      IPv4 adresine bakıp IP=<adres> bash scripts/kume-makinesi.sh ... şeklinde veriniz." >&2
        exit 1
    fi
    echo "$ip"
}

kullanim() { sed -n '2,27p' "$0" | sed 's/^# \{0,1\}//'; exit 1; }

command -v docker >/dev/null || { echo "HATA: docker bulunamadı (go-baslangic reposundaki kuruluma bakınız)"; exit 1; }

case ${1:-} in
koordinator)
    model=${2:-}
    [[ -n $model ]] || kullanim
    if [[ $model == yok ]]; then
        uretici=""
        echo "Dil modeli olmadan başlatılıyor: ANSWER komutu 'ERROR URETICI_YOK' döndürecektir."
    else
        uretici=http://$model:8081
        printf 'Dil modeline erişim deneniyor (%s)... ' "$uretici"
        if curl -sf -m 5 "$uretici/health" >/dev/null; then
            echo "tamam"
        else
            echo "ULAŞILAMADI"
            echo "  Dil modeli makinesinde 'bash scripts/dil-modeli.sh' çalışıyor mu, IP doğru mu,"
            echo "  güvenlik duvarı 8081 portuna izin veriyor mu? Koordinatör yine de başlatılmaktadır;"
            echo "  dil modeli açılınca ANSWER kendiliğinden çalışacaktır."
        fi
    fi
    ip=$(ip_bul)
    echo "Koordinatör derleniyor (ilk seferde birkaç dakika sürebilir)..."
    docker compose build -q koordinator
    URETICI=$uretici docker compose up -d --no-deps koordinator
    echo
    echo "============================================================"
    echo " Koordinatör çalışıyor."
    if [[ -n $ip ]]; then
        echo " Düğüm makinelerinde:   bash scripts/kume-makinesi.sh dugum $ip <no>"
    else
        echo " Düğüm makinelerinde:   bash scripts/kume-makinesi.sh dugum <bu-makinenin-IP'si> <no>"
    fi
    echo " Masal yüklemek:        docker compose exec koordinator bash /kod/scripts/yukle.sh /kod/veri/grup-NN.txt"
    echo " Soru sormak:           docker compose exec koordinator bash /kod/scripts/sor.sh \"ANSWER 5 <soru>\""
    echo " Durdurmak:             bash scripts/kume-makinesi.sh durdur"
    echo " Güvenlik duvarı 7000 ve 7001 portlarına izin vermelidir."
    echo "============================================================"
    echo " Koordinatörün günlükleri aşağıdadır (Ctrl+C yalnızca izlemeyi bırakır)."
    echo
    exec docker compose logs -f --tail 20 koordinator
    ;;

dugum)
    koordinator=${2:-}
    no=${3:-1}
    [[ -n $koordinator ]] || kullanim
    [[ $no =~ ^[1-9]$ ]] || { echo "HATA: düğüm numarası 1 ile 9 arasında olmalıdır"; exit 1; }
    ip=$(ip_gerekli)
    # Konteynerin içinden 127.0.0.1 konteynerin kendisidir; aynı makinedeki
    # koordinatöre makinenin IP'si üzerinden gidilmektedir.
    if [[ $koordinator == 127.0.0.1 || $koordinator == localhost ]]; then
        koordinator=$ip
    fi
    ad=dugum-${ip##*.}$no
    port=$((7100 + no))
    depo=$(sed -n 's/^DEPO=//p' .env 2>/dev/null | tail -1)
    depo=${DEPO:-${depo:-bellek}}

    if docker ps -q -f name="^$ad\$" | grep -q .; then
        echo "HATA: $ad zaten çalışıyor (başka bir terminalde). Başka bir numara veriniz."
        exit 1
    fi
    echo "Düğüm derleniyor (ilk seferde birkaç dakika sürebilir)..."
    docker compose build -q dugum
    echo "============================================================"
    echo " $ad başlatılıyor: koordinatör $koordinator:7001, ilan $ip:$port, depo $depo"
    echo " kill -9 ile öldürmek (başka bir terminalden):  docker kill -s KILL $ad"
    echo " Yeniden başlatmak: bu komutu tekrar çalıştırınız (aynı kimlik, aynı veri)."
    echo " Güvenlik duvarı $port portuna izin vermelidir."
    echo "============================================================"
    exec docker compose run --rm --no-deps --name "$ad" -p "$port:7100" dugum \
        dugum -koordinator "$koordinator:7001" -dinle 0.0.0.0:7100 -ilan "$ip:$port" \
        -ad "$ad" -veri "/veri/{ad}" -depo "$depo"
    ;;

durdur)
    dugumler=$(docker ps -aq -f name='^dugum-[0-9]+$')
    [[ -n $dugumler ]] && docker rm -f $dugumler >/dev/null
    docker compose stop koordinator >/dev/null 2>&1 || true
    echo "küme durduruldu (veriler duruyor; silmek için: docker compose down -v)"
    ;;

*) kullanim ;;
esac
