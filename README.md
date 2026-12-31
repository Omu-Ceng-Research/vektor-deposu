# Dağıtık Vektör Deposu — Şablon

Sistem Programlama 2026–2027 dönem ödevinin şablon reposudur. Ödevin bütün
ayrıntıları (mimari, görevler, testler, puanlama, takvim) ödev metninde
anlatılmaktadır. Bu dosyada yalnızca şablonun nasıl çalıştırıldığı yer almaktadır.

### 📄 [Ödev metni için tıklayınız](odev/ODEV-METNI.md)

- [Ödevin akışı: bir cümle sisteme nasıl girer, bir soru nasıl cevaplanır?](odev/ODEV-AKISI.md)
- [Uygulama: ödevdeki sistem çağrılarının C ve Go örnekleri](uygulama/README.md)

Şablon ilk günden uçtan uca çalışmaktadır: küme kurulmakta, masallar yüklenmekte,
sorular anlamca aranmakta ve dil modeli cevap üretmektedir. Ancak kayıtlar yalnızca
bellekte ve tek kopya tutulmaktadır; bir düğüm `kill -9` ile öldürüldüğünde kayıtlar
kaybolmaktadır. Bu eksikleri gidermek sizin görevinizdir.

## Repo nasıl kullanılmalıdır?

- Bu repo, grubun **yalnızca bir üyesi** tarafından fork'lanmalıdır (sağ üstteki
  **Fork** düğmesi). Diğer üyeler bu fork'a collaborator olarak eklenmeli
  (Settings → Collaborators) ve bütün grup aynı fork üzerinde çalışmalıdır.
- Biten ödev, fork'un `main` dalına **push** edilmeli ya da dallardan pull request
  açılarak fork'un içinde **merge** edilmelidir. Şablon repoya
  (`Omu-Ceng-Research/vektor-deposu`) pull request açılmamalıdır.
- Teslim, fork'un `main` dalına konan `v1.0` etiketiyle, en geç **3 Ocak 2027 Pazar 23.59**
  yapılmaktadır (ayrıntılar: [ödev metni, 11.1](odev/ODEV-METNI.md#111-teslim)).
- 3 ve 4 kişilik gruplar için önerilen iş bölümü ve haftalık plan
  [ödev metninin 10. bölümünde](odev/ODEV-METNI.md#10-çalışma-takvimi-ve-iş-bölümü) verilmektedir.

```bash
git clone https://github.com/<fork-sahibi>/vektor-deposu
cd vektor-deposu
# ... çalışma ...
git push origin main
git tag v1.0 && git push origin v1.0      # teslim
```

## İçindekiler

| Bileşen | Dosya | Durum |
|---|---|---|
| Küme üyeliği: katılım, kalp atışı, CANLI/OLU | `koordinator/kume.go`, `dugum/uyelik.go` | hazır |
| gRPC arayüzü ve üretilmiş kodu | `proto/kume.proto`, `kumepb/` | hazır |
| Düğümler arası mesaj (Selam) | `dugum/sunucu.go`, `dugum/uyelik.go` | hazır |
| İstemci protokolü (ADD, GET, ASK, ANSWER, STATS, QUIT) | `koordinator/protokol.go`, `koordinator/sunucu.go` | hazır |
| Embedding modeli (çocuk process, pipe) | `koordinator/embedder.go`, `cmd/sahte-embedder` | hazır |
| Dil modeli ile cevap üretme | `koordinator/uretici.go` | hazır |
| Tek komutla çalıştırma | `docker-compose.yml`, `Dockerfile`, `.env` | hazır |
| Ölçüm ve test araçları (`yuk`, `onbellek`, `strace-dugum.sh`) | `cmd/yuk`, `cmd/onbellek`, `scripts/strace-dugum.sh` | hazır |
| **Görev A:** sistem çağrılarıyla diske yazma | `dugum/disk.go` | yazıldı, bkz. [bölüm 12](#12-durable-storage-on-a-node-task-a) |
| **Görev B:** shard koordinasyonu, katalog | `koordinator/yerlesim.go`, `koordinator/catalog.go` | yazıldı, bkz. [bölüm 14](#14-distribution-and-query-task-b) ve [bölüm 15](#15-the-catalog-kataloglog-task-b) |
| Çökme testi scripti (T2, T3, T4) | `scripts/cokme-testi.sh` | yazıldı, bkz. [bölüm 9](#9-crash-test-scriptscokme-testish) |
| `fsync` ölçümü (M2) | `scripts/m2-olcum.sh` | yazıldı, bkz. [bölüm 10](#10-cost-of-fsync-m2) |
| Düğüm çökme testi (T3) | `scripts/t3-dugum.sh` | yazıldı, bkz. [bölüm 11](#11-crash-recovery-of-one-node-t3) |
| Yük dengesi testi (T1) | `scripts/t1-denge.sh` | yazıldı, bkz. [bölüm 13](#13-load-balance-t1) |
| Sistem çağrısı ölçümü (M3) | `scripts/m3-olcum.sh` | yazıldı, bkz. [bölüm 16](#16-system-calls-of-one-node-m3) |
| Çok makineli kurulum | `scripts/kume-makinesi.sh`, `scripts/dil-modeli.sh` | bkz. [bölüm 7](#7-grupta-çok-makineli-çalıştırma) ve [bölüm 17](#17-running-on-four-machines) |
| Geçici yerine-koyucular | `dugum/bellek.go`, `koordinator/basit_yerlesim.go` | hazır, sonra kullanılmayacak |

## 1. Gereksinimler

- Docker Desktop (Windows, macOS) ya da Docker Engine (Linux)
- `go-baslangic` reposundaki ortam. İmajlar ilk çalıştırmada kendiliğinden
  indirilmektedir (toplam ~2,5 GB, bir kez).
- Docker Desktop'ta en az 4 GB bellek ayrılmış olmalıdır (Settings → Resources).

## 2. Tek komutla çalıştırma

Repo klasöründe:

```bash
docker compose up --build
```

1 koordinatör (gerçek embedding modeliyle), 5 depolama düğümü ve dil modeli
başlamaktadır. Düğümler kendiliğinden kümeye katılmakta ve birbirlerine selam
göndermektedir. Durdurmak için Ctrl+C'ye basınız.

Arka planda çalıştırmak ve günlükleri izlemek için:

```bash
docker compose up --build -d
docker compose logs -f koordinator
docker compose logs -f dugum
```

## 3. Masalınızı yükleme ve soru sorma

Grubunuza verilen `grup-NN.txt` dosyasını `veri/` klasörüne kopyalayınız. Sonra:

```bash
docker compose exec koordinator bash /kod/scripts/yukle.sh /kod/veri/grup-NN.txt
docker compose exec koordinator bash /kod/scripts/sor.sh "ASK 3 Kahramanın atının adı neydi?"
docker compose exec koordinator bash /kod/scripts/sor.sh "ANSWER 5 Kahramanın atının adı neydi?"
docker compose exec koordinator bash /kod/scripts/sor.sh STATS
```

Masalınız gelene kadar `veri/ornek-masal.txt` dosyası kullanılabilir; örnek
sorular ve beklenen cevaplar `veri/ornek-sorular.txt` dosyasındadır.
Bütün soruları tek seferde sormak ve beklenen cevabın bulunup bulunmadığını görmek için:

```bash
docker compose exec koordinator yuk soru-testi /kod/veri/ornek-sorular.txt          # yalnızca ASK
docker compose exec koordinator yuk soru-testi -answer /kod/veri/ornek-sorular.txt  # ANSWER da (yavaş)
```

Hazır `BellekDepo` ile 25 sorunun 21'inde doğru cümle ilk 5 sonuç içinde gelmektedir. Kendi
kodunuzla da aynı sonuç alınmalıdır. Kendi masalınız için aynı biçimde (`soru<TAB>beklenen`)
bir soru dosyası yazabilirsiniz.

Komutları elle yazmak için koordinatöre bağlanınız:

```bash
docker compose exec koordinator nc localhost 7000
```

Embedding modelinin metinleri nasıl sayılara çevirdiğini kümeden bağımsız görmek için:

```bash
docker compose exec koordinator vektorle /kod/veri/ornek-masal.txt
docker compose exec koordinator vektorle -sor "Değerli eşyayı kim çaldı?" /kod/veri/ornek-masal.txt
```

## 4. Kümeyle oynama

| Amaç | Komut |
|---|---|
| Düğüm sayısını 8 yapmak | `docker compose up -d --scale dugum=8` |
| 3. düğümü `kill -9` ile öldürmek | `docker kill -s KILL vektor-deposu-dugum-3` |
| 3. düğümü yeniden başlatmak | `docker start vektor-deposu-dugum-3` |
| Koordinatörü öldürmek | `docker kill -s KILL vektor-deposu-koordinator-1` |
| Embedder'ı öldürmek | `docker compose exec koordinator pkill -9 -f model-embedder` |
| 3. düğümün sistem çağrılarını izlemek | `docker compose exec --index 3 dugum sh -c 'strace -f -p $(pidof dugum)'` |
| 3. düğümün veri klasörüne bakmak | `docker compose exec --index 3 dugum ls -l /veri/dugum-3` |
| Kümeyi durdurmak (veriler kalır) | `docker compose down` |
| Kümeyi verileriyle birlikte silmek | `docker compose down -v` |

### 4.1 Ölçüm araçları

Ölçümler (ödev metni, bölüm 8) için şu araçlar hazır verilmektedir. Yük ölçümlerinde
`.env` dosyasında `EMBEDDER=sahte-embedder` kullanınız; gerçek model cümle başına 30–100 ms
harcadığı için sizin kodunuzun süresini gölgelemektedir.

| Amaç | Komut | Ölçüm |
|---|---|---|
| 10.000 ADD gönderip saniyedeki ADD sayısını ve gecikmeyi ölçmek | `docker compose exec koordinator yuk ekle -n 10000 -es 8` | M2 |
| 100 ASK gönderip gecikme dağılımını ölçmek | `docker compose exec koordinator yuk sor -n 100 -k 10` | M1, M4 |
| Bir düğümün sistem çağrılarını bir komut süresince saymak | `bash scripts/strace-dugum.sh 1 yuk ekle -n 1000 -es 1` | M3 |
| Bir dosyanın yüzde kaçının sayfa önbelleğinde olduğunu görmek | `docker compose exec --index 1 dugum onbellek durum /veri/dugum-1/vektor.dat` | M1, M5 |
| Bir dosyayı önbellekten atmak (soğuk önbellek; root gerekmez) | `docker compose exec --index 1 dugum onbellek bosalt /veri/dugum-1/vektor.dat` | M1, M5 |
| Bir komutun süresini, CPU zamanını ve page fault sayılarını görmek | `/usr/bin/time -v <komut>` | M1, M5 |

- `yuk ekle` her seferinde aynı cümleleri üretmektedir (`-tohum`); id'ler `-ilk` ile verilmektedir. Aynı id ikinci kez gönderilirse `ERROR VAR` alınmaktadır.
- `yuk` bilgisayarınızdan da çalıştırılabilmektedir: `go run ./cmd/yuk -adres 127.0.0.1:7000 sor -n 100`.
- `onbellek bosalt`, `posix_fadvise(POSIX_FADV_DONTNEED)` ile yalnızca verilen dosyanın sayfalarını atmaktadır; `echo 3 > /proc/sys/vm/drop_caches` gibi bütün sistemi etkilememekte ve Docker Desktop'ta da çalışmaktadır. Ardından `onbellek durum` ile %0'a indiği doğrulanmalıdır.
- `strace-dugum.sh` çıktısı `strace-dugum-<no>.txt` dosyasına da yazılmaktadır. R=2 ve 5 düğümde her kayıt yalnızca 2 düğüme gittiği için seçilen düğüm isteklerin bir kısmını görmektedir.

## 5. Ayarlar

`.env` (docker compose kendiliğinden okumaktadır):

| Değişken | Değerler |
|---|---|
| `DUGUM_SAYISI` | düğüm sayısı (varsayılan 5) |
| `DEPO` | `bellek` (hazır) · `disk` (Görev A) |
| `EMBEDDER` | `model-embedder` (gerçek model) · `sahte-embedder` (testler, hızlı ve deterministik) |

`kume.conf` (koordinatör):

| Değişken | Değerler |
|---|---|
| `KOPYA` | her kaydın kaç düğümde saklanacağı, R (varsayılan 2) |
| `YERLESIM` | `basit` (hazır) · `shard` (Görev B) |

Ayar değiştirildikten sonra `docker compose up --build -d` komutunu tekrar çalıştırınız.

## 6. Geliştirme döngüsü

Kodu değiştirdikten sonra yalnızca şu komut yeterlidir; değişen imajlar yeniden
derlenmekte ve değişen konteynerler yeniden başlatılmaktadır:

```bash
docker compose up --build -d
```

Docker Compose olmadan, process'ler hâlinde (strace ve `kill -9` denemeleri için
en kolay yol) `go-baslangic` ortamının içinde:

```bash
bash scripts/yerel-kume.sh 3 disk        # 1 koordinatör + 3 düğüm, sahte-embedder ile
kill -9 $(cat veri/log/dugum-2.pid)
strace -f -e trace=write,fsync -p $(cat veri/log/dugum-1.pid)
bash scripts/yerel-kume.sh durdur
```

## 7. Grupta çok makineli çalıştırma

Gruplar 3–4 kişiden oluşmaktadır; sistem en az iki makinede çalıştırılmaktadır.
Makineler iki türe ayrılmaktadır:

| Makine | Sayı | Çalışan | Script |
|---|---|---|---|
| Dil modeli makinesi | 1 | llama.cpp sunucusu (port 8081) | `scripts/dil-modeli.sh` |
| Küme makineleri | en az 1 | koordinatör (yalnızca birinde, port 7000/7001) ve düğümler (port 7101–7109) | `scripts/kume-makinesi.sh` |

**Her grup dil modelini kendi bilgisayarlarından birinde çalıştırmaktadır;** bölüm
tarafından ortak bir dil modeli sunucusu verilmemektedir. Ekran kartı
gerekmemektedir: Qwen3.5-4B (`orta`) yalnızca işlemciyle de çalışmaktadır (dizüstü
bir işlemcide bir cevap yaklaşık 10–30 saniye). **Dil modeli makinesi olarak belleği
en fazla olan (en az 8 GB) bilgisayarı seçiniz.** Grupta NVIDIA ekran kartlı bir
bilgisayar varsa o seçilip 9B modeli (`buyuk --gpu`) kullanılabilmektedir. Grup
sayısına göre dağılım şöyledir:

| Grup | Dil modeli makinesi | Küme makineleri |
|---|---|---|
| 3 kişi | A | B: koordinatör ve düğümler; C: düğümler |
| 4 kişi | A | B: koordinatör ve düğümler; C ve D: düğümler |

Dil modeli makinesi de isterse düğüm çalıştırabilmektedir (düğümler az bellek
kullanmaktadır). Bütün makineler aynı ağda olmalı ve güvenlik duvarı ilgili
portlara izin vermelidir.

### 7.1 Dil modeli makinesi

```bash
bash scripts/dil-modeli.sh kucuk         # Qwen3.5-0.8B, indirme yok, ~1,5 GB RAM
bash scripts/dil-modeli.sh orta          # Qwen3.5-4B, ~3 GB bir kez indirilir, ~4 GB RAM (önerilen)
bash scripts/dil-modeli.sh buyuk --gpu   # Qwen3.5-9B, ~5,7 GB, NVIDIA ekran kartıyla
```

Script modeli indirmekte (SHA-256 ile doğrulamaktadır), sunucuyu başlatmakta,
bir deneme sorusu göndermekte ve koordinatör makinesinde çalıştırılacak komutu
basmaktadır. Sunucu arka planda çalışmaya devam etmektedir:

```bash
bash scripts/dil-modeli.sh dene          # bir soru gönderip süresini ölçer
docker logs -f vektor-dil-modeli         # günlükler
bash scripts/dil-modeli.sh durdur
```

### 7.2 Küme makineleri

Koordinatör makinesinde (dil modeli 10.0.0.7'de çalışıyorsa):

```bash
bash scripts/kume-makinesi.sh koordinator 10.0.0.7
```

Her düğüm **ayrı bir terminalde** başlatılmaktadır; koordinatör makinesi de
düğüm çalıştırabilmektedir. Koordinatörün IP'si 10.0.0.5 ise:

```bash
bash scripts/kume-makinesi.sh dugum 10.0.0.5 1     # 1. terminal
bash scripts/kume-makinesi.sh dugum 10.0.0.5 2     # 2. terminal
```

Düğümün adı makinenin IP'sinin son sayısından ve düğüm numarasından
oluşmaktadır: 10.0.0.12 makinesindeki 2. düğüm `dugum-122` adını almakta ve
7102 portunu dinlemektedir. Aynı komut tekrar çalıştırıldığında düğüm aynı
kimlikle ve aynı veri klasörüyle kümeye geri dönmektedir.

| Amaç | Komut |
|---|---|
| Düğümü `kill -9` ile öldürmek | `docker kill -s KILL dugum-122` |
| Düğümü düzgünce durdurmak | düğümün terminalinde Ctrl+C |
| Düğümün sistem çağrılarını izlemek | `docker exec dugum-122 sh -c 'strace -f -p $(pidof dugum)'` |
| Bu makinedeki kümeyi durdurmak | `bash scripts/kume-makinesi.sh durdur` |

Depo türü `.env` dosyasındaki `DEPO` değişkeninden alınmaktadır. IP
kendiliğinden bulunamazsa (Windows/WSL'de) `ipconfig` ile bakılan adres
verilmelidir:

```bash
IP=10.0.0.12 bash scripts/kume-makinesi.sh dugum 10.0.0.5 1
```

Tek başına geliştirme yaparken (dil modeli makinesine erişim yokken) koordinatör
`yok` ile başlatılabilmektedir; o durumda ANSWER dışındaki bütün komutlar
çalışmaktadır:

```bash
bash scripts/kume-makinesi.sh koordinator yok
```

## 8. gRPC kodunun yeniden üretilmesi

`proto/kume.proto` değiştirilirse `kumepb/` yeniden üretilmelidir. `protoc`,
`protoc-gen-go` ve `protoc-gen-go-grpc` kurulu bir ortamda:

```bash
protoc --go_out=. --go_opt=module=vektordeposu --go-grpc_out=. --go-grpc_opt=module=vektordeposu proto/kume.proto
```

Değişikliğin gerekçesi README'nize yazılmalıdır.

## 9. Crash test (`scripts/cokme-testi.sh`)

The crash test runs scenarios T2, T3 and T4 of the assignment
([section 7](odev/ODEV-METNI.md)) and prints `GECTI` (passed) or `KALDI`
(failed) for each. It starts its own cluster without Docker: one coordinator
and the nodes as plain processes, with the fake embedder. It needs Go and
bash, and nothing else.

```bash
bash scripts/cokme-testi.sh                        # 5 nodes, 10000 records, in memory
bash scripts/cokme-testi.sh 5 32 2000 120 disk     # DiskDepo, fewer records, longer time limit
YERLESIM=basit bash scripts/cokme-testi.sh         # the template's one-copy placement: all KALDI
bash scripts/cokme-testi.sh --help
```

### Arguments

All five are optional and are given in this order.

| Argument | Default | Meaning |
|---|---|---|
| `nodes` | `5` | Number of storage nodes to start (at least 2) |
| `text-len` | `32` | Length in characters of each stored text (at least 16) |
| `freq` | `10000` | How many records are added and read back with GET (at least 20) |
| `time` | `60` | Time limit in seconds for each step: a load, a read-back, a node being marked `CANLI` or `OLU` |
| `location` | `memory` | Where the nodes keep the records: `memory` (`BellekDepo`) or `disk` (`DiskDepo`) |

The placement and the copy count are not arguments. They come from
`kume.conf` (`YERLESIM=shard`, `KOPYA=2`), and an environment variable of the
same name overrides the file.

### What each scenario does

**T2: a node dies after the load.**

1. Start a fresh cluster and add `freq` records. Every ADD must answer `OK`.
2. Send 20 fixed `ASK 10` queries and keep the results.
3. `kill -9` one random node and wait until the coordinator marks it `OLU`.
4. GET every record. Each reply must be the stored text.
5. Send the same 20 queries again. The results must be the same as in step 2.

**T3: a node dies during the load.**

1. Start a fresh cluster and start adding `freq` records.
2. At a random point between 20% and 80% of the load, `kill -9` one random
   node. Some ADDs may fail from here on; that is allowed.
3. When the coordinator has marked the node `OLU`, start it again with the
   same name and data folder, and wait until all nodes are `CANLI`.
4. GET every record whose ADD answered `OK`. Each reply must be the stored
   text.

**T4: the coordinator dies.**

1. Start a fresh cluster and add the first half of the records (5,000 of the
   default 10,000). Every ADD must answer `OK`.
2. `kill -9` the coordinator, start it again and wait until all nodes are
   `CANLI`. GET every record added so far. Each reply must be the stored text.
3. Add the second half. At a random point between 20% and 80% of it, `kill -9`
   the coordinator again and restart it.
4. Send the ADDs that got no `OK` again. All must answer `OK`. Only the first
   one may answer `ERROR VAR`: it was running at the kill, and its record can
   have reached the catalog before the `OK` was sent.
5. GET every record of both halves.

### Output

One line per scenario. A `KALDI` line says why, with up to 10 of the ids that
could not be read:

```
T2 (kill -9 one node, 10000 GET + 20 ASK): GECTI
T3 (kill -9 under ADD load, then restart): KALDI  (3 of the 9055 ids that got OK are not readable after dugum-3 was killed at ADD 5269: 4411 4412 4415)
T4 (kill -9 the coordinator, then restart): GECTI  (killed after 5000 ADDs and again at ADD 7712 under load, all 10000 ids readable)
```

| Exit status | Meaning |
|---|---|
| 0 | All scenarios passed |
| 1 | At least one scenario printed `KALDI` |
| 2 | The test could not run: bad arguments, the build failed, the cluster did not start, or port 7200 is in use |

### Good to know

- **It does not touch your own cluster.** It uses ports 7200, 7201 and 7211
  upwards, and the folder `veri/cokme-testi`, which it deletes and recreates
  for every scenario. A cluster started with `scripts/yerel-kume.sh` (ports
  7000, 7001, 7101 upwards) can keep running.
- **After a `KALDI`, the evidence is in `veri/cokme-testi`**: the commands
  sent (`add.txt`, `get.txt`), the replies (`add-replies.txt`,
  `get-replies.txt`), the expected replies (`expected.txt`), the ASK results
  before and after the kill, and one log per process.
- **`disk` is much slower than `memory`**, because every record is synced to
  the disk before its `OK`. Use fewer records or a longer time limit.
- **The script sends one command at a time and waits for its reply.** The
  coordinator holds replies back while more commands are queued on the same
  connection, so sending a whole file at once would deliver each `OK` long
  after its ADD was done, and T3 could not tell which ADDs were confirmed
  before the kill.
- **With the template's `BasitYerlesim` all three print `KALDI`**, which is
  correct: it keeps one copy of each record, so the records on the killed node
  are gone, and its catalog is only in memory, so a restarted coordinator knows
  no record. This also shows that the test can fail.

### Results

`YERLESIM=shard`, `KOPYA=2`, 5 nodes. Machine: Intel Core i7-10750H, WD10SPZX
hard disk, ext4, Linux 7.3.9, Go 1.27.5.

| Command | T2 | T3 | T4 |
|---|---|---|---|
| `bash scripts/cokme-testi.sh 5 32 5000 60 memory` | GECTI | GECTI, node killed at ADD 3,730 | GECTI, coordinator killed at ADD 2,500 and 3,663 |
| `bash scripts/cokme-testi.sh 5 32 200 60 disk` | GECTI | GECTI, node killed at ADD 135 | GECTI, coordinator killed at ADD 100 and 140 |
| `YERLESIM=basit bash scripts/cokme-testi.sh 5 32 1000 30 memory` | KALDI | KALDI | KALDI |

The first and the last run were on `tmpfs`, the second one on the hard disk, which
manages about 7 ADDs per second. T2 and T3 with 10,000 records are in
[section 14](#14-distribution-and-query-task-b).

## 10. Cost of fsync (M2)

`Kaydet` calls `fsync` twice for every record: once for `metin.dat` and once
for `vektor.dat`. This measurement shows what that costs, and why we pay it.

```bash
bash scripts/m2-olcum.sh      # about 40 s, needs only Go and bash
```

### Method

- The shipped code always calls `fsync`. The version without it is built from
  a copy of `dugum/disk.go` in which one line of `appendAndSync` is changed,
  using `go build -overlay`. There is no setting that turns `fsync` off.
- **`Kaydet` alone:** `BenchmarkKaydet`, 5,000 records, no network.
- **Whole path:** `yuk ekle -n 10000 -es 8` against one coordinator and one
  disk node, with the fake embedder and `YERLESIM=basit`. With `shard` the
  coordinator would add the `fsync` of its catalog to every ADD.
- 3 rounds each, the two versions taking turns, on empty folders. A run counts
  only if all 10,000 ADDs answer `OK`.

### Result (average of 3 rounds)

| Version | `Kaydet` (ms) | `Kaydet` per second | ADD per second | ADD latency (ms) |
|---|---|---|---|---|
| with `fsync` | 0.8131 | 1,230 | 1,194 | 6.70 |
| without `fsync` | 0.0053 | 187,994 | 16,827 | 0.47 |

Machine: AMD Ryzen 5 7535HS, WD PC SN740 512 GB NVMe, ext4, Linux 6.8.0-155,
Go 1.26.0, on AC power, `powersave` governor.

- **`Kaydet` is about 150 times slower with `fsync`.** Without it, `write` only
  copies the record into the page cache. With it, almost all of the 0.81 ms is
  spent waiting for the disk, about 0.4 ms per `fsync`.
- **An ADD is about 14 times slower.** The gap is smaller because the network,
  gRPC and the embedder take their share of the time in both versions.
- **8 connections are not faster than one.** `Kaydet` holds `writeMutex` during
  both `fsync` calls, so records are written one after another and an ADD also
  waits for the ones ahead of it: 8 x 0.81 ms is about 6.5 ms, close to the
  measured 6.70 ms.

### Why the version without fsync is not acceptable

`OK` promises that the record is durable. Without `fsync`, the record may exist
only in the page cache when `OK` is sent. If the power fails or the operating
system crashes before the kernel writes it to the disk, the record is lost
although the client was told it is safe.

The order is lost too. The kernel may write the two files in any order, so a
vector can reach the disk before its text. Recovery then cuts both files at the
first damaged or mismatched record, which also removes later records.

`kill -9` does not show this problem: the page cache belongs to the kernel and
survives the process, so T3 alone cannot tell the two versions apart.

## 11. Crash recovery of one node (T3)

```bash
bash scripts/t3-dugum.sh      # about 30 s, needs only Go and bash
```

The test runs 1 coordinator and 1 disk node. Four connections send ADDs, the
node is killed with `kill -9` at a random moment and started again on the same
data folder, and every record that ever got `OK` is read back with GET. This is
repeated 10 times on the same files. With only one node there is no second
copy, so every answer comes from the recovered files.

`cokme-testi.sh` ([section 9](#9-crash-test-scriptscokme-testish)) tests the
whole cluster, where another copy could hide a record that one node lost.

### Result

```
T3 (node): GECTI  (10 kills, all 14382 records that got OK are readable)
```

In 5 of the 10 restarts, recovery cut a half-written tail, for example:

```
kept 2114 records, cut 43 bytes from metin.dat and 0 bytes from vektor.dat
```

The node was killed after the text record was written and before its vector
record was. That record never got `OK`, so cutting its text loses nothing that
was promised, and both files hold the same ids again.

With 5 nodes, `YERLESIM=shard` and `KOPYA=2`, T2 and T3 of `cokme-testi.sh`
also passed with disk nodes (1,500 records).

`kill -9` leaves the page cache in place, so this test checks the recovery and
the write order, not `fsync` (see
[section 10](#10-cost-of-fsync-m2)). Records cut in the middle and damaged
checksums are covered by the unit tests and the fuzz target in
`dugum/disk_test.go`.

## 12. Durable storage on a node (Task A)

`DiskDepo` (`dugum/disk.go`) keeps the records of a node in two files that only
grow at the end. This section covers writing and recovery.

### File formats (little-endian)

| File | One record | Size |
|---|---|---|
| `metin.dat` | `id` uint64, `length` uint32, `crc32` uint32, text | 16 + length bytes |
| `vektor.dat` | `id` uint64, 384 x float32 | 1,544 bytes |

- Vectors have a fixed size, so record `i` starts at byte `i * 1544` and the
  file can be searched through `mmap` without an index.
- Texts have different sizes, so `length` says where the next record starts.
  The node keeps an `id -> offset` map in memory and builds it on open.
- `crc32` covers the text bytes and is checked on open and on every read.

### Write order

`Kaydet` returns nil, and the coordinator may answer `OK`, only after these
steps:

1. `write` the text record to `metin.dat`
2. `fsync metin.dat`
3. `write` the vector record to `vektor.dat`
4. `fsync vektor.dat`
5. publish: add the id to the map and count the record

- The text goes first, so a vector on disk always has its text.
- A record is visible to `Getir` and `Ara` only after step 5, so a search never
  returns a record that is not on disk yet.
- `Kaydet` is idempotent: an id that is already stored returns nil without
  writing, so the coordinator may safely send it again.
- If a write or `fsync` fails, both files are truncated to their old sizes. If
  truncating fails too, the store refuses new records until it is opened again.
- One mutex lets only one `Kaydet` write at a time, so record `i` of both files
  belongs to the same id.

### Recovery: making the two files agree

A crash can leave half a record, or a text without its vector. On open, both
files are read side by side, one record from each:

| Problem found | Meaning |
|---|---|
| incomplete header, text or vector | the write was interrupted |
| text does not match its `crc32` | damaged text |
| the two records have different ids, or one file has no partner record | the files disagree |
| an id appears twice | damaged file |

At the first problem, **both files are cut** with `ftruncate` to the last record
that was valid in both, then fsynced. The directory is fsynced too, so that new
files survive a power loss.

- A text without its vector is cut as well. If it stayed in the map, a retry of
  that id would answer `OK` although the vector was never written.
- After a `kill -9` no confirmed record is lost, because `OK` is sent only when
  both records are complete (see [section 11](#11-crash-recovery-of-one-node-t3)).
- A read error stops the open without cutting anything, so a disk problem
  cannot delete valid records.

### System calls

Recorded with `strace -f -y -e trace=write,fsync,pread64,ftruncate` on a node
started with `-depo disk` (`<data>` stands for its folder, long buffers are
shortened).

One ADD, then one GET:

```
write(3<<data>/metin.dat>, "\1\0\0\0\0\0\0\0\20\0\0\0\322\356\217\263once upon a time", 32) = 32
fsync(3<<data>/metin.dat>) = 0
write(6<<data>/vektor.dat>, "\1\0\0\0\0\0\0\0"..., 1544) = 1544
fsync(6<<data>/vektor.dat>) = 0
pread64(3<<data>/metin.dat>, "\1\0\0\0\0\0\0\0\20\0\0\0\322\356\217\263", 16, 0) = 16
pread64(3<<data>/metin.dat>, "once upon a time", 16, 16) = 16
```

For the next open, 100 bytes were removed from the end of `vektor.dat`, which
leaves the second record half written:

```
pread64(3<<data>/metin.dat>, "\1\0\0\0"..., 61, 0) = 61
pread64(6<<data>/vektor.dat>, "\1\0\0\0"..., 2988, 0) = 2988
ftruncate(3<<data>/metin.dat>, 32) = 0
fsync(3<<data>/metin.dat>) = 0
ftruncate(6<<data>/vektor.dat>, 1544) = 0
fsync(6<<data>/vektor.dat>) = 0
fsync(7<<data>>) = 0
recovery: kept 1 records, cut 29 bytes from metin.dat and 1444 bytes from vektor.dat
```

### Limits

- Damage in the middle of a file also removes every record after it, because
  `length` of a damaged record cannot be trusted to find the next one. The
  other copies of those records are on other nodes.
- Vectors have no checksum, so a changed value inside a vector is not detected.
- A region that the disk returns as zeros looks like a text of length 0 with a
  matching `crc32`. Recovery still cuts it unless the vector record has id 0
  too, but `Getir` does not compare the id in the header, so it would return an
  empty text instead of an error.

## 13. Load balance (T1)

```bash
bash scripts/t1-denge.sh         # about 95 s, needs only Go and bash
bash scripts/t1-denge.sh disk    # the same with DiskDepo, slower
```

T1 passes when all 10,000 ADDs answer `OK` and every node holds between 0.8
and 1.2 times the average number of records.

### Method

- 1 coordinator with `YERLESIM=shard` and `KOPYA=2`, 5 nodes that keep the
  records in memory, and the fake embedder.
- The ADDs are sent with `yuk ekle -n 10000 -es 8` (ids 1000000 to 1009999).
- The script reads `STATS` when the counts of the 5 nodes add up to 20,000,
  because the nodes report their counts with a heartbeat every 2 s.

### Result

```
ADD: 10000 of 10000 answered OK
DUGUM 1 127.0.0.1:7511 CANLI 4018
DUGUM 2 127.0.0.1:7512 CANLI 4024
DUGUM 3 127.0.0.1:7513 CANLI 4004
DUGUM 4 127.0.0.1:7514 CANLI 3986
DUGUM 5 127.0.0.1:7515 CANLI 3968
TOPLAM 10000
T1 (memory): GECTI  (10000 ADDs OK, every node inside 0.8 to 1.2 times the average)
```

### Calculation

- Copies in the cluster: 10,000 records x 2 copies = 20,000
- Average per node: 20,000 / 5 = 4,000
- Allowed: 4,000 x 0.8 = 3,200 to 4,000 x 1.2 = 4,800

| Node | Records | Records / average | Difference | Allowed |
|---|---|---|---|---|
| 1 | 4,018 | 1.004 | +0.4% | yes |
| 2 | 4,024 | 1.006 | +0.6% | yes |
| 3 | 4,004 | 1.001 | +0.1% | yes |
| 4 | 3,986 | 0.997 | -0.4% | yes |
| 5 | 3,968 | 0.992 | -0.8% | yes |

The largest difference is 0.8%, and the limit is 20%.

### Why the load is even

- Every id is hashed to one of 256 shards, so ids that follow each other are
  spread over all shards.
- The shards are given to the nodes in turn. With 5 nodes and 2 copies, two
  nodes hold 103 shards and three nodes hold 102.
- The place of a record depends only on its id and the node list. While all
  nodes are alive and no save fails, the same ids give the same counts on every
  run, with memory or disk nodes.

## 14. Distribution and query (Task B)

`ShardYerlesim` (`koordinator/yerlesim.go`) decides which nodes store a record,
and answers GET and ASK from those nodes. R is the number of copies (`KOPYA`).

### Shard map

```
shard = top byte of FNV-1a(id)                    0 to 255
nodes = positions shard, shard + 1, ... (R nodes)  in the node list sorted by id
```

With 5 nodes and R = 2, shard 3 is on nodes 4 and 5, and shard 4 is on nodes 5
and 1.

- **256 shards:** the nodes differ by at most one shard for each copy, which is
  small next to the 102 shards of a node. More shards do not make the load more
  even.
- **The id is hashed**, because ids can follow a pattern. With `id % 256` and
  only even ids, some nodes would stay empty. We counted 1,100 id patterns with 3
  to 8 nodes and R = 1 to 4: every node stayed between 0.90 and 1.10 times the
  average.
- **The top byte is used, not the low byte.** With ids going up by 257, the low
  byte gave one node 3.2 times the average.
- **The map is calculated, not stored.** It needs only the id and the node list,
  and the node list is on disk (`uyeler.txt`). After `kill -9` the coordinator
  calculates the same map again.
- **Dead nodes stay in the map**, so it does not change when a node dies or
  comes back. ADD uses a backup node instead.
- **A node that joins later gets only new records.** The catalog stores the
  nodes of every record, so old records are still found.

### ADD (`Ekle`)

1. reserve the id in the catalog; a known id gives `ERROR VAR`, and of two ADDs
   for one id at the same time only one goes on
2. send `Kaydet` to R live nodes in parallel, at most 3 s each
3. for every node that failed, try another live node
4. when R nodes confirmed: append the record and its nodes to `katalog.log`,
   `fsync`, answer `OK`

- If R confirmations cannot be reached, the reservation is cancelled and the
  answer is `ERROR YETERSIZ_KOPYA`.
- The backup nodes start at a different place in the live list for each shard,
  so the share of a dead node is spread over all the others. Always taking the
  next neighbor would give that one node up to 1.8 times the average.

### GET (`Getir`)

- The catalog says which nodes hold the record. An id that is not in it gives
  `NOT_FOUND`, and no node is asked.
- The copies are tried one after another, at most 1 s each: nodes marked `CANLI`
  first, then nodes marked `OLU`. After a coordinator restart every node is `OLU`
  until its next heartbeat, although it is alive.
- If no copy answers, the result is `ERROR ERISILEMEZ`.

### ASK (`Sor`)

- All `CANLI` nodes are asked in parallel, at most 2 s each. A slow or dead node
  only lowers the first number in `RESULTS 10 4/5` (4 answered, 5 were asked).
- The results are merged: each id counts once, and ids that are not in the
  catalog are dropped. A failed ADD can leave such a record on a node.
- Each node is asked for `2k` results (at most 100), so dropped ids do not push
  real records out of the best `k`.
- With R = 2 the answer stays the same after one node dies, because every record
  has a second copy on another node.

### System calls

Recorded with `strace -f -yy -tt` on the coordinator with 5 disk nodes and R = 2.
Calls that belong to other work are left out, and long buffers are shortened.

`ADD 7 once upon a time`:

```
57.540777 write(18<TCP:[...->127.0.0.1:7611]>, "\0\6\34\0\1\0\0\0\1"..., 1573)     Kaydet to node 1
57.540986 write(19<TCP:[...->127.0.0.1:7612]>, "\0\0T\1\4\0\0\0\1"..., 1666)       Kaydet to node 2
57.567111 read(18<TCP:[...->127.0.0.1:7611]>, "\0\0\16\1\4\0\0\0\1"..., 32768)     node 1 confirmed
57.576053 read(19<TCP:[...->127.0.0.1:7612]>, "\0\0\16\1\4\0\0\0\1"..., 32768)     node 2 confirmed
57.576930 pwrite64(7<katalog.log>, "\331ef0\1\2\0\0\7\0\0\0\0\0\0\0"..., 32, 64)   catalog record
57.577095 fsync(7<katalog.log>)                                                    returned at 57.586201
57.586230 write(17<TCP:[127.0.0.1:7600->...]>, "OK\nBYE\n", 7)                     answer to the client
```

- The two requests leave 0.2 ms apart, before any node has answered.
- `OK` is sent only after both nodes confirmed and the catalog is synced.
- `GET 7` wrote one request to node 1 and read its reply. `GET 8`, an unknown id,
  sent nothing to any node.
- `ASK 3` sent one request to each of the 5 nodes.

### Tests

| Test | Command | Result |
|---|---|---|
| T1, memory nodes | `bash scripts/t1-denge.sh` | GECTI, see [section 13](#13-load-balance-t1) |
| T2 and T3, memory nodes | `YERLESIM=shard KOPYA=2 bash scripts/cokme-testi.sh 5 32 10000 600 memory` | both GECTI, 182 s |
| T2 and T3, disk nodes | `YERLESIM=shard KOPYA=2 bash scripts/cokme-testi.sh 5 32 10000 600 disk` | both GECTI, 722 s |

### Limits

- Lost copies are not made again: when a node is gone for good, its records have
  one copy less.
- For 2 to 3 s after a coordinator restart every node is still `OLU`, so ADD
  answers `ERROR YETERSIZ_KOPYA` and ASK answers `RESULTS 0 0/0`. GET works.
- A failed ADD can leave a copy on a node. It never appears in an answer,
  because its id is not in the catalog.
- R can be 1 to 4, because a catalog record has room for 4 node ids.

## 15. The catalog (`katalog.log`, Task B)

`koordinator/catalog.go` keeps the list of every record that got `OK` and the
nodes that hold it. It is what makes `OK` survive a `kill -9` of the
coordinator. An id that is not in it appears in no answer.

### File format (little-endian)

A 64-byte header, written once, then one 32-byte record per successful ADD:

| Header bytes | Field |
|---|---|
| 0-7 | magic, the text `CATA.LOG` |
| 8-11, 12-15 | format version (1), record size (32) |
| 16-23 | random salt from `getrandom` |
| 24-31 | creation time |
| 32-59 | reserved, zero |
| 60-63 | CRC32C of bytes 0-59 |

| Record bytes | Field |
|---|---|
| 0-3 | chained CRC32C |
| 4 | type: 1 = ADD, 0 = empty slot |
| 5 | number of copies, 1 to 4 |
| 6-7 | flags, zero |
| 8-15 | record id |
| 16-31 | up to four node ids |

- **Every record has the same size**, so record `i` is at byte `64 + 32 * i`.
  The file can be read through `mmap` as an array, without parsing or copying.
  The price is a limit of 4 copies.
- **The CRC is chained.** The CRC of a record continues from the CRC of the
  record before it, and the first one from the header. A record is valid only
  if everything before it is valid too, so the scan needs no end marker: the
  first record that does not fit is the end.
- **The salt feeds the chain.** Old records of another catalog that happen to be
  on the same disk blocks can never look valid.
- **The nodes that confirmed are stored**, not the ones the shard map suggests.
  They differ when a backup node was used, and GET must find the real copies.

### ADD: `reserve`, then `commit` or `abort`

1. `reserve(id)` returns `ErrVar` if the id is stored or another ADD for it is
   running. Otherwise the id goes into a set in memory. Both checks and the
   insert happen under one lock, so of two ADDs for one id only one goes on.
2. The record is sent to R nodes ([section 14](#14-distribution-and-query-task-b)).
3. `commit(id, nodes)` writes the record with one `pwrite` and calls `fsync`.
   Only then is the id visible to GET, and the client gets `OK`. If the copies
   could not be made, `abort(id)` frees the id instead.

- Nothing is written to the file for a reservation. If the coordinator dies
  between 1 and 3, the id is simply free again after the restart, and the client
  can repeat its ADD: the nodes accept a record they already have.
- If `fsync` fails, the catalog refuses every later ADD until the coordinator is
  restarted. After a failed `fsync` the kernel may drop the data, and calling
  it again can report success without writing anything.

### Restart

1. Open the folder and the file with `openat2`, without following symbolic
   links (`openat` with `O_NOFOLLOW` before Linux 5.6).
2. Check the header. A damaged header stops the coordinator and leaves the file
   as it is, because guessing could delete valid records. A file of zeros is a
   new file: the crash came before the header was written.
3. Map the file with `mmap` and follow the CRC chain from the first record. The
   last valid record is the end of the catalog.
4. Overwrite everything after it with zeros and `fsync`. That is a record that
   was only half written, so its ADD never got `OK`.
5. Build the `id -> record` index in memory.

The shard map needs no file of its own: it is calculated from the node list
(`uyeler.txt`), see [section 14](#14-distribution-and-query-task-b).

### Growing the file

The mapping is 1 GiB from the start, which is address space and not memory. The
file grows below it in steps of 1 MiB with `fallocate`, once per 32,768 records.
So the mapping never moves, and a full disk is noticed when the file grows, not
in the middle of a record. The limit is 33,554,430 records; the next ADD gets an
error.

### System calls

Recorded with `strace -f -yy` on the coordinator, paths shortened. First start,
then `ADD 7 once upon a time` on nodes 1 and 2:

```
openat2(AT_FDCWD, "koordinator", {flags=O_RDONLY|O_CLOEXEC|O_DIRECTORY, resolve=RESOLVE_NO_MAGICLINKS}, 24) = 4
openat2(4<koordinator>, "katalog.log", {flags=O_RDWR|O_CREAT|O_CLOEXEC, mode=0644, resolve=...}, 24) = 7
fstat(7<katalog.log>, {st_mode=S_IFREG|0644, st_size=0, ...}) = 0
pwrite64(7<katalog.log>, "CATA.LOG\1\0\0\0 \0\0\0\341\22F\223\37%\317Y"..., 64, 0) = 64
fsync(7<katalog.log>) = 0
fallocate(7<katalog.log>, 0, 0, 1048576) = 0
fsync(4<koordinator>) = 0
mmap(NULL, 1073741824, PROT_READ, MAP_SHARED, 7<katalog.log>, 0) = 0x7fc328000000

pwrite64(7<katalog.log>, "\24\206\23\250\1\2\0\0\7\0\0\0\0\0\0\0\1\0\0\0\2\0\0\0"..., 32, 64) = 32
fsync(7<katalog.log>) = 0
```

The folder is synced too, so that a new file is still there after a power loss.
For the restart after two ADDs, 3 bytes were written behind the last record, as
if a third one had been cut off:

```
pread64(7<katalog.log>, "CATA.LOG\1\0\0\0 \0\0\0\341\22F\223\37%\317Y"..., 64, 0) = 64
mmap(NULL, 1073741824, PROT_READ, MAP_SHARED, 7<katalog.log>, 0) = 0x7f7318000000
pwrite64(7<katalog.log>, "\0\0\0", 3, 128) = 3
fsync(7<katalog.log>) = 0
```

`GET 7` still returned the text, and `STATS` said `TOPLAM 2`.

### Tests and speed

- T4 ([section 9](#9-crash-test-scriptscokme-testish)): the coordinator is killed
  twice, once of them under load.
- `koordinator/catalog_test.go`: the file is cut, and damaged, at every single
  byte offset, 64 goroutines race for one id, and readers run next to writers
  under the race detector. A fuzz target feeds random files to the scan.

| Operation (`make bench-report`, Intel Core i7-10750H) | Time |
|---|---|
| append one record, without the disk (`tmpfs`) | 0.64 us |
| check the CRC chain of 100,000 records | 1.0 ms |
| load a catalog of 100,000 records, with the index | 2.0 ms |
| look up one id | 53 ns |

On a real disk the `fsync` decides the time of an append.

### Limits

- Records are never removed: the protocol has no command to delete one.
- Damage in the middle of the file ends the scan there, so the records after it
  are lost as well. They could not be trusted without the chain.
- Every ADD waits for its own `fsync`, one after another.

## 16. System calls of one node (M3)

```bash
bash scripts/m3-olcum.sh      # 3 rounds; needs Go, bash and strace, no Docker
```

### Method

- 1 coordinator with `YERLESIM=shard` and `KOPYA=1`, and 1 disk node. With one
  node, every request reaches the measured one.
- The node runs under `strace -c -f`. `yuk ekle -n 1000 -es 1` sends 1,000
  `Kaydet`, then `yuk sor -n 100 -k 10` sends 100 `Ara`. A round counts only if
  all 1,000 ADDs answer `OK` and the node answers all 100 ASKs.
- 3 rounds on empty folders, then one node that gets no request for 10 s. The
  table lists the calls that the requests raised by at least 100.

### Result

| System call | Calls (average of 3) | Lowest to highest | Idle node, 10 s | Kernel CPU time |
|---|---|---|---|---|
| `nanosleep` | 73952 | 73709 to 74139 | 222 | 5.9% |
| `futex` | 21250 | 21109 to 21333 | 227 | 78.8% |
| `epoll_pwait` | 9441 | 9425 to 9452 | 82 | 8.1% |
| `read` | 7164 | 7128 to 7188 | 50 | 0.5% |
| `write` | 5693 | 5660 to 5714 | 25 | 1.6% |
| `pread64` | 4160 | 4158 to 4161 | 16 | 0.0% |
| `fsync` | 2003 | 2003 to 2003 | 3 | 4.4% |
| `rt_sigreturn` | 1080 | 1075 to 1085 | 13 | 0.1% |
| `getpid` | 1079 | 1074 to 1084 | 12 | 0.2% |
| `tgkill` | 1079 | 1074 to 1084 | 12 | 0.3% |
| `sched_yield` | 856 | 768 to 914 | 12 | 0.1% |
| `sched_getaffinity` | 153 | 151 to 154 | 9 | 0.0% |

Machine: Intel Core i7-10750H, WD10SPZX hard disk (5,400 rpm), ext4, Linux 7.3.9,
Go 1.27.5, strace 7.3, no Docker. A round took about 150 s, because every
`Kaydet` waits for the hard disk twice.

### Which call, how often, and why

To see where the calls go, one more round was traced with `strace -f -yy`.

- **`fsync`: 2 for each `Kaydet`**, one for `metin.dat` and one for
  `vektor.dat` ([section 12](#12-durable-storage-on-a-node-task-a)), so 2,000.
  The other 3 are at the start: both files and their folder.
- **`pread64`: 40 for each `Ara`.** `ShardYerlesim` asks a node for `2k` = 20
  results, and reading a text takes two calls: the header, then the text. That is
  100 x 20 x 2 = 4,000. The other 160 and `sched_getaffinity` are the Go runtime,
  which checks about once a second whether the CPU limit of the process changed.
- **No call reads the vectors.** `Ara` goes through `vektor.dat` with `mmap`, and
  a page that is not mapped yet causes a page fault, not a system call. With
  `read`, every `Ara` would have to copy the whole file.
- **`write`: 2 for each `Kaydet` go to the files**, so 2,000: the text record and
  the vector record, each written with one call. The others, 3 to 4 for each of
  the 1,100 requests, go to the connection of the coordinator: the reply, the
  answer to a gRPC ping, and a window update with a ping of its own. gRPC uses
  these pings to measure the speed of the connection.
- **`read`: 6 to 7 for each request**, all from the connection. Three bring data
  (the request and the two ping messages). The others return `EAGAIN`: Go reads
  until nothing is left before it waits.
- **`nanosleep`, `futex`, `epoll_pwait` and `sched_yield` are not in our code.**
  They are the Go runtime. Its background thread sleeps with `nanosleep` between
  two looks at the other threads, about 500 times a second here. `futex` puts
  threads to sleep and wakes them when a goroutine can go on, and `epoll_pwait`
  waits for the sockets. They depend on the timing: on `tmpfs`, where a round
  takes 2 s, there were only about 4,000 `nanosleep` and 10,000 `futex` calls.
  The calls of `DiskDepo` were the same.
- **`getpid`, `tgkill` and `rt_sigreturn` belong together**, about 1,080 each. The
  runtime sends a signal to a thread that has not given way for a while, and
  `rt_sigreturn` ends the signal handler. It comes from the slow disk: on `tmpfs`,
  where `fsync` returns at once, the same test made only 24 of them.
- **The last column is not the waiting time.** `strace -c` counts the time the
  kernel spends computing. A thread that waits for the disk in `fsync` uses almost
  none, so `fsync` looks cheap here, although it takes most of the time of a
  `Kaydet` ([section 10](#10-cost-of-fsync-m2)).

## 17. Running on four machines

[Section 7](#7-grupta-çok-makineli-çalıştırma) explains the scripts. This
section is our plan for four computers on one Ethernet switch, and what we
learned from trying it.

| Machine | Runs | Ports to open |
|---|---|---|
| A | language model, 1 node | 8081, 7101 |
| B | coordinator, 2 nodes | 7000, 7001, 7101, 7102 |
| C | 1 node | 7101 |
| D | 1 node | 7101 |

**The machine with two nodes must be B.** The nodes of one machine follow each
other in the sorted node list, so 51 of the 256 shards have both copies on that
machine. If it were C, pulling its cable would make one record in five
unreachable. When B is down there is no coordinator, so the cluster is down
anyway, and nothing more is lost.

### Before the day (needs internet)

1. All machines: the same commit, `git pull`, then `docker compose build`. The
   first build downloads the base images (about 2.5 GB).
2. A: `bash scripts/dil-modeli.sh orta` once, which downloads the model (3 GB).

### Start

Every command gets the address of its own machine on the wired network as `IP`.
Here A is 10.0.0.7, B is 10.0.0.5, C is 10.0.0.12 and D is 10.0.0.13. Each line
needs its own terminal.

```bash
# A
IP=10.0.0.7 bash scripts/dil-modeli.sh orta
IP=10.0.0.7 DEPO=disk bash scripts/kume-makinesi.sh dugum 10.0.0.5 1
# B: the coordinator first
IP=10.0.0.5 EMBEDDER=sahte-embedder bash scripts/kume-makinesi.sh koordinator 10.0.0.7
IP=10.0.0.5 DEPO=disk bash scripts/kume-makinesi.sh dugum 10.0.0.5 1
IP=10.0.0.5 DEPO=disk bash scripts/kume-makinesi.sh dugum 10.0.0.5 2
# C
IP=10.0.0.12 DEPO=disk bash scripts/kume-makinesi.sh dugum 10.0.0.5 1
# D
IP=10.0.0.13 DEPO=disk bash scripts/kume-makinesi.sh dugum 10.0.0.5 1
```

`EMBEDDER=sahte-embedder` is for the tests. Leave it out for the real model.

**Without Docker**, on Linux with Go, the same cluster needs no downloads. The
nodes find their own address, because they announce the one that leads to the
coordinator:

```bash
go build -o bin/ ./cmd/... && export PATH=$PWD/bin:$PATH
URETICI=http://10.0.0.7:8081 koordinator -conf kume.conf                                      # B
dugum -ad dugum-121 -koordinator 10.0.0.5:7001 -dinle 0.0.0.0:7101 -depo disk                 # C
```

### Check

From any machine, `bash scripts/sor.sh STATS 10.0.0.5` must list 5 nodes as
`CANLI`, each with an address of the wired network. Then add a few records and
look at the counts again.

| What you see | Why | What to do |
|---|---|---|
| A node is `CANLI`, but its count stays 0 and ASK answers `4/5` | Its heartbeats reach the coordinator, but the coordinator cannot reach the node. The node announced its Wi-Fi address, or its firewall blocks port 710x. | Start it with `IP=<wired address>`, open the port |
| A node never appears | It cannot reach port 7001 of B | Ping B; open 7000 and 7001 on B |
| `ERROR YETERSIZ_KOPYA` | Fewer than 2 nodes can be reached | As in the first row |
| `ERROR URETICI` | B cannot reach port 8081 of A | `bash scripts/dil-modeli.sh dene http://10.0.0.7:8081` on B |

A laptop with a cable and Wi-Fi is the usual reason for the first row: the
scripts take the address of the default route, and that is often the Wi-Fi.

### What we tried

On one computer, with four network namespaces that each had their own address,
on a virtual switch with 1 Gbit/s and a round trip of 0.6 ms. The nodes kept
their records in memory and ran without Docker.

| Test | Result |
|---|---|
| T1: 10,000 ADDs sent from another machine | all `OK`, 5,300 per second; every node between 0.99 and 1.01 times the average |
| T2: `kill -9` the node on C | all 10,000 GETs right, the 20 ASKs the same as before |
| A disappears (language model and 1 node) | all 300 GETs right, ASK answers `4/4`, only `ANSWER` fails |
| Cable of a machine with 1 node pulled | all 300 GETs right; the first ones wait up to 1 s each, until the node is marked `OLU` after 6 s |
| Cable of a machine with 2 nodes pulled | some GETs answer `ERROR ERISILEMEZ`, until the cable is back |
| A node that announces an address nobody can reach | `CANLI` with 0 records, ADD still works through the other nodes |

With two real computers on one wired network (100 Mbit/s), the
coordinator on one answered `ANSWER` through the language model on the other
(`dil-modeli.sh kucuk`) in 0.5 to 1.4 s. The wired network had no internet access;
it is only needed for the downloads.

This shows that the program works over a network between four addresses. It does
not replace T6: storage nodes on four real computers, their firewalls and Docker
are still to be tried by the whole group.
