# Görev A – Disk Yazma ve Kurtarma

## Gerçekleştirilen işlemler

- Disk tabanlı kayıt ve okuma mekanizması geliştirildi.
- Metin kayıtlarında CRC32 bütünlük kontrolü uygulandı.
- Little-endian ikili dosya formatı kullanıldı.
- Metin ve vektör kayıtlarının ardından ayrı ayrı fsync uygulandı.
- Aynı ID'nin tekrar kaydedilmesi engellendi.
- Mutex ile eşzamanlı erişim kontrolü sağlandı.
- Açılış sırasında yarım ve bozuk kayıtların temizlenmesi sağlandı.
- Metin ve vektör dosyalarının tutarlılığı kontrol edildi.

## Test sonuçları

| Test | Sonuç |
|---|---|
| Disk yazma ve okuma | GEÇTİ |
| Tekrarlanan ID | GEÇTİ |
| Yarım metin kaydı | GEÇTİ |
| Yarım vektör kaydı | GEÇTİ |
| CRC32 bozuk kayıt | GEÇTİ |
| Eksik vektör kaydı | GEÇTİ |
| Kurtarma sonrası yeni kayıt | GEÇTİ |
| Strace yazma sırası | GEÇTİ |
| Strace kurtarma kontrolü | GEÇTİ |
| Tam T3 kabul testi | Entegrasyon bekleniyor |

## Strace doğrulaması

Sistem çağrıları aşağıdaki sırayla gözlemlenmiştir:

1. pwrite64(metin.dat)
2. fsync(metin.dat)
3. pwrite64(vektor.dat)
4. fsync(vektor.dat)

Kurtarma sırasında ftruncate ve fsync çağrılarının başarılı olduğu doğrulanmıştır.

## M2 – Fsync performans ölçümü

### Test ortamı

- Bilgisayar: HP Victus 16
- İşlemci: Intel Core i7-14700HX
- RAM: 16 GB
- Fiziksel çekirdek: 20
- Mantıksal çekirdek: 28
- Ortam: Windows, Docker, WSL2
- Mimari: Linux AMD64
- Kayıt sayısı: 1000
- Tekrar sayısı: 3

### Ölçüm sonuçları

| Tekrar | Fsync var (kayıt/s) | Fsync yok (kayıt/s) |
|---|---:|---:|
| 1 | 533,8 | 326383 |
| 2 | 524,9 | 345687 |
| 3 | 531,6 | 346218 |
| Ortalama | 530,1 | 339429,33 |

Fsync kullanılmayan senaryo yaklaşık 640,3 kat daha yüksek kayıt hızına ulaşmıştır. Ancak fsync kullanılmaması verilerin kalıcılığını garanti etmemektedir.

Ölçüm, Kaydet işleminin yazma mantığını taklit eden ortak bir benchmark fonksiyonu ile gerçekleştirilmiştir. İki senaryo arasındaki tek fark fsync çağrılarıdır. Test dosyaları konteynerin geçici dosya sisteminde oluşturulmuştur. Üretim kodunda fsync zorunlu olarak korunmuştur.

### Ölçüm komutu

```powershell
docker run --rm -v "${PWD}:/src" -w /src ghcr.io/omu-ceng-research/sysprog-go:latest go test ./dugum -run "^$" -bench "^BenchmarkDiskFsync" -benchtime=1000x -count=3
```

## Entegrasyon

Mmap tabanlı arama ve shard yönetimi diğer grup üyelerinin sorumluluğundadır. Tam T3 kabul testi grup kodları birleştirildikten sonra gerçekleştirilecektir.