# Dağıtık Vektör Deposu — Şablon

Sistem Programlama 2026–2027 dönem ödevinin şablon reposudur. Ödevin bütün
ayrıntıları (mimari, görevler, testler, puanlama, takvim) ödev metninde
anlatılmaktadır. Aşağıda kurulum adımları ve Görev A için tasarım notları yer alıyor.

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

## İş bölümü

Ödevdeki [dört kişilik iş bölümü](odev/ODEV-METNI.md) esas alınmıştır. Görev takibi: [proje panosu](https://github.com/users/emi-ran/projects/2).

| Üye | Kod | Test | Ölçüm |
|---|---|---|---|
| Emirkan Çelik | Görev A: dosya biçimi, yazma sırası, `fsync`, kurtarma. Görev B: `katalog.log` | Kurtarma testleri, T3 (düğüm tarafı), T4 | M2 |
| Emirhan Çetinkaya | Görev A: `mmap` ile arama; 1 milyon kayıt programı | T5 | M1 |
| Elif Gültek | Görev B: shard haritası, kopyalar, düğüm ölünce okuma, paralel arama | T1 ve dağılım hesabı | `STATS` dağılımı |
| Efe Can Turan | `scripts/cokme-testi.sh` | T2, T3 (betik) | M3 |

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
| **Görev A:** sistem çağrılarıyla diske yazma | `dugum/disk.go` | **★ sizin** |
| **Görev B:** shard koordinasyonu, katalog | `koordinator/yerlesim.go` | **★ sizin** |
| Çökme testi scripti | `scripts/cokme-testi.sh` | **★ sizin** |
| Geçici yerine-koyucular | `dugum/bellek.go`, `koordinator/basit_yerlesim.go` | hazır, sonra kullanılmayacak |

### Görev A — Disk deposu ve savunma notları

Disk deposunu açmak için `.env` içinde `DEPO=disk` seçilir. [DiskDepo](dugum/disk.go)
her kaydın metnini ve vektörünü aynı ID ile iki ayrı dosyaya ekler.

**Neden iki kez `fsync` çağırıyoruz?** Önce `metin.dat` dosyasına metni yazıp
kalıcı hale getiriyoruz. Sonra aynı işlemi `vektor.dat` için yapıyoruz.
Ancak iki işlem de başarılıysa ID'yi bellekteki indekse ekleyip başarı
dönüyoruz. Aynı ID tekrar gelirse dosyalara ikinci kez yazmıyoruz.

**İki yazma arasında süreç öldürülürse ne olur?** Örneğin ilk 10 kayıt
tamamlandı, 11. metin yazıldı ama vektörü yarım kaldı. Açılışta ilk 10 çiftin
ID'lerini ve metinlerin CRC32 değerlerini doğrulayıp indeksi yeniden kuruyoruz.
Yarım vektörü ve eşleşmeyen 11. metni `ftruncate` ile kesiyoruz.
Kesilen kayıt için hiç onay dönülmediğinden bu güvenlidir.

**Bozuk veri bulursak ne yapıyoruz?** CRC32 metin baytlarındaki bozulmayı
denetler. CRC'si bozuk **son** kayıt kesilir. Ortadaki bozulmada ya da iki
dosyadaki ID'ler farklıysa (son kayıtta bile) hiçbir şey silmeden açılışı
durduruyoruz. Bir dosya kayıpsa ve diğerinde veri varsa da duruyoruz.

**Arama sürerken nasıl yazabiliyoruz?** `mmap` ile dosyayı 32.768 kayıtlık
parçalar halinde belleğe eşliyoruz. Bu boyutta her parça sayfa sınırında
başlar. Yeni aramada yalnızca büyüyen son parçayı yeniden eşliyor ve varsa
yeni parçaları ekliyoruz. Arama parçaların listesini alıp kilidi bırakır.
Böylece yazma devam eder. Referans sayacı sayesinde eski eşlemeyi son okur
işini bitirince kaldırırız.

**Neden her parçanın ilk k sonucu yeterli?** Örneğin kendi parçasında 11.
olan kaydın önünde zaten 10 kayıt vardır. Genel ilk 10'a da giremez.
Eşit skorda küçük ID önce gelir. Yalnızca genel ilk k kaydın metnini
indeksteki konumdan okuyoruz.

[Yerel birim testleri](dugum/disk_test.go) depoyu tek başına sınar.
[Küme testleri T2 ve T3](odev/ODEV-METNI.md#7-test-senaryoları) ayrıca
`scripts/cokme-testi.sh` üzerinden çalıştırılmalıdır.

### Kart 3 — Düğüm kurtarma provası (Emirkan Çelik)

**İki deneyde de düğüm yeniden açıldı ve onay alan tüm metinler doğru okundu.**
`YERLESIM=basit` tek kopya kullandığı için `KOPYA=2` ayarına rağmen deneyler
`R=1` ile çalıştı. [Resmî T3](odev/ODEV-METNI.md#7-test-senaryoları) için
`R=2` ile ayrıca deneme yapılması gerekiyor.

**Ortam ve yöntem.** `e54779e` sürümünü Apple M2, 8 GiB RAM, SSD, macOS
27.0.1 ve Go 1.27.2 ile denedik. Docker Desktop üzerinde tek bir Linux arm64
konteynerinde beş disk düğümü, bir koordinatör ve sahte embedder çalıştırdık.
Her turda sekiz bağlantıdan ADD yükü sürerken rastgele seçilen bir düğümü
`SIGKILL` ile durdurduk. Aynı kimlik ve veri diziniyle yeniden açtık.
O ana kadar OK alan bütün ID’leri GET ile okuduk. Ayrıca geri dönen düğüme
doğrudan yeni bir kayıt yazıp okuduk.

| Deney | Tur | Hedef düğüm | ADD | OK | YETERSIZ_KOPYA | O turda OK alıp GET ile doğrulanan |
|---|---|---|---:|---:|---:|---:|
| 1 | 1 | 3 | 2.000 | 1.680 | 320 | 1.680 |
| 1 | 2 | 1 | 2.000 | 1.670 | 330 | 1.670 |
| 1 | 3 | 5 | 2.000 | 1.675 | 325 | 1.675 |
| 2 | 1 | 5 | 2.000 | 1.646 | 354 | 1.646 |
| 2 | 2 | 4 | 2.000 | 1.671 | 329 | 1.671 |
| 2 | 3 | 2 | 2.000 | 1.685 | 315 | 1.685 |

İlk deneyde 5.025, ikincisinde 5.002 yük isteği OK aldı. Tabloda izleme
isteği ve düğüme doğrudan yazılan kayıtlar yok. İlk deneyde istemci ilk
uyuşmazlıkta duracak şekilde metinleri karşılaştırdı. Konsoldaki kayıp ve
yanlış sayaçları sabitti. İkinci deneyde sayaçları gerçek yanıtlardan
hesapladık ve ham yanıtları sakladık. İzleme kaydıyla birlikte 5.003 farklı
ID’yi doğruladık. Önceki turların tekrar okumalarıyla toplam 9.968 GET
yanıtında eksik veya yanlış metin görmedik.

**Açılışta ne değişti?** İlk deneyde süreç durduktan hemen sonra ve düğüm
yeniden açıldıktan sonra dosya boylarını ölçtük.

| Düğüm | metin.dat önce → sonra (bayt) | vektor.dat önce → sonra (bayt) |
|---|---:|---:|
| 3 | 3.496 → 3.496 | 117.344 → 117.344 |
| 1 | 23.870 → 23.870 | 801.336 → 801.336 |
| 5 | 39.238 → 39.192 | 1.315.488 → 1.315.488 |

Düğüm 5 açılışta metin dosyasının sonundan 46 bayt kesti. Bu düğümdeki
852 onaylı kaydın her biri için 16 bayt başlık ve metnin UTF-8 bayt sayısını
topladık. Sonuç açılış sonrası boyutla aynıydı (39.192 bayt).
Tek bir kayıt için `strace` ile önce `metin.dat` dosyasına 42 bayt yazıldığını
ve `fsync` çağrıldığını, ardından `vektor.dat` dosyasına 1.544 bayt yazıldığını
ve yeniden `fsync` çağrıldığını gördük. İki çağrı da 0 döndürdü.

#### Deneyin sınırları

- Tek düğümün yazma onayıyla OK dönüldü ve katalog bellekte tutuldu.
  Düğüm kapalıyken oradaki tek kopyaya erişilemez. İki ayrı düğümden ve
  kalıcı katalogdan onay alan shard yerleşimiyle T3 tekrarlanmalıdır.
- Yük altında metinleri, CRC32 değerlerini, ID’leri ve kayıt boylarını
  kontrol ettik. `TestVektorYenidenAcilincaBaytlarKorunur` ayrıca normal
  kapatma ve yeniden açma sonrasında tek bir vektörün 1.536 baytını karşılaştırır.
- `kill -9` süreci durdurur, çekirdeğin sayfa önbelleğini temizlemez.
  Fiziksel güç kesintisini sınamadık. Böyle bir kesintiden sonra iki kayıt
  tam boyda görünse bile ID’leri farklıysa düğüm dosyaları kesmeden açılışı
  durdurur. Yalnızca bu uyuşmazlıktan kaydın OK alıp almadığı anlaşılamaz.
  Bu yüzden herhangi bir kayıt silinmeden önce dosyalar incelenmelidir.

## Ölçümler (Görev A)

### T5 ve M1: 1.000.000 vektörde arama

`cmd/milyon` veri dosyalarını doğrudan üretir (her kayıtta `fsync` yapan
`Kaydet` ile çok uzun sürerdi). `cmd/olcum` aynı aramayı `mmap` (`DiskDepo.Ara`)
ya da `read` (`DiskDepo.AraOku`, yalnızca ölçüm için) ile çalıştırır.

```bash
docker compose build dugum
docker compose run --rm --no-deps dugum milyon -veri /veri/olcum
docker compose run --rm --no-deps dugum olcum -veri /veri/olcum -yontem mmap
docker compose run --rm --no-deps dugum olcum -veri /veri/olcum -yontem read
docker compose run --rm --no-deps dugum olcum -veri /veri/olcum -yontem mmap -soguk
```

Makine: Intel i7-13700HX, NVMe SSD (WD SN560), Windows 11 + Docker Desktop
(WSL2 çekirdeği 6.18, 24 CPU, 7,6 GiB bellek). `k=10`, 3 tekrarın ortalaması.
Sıcak ölçümde her tekrar 10 aramanın ortalamasıdır.

| Yöntem | Sıcak önbellek | Soğuk, ilk arama | Sıcakta minor / major fault (arama başına) |
|---|---|---|---|
| `mmap` | 477 ms | 660 ms | ~690 / 0 |
| `read` | 661 ms | 971 ms | ~4900 / 0 |

**Yorum.** `read` her aramada 1,5 GB'ı çekirdeğin sayfa önbelleğinden kendi
tamponumuza kopyalar. `mmap` aynı sayfaları doğrudan okur, kopya yoktur; fark
(~180 ms) esas olarak bu kopyadır. Sıcak önbellekte major fault yoktur, çünkü
sayfalar zaten bellektedir. Soğuk ölçümde `posix_fadvise(DONTNEED)` kullanıldı.
WSL2'nin sanal diski Windows tarafında da önbelleklenebildiği için "soğuk"
değerler gerçek diskten okumaya göre iyimser olabilir.

**T5:** `mmap` araması 1 milyon vektörde sıcak önbellekte ~0,48 s, sınır 2 s.
Bu süre düğümdeki `Ara` çağrısıdır.

**T5, koordinatör üzerinden:** tek düğüm (`DEPO=disk`), `YERLESIM=shard`,
`KOPYA=1`, `sahte-embedder`, 1.000.000 kayıt, aynı makine. `yuk sor -n 100 -k 10`
bir ısınma turundan sonra 3 kez çalıştırıldı; 300 sorgunun hepsi `1/1` cevap aldı.

| Tur | p50 | p95 | en çok |
|---|---|---|---|
| 1 | 461 ms | 499 ms | 541 ms |
| 2 | 455 ms | 472 ms | 486 ms |
| 3 | 452 ms | 502 ms | 530 ms |

Sınır 2 s, T5 geçiyor. Kayıtlar `ADD` ile değil, hazır dosya olarak yüklendi
(ödev yükleme yöntemini serbest bırakıyor): düğüm dosyaları `milyon` ile,
koordinatörün `katalog.log` dosyası aynı ID'ler için `id shard 1 1 crc32`
satırlarıyla geçici bir script'le üretildi.

### Görev B — Shard koordinasyonu ve savunma notları (Elif Gültek)

Shard yerleşimini açmak için `kume.conf` içinde `YERLESIM=shard` seçilir.
[ShardYerlesim](koordinator/yerlesim.go) kayıtları `64` sabit shard'a böler ve
her kaydı `R` (varsayılan `2`) farklı düğüme yazar. Katalog erişimi, kalıcı
`katalog.log` entegrasyonuyla çakışma olmaması için ayrı [Katalog](koordinator/katalog.go)
katmanına ayrılmıştır.

**`id → shard` ve `shard → düğüm` eşlemesi nasıl çalışır?** `idShard`,
düz `id % 64` yerine SplitMix64 bit karıştırması sonrası `% 64` uygular; böylece
ardışık ya da belirli aralıklı (ör. hep çift) ID'ler de 64 shard'a eşit dağılır.
Hangi shard'ın hangi `R` düğümde olduğu [shard haritasında](koordinator/harita.go)
tutulur ve koordinatörün veri klasöründeki `shard.harita` dosyasına yazılır
(her satır: shard numarası ve düğüm ID'leri). Harita ilk `ADD`'de kurulur:
her shard'a o an en az shard taşıyan canlı düğümler seçilir. Dosya önce
`shard.harita.tmp` olarak yazılır, `fsync` edilir ve `rename` ile yerine konur;
çökme olursa diskte ya eski ya yeni harita kalır. Koordinatör açılışta haritayı
bu dosyadan yükler.

**Yeni düğüm katılırsa veya bir düğüm ölürse ne olur?** Harita yalnızca yeni
kayıtların yerini belirler; eski kayıtların yeri katalogdadır (`id → [dugumID...]`),
bu yüzden veri taşınmaz. Ölen düğüm haritada kalır (geri dönebilir), yeni `ADD`
sırasında yerine canlı bir **yedek düğüm** seçilir. Eski kayıtlar kalan canlı
kopyadan okunur; yeniden kopyalama kapsam dışı olduğundan bunların canlı kopya
sayısı geçici olarak `R-1` olur. Yeni katılan düğüm, shard sayıları dengelenene
(fark en çok 1) kadar en dolu düğümlerden shard devralır. Bir düğüm ilk `ADD`'den
sonra katılırsa daha önce yazılan kayıtlar ona taşınmadığı için kayıt dağılımı
bir süre dengesiz kalır.

**ADD, GET ve ASK nasıl çalışır?**
- **ADD (`Ekle`):** Kilit altında `katalog` ve `yazilan` (o an işlenen ID'ler)
  denetlenir; eşzamanlı iki aynı ID'den yalnız biri ilerler, diğeri `ERROR VAR`
  alır. Seçilen `R` düğüme `3 sn` zaman aşımıyla paralel `Kaydet` gönderilir;
  başarısız olanların yerine canlı yedek düğümler denenir. Onay veren düğümden
  metin geri okunup karşılaştırılır: `Kaydet` idempotent olduğundan, yarım kalmış
  bir `ADD`'den aynı ID'yi tutan düğüm yeni metni yazmadan başarılı döner; böyle
  bir düğüm kopya sayılmaz. `R` onay toplanamazsa
  `ERROR YETERSIZ_KOPYA` dönülür ve kataloga yazılmaz.
- **GET (`Getir`):** Katalogdaki kopyalar canlılar başa gelecek şekilde sıralanır
  ve sırayla `1 sn` zaman aşımıyla sorgulanır; hiçbiri dönmezse `ERROR ERISILEMEZ`.
- **ASK (`Sor` — scatter-gather):** Bütün canlı düğümlere `2 sn` zaman aşımıyla
  paralel `Ara` gönderilir. Katalogda olmayan ID'ler (yarım kalmış `ADD` artığı)
  ve kaydın kopya listesinde olmayan düğümden gelen sonuçlar atılır, farklı kopyalardan gelen aynı ID'ler tekilleştirilir ve `vektor.EnIyiK`
  ile ilk `k` sonuç döndürülür.

[Yerel birim testleri](koordinator/yerlesim_test.go) (`go test -race ./koordinator`)
yük dengesini, haritanın diskten yüklenmesini, eski metinli düğümü,
eşzamanlı aynı ID korumasını, yedek düğüme yazmayı, GET failover'ı,
paralel ASK tekilleştirme/filtrelemeyi ve 2 sn zaman aşımını doğrular.

### T1 ve dağılım hesabı (`STATS`)

`YERLESIM=shard`, `KOPYA=2`, `EMBEDDER=sahte-embedder` ile 5 düğümlü kümede
10.000 `ADD` (`yuk ekle -n 10000 -es 8`) çalıştırıldı (Windows + Docker Desktop,
`sysprog-go:latest` konteyneri, `bellek` deposu). Bütün istekler `OK` döndü
(`10.000/10.000`, toplam `5,53 sn`, `1.807,8 ADD/sn`).

Beklenen düğüm ortalaması `10.000 × 2 / 5 = 4.000` kayıt, ödev ölçütü (`±%20`)
`3.200 – 4.800` aralığıdır:

| Düğüm | Durum | Kayıt sayısı | Ortalamadan sapma | Ölçüt (`3.200–4.800`) |
|---|---|---:|---:|---|
| `DUGUM 1` | `CANLI` | 3.960 | -%1,00 | GEÇTİ |
| `DUGUM 2` | `CANLI` | 4.068 | +%1,70 | GEÇTİ |
| `DUGUM 3` | `CANLI` | 4.061 | +%1,53 | GEÇTİ |
| `DUGUM 4` | `CANLI` | 3.977 | -%0,58 | GEÇTİ |
| `DUGUM 5` | `CANLI` | 3.934 | -%1,65 | GEÇTİ |
| **Toplam kopya / `TOPLAM`** | — | **20.000 / 10.000** | **en çok ±%1,70** | **GEÇTİ** |

Ardından `dugum-3` `kill -9` ile öldürülüp `OLU` durumuna geçtikten sonra aynı
`ASK 5` sorgusu (`4/4` canlı düğümle) çökme öncesiyle (`5/5`) birebir aynı 5 ID
ve skoru döndürdü; örnek `GET` istekleri de kalan kopyadan doğru metni okudu.

**`disk` deposuyla tekrar (27 Aralık).** Aynı kurulum `DEPO=disk` ile çalıştırıldı:
10.000 `ADD`'in hepsi `OK` (22,4 sn, 446,5 ADD/sn); dağılım `4003 / 3984 / 4042 /
4018 / 3953`, ölçüte uyuyor. `dugum-3` öldürüldükten sonra 10.000 `GET`'in hepsi
`TEXT` döndü ve 20 sabit sorgunun `ASK 10` sonuçları öncekiyle aynı kaldı.

### Görev B — Kalıcı katalog ve T4 (Emirkan Çelik)

**Koordinatör neyi saklıyor?** [Katalog](koordinator/katalog.go), her
kaydın shard numarasını ve yazmayı gerçekten onaylayan düğümleri tutar.
Örneğin deneydeki `5 26 2 4 3 96b32ed7` satırı, ID 5'in shard 26'da
olduğunu ve iki kopyasının 4 ve 3 numaralı düğümlerde bulunduğunu gösterir.
Son alan, önceki alanların aralarındaki boşluklarla birlikte CRC32 değeridir.
Metin ve vektör koordinatörde saklanmaz.

**Ne zaman OK dönüyor?** Aynı ID için eşzamanlı istekleri `ShardYerlesim`
ayırt eder. `R` farklı düğümden onay gelince koordinatör `katalog.log` sonuna
bir satır ekler ve `fsync` bekler. Ancak bundan sonra kaydı bellekteki
kataloğa ekler ve başarı döner.

**Yazma veya eşitleme hatası.** Koordinatör `ERROR` döner ve başarısız kaydı
çalışan süreçte görünür yapmaz. Dosyayı yazma öncesindeki boyuna kesip
kesme işlemini de `fsync` ile kalıcılaştırmayı dener. Geri alma başarılı olsa
bile depolama hatası sürebileceğinden yeniden açılışa kadar yeni yazmaları
durdurur. Geri alma da başarısız olur ve dosyada tam, geçerli bir satır
kalırsa koordinatör yeniden açıldığında bu satırı yükleyebilir. Bu durumda
istemci `ERROR` almış olsa bile kayıt görünür olabilir.

**Yeniden açılış ve shard haritası.** Koordinatör `katalog.log` dosyasından
her kaydın shard numarasını ve gerçek kopyalarının düğüm kimliklerini okur.
Böylece eski kayıtların yedek kopyaları da bulunabilir. Sonunda satır sonu
eksik bir kayıt varsa yalnızca bu kuyruğu keser. Tam satırda CRC32, shard,
kopya sayısı veya kimlik hatası varsa dosyayı kesmeden açılışı durdurur.

Koordinatör yeni kayıtlar için [shard haritasını](koordinator/harita.go)
`shard.harita` dosyasından yükler. Harita yeni yazma hedeflerini belirler.
`katalog.log` ise her eski kaydın gerçekten hangi düğümlere yazıldığını
gösterir. İki deneyde de 64 shard için kaydedilen eşlemeleri kontrol ettik.
Koordinatörü durdurmadan önceki ve yeniden başlattıktan sonraki
`shard.harita` dosyaları bayt bayt aynıydı.

**T4 ve yük altında çökme deneyi.** Docker Desktop üzerinde beş disk düğümü,
`YERLESIM=shard`, `KOPYA=2`, `sahte-embedder` ve sekiz istemci bağlantısı
kullandık. İki deneyi ayrı boş kümelerde yaptık. Her seferinde yalnızca
koordinatörü `SIGKILL` ile durdurduk (çıkış kodu 137). Aynı veri alanıyla
yeniden başlatıp her `OK` alınan ID için `GET` yanıtını beklenen metinle
karşılaştırdık.

| Deney | Alınan OK | Açılışta TOPLAM | Doğru metin | Yeni ADD ve GET |
|---|---:|---:|---:|---|
| T4, 5.000 ADD sonrasında | 5.000 | 5.000 | 5.000/5.000 | GEÇTİ |
| ADD sürerken koordinatörü durdurma | 693 | 694 | 693/693 | GEÇTİ |

T4'te tekrar gönderilen ID 1 için `ERROR VAR` döndü. Yeni ID 9000000 için
`ADD` ve `GET` başarılı oldu, `TOPLAM` 5.001'e çıktı. Yük deneyinde sekiz
isteğin yanıtı alınamadı. Bu sekiz ID için yeniden başlatma sonrası ayrıca
`GET` gönderdik. Katalogdaki ID 701 beklenen metni verdi. Katalog dışında
kalan yedi ID için `NOT_FOUND` döndü. Koordinatör satırı yazdıktan sonra
istemci yanıtı almadan durabilir. Bu nedenle sekiz isteği de onaylı kayıt
sayısının dışında tuttuk.

`TestKatalogEksikOnayYenidenAcilis` birim testi, tek düğümde bulunan ancak
katalogda olmayan bir kaydın yeniden açılışta `Getir` ile bulunamadığını
ve `Sor` sonuçlarında yer almadığını doğrular.

[Katalog testleri](koordinator/katalog_test.go) Linux'ta
`go test ./koordinator -run TestKatalog -count=1 -v` ile çalıştırılabilir.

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

### 4.2 M2 — Her kayıtta `fsync` beklemenin maliyeti

Üç tekrarda tek düğüm, her kayıt için iki kez `fsync` beklediğinde saniyede
yaklaşık **2.500 kayıt** yazdı (2.311–2.583 kayıt/sn). Yalnızca deney kopyasında
bu iki beklemeyi kaldırdığımızda ortalama yaklaşık **512.000 kayıt/sn** oldu
(497.875–521.760 kayıt/sn). Aralıklar üç turda gözlenen en düşük ve en yüksek
hızları gösteriyor.

| Ölçüm | Kayıt başına `fsync` | 1. tur | 2. tur | 3. tur | Ortalama | Örnek standart sapması |
|---|---|---:|---:|---:|---:|---:|
| Tek düğüm, Kaydet/sn | 2 | 2.521,6 | 2.583,3 | 2.310,6 | 2.471,8 | 143,0 |
| Tek düğüm, Kaydet/sn | 0 | 497.874,7 | 515.862,8 | 521.759,6 | 511.832,3 | 12.442,1 |
| Beş düğüm, ADD/sn | 2 | 2.583,8 | 2.558,0 | 2.653,6 | 2.598,5 | 49,5 |
| Beş düğüm, ADD/sn | 0 | 9.403,7 | 10.631,1 | 10.244,1 | 10.093,0 | 627,5 |

Üç turun hızlarından aritmetik ortalamayı ve örnek standart sapmasını
hesapladık. Her turda önce açık, ardından kapalı koşulu çalıştırdık.

**Ortam ve sürüm**

Apple M2, 8 GB RAM, SSD, macOS 27.0.1, Docker Desktop (Linux 7.0.14-linuxkit,
ARM64, 8 sanal CPU, 3,82 GiB RAM), Docker Engine 29.10.1 ve Go 1.27.2
kullandık. Her deneme yeni bir ext4 Docker biriminde başladı.
Ölçüm programını `7c8006b` kaynak ağacına ekledik. Bu sürümdeki
`dugum/disk.go` ile iki dalın ortak atası `e54779e` içindeki dosyanın
SHA-256 değerleri aynı. İki sürüm arasında yalnızca README değişti.

**Tek düğüm**

[Ölçüm programı](cmd/kaydet-olcum/main.go) 10.000 farklı ID
için önceden hazırlanan metinleri ve aynı birim vektörü sırayla kaydetti.
Yalnızca `Kaydet` döngüsünü zamanladık. Her çalıştırmadan sonra vektör dosyasının
boyunu kontrol ettik, depoyu yeniden açtık ve 10.000 metni `Getir` ile doğruladık.
Ayrı 100 kayıtlık ısınma ve üç kayıtlık `strace` kontrolü süreye dahil edilmedi.

**Küme**

Beş disk düğümü, `YERLESIM=basit` (tek kopya), `sahte-embedder` ve
sekiz bağlantı kullandık. Her turda aynı ID aralığına 10.000 isteğin tamamı
`OK` döndü. `STATS` toplamı 0'dan 10.000'e çıktı. Uçtan uca `ADD` hızına ağ,
koordinatör ve vektör üretimi de dahildir. `fsync` açıkken 2.558–2.654 ADD/sn,
kapalıyken 9.404–10.631 ADD/sn gözledik.

**Yorum**

`fsync` beklemeleri kalkınca üç turun ortalama hızı tek düğümde yaklaşık
200 kat, kümede yaklaşık 4 kat arttı. Kümede ağ ve koordinatörün yaptığı iş
devam ediyor. Tek düğümde `fsync` kapalıyken 10.000 kayıt yaklaşık 20 ms
sürdü. Bu kısa deneyde yazılar işletim sisteminin önbelleğine sığabiliyor.
Bu yüzden sonucu diskin sürekli yazma hızı olarak yorumlayamayız.

**Komutlar**

Her koşulda ilgili Linux programlarını konteynere `/m2` altında
salt okunur bağladık. Kümede yalnızca düğüm programını değiştirdik.

```bash
# Tek düğüm konteynerinde
/m2/kaydet-olcum -n 10000 -veri /veri
# Her tur için yeni kurulan kümede, ana makineden
docker compose exec -T koordinator yuk ekle -n 10000 -es 8
```

**Neden teslimde açık kalıyor?**

Normal sürümde önce `metin.dat`, sonra
`vektor.dat` yazılır ve her yazıdan sonra `fsync` beklenir. Geçici kopyada
yalnızca `yazVeDiskeIsle` içindeki `f.Sync()` atlandı. Üç kaydın sistem çağrısı
izinde veri dosyaları için sırasıyla altı ve sıfır `fsync` gördük. `write`
başarılı olsa bile elektrik kesilirse önbellekteki veri kaybolabilir ve istemci
`OK` aldığı kaydı bulamayabilir. Normal yeniden açılış bu riski sınamaz.
Teslim kodu her iki dosyayı da eşitlemeye devam ediyor.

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
