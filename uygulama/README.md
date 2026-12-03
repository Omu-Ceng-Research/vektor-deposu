# Uygulama: Ödevdeki sistem çağrıları (C ve Go)

Sistem Programlama · Dağıtık Vektör Deposu ödevine hazırlık · 1 saatlik laboratuvar

Bu klasördeki her örnek, ödevde kullanılacak bir grup sistem çağrısını **küçük ve çalışır** bir
programla göstermektedir. Örneklerin C ve Go sürümleri aynı dosya biçimlerini kullanmaktadır; biri
yazdığını öteki okuyabilmektedir.

```bash
make                    # bütün örnekleri derler (gcc ve go gerekir; Linux ya da WSL2)
make temizle
```

Örnekler `strace` ile birlikte çalıştırılmak üzere hazırlanmıştır. `strace` yoksa:
`sudo apt install strace`.

---

## 0. Ödevin akışı

Bir cümlenin sisteme nasıl girdiği ve bir sorunun nasıl cevaplandığı adım adım
[ödevin akışı](../odev/ODEV-AKISI.md) dosyasında anlatılmaktadır. Laboratuvara başlamadan önce okuyunuz;
aşağıdaki örneklerin her biri o akıştaki bir adımın sistem çağrısı düzeyindeki karşılığıdır.

### Kafka benzerliği

| Kafka | Bu ödev |
|---|---|
| Partition | Shard |
| Replication factor | `R` |
| Append-only log segmentleri | `metin.dat`, `vektor.dat`, `katalog.log` |
| Açılışta CRC ile log kurtarma | Düğümün açılışta CRC + `ftruncate` yapması |
| `mmap` edilen ofset indeksi | `mmap` edilen `vektor.dat` |
| `acks=all` | `R` onay gelince `OK` |
| Controller | Koordinatör ve shard haritası |
| Tüketiciye `sendfile` ile sıfır kopya | Bonus: yeniden kopyalamada `sendfile` |

Fark: Kafka her mesajda `fsync` yapmaz; işletim sisteminin sayfa önbelleğine ve kopyalara
güvenir. Ödevde her kayıtta `fsync` zorunludur. Bunun bedeli örnek 01 ve 06'da ölçülmektedir.

---

## 1 saatlik plan

| Süre | Konu | Örnek |
|---|---|---|
| 0–10 dk | [Ödevin akışı](../odev/ODEV-AKISI.md), `make` | — |
| 10–20 dk | `write`, `writev`, `fsync`, `fdatasync` | 01 |
| 20–30 dk | Çökme sonrası kurtarma: `pread`, CRC, `ftruncate` | 02 |
| 30–40 dk | `read` ile `mmap`, page fault, `madvise` | 03 |
| 40–50 dk | `pipe2`, `fork`/`clone`, `execve`, `kill`, `wait4`, zombi | 04 |
| 50–60 dk | Sıfır kopya (`sendfile`) ve mini Kafka | 05, 06 |

Yetişmeyen egzersizler evde tamamlanmalıdır.

---

## 01 — `write`, `writev`, `fsync`, `fdatasync`

Ödevde: `DiskDepo.Kaydet` (5.2), ölçüm M2, grup commit bonusu.

```bash
cd 01-yazma-fsync
rm -f /tmp/m.dat; ./yaz /tmp/m.dat 2000 yok
rm -f /tmp/m.dat; ./yaz /tmp/m.dat 2000 fsync
rm -f /tmp/m.dat; ./yaz /tmp/m.dat 2000 fdatasync
rm -f /tmp/m.dat; ./yaz /tmp/m.dat 2000 fsync writev
./yaz-go /tmp/g.dat 2000 fsync
strace -c -e trace=write,writev,fsync,fdatasync ./yaz /tmp/x.dat 500 fsync writev
```

Bu makinede ölçülen örnek (NVMe disk): `fsync`'siz yaklaşık 1.000.000 kayıt/sn, `fsync`'li
yaklaşık 1.100 kayıt/sn. Sizin diskinizde farklı olacaktır; ölçünüz.

**Egzersizler**

1. `yok` ile `fsync` arasındaki farkı kendi bilgisayarınızda ölçünüz (3 tekrar). Fark neden bu kadar büyüktür?
2. `fsync`'siz yazılmış bir kaydın, program `OK` dedikten sonra hangi durumda kaybolabileceğini açıklayınız. `kill -9` yeterli midir, yoksa elektrik kesintisi mi gerekir?
3. `strace` çıktısında `write` yerine `writev` görünce kaç çağrı azaldı? `writev` neden `memcpy` ile tek tampona kopyalamaktan daha iyidir?
4. `fdatasync`, sona ekleme yaparken `fsync`'ten neden pek hızlı değildir? (İpucu: dosya boyu değişmektedir.)

## 02 — Çökme sonrası kurtarma: `pread`, CRC, `ftruncate`

Ödevde: `AcDiskDepo` (5.3), `Getir`, test T3.

```bash
cd 02-kurtarma
rm -f /tmp/k.dat
./kurtar yaz /tmp/k.dat 20
./kurtar yarim /tmp/k.dat         # write'ın ortasında kill -9 olmuş gibi
./kurtar ac /tmp/k.dat 7          # yarım sonu keser, 7 numaralı kaydı pread ile okur
./kurtar-go ac /tmp/k.dat 19      # Go sürümü aynı dosyayı açar
strace -e trace=pread64,ftruncate,fsync ./kurtar ac /tmp/k.dat 3
```

**Egzersizler**

1. `./kurtar yarim` çalıştırdıktan sonra `ls -l` ile dosya boyuna, `./kurtar ac`'tan sonra tekrar bakınız. Kaç bayt kesildi?
2. Dosyanın **ortasındaki** bir baytı bozunuz: `printf 'Z' | dd of=/tmp/k.dat bs=1 seek=200 conv=notrunc`. `ac` ne yaptı? Bu davranış doğru mudur? Ödevde aynı şey olsa ne yapardınız?
3. Gerçek bir çökme deneyiniz: `../01-yazma-fsync/yaz /tmp/k.dat 100000 fsync &` başlatıp birkaç saniye sonra `kill -9 %1` yapınız, ardından `./kurtar ac /tmp/k.dat`. (01'in kayıt biçimi aynıdır.)
4. Ödevde iki dosya vardır: `metin.dat` 120 kayıt, `vektor.dat` 119 kayıt bulundu. Ne yapmalısınız?

## 03 — `read` ile `mmap`, page fault, `madvise`

Ödevde: `DiskDepo.Ara` (5.4), ölçüm M1, test T5. Dosya biçimi `vektor.dat` ile aynıdır.

```bash
cd 03-mmap-arama
./ara uret /tmp/v.dat 200000          # ~300 MB; 1.000.000 → ~1,5 GB
./ara read /tmp/v.dat
./ara mmap /tmp/v.dat
./ara mmap /tmp/v.dat soguk           # posix_fadvise ile önbellekten atılmış dosya
./ara mmap /tmp/v.dat soguk seq       # + madvise(MADV_SEQUENTIAL)
./ara-go mmap /tmp/v.dat
strace -c ./ara read /tmp/v.dat ; strace -c ./ara mmap /tmp/v.dat
```

Çıktıda en üstte `12345` numaralı kayıt (skor ≈ 1) görünmelidir; sorgu bu kaydın biraz
bozulmuş hâlidir.

**Egzersizler**

1. `read` ve `mmap` için süreyi ve **minor fault** sayısını karşılaştırınız. `read` sürümünde minor fault neden çok yüksektir? (İpucu: `malloc` ile alınan 300 MB.)
2. `soguk` ile **major fault** sayısı neden arttı? Major fault sırasında çekirdek ne yapmaktadır?
3. `seq` ipucu sizin makinenizde hızlandırdı mı, yavaşlattı mı? Ölçmeden yorum yapmayınız.
4. Ödevde `vektor.dat` büyürken arama devam etmektedir. `mmap` edilmiş bölgenin sonuna yeni kayıt eklenince ne yapılmalıdır?

## 04 — `pipe2`, `fork`/`clone`, `execve`, `read` döngüsü, `kill`, `wait4`

Ödevde: hazır verilen `koordinator/embedder.go` (savunmada sorulabilir).

```bash
cd 04-pipe-cocuk
./ebeveyn
./ebeveyn oldur                        # zombi (Z) durumunu görünüz
./ebeveyn-go tekread                   # YANLIŞ okuma: kaç bayt geldi?
./ebeveyn-go
strace -f -e trace=pipe2,clone,clone3,execve,kill,wait4 ./ebeveyn
```

**Egzersizler**

1. 1536 bayt kaç `read` çağrısıyla geldi? Çocuğu değiştirip tek `write` ile yazdırınız; şimdi kaç `read` gerekiyor? Bu her zaman böyle midir?
2. `ebeveyn oldur` çıktısındaki `Z` ne demektir? `waitpid` hiç çağrılmasaydı ne olurdu?
3. `strace` çıktısında `fork()` yerine hangi çağrıyı görüyorsunuz? Go sürümünde hangisini?
4. Ebeveyn `kill -9` ile öldürülürse çocuğa ne olur? Go sürümündeki `Pdeathsig` satırını silip deneyiniz.

## 05 — Sıfır kopya: `read`+`write` ile `sendfile`

Ödevde: yeniden kopyalama bonusu (düğümden düğüme dosya aktarımı), Kafka'nın tüketiciye veri
göndermesi.

```bash
cd 05-sifir-kopya
./kopya uret /tmp/buyuk.bin 512
./kopya readwrite /tmp/buyuk.bin
./kopya sendfile  /tmp/buyuk.bin
./kopya-go readwrite /tmp/buyuk.bin
./kopya-go iocopy    /tmp/buyuk.bin
strace -f -c -e trace=read,write,sendfile ./kopya-go iocopy /tmp/buyuk.bin
```

Bu makinede ölçülen örnek (512 MB, yerel TCP): `readwrite` 16.384 çağrı ve 0,15 sn çekirdek
CPU; `sendfile` 1 çağrı ve 0,04 sn çekirdek CPU.

**Egzersizler**

1. İki modda **çekirdek CPU süresini** karşılaştırınız. Duvar saati süresi neden bu kadar farklı değildir? (İpucu: alıcı taraf da veriyi kopyalamaktadır.)
2. `readwrite` modunda veri kaç kez kopyalanmaktadır? `sendfile`'da kaç kez? Bir şekil çiziniz.
3. Go'daki `iocopy` modu, kodda hiç `sendfile` yazmadığı hâlde `strace`'te `sendfile` göstermektedir. Neden? Ödevin bonusunda bunu nasıl **kanıtlarsınız**?
4. `sendfile` neden yalnızca dosyadan sokete (ya da dosyaya) çalışır da sokettan dosyaya çalışmaz? Hangi çağrı (`splice`) bu işi yapabilir?

## 06 — Mini Kafka: append-only log, indeks, toplu `fsync`, kurtarma

```bash
cd 06-mini-kafka
./kafka-go uret /tmp/p0 500            # her mesajda fsync (Kafka'da acks=all + flush her mesaj)
./kafka-go uret /tmp/p0 5000 100       # her 100 mesajda bir fsync: "grup commit"
./kafka-go tuket /tmp/p0 3 5           # ofset 3'ten 5 mesaj: indeks mmap, mesaj pread
./kafka-go yarim /tmp/p0
./kafka-go kurtar /tmp/p0
```

**Egzersizler**

1. `toplu` değerini 1, 10, 100, 1000 yapıp mesaj/sn ölçünüz ve tablo yapınız.
2. `toplu=100` iken program 50. mesajda `kill -9` ile ölürse, istemciye "yazıldı" denmiş kaç mesaj kaybolabilir? Ödevdeki grup commit bonusunda bu sorun nasıl önlenmelidir? (İpucu: `OK`, `fsync`'ten **sonra** dönülmelidir.)
3. İndeks dosyası neden `fsync` edilmiyor da yine de güvenli? Kafka da aynısını yapmaktadır.
4. Segment boyutu 1 MB'ı geçince yeni bir `.log` dosyası açılmasını ekleyiniz (Kafka'da "log segment roll").
