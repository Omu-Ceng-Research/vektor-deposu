#!/usr/bin/env bash
# DİL MODELİ MAKİNESİ
#
# Grubun bilgisayarlarından biri (belleği en fazla olan; varsa NVIDIA ekran kartlı olan)
# dil modeline ayrılmaktadır. Bu script modeli
# (gerekirse) indirmekte, llama.cpp sunucusunu bir konteynerde başlatmakta ve
# laboratuvar ağındaki diğer makinelere 8081 portundan açmaktadır. Koordinatör
# ANSWER komutunda bu sunucuya HTTP ile bağlanmaktadır.
#
# Kullanım:
#   bash scripts/dil-modeli.sh [kucuk|orta|buyuk] [--gpu]    modeli başlatır (varsayılan: kucuk)
#   bash scripts/dil-modeli.sh dene [adres]                   bir soru gönderip süresini ölçer
#   bash scripts/dil-modeli.sh durdur                         sunucuyu durdurur
#
# Modeller:
#   kucuk  Qwen3.5-0.8B  imajın içinde gelmektedir, indirme yok, ~1,5 GB RAM
#   orta   Qwen3.5-4B    ~3,0 GB indirilir, ~4 GB RAM
#   buyuk  Qwen3.5-9B    ~5,7 GB indirilir, ~7 GB RAM (NVIDIA ekran kartı önerilir)
#
#   THREADS=4 ile kullanılacak işlemci çekirdeği sayısı verilebilmektedir
#   (varsayılan: llama.cpp kendisi seçmektedir).
#
#   --gpu  NVIDIA ekran kartı kullanılır (Linux'ta nvidia-container-toolkit,
#          Windows'ta Docker Desktop + WSL2 + güncel NVIDIA sürücüsü gerekmektedir).
#
# Bilgisayarın laboratuvar ağındaki IP'si kendiliğinden bulunamazsa IP
# değişkeniyle verilmelidir:   IP=10.0.0.7 bash scripts/dil-modeli.sh orta
set -euo pipefail
cd "$(dirname "$0")/.."

AD=vektor-dil-modeli
PORT=${PORT:-8081}
IMAJ_CPU=ghcr.io/omu-ceng-research/sysprog-go:llm
IMAJ_GPU=ghcr.io/ggml-org/llama.cpp:server-cuda-b11552

# Laboratuvar ağındaki IP: Linux'ta varsayılan rotanın kaynağı, macOS'ta en0.
# WSL2'nin kendi IP'si sanal bir ağa aittir; Windows'un IP'si (ipconfig) gerekmektedir.
ip_bul() {
    if [[ -n ${IP:-} ]]; then echo "$IP"; return; fi
    if grep -qi microsoft /proc/version 2>/dev/null; then return; fi
    if command -v ip >/dev/null; then
        ip -4 route get 1.1.1.1 2>/dev/null | awk '{for (i = 1; i < NF; i++) if ($i == "src") print $(i + 1)}'
    elif command -v ipconfig >/dev/null; then
        ipconfig getifaddr en0 2>/dev/null || true
    fi
}

dene() {
    local adres=${1:-http://127.0.0.1:$PORT}
    echo "Soru gönderiliyor: $adres"
    local basla bitis cevap
    basla=$(date +%s.%N)
    cevap=$(curl -sS -m 300 "$adres/v1/chat/completions" -H 'Content-Type: application/json' -d '{
        "messages": [
          {"role": "system", "content": "Yalnızca verilen BAĞLAM bilgisini kullan. Kısa ve düzgün Türkçe ile cevap ver."},
          {"role": "user", "content": "BAĞLAM:\n- Edric Holt’un atının adı Gümüşyele idi.\n- Edric, kuzey kasabasında demircilik yapıyordu.\n\nSORU: Edric’in atının adı neydi?"}
        ],
        "temperature": 0.2, "max_tokens": 200}')
    bitis=$(date +%s.%N)
    echo "$cevap" | sed -n 's/.*"content":"\([^"]*\)".*/Cevap: \1/p'
    echo "$cevap" | sed -n 's/.*"predicted_per_second":\([0-9.]*\).*/Üretim hızı: \1 token\/sn/p'
    awk -v a="$basla" -v b="$bitis" 'BEGIN { printf "Toplam süre: %.1f sn\n", b - a }'
}

case ${1:-kucuk} in
durdur)
    docker rm -f "$AD" >/dev/null 2>&1 && echo "dil modeli durduruldu" || echo "çalışan dil modeli yok"
    exit 0 ;;
dene)
    dene "${2:-}"
    exit 0 ;;
kucuk) dosya=qwen3.5-0.8b-q8_0.gguf; boyut=0; sha="" ;;
orta)
    dosya=Qwen3.5-4B-Q4_K_M.gguf; boyut=3032091584
    url=https://huggingface.co/ggml-org/Qwen3.5-4B-GGUF/resolve/main/$dosya
    sha=217002fa8008ef4fc6d548353a3aebef055a96e6ff8e0e2c0953ef8254a89c14 ;;
buyuk)
    dosya=Qwen3.5-9B-Q4_K_M.gguf; boyut=5680522464
    url=https://huggingface.co/unsloth/Qwen3.5-9B-GGUF/resolve/main/$dosya
    sha=03b74727a860a56338e042c4420bb3f04b2fec5734175f4cb9fa853daf52b7e8 ;;
*)
    sed -n '2,24p' "$0" | sed 's/^# \{0,1\}//'
    exit 1 ;;
esac
gpu=false
[[ ${2:-} == --gpu ]] && gpu=true

command -v docker >/dev/null || { echo "HATA: docker bulunamadı (go-baslangic reposundaki kuruluma bakınız)"; exit 1; }

# Büyük modeller bir kez indirilmekte, modeller/ klasöründe saklanmaktadır. İndirme
# yarıda kalırsa script tekrar çalıştırıldığında kaldığı yerden devam etmektedir.
if [[ $boyut != 0 && ! -f modeller/$dosya ]]; then
    mkdir -p modeller
    echo "$dosya indiriliyor (~$((boyut / 1000000)) MB, bir kez)..."
    curl -fL -C - --retry 5 -o "modeller/$dosya.part" "$url"
    echo "SHA-256 kontrol ediliyor..."
    if command -v sha256sum >/dev/null; then
        bulunan=$(sha256sum "modeller/$dosya.part" | cut -d' ' -f1)
    else
        bulunan=$(shasum -a 256 "modeller/$dosya.part" | cut -d' ' -f1)
    fi
    if [[ $bulunan != "$sha" ]]; then
        echo "HATA: dosya bozuk indi (beklenen $sha, bulunan $bulunan)."
        echo "      rm modeller/$dosya.part ile silip tekrar deneyiniz."
        exit 1
    fi
    mv "modeller/$dosya.part" "modeller/$dosya"
fi

# Bağlam 8192 token'dır ve 2 eş zamanlı isteğe (slot) bölünmektedir: istek başına 4096.
argumanlar=(--host 0.0.0.0 --port 8081 --ctx-size 8192 --parallel 2 --reasoning off --no-webui)
[[ -n ${THREADS:-} ]] && argumanlar+=(--threads "$THREADS")
if [[ $boyut == 0 ]]; then
    argumanlar+=(--model /opt/modeller/$dosya)
else
    argumanlar+=(--model /modeller/$dosya)
fi

docker rm -f "$AD" >/dev/null 2>&1 || true
if $gpu; then
    docker run -d --name "$AD" --restart unless-stopped --gpus all -p "$PORT:8081" \
        -v "$PWD/modeller:/modeller:ro" "$IMAJ_GPU" "${argumanlar[@]}" --n-gpu-layers 99 >/dev/null
else
    docker run -d --name "$AD" --restart unless-stopped -p "$PORT:8081" \
        -v "$PWD/modeller:/modeller:ro" -e LD_LIBRARY_PATH=/opt/llama \
        --entrypoint /opt/llama/llama-server "$IMAJ_CPU" "${argumanlar[@]}" >/dev/null
fi

printf 'Model yükleniyor'
for _ in $(seq 1 180); do
    if curl -sf "http://127.0.0.1:$PORT/health" >/dev/null 2>&1; then break; fi
    if ! docker ps -q -f name="^$AD\$" | grep -q .; then
        echo; echo "HATA: sunucu kapandı. Son günlük satırları:"; docker logs --tail 20 "$AD"; exit 1
    fi
    printf '.'; sleep 1
done
echo
curl -sf "http://127.0.0.1:$PORT/health" >/dev/null || { echo "HATA: sunucu 3 dakikada hazır olmadı (docker logs $AD)"; exit 1; }

dene "http://127.0.0.1:$PORT"

ip=$(ip_bul)
echo
echo "============================================================"
if [[ -n $ip ]]; then
    echo " Dil modeli hazır:  http://$ip:$PORT"
    echo
    echo " Koordinatör makinesinde şu komut çalıştırılmalıdır:"
    echo "   bash scripts/kume-makinesi.sh koordinator $ip"
else
    echo " Dil modeli hazır, ancak bu makinenin laboratuvar IP'si bulunamadı."
    echo " Windows'ta 'ipconfig' ile IPv4 adresine bakınız; koordinatör makinesinde:"
    echo "   bash scripts/kume-makinesi.sh koordinator <bu-makinenin-IP'si>"
fi
echo
echo " Günlükler:   docker logs -f $AD"
echo " Durdurmak:   bash scripts/dil-modeli.sh durdur"
echo " Not: güvenlik duvarı $PORT portuna gelen bağlantılara izin vermelidir."
echo "============================================================"
