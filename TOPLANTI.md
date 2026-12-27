# Toplantı notu: Dağıtık Vektör Deposu

**Teslim: 3 Ocak 2027 Pazar 23.59** (fork'un `main` dalında `v1.0` etiketi). Takvimin gerisindeyiz, 12 gün var.

> **Önce bunu bilin:** Teslimden sonra herkes tek tek savunmaya giriyor. Grup puanı, kendi kısmını ne kadar
> açıklayabildiğine göre **0 ile 1 arasında** bir katsayıyla çarpılıyor. Açıklanamayan kısma, kod çalışsa bile
> puan verilmiyor. Yani herkes kendi kodunu satır satır anlatabilmeli.

## 1. Proje ne?

Cümleleri **anlamına göre** arayan, birden fazla makineye dağılmış ve makineler çökse bile veri kaybetmeyen bir depo.

Örnek: "Değerli eşyayı kim çaldı?" diye soruyoruz, sistem "Draven beyaz kuşağı çalıp kaçtı" cümlesini buluyor.
Ortak kelime yok, eşleşme anlamdan geliyor.

```
         İSTEMCİ  ── ADD / GET / ASK / ANSWER / STATS
             │
             ▼
       KOORDİNATÖR ◄──pipe──► EMBEDDER   (cümleyi 384 sayıya çevirir)
       defter: hangi kayıt    ──HTTP──► DİL MODELİ  (yalnızca ANSWER için)
       hangi düğümlerde
             │ gRPC
    ┌────────┼────────┐
 DÜĞÜM 1  DÜĞÜM 2  DÜĞÜM 3 ...
 cümleler ve vektörler burada durur
```

| Komut | Ne yapar? |
|---|---|
| `ADD 16 <cümle>` | Cümleyi 2 farklı düğüme yazar, sonra `OK` der |
| `GET 16` | Deftere bakar, cümleyi düğümlerden birinden okur |
| `ASK 3 <soru>` | Bütün canlı düğümlere sorar, anlamca en yakın 3 cümleyi getirir |
| `ANSWER 5 <soru>` | En yakın 5 cümleyi dil modeline verip cevap yazdırır |

**Temel kural: "OK bir sözdür."** `OK` denen kayıt 2 düğümün diskindedir ve hiçbir program çökmesiyle kaybolmaz.

## 2. Hazır olanlar

Hoca şablonda şunları verdi, dokunmuyoruz:

- İstemci komutlarının okunması, cevapların yazılması
- Embedder ve dil modeliyle konuşma
- Düğümlerin kümeye katılması, kalp atışı, `CANLI`/`OLU` takibi
- Düğümlerle gRPC haberleşmesi
- Docker ile tek komutla çalıştırma, ölçüm araçları (`yuk`, `onbellek`, `strace-dugum.sh`)

Şablon şu an çalışıyor, ama içinde bilerek zayıf bırakılmış iki geçici parça var. Deneyip gördük:

| Deney | Sonuç | Sebep |
|---|---|---|
| Bir düğümü öldürdük | 50 kayıttan 13'üne ulaşılamadı | Her kayıt tek düğümde |
| Düğümü geri açtık | 13 kayıt yine yok | Kayıtlar yalnızca RAM'de |

## 3. Bizim yapacağımız

| İş | Dosya | Puan |
|---|---|---|
| **Görev A:** kayıtları diske yazma, çökme sonrası kurtarma, diskte arama | `dugum/disk.go` | 35 |
| **Görev B:** her kaydı 2 düğüme yazma, kalıcı defter, düğüm ölünce diğer kopyadan okuma | `koordinator/yerlesim.go` | 35 |
| **Ölçümler** M1–M3 ve yorumları | README | 10 |
| **Çökme testi** ve laboratuvar demosu | `scripts/cokme-testi.sh` | 10 |
| **README** ve GitHub Projects'te görev takibi | `README.md` | 10 |

**Şu anki durum:** Görev A'nın ilk parçası (diske yazma ve okuma) yazıldı, testleri geçiyor. Kurtarma ve arama
sırada. Görev B, çökme testi ve ölçümler henüz başlamadı.

## 4. İş bölümü

| Kim | Kod | Test | Ölçüm |
|---|---|---|---|
| **Alp** | Görev A'nın tamamı; Görev B'nin yazma tarafı (shard haritası, `Ekle`, `katalog.log`) | T4 | M2 |
| **Üye 2:** Emirhan| Görev B'nin okuma tarafı: `Getir` ve `Sor` | T2 | M4 (bonus) |
| **Üye 3:** Emre | `scripts/cokme-testi.sh` | T1, T3 | M3 |
| **Üye 4:** Faruj | 1.000.000 kayıt yükleyen program; çok makineli kurulum | T5 | M1 |

Herkes README'de kendi kısmını yazar ve laboratuvar demosuna (T6, en az 4 bilgisayar) kendi bilgisayarıyla katılır.

### Üye 2: `Getir` ve `Sor` (Go)
- **`Getir`:** kaydın olduğu düğümleri sırayla dener, canlılar önce, her birine en fazla 1 saniye bekler.
- **`Sor`:** bütün canlı düğümlere **aynı anda** sorar, en fazla 2 saniye bekler. Tekrar eden kayıtları ve defterde
  olmayanları atar, en iyi `k` tanesini döndürür.
- **Başlangıç:** `koordinator/basit_yerlesim.go` dosyasını oku; aynı işin basit hâli orada. Görev A'yı beklemeden
  mevcut bellek deposuyla geliştirilebilir. Defterin bellekteki biçimini Alp ile ilk gün kararlaştırın.

### Üye 3: çökme testi (Bash)
- **T2:** 10.000 kayıt yükle, bir düğümü öldür, hepsinin hâlâ okunabildiğini ve arama sonuçlarının değişmediğini göster.
- **T3:** kayıt yüklenirken düğüm öldür, yeniden başlat, `OK` alan hiçbir kaydın kaybolmadığını göster.
- Script her senaryo için `GECTI` ya da `KALDI` yazmalı.
- **Başlangıç:** `scripts/cokme-testi.sh` içindeki ipuçları. Script şimdiden yazılabilir; Görev A ve B bitene kadar
  `KALDI` demesi normal.

### Üye 4: yükleyici ve kurulum (Go)
- 1.000.000 kaydı (yaklaşık 1,5 GB) düğümün dosya biçiminde üreten küçük bir Go programı. Bu veride arama 2 saniyenin
  altında bitmeli (T5).
- M1: aynı aramayı dosyayı `read` ile okuyarak ve `mmap` ile yapıp süreleri karşılaştırma.
- Kümeyi birden fazla bilgisayarda çalıştırma: README bölüm 7.
- **Başlangıç:** dosya biçimi ödev metni bölüm 5.1'de; `dugum/disk_test.go` içindeki biçim testi iyi bir örnek.

## 5. Takvim

| Tarih | Alp | Diğerleri |
|---|---|---|
| 22–24 Aralık | Görev A | Kurulum, hazır kodu okuma, kendi kısmına başlama |
| 25–27 Aralık | Görev B yazma tarafı | Kendi kodunu bitirme |
| 28–30 Aralık | Birleştirme, T4, M2 | T1–T3, T5, M1, M3 |
| 31 Aralık – 2 Ocak | Hata düzeltme, README | Çok makineli prova, README |
| **3 Ocak 23.59** | **`v1.0` etiketi** | |

## 6. Herkesin bugün yapacağı

1. WSL'i kur (yönetici PowerShell'de `wsl --install`), bilgisayarı yeniden başlat, Docker Desktop'ı kur.
2. GitHub kullanıcı adını Alp'e gönder; collaborator olarak eklenince repoyu klonla.
3. Proje klasöründe `docker compose up --build` çalıştır. İlk seferde birkaç GB iner. `ghcr.io` bağlantı hatası
   verirse tekrar dene ya da başka bir ağ kullan.
4. İkinci bir terminalde dene:
   ```
   docker compose exec koordinator bash /kod/scripts/yukle.sh /kod/veri/ornek-masal.txt
   docker compose exec koordinator bash /kod/scripts/sor.sh "ASK 3 Değerli eşyayı kim çaldı?"
   ```
5. `odev/ODEV-AKISI.md` dosyasını oku (kısa), sonra ödev metninde kendi kısmını oku.

## 7. Toplantıda karar verilecekler

- [ ] Kim Üye 2, Üye 3 ve Üye 4? (Üye 2'nin kısmı en çok Go kodu isteyen.)
- [ ] Bize verilen `grup-NN.txt` masal dosyası kimde?
- [ ] Dil modelini kim çalıştıracak? (Belleği en fazla olan bilgisayar, en az 8 GB.)
- [ ] GitHub Projects panosunu kim açacak?
- [ ] Çok makineli prova için hepimizin aynı ağda olacağı gün hangisi?
