# Dağıtık Vektör Deposu

**Sistem Programlama · 2026–2027 Dönem Ödevi**<br>
Ondokuz Mayıs Üniversitesi · Bilgisayar Mühendisliği<br>
*Sistem çağrılarıyla kalıcı depolama ve shard koordinasyonu*

| **Teslim** | 3 Ocak 2027 Pazar, 23.59 (`v1.0` etiketi) |
|---|---|
| **Grup** | 3–4 kişi; en az 2 bilgisayarla çalışılmaktadır |
| **Dil** | Go |
| **Şablon repo** | github.com/Omu-Ceng-Research/vektor-deposu |
| **Demo ve savunma** | Duyurulacaktır |

> **Önemli:** Bu doküman ödevin tek resmî kaynağıdır. Güncellemeler dokümanın sonundaki **Değişiklik Günlüğü** bölümünde duyurulmaktadır.

## İçindekiler

1. Ödevin amacı

2. Sistemin genel görünümü

3. Hazır verilen bileşenler

4. İstemci protokolü

5. Görev A: Sistem çağrılarıyla diske yazma

6. Görev B: Shard koordinasyonu

7. Test senaryoları

8. Ölçümler

9. Puanlama

10. Çalışma takvimi ve iş bölümü

11. Teslim ve savunma

Ek A. Komut özeti

Değişiklik Günlüğü

## 1. Ödevin amacı

Bu ödevde, metinleri anlamlarına göre arayabilen, **birden fazla makineye dağılmış** ve **makine çökmelerine dayanıklı** bir depo geliştirilmektedir. İstemci depoya cümleler eklemekte, sonra anlamca en yakın cümleleri sormaktadır. Kelimelerin birebir aynı olması gerekmemektedir: aşağıdaki soruda geçen "değerli eşya" ve "çaldı" kelimeleri, bulunan cümlede "kuşak" ve "çalıp kaçtı" olarak geçmektedir.

Şablonun gerçek çıktısı (örnek masal yüklenmiş, 5 düğümlü küme):

```
ADD 16 Draven taş kuleden kırk düğümlü beyaz kuşağı çalıp kaçtı.
OK
ASK 3 Değerli eşyayı kim çaldı?
RESULTS 3 5/5
16 0.8214 Draven taş kuleden kırk düğümlü beyaz kuşağı çalıp kaçtı.
13 0.8133 Hazine kasaba meydanındaki eski taş kulede saklanırdı.
49 0.8010 Bu hikâyeyi ilk kez Emmet adlı gezgin bir şarkıcı anlattı.
ANSWER 5 Değerli eşyayı kim çaldı?
ANSWER Draven taş kuleden kırk düğümlü beyaz kuşağı çalıp kaçtı.
```

Bunu mümkün kılan, küçük bir dil modelidir (**embedding modeli**). Model her metni 384 sayıdan oluşan bir **vektöre** çevirmektedir; anlamca yakın metinlerin vektörleri de birbirine yakındır. İkinci bir küçük dil modeli ise bulunan cümleleri okuyarak soruya tek cümlelik bir cevap üretmektedir (`ANSWER`).

Modeller, küme altyapısı (düğümlerin kümeye katılması, kalp atışları, gRPC haberleşmesi) ve tek komutla çalıştırma şablon repoda **hazır verilmektedir**. Ödevin konusu, bu altyapının üzerine yazılacak iki parçadır:

- **Görev A — Diske yazma:** Kayıtların sistem çağrılarıyla (`write`, `fsync`, `ftruncate`, `mmap`) diske yazılması, `kill -9` ile çöken bir düğümün açılışta kendini kurtarması ve aramanın diskteki veri üzerinde yapılması.
- **Görev B — Shard koordinasyonu:** Kayıtların hangi düğümlerde saklanacağına karar verilmesi, her kaydın `R` kopya tutulması, kalıcı bir katalog ve düğümler çöktüğünde bile doğru cevap verilmesi.

> **Ödeve ilham olan başarı hikâyeleri:** [Qdrant](https://qdrant.tech), [Milvus](https://milvus.io) ve [Weaviate](https://weaviate.io) gibi vektör veritabanları; küme üyeliği için [Hazelcast](https://hazelcast.com), [Coherence](https://coherence.community) ve [Terracotta](https://www.terracotta.org). Weaviate ve Milvus'un önemli kısımları Go ile yazılmıştır.

> [!CAUTION]
> ## ⚠️ UYARI ❗
> **Üretken yapay zekâ veya bir başka sebeple, teslim edilen ödevin istenen bölümlerinin raporda veya savunmada izah edilememesi durumunda, ödev çalışsa dahi puanlama yapılmayacaktır.**

## 2. Sistemin genel görünümü

![](sekiller/01-genel-mimari.png)

**Şekil 1.** Genel mimari. Mavi kutular hazır verilmektedir; turuncu kutular sizin yazacağınız kısımlardır.

**Tablo 1.** Roller

| **Bileşen** | **Sayı** | **Görevi** | **Tuttuğu veri** |
|---|---|---|---|
| **İstemci** | herhangi | Koordinatöre satır tabanlı metin komutları gönderir (`nc` yeterlidir) | — |
| **Koordinatör** | 1 | İstemciyi dinler, embedding modelini yönetir, kayıtları düğümlere dağıtır, sorguları toplar | Yalnızca **katalog** ve **shard haritası**. Metin ve vektör tutmaz. |
| **Embedder** | 1 | Koordinatörün çocuk process'i. stdin'den metin alır, stdout'a vektör yazar | — |
| **Dil modeli (uretici)** | 1 | ANSWER için bulunan cümlelerden cevap üretir (HTTP) | — |
| **Depolama düğümü** | 3–8 | Metin ve vektörleri diske yazar, `mmap` ile arar | `metin.dat`, `vektor.dat` |

### 2.1 Temel kurallar

1. **Kopya sayısı R.** Her kayıt `R` farklı düğümde saklanmaktadır. `R`, koordinatörün `kume.conf` dosyasından okunmaktadır (`KOPYA=2`). Sistem, `R−1` düğümün çökmesine rağmen bütün kayıtları okuyabilmelidir.

2. **Koordinatör veri tutmaz.** Bir kaydın metnini istemciye döndürmek için mutlaka bir depolama düğümüne sorulmalıdır. (Geçen yılın ödevinde lider veriyi kendisi de tuttuğu için çökme testleri bir şey ölçmüyordu.)

3. **OK bir sözdür.** Koordinatör istemciye `OK` dediyse, o kayıt `R` düğümde diske `fsync` ile yazılmış ve katalog da diske `fsync` ile yazılmış demektir. Bundan sonra herhangi bir process `kill -9` ile öldürülse bile o kayıt kaybolmamalıdır.

4. **Model yalnızca koordinatörde çalışır.** Depolama düğümleri metin değil hazır vektör almaktadır. Bütün vektörlerin aynı modelle üretilmesi bu sayede garanti edilmektedir.

### 2.2 Kapsam dışı

- Koordinatörün yedeklenmesi ve lider seçimi. Koordinatör çökerse **aynı makinede yeniden başlatılmakta** ve diskten kaldığı yerden devam etmektedir.
- Kayıt silme ve güncelleme. Bir id bir kez eklenmekte, değişmemektedir.
- Ağ bölünmesi (network partition), güvenlik, TLS, kimlik doğrulama.
- Yaklaşık arama indeksleri (HNSW, IVF vb.). Arama **brute-force** yapılmaktadır.
- Sonradan katılan bir düğüme eski kayıtların taşınması (yalnızca bonus).

## 3. Hazır verilen bileşenler

Şablon repo **ilk günden uçtan uca çalışmaktadır**: küme kurulmakta, masal yüklenmekte, sorular anlamca aranmakta ve dil modeli cevap üretmektedir. Bunun için iki geçici parça verilmiştir: kayıtları yalnızca bellekte tutan `BellekDepo` ve her kaydı rastgele tek bir düğüme yazan `BasitYerlesim`. Bir düğüm `kill -9` ile öldürüldüğünde bu parçalarla kayıtlar kaybolmaktadır. Bu iki parçanın yerine Görev A'da `DiskDepo`, Görev B'de `ShardYerlesim` yazılacaktır. Geri kalan her şey hazırdır.

![](sekiller/02-kod-haritasi.png)

**Şekil 2.** Şablon reposunun kod haritası. ★ işaretli dosyalar sizin yazacağınız dosyalardır.

Hazır kodu okumanız beklenmektedir: gRPC çağrılarının nasıl yapıldığı (`basit_yerlesim.go`), bir çocuk process'in pipe ile nasıl yönetildiği (`embedder.go`) ve kalp atışlarının nasıl izlendiği (`kume.go`) savunmada sorulabilecek konulardır. Hazır kodda her sistem çağrısının yanında açıklama bulunmaktadır.

### 3.1 Tek komutla çalıştırma

Gereksinim yalnızca Docker'dır (Windows ve macOS'ta Docker Desktop, Linux'ta Docker Engine). İmajlar `go-baslangic` reposundaki ortamla aynıdır ve ilk çalıştırmada kendiliğinden indirilmektedir (toplam yaklaşık 2,5 GB, bir kez). Docker Desktop'a en az 4 GB bellek ayrılmış olmalıdır.

Repo klasöründe:

```
git clone https://github.com/<grubunuz>/vektor-deposu
cd vektor-deposu
docker compose up --build
```

Bu komut 1 koordinatör (gerçek embedding modeliyle), 5 depolama düğümü ve dil modelini başlatmaktadır. Düğüm sayısı `.env` dosyasında ayarlanmaktadır; çalışan kümeye düğüm eklemek için `docker compose up -d --scale dugum=8` yeterlidir.

![](sekiller/03-docker-compose.png)

**Şekil 3.** Docker Compose ile tek bilgisayarda küme.

Örnek masalın yüklenmesi ve küme durumu (gerçek çıktı):

```
$ docker compose exec koordinator bash /kod/scripts/yukle.sh /kod/veri/ornek-masal.txt
OK: 50   ERROR: 0
Süre: 0.73 sn
$ docker compose exec koordinator bash /kod/scripts/sor.sh STATS
DUGUM 1 172.18.0.6:7100 CANLI 11
DUGUM 2 172.18.0.5:7100 CANLI 6
DUGUM 3 172.18.0.8:7100 CANLI 19
DUGUM 4 172.18.0.2:7100 CANLI 9
DUGUM 5 172.18.0.7:7100 CANLI 5
TOPLAM 50
```

Kayıt sayıları dikkat çekmektedir: `BasitYerlesim` kayıtları rastgele dağıttığı için 5 ile 19 arasında değişmektedir ve toplam 50'dir, yani her kayıt tek kopyadır. Görev B'de hem kopya sayısı `R`'ye çıkarılacak hem de dağılım dengelenecektir (bkz. 6.1).

**Tablo 2.** Kümeyle çalışırken sık kullanılan komutlar

| **Amaç** | **Komut** |
|---|---|
| Düğüm sayısını 8 yapmak | `docker compose up -d --scale dugum=8` |
| 3. düğümü `kill -9` ile öldürmek | `docker kill -s KILL vektor-deposu-dugum-3` |
| 3. düğümü yeniden başlatmak | `docker start vektor-deposu-dugum-3` |
| Koordinatörü öldürmek | `docker kill -s KILL vektor-deposu-koordinator-1` |
| Embedder'ı öldürmek | `docker compose exec koordinator pkill -9 -f model-embedder` |
| Düğümün sistem çağrılarını izlemek | `docker compose exec --index 3 dugum sh -c 'strace -f -p $(pidof dugum)'` |
| Koordinatöre elle komut yazmak | `docker compose exec koordinator nc localhost 7000` |
| Günlükleri izlemek | `docker compose logs -f dugum` |
| Kümeyi verileriyle birlikte silmek | `docker compose down -v` |

Docker Compose olmadan, process'ler hâlinde çalıştırmak da mümkündür (`strace` ve `kill -9` denemeleri için en kolay yol): `go-baslangic` ortamının içinde `bash scripts/yerel-kume.sh 3 disk` komutu 1 koordinatör ve 3 düğüm başlatmaktadır.

### 3.2 Küme üyeliği (Hazelcast benzeri)

Kaç düğüm başlatılırsa başlatılsın her biri, yalnızca koordinatörün adresini bilerek kendiliğinden kümeye katılmaktadır. Düğüm ilk katılımda koordinatörden kalıcı bir kimlik almakta ve bunu veri klasöründeki `dugum.kimlik` dosyasına yazmaktadır; yeniden başladığında aynı kimlikle katılmaktadır. Düğümler her **2 saniyede** kalp atışı göndermektedir; **6 saniye** kalp atışı gelmeyen düğüm `OLU` sayılmakta, kalp atışı yeniden gelince `CANLI` olmaktadır. Kalp atışının cevabında güncel üye listesi döndüğü için her düğüm diğer bütün üyeleri tanımakta ve onlara doğrudan (koordinatörden geçmeden) `Selam` mesajı göndermektedir.

![](sekiller/04-kume-uyeligi.png)

**Şekil 4.** Kümeye katılma, düğümler arası selam, kalp atışı ve OLU/CANLI geçişi.

Bir düğümün günlüğü (gerçek çıktı):

```
[dugum-2] 22:48:57.475145 kümeye katıldı: dugum-2, ilan adresi 172.18.0.5:7100, veri klasörü /veri/dugum-2
Üyeler {canlı: 3, toplam: 3} [
    Üye 172.18.0.5:7100       dugum-2   CANLI  ← bu düğüm
    Üye 172.18.0.8:7100       dugum-3   CANLI
    Üye 172.18.0.2:7100       dugum-4   CANLI
]
[dugum-2] 22:48:57.477734 selam gönderildi → dugum-3, cevap: "hoş geldin dugum-2, ben dugum-3"
[dugum-2] 22:48:57.477760 selam gönderildi → dugum-4, cevap: "hoş geldin dugum-2, ben dugum-4"
[dugum-2] 22:48:57.657117 mesaj geldi ← dugum-1: "merhaba, ben dugum-1"
[dugum-2] 22:48:57.841591 mesaj geldi ← dugum-5: "merhaba, ben dugum-5"
```

Koordinatörde üye listesine `kume.go` üzerinden erişilmektedir. Görev B'de kullanılacak fonksiyonlar şunlardır:

```
kume.CanliUyeler() []Uye                       // yalnızca CANLI üyeler, id sırasıyla
kume.Uyeler() []Uye                            // bütün üyeler (CANLI ve OLU)
kume.Uye(id uint32) (Uye, bool)
kume.Istemci(id uint32) (kumepb.DugumClient, error)   // düğüme gRPC istemcisi
 
type Uye struct {
    ID          uint32
    Adres       string // ilan adresi, ör. "172.18.0.5:7100"
    Canli       bool
    KayitSayisi uint64 // son kalp atışında bildirilen
}
```

### 3.3 gRPC arayüzü

Koordinatör ile düğümler arasındaki bütün çağrılar `proto/kume.proto` dosyasında tanımlanmıştır. Bu dosyadan üretilmiş Go kodu `kumepb/` klasöründe hazır verilmektedir; `protoc` kurulması gerekmemektedir.

proto/kume.proto (özet):

```
service Koordinator {                       // düğüm → koordinatör (hazır)
  rpc UyeOl(UyeOlIstek) returns (UyeOlCevap);
  rpc KalpAtisi(KalpAtisiIstek) returns (KalpAtisiCevap);
}
 
service Dugum {                             // koordinatör → düğüm, düğüm → düğüm
  rpc Kaydet(KaydetIstek) returns (KaydetCevap);   // id, metin, vektör (1536 bayt)
  rpc Getir(GetirIstek) returns (GetirCevap);      // id → metin
  rpc Ara(AraIstek) returns (AraCevap);            // vektör, k → en yakın k kayıt
  rpc Selam(SelamIstek) returns (SelamCevap);      // düğümler arası basit mesaj
}
```

Vektörler gRPC mesajlarında `bytes` olarak taşınmaktadır: 384 adet `float32`, little-endian, toplam 1536 bayt. Bu biçim embedder'ın pipe'a yazdığı biçimle ve `vektor.dat` dosyasındaki biçimle aynıdır; böylece vektör hiçbir dönüşüm yapılmadan modelden diske kadar taşınabilmektedir. `.proto` dosyası değiştirilebilmektedir; değiştirilirse kod yeniden üretilmeli ve gerekçe README'ye yazılmalıdır.

### 3.4 Embedding: metinlerin sayılara dönüştürülmesi

Embedder, koordinatörün **çocuk process'i** olarak çalışmakta ve koordinatörle iki **pipe** üzerinden konuşmaktadır. Pipe konteyner sınırını geçemediği için gerçek model koordinatörle aynı imajdadır. Embedder'ın yönetimi (`embedder.go`) hazır verilmektedir.

![](sekiller/05-embedder-pipe.png)

**Şekil 5.** Koordinatör ile embedder arasındaki pipe protokolü.

1. Embedder başlayınca stdout'a tek satır yazmaktadır: `HAZIR 384\n`.

2. Koordinatör stdin'e bir satır metin yazmaktadır: `<metin>\n`.

3. Embedder stdout'a **tam olarak 1536 bayt** yazmaktadır: 384 adet `float32`, little-endian, birim uzunlukta.

4. 2–3 tekrarlanmaktadır. stdin kapanınca embedder çıkmaktadır.

Pipe'tan tek bir `read(2)` çağrısının 1536 baytın hepsini döndüreceğinin garantisi yoktur; bu yüzden `io.ReadFull` kullanılmaktadır. Bir istek **5 saniyede** cevaplanmazsa embedder `SIGKILL` ile öldürülüp yeniden başlatılmakta, istemciye `ERROR MODEL` dönülmektedir. Koordinatör öldüğünde çekirdek embedder'a `SIGKILL` göndermektedir (`Pdeathsig`); geride yetim process kalmamaktadır.

Modelin metinleri nasıl sayılara çevirdiği, kümeye ihtiyaç duymadan `vektorle` aracıyla görülebilmektedir:

Gerçek çıktı:

```
$ docker compose exec koordinator vektorle /kod/veri/ornek-masal.txt
  1  [ 0.0488 -0.0369 -0.0094 -0.0507 ...  0.0764]  Bu hikâye Sessiz Çan Yılı'nda, Estrin Vadisi'nde kurulu Kes…
  2  [ 0.0429 -0.0053 -0.0252 -0.0410 ...  0.0784]  O yıllarda ülkeyi Kral Aldren yönetiyordu.
  3  [ 0.0346  0.0248 -0.0544 -0.0284 ...  0.0691]  Kestrin kasabasını Lord Alaric yönetirdi ve Lord Alaric Kra…
 
$ docker compose exec koordinator vektorle -sor "Değerli eşyayı kim çaldı?" -k 4 /kod/veri/ornek-masal.txt
  skor  satır  metin
0.8214     16  Draven taş kuleden kırk düğümlü beyaz kuşağı çalıp kaçtı.
0.8133     13  Hazine kasaba meydanındaki eski taş kulede saklanırdı.
0.8010     49  Bu hikâyeyi ilk kez Emmet adlı gezgin bir şarkıcı anlattı.
0.7942     12  Usta Corwen hazinenin üzerine kırk çiçek işlemişti.
```

İki embedder verilmektedir. Aynı pipe protokolünü konuştukları için birbirinin yerine kullanılabilmektedir (`.env` dosyasında `EMBEDDER=`):

**Tablo 3.** İki embedder

|  | **sahte-embedder** | **model-embedder** |
|---|---|---|
| Ne yapar | Karakter üçlülerini hash'leyerek vektör üretir | multilingual-e5-small (118M parametre, MIT) |
| Açılış (HAZIR gelene kadar) | anında | 1–3 saniye (ölçülen) |
| Cümle başına süre | \< 1 ms | ~30–100 ms |
| Bellek | birkaç MB | ~1,2 GB |
| Anlam | yok: benzer harfler → benzer vektör | var |
| Kullanım | geliştirme ve **bütün notlandırma testleri** | demo, masallar |

Sahte embedder deterministiktir: aynı metin her zaman aynı vektörü vermektedir. Bu yüzden test sonuçları her çalıştırmada aynıdır ve referans çözümle karşılaştırılabilmektedir. Gerçek modelde skorlar dar bir aralıkta toplanmaktadır (yukarıda 0,79–0,82); önemli olan skorun mutlak değeri değil sıralamadır.

### 3.5 Dil modeli ile cevap üretme (ANSWER)

`ANSWER <k> <soru>` komutu önce `ASK` ile en yakın `k` cümleyi bulmakta, sonra bu cümleleri **BAĞLAM** olarak, soruyla birlikte dil modeline vermektedir. Model (Qwen3.5-0.8B, llama.cpp) ayrı bir konteynerde çalışmakta, koordinatör onunla HTTP üzerinden (OpenAI uyumlu `/v1/chat/completions`) konuşmaktadır. Bu yönteme *retrieval-augmented generation* (RAG) denmektedir. `ANSWER` tamamen hazırdır; Görev A ve B doğru çalıştığında kendiliğinden doğru bağlamı almaktadır. Grupta dil modeli, grubun kendi bilgisayarlarından birinde ve daha büyük bir modelle (Qwen3.5-4B; NVIDIA ekran kartı varsa 9B) çalıştırılmaktadır (bkz. 3.7).

![](sekiller/06-answer-akisi.png)

**Şekil 6.** ANSWER komutunun akışı.

Gerçek çıktı (cevap başına 1–4 saniye):

```
ANSWER 5 Edric Holt kiminle nişanlıydı?
ANSWER Şarkıcı Avella idi.
ANSWER 5 Yolculuk ne kadar sürdü?
ANSWER Yolculuk on dört gün sürdü.
ANSWER 5 Aldo Valt'ın atının adı neydi?
ANSWER Aldo Valt, Edric Holt'un atının adı "Kral Aldren" idi.
```

> **Modelin sınırı:** Son soru başka bir masalın kahramanı hakkındadır; doğru cevap "Bu bilgi depoda yok." olmalıydı. 0,8 milyar parametreli küçük model bu durumda bağlamdaki adları karıştırabilmektedir. Bu, sistemin değil modelin sınırıdır ve notlandırmaya girmemektedir.

### 3.6 Masallar

Her gruba kendi masalı `grup-NN.txt` dosyası olarak ayrıca verilmektedir. Masallar uydurma bir masal dünyasında geçmektedir; her satırda tek cümle vardır (49–50 cümle) ve dosya doğrudan `yukle.sh` ile yüklenebilmektedir. Masallar gruplar arasında farklıdır. Masalınız gelene kadar şablondaki `veri/ornek-masal.txt` kullanılabilir; örnek sorular ve beklenen cevaplar `veri/ornek-sorular.txt` dosyasındadır. Sorular masaldaki kelimeleri bilerek birebir tekrar etmemektedir (masalda "hazine", soruda "en değerli eşya"); böylece aramanın anlam üzerinden yapıldığı görülmektedir. Bütün sorular `yuk soru-testi` komutuyla tek seferde sorulabilmektedir; hazır `BellekDepo` ile alınan sonuç dosyanın başında yazmaktadır ve kendi kodunuzla da aynı sonuç alınmalıdır.

### 3.7 Grupta çok makineli çalıştırma

Gruplar 3–4 kişiden oluşmaktadır; sistem **en az iki bilgisayarda** çalıştırılmaktadır. Bilgisayarlar iki türe ayrılmaktadır: **dil modeli makinesi** yalnızca llama.cpp sunucusunu (port 8081), **küme makineleri** ise koordinatörü (yalnızca birinde, port 7000/7001) ve depolama düğümlerini (port 7101–7109) çalıştırmaktadır. Her iki tür için şablonda hazır script bulunmaktadır.

> **Önemli:** Her grup dil modelini **kendi bilgisayarlarından birinde** çalıştırmaktadır; bölüm tarafından ortak bir dil modeli sunucusu verilmemektedir. Ekran kartı gerekmemektedir: Qwen3.5-4B (`orta`) yalnızca işlemciyle de çalışmaktadır (dizüstü bir işlemcide bir cevap yaklaşık 10–30 saniye sürmektedir). Dil modeli makinesi olarak grubun **belleği en fazla olan** (en az 8 GB) bilgisayarını seçiniz. Grupta NVIDIA ekran kartlı bir bilgisayar varsa o bilgisayarı seçip 9B modelini (`buyuk --gpu`) kullanabilirsiniz.

**Tablo 4.** Grupta makine dağılımı

| **Grup** | **Dil modeli makinesi** | **Küme makineleri** |
|---|---|---|
| 3 kişi | A | B: koordinatör ve düğümler · C: düğümler |
| 4 kişi | A | B: koordinatör ve düğümler · C ve D: düğümler |

![](sekiller/12-laboratuvar.png)

**Şekil 7.** Üç bilgisayarlı bir grupta küme.

Makine A, dil modeli (IP'si 10.0.0.7):

```
bash scripts/dil-modeli.sh kucuk           # Qwen3.5-0.8B, indirme yok, ~1,5 GB RAM
bash scripts/dil-modeli.sh orta            # Qwen3.5-4B, ~3 GB bir kez indirilir, ~4 GB RAM (önerilen)
bash scripts/dil-modeli.sh buyuk --gpu     # Qwen3.5-9B, ~5,7 GB, NVIDIA ekran kartıyla
```

Makine B, koordinatör ve düğüm (IP'si 10.0.0.5):

```
bash scripts/kume-makinesi.sh koordinator 10.0.0.7     # 1. terminal
bash scripts/kume-makinesi.sh dugum 10.0.0.5 1         # 2. terminal: dugum-51
```

Makine C, düğümler (IP'si 10.0.0.12):

```
bash scripts/kume-makinesi.sh dugum 10.0.0.5 1         # 1. terminal: dugum-121
bash scripts/kume-makinesi.sh dugum 10.0.0.5 2         # 2. terminal: dugum-122
```

Her düğüm ayrı bir terminalde çalışmaktadır. Düğümün adı makinenin IP'sinin son sayısından ve düğüm numarasından oluşmakta, aynı komut tekrar çalıştırıldığında düğüm aynı kimlikle ve aynı veri klasörüyle kümeye dönmektedir. Düğümün **dinlediği adres** (`-dinle`) ile **ilan ettiği adres** (`-ilan`) bu durumda farklıdır: konteyner kendi içinde `0.0.0.0:7100` adresini dinlemekte, diğerlerine ise bilgisayarın ağdaki IP'sini ve dışarıya açılan portu (ör. `10.0.0.12:7101`) ilan etmektedir. Bütün komutlar ve Windows/WSL ayrıntıları şablonun README dosyasında (bölüm 7) anlatılmaktadır.

## 4. İstemci protokolü

Koordinatör `7000` portunu dinlemektedir. Her komut tek satırdır, her cevap `\n` ile bitmektedir. Bir bağlantı üzerinden birden fazla komut gönderilebilmekte, birden fazla istemci aynı anda bağlanabilmektedir. Protokol hazır verilmektedir; komutların arkasındaki işi Görev A ve B yapmaktadır.

**Tablo 5.** İstemci komutları

| **Komut** | **Başarılı cevap** | **Hata cevapları** |
|---|---|---|
| `ADD <id> <metin>` | `OK` | `ERROR VAR` (id zaten kayıtlı) · `ERROR GECERSIZ` · `ERROR YETERSIZ_KOPYA` · `ERROR MODEL` |
| `GET <id>` | `TEXT <metin>` | `NOT_FOUND` · `ERROR ERISILEMEZ` (bütün kopyalar ölü) |
| `ASK <k> <soru>` | `RESULTS <n> <cevap_veren>/<sorgulanan>` ve ardından `n` satır: `<id> <skor> <metin>` | `ERROR GECERSIZ` · `ERROR MODEL` |
| `ANSWER <k> <soru>` | `ANSWER <cevap>` | `ERROR URETICI` · `ERROR MODEL` |
| `STATS` | Her düğüm için `DUGUM <id> <adres> <CANLI\|OLU> <kayıt_sayısı>`, sonda `TOPLAM <katalogdaki_kayıt>` | — |
| `QUIT` | `BYE` ve bağlantı kapanır | — |

- `<id>`: 0 ile 2⁶⁴−1 arasında tam sayı (`uint64`).
- `<metin>`: id'den sonraki boşluktan satır sonuna kadar her şey. Boş olamaz, en fazla **4096 bayt** (UTF-8).
- `<k>`: 1–100 arası. `<skor>` virgülden sonra 4 basamak, büyükten küçüğe sıralı.
- `<cevap_veren>/<sorgulanan>`: sorgunun gönderildiği canlı düğüm sayısı ve zamanında cevap veren düğüm sayısı. `5/5` tam sonuçtur; `4/5` bir düğümün zaman aşımına uğradığını göstermektedir.
- Koordinatör her 10 saniyede `STATS` çıktısını, her düğüm de kendi kayıt sayısını ekrana basmaktadır.

## 5. Görev A: Sistem çağrılarıyla diske yazma

Görev A, depolama düğümünün kayıtları **kalıcı** olarak saklamasıdır. `dugum/disk.go` dosyasındaki `DiskDepo` tipi, `dugum/depo.go` dosyasındaki `Depo` arayüzünü gerçekleştirecektir. gRPC sunucusu yalnızca bu arayüzü kullandığı için düğümün geri kalanına dokunmak gerekmemektedir. `DiskDepo`, `.env` dosyasında `DEPO=disk` yapılarak (Docker'sız çalıştırmada `-depo disk` ile) devreye alınmaktadır.

dugum/depo.go:

```
type Depo interface {
    // nil döndüyse kayıt KALICIDIR: süreç hemen ardından kill -9 ile öldürülse bile
    // kaybolmamalıdır. Aynı id ikinci kez gelirse yazmadan nil dönülmelidir.
    Kaydet(id uint64, metin string, vektor []byte) error   // vektor: 1536 bayt
    Getir(id uint64) (metin string, bulundu bool, err error)
    Ara(sorgu []float32, k int) ([]vektor.Sonuc, error)    // Kaydet ile eşzamanlı çağrılabilir
    Sayi() int
    Kapat() error
}
```

### 5.1 Dosya biçimleri

Her düğüm kendi veri klasöründe (Docker'da `/veri/dugum-N`) iki dosya tutmaktadır. İkisi de **yalnızca sona ekleme (append-only)** ile yazılmaktadır.

![](sekiller/07-dosya-bicimleri.png)

**Şekil 8.** metin.dat ve vektor.dat dosyalarının bayt düzeni.

```
metin.dat   [id: uint64][uzunluk: uint32][crc32: uint32][metin: uzunluk bayt]
vektor.dat  [id: uint64][384 × float32]                                   (8 + 1536 = 1544 bayt)
```

Bütün sayılar little-endian'dır. `crc32`, metin baytlarının IEEE CRC32 değeridir (`hash/crc32`).

### 5.2 Yazma sırası

![](sekiller/08-kaydet-yazma-sirasi.png)

**Şekil 9.** Bir Kaydet isteğinin yazma sırası.

1. `metin.dat` sonuna eklenmekte → `fsync`

2. `vektor.dat` sonuna eklenmekte → `fsync`

3. Ancak bundan sonra koordinatöre onay dönülmektedir.

Aynı id ikinci kez gelirse (ör. koordinatör zaman aşımından sonra tekrar denediyse) düğüm diske yazmadan başarılı dönmektedir (**idempotent**).

### 5.3 Çökme sonrası kurtarma

Testlerde düğümler yoğun yazma sırasında `kill -9` ile öldürülmektedir. Düğüm açılışta:

1. `metin.dat` dosyasını baştan okumakta, her kaydın `crc32` değerini doğrulamakta ve bellekte `id → dosya ofseti` haritasını kurmaktadır. Sondaki yarım ya da bozuk kaydı `ftruncate` ile kesmektedir.

2. `vektor.dat` boyutu 1544'ün katı değilse sondaki yarım kaydı kesmektedir.

3. `vektor.dat` dosyasını `mmap` ile belleğe eşlemektedir.

İki dosyanın kayıt sayıları çökmeden sonra farklı olabilmektedir (ör. metin yazılmış, vektör yazılamamışken öldürüldüyse). Bu durumda ne yapılacağını kurgulayınız ve README'de açıklayınız.

### 5.4 Arama

- `Ara(vektor, k)`: `vektor.dat` üzerinde `mmap` ile brute-force iç çarpım yapılmaktadır. Vektörler birim uzunlukta olduğu için iç çarpım kosinüs benzerliğine eşittir. En yüksek `k` sonuç (id, skor, metin) dönülmektedir. `vektor.IcCarpim` ve `vektor.EnIyiK` hazırdır.
- Dosya büyüdükçe eşleme genişletilmelidir. Yöntem size kalmıştır; README'de açıklanmalıdır.
- Arama sürerken yeni kayıt eklenebilmelidir.

**Yapılacaklar**

- [ ] `AcDiskDepo` fonksiyonunu yazınız: dosyaları açınız (yoksa oluşturunuz) ve 5.3'teki kurtarma adımlarını uygulayınız.
- [ ] `Kaydet` fonksiyonunu 5.2'deki yazma sırasıyla yazınız; idempotent olmasını sağlayınız.
- [ ] `Getir` fonksiyonunu `id → ofset` haritası üzerinden yazınız (`pread` kullanılabilir).
- [ ] `Ara` fonksiyonunu `mmap` edilmiş `vektor.dat` üzerinde yazınız; eşlemenin büyütülmesini kurgulayınız.
- [ ] `Ara` ile `Kaydet` aynı anda çalıştığında doğru sonuç verecek kilitlemeyi kurgulayınız.
- [ ] Düğümü `-depo disk` ile çalıştırınız, yük altında `kill -9` ile öldürünüz, yeniden başlatınız ve bütün kayıtların okunabildiğini gösteriniz.
- [ ] `strace -f -e trace=write,fsync` ile bir `Kaydet` sırasında yapılan sistem çağrılarını gösteriniz.

Kullanılabilecek paketler: Go standart kütüphanesi (`os`, `syscall`, `encoding/binary`, `hash/crc32`, `sync` …) ve `golang.org/x/sys/unix`. Başka bir kütüphane için önce izin isteyiniz. **Hazır vektör veritabanı, ANN kütüphanesi ve gömülü veritabanı (SQLite, BoltDB, Badger vb.) kullanılamaz.**

## 6. Görev B: Shard koordinasyonu

Görev B, koordinatörün kayıtları düğümlere dağıtması ve geri toplamasıdır. `koordinator/yerlesim.go` dosyasındaki `ShardYerlesim` tipi, aynı dosyadaki `Yerlesim` arayüzünü gerçekleştirecektir. İstemci sunucusu yalnızca bu arayüzü kullanmaktadır. `ShardYerlesim`, `kume.conf` dosyasında `YERLESIM=shard` yapılarak devreye alınmaktadır.

koordinator/yerlesim.go:

```
type Yerlesim interface {
    Ekle(ctx context.Context, id uint64, metin string, v []byte) error          // ErrVar, ErrYetersizKopya
    Getir(ctx context.Context, id uint64) (string, error)                       // ErrBulunamadi, ErrErisilemez
    Sor(ctx context.Context, v []byte, k int) (sonuclar []vektor.Sonuc, cevapVeren, sorgulanan int, err error)
    Toplam() int                                                                // katalogdaki kayıt sayısı
}
```

`BasitYerlesim` (`basit_yerlesim.go`) bu arayüzün bilerek eksik bırakılmış bir örneğidir: gRPC çağrılarının nasıl yapıldığını göstermektedir, ancak tek kopya tutmakta, katalogu yalnızca bellekte saklamakta ve düğümleri sırayla, zaman aşımı olmadan sorgulamaktadır.

### 6.1 Shard haritası ve yük dengesi

Kayıtlar **shard**'lara bölünmekte, her shard `R` farklı düğümde saklanmaktadır. Hangi shard'ın hangi düğümlerde olduğunu koordinatör tutmaktadır (**shard haritası**). Shard sayısı, `id → shard` eşlemesi, `shard → düğüm` ataması ve sonradan katılan düğümlerin nasıl kullanılacağı sizin tasarımınızdır; gerekçesi README'de açıklanmalıdır.

![](sekiller/09-shard-haritasi.png)

**Şekil 10.** Shard haritası için bir örnek (R = 2).

Tasarımın ölçütü sayısaldır: bütün düğümler canlıyken 10.000 ADD sonrasında her düğümdeki kayıt sayısı `ortalama × 0,8` ile `ortalama × 1,2` arasında olmalıdır (`ortalama = 10.000 × R / düğüm_sayısı`).

### 6.2 ADD

![](sekiller/10-add-akisi.png)

**Şekil 11.** ADD komutunun akışı (R = 2).

1. Id katalogda varsa `ErrVar`. Aynı id için eşzamanlı iki ADD'den yalnızca biri başarılı olabilmektedir.

2. Metin embedder'a gönderilmekte, vektör alınmaktadır (bu adım `sunucu.go`'da hazırdır).

3. Shard haritasına göre `R` canlı düğüm seçilmekte, `Kaydet` istekleri **paralel** gönderilmektedir (zaman aşımı 3 sn).

4. Başarısız olanların yerine başka canlı düğüm denenmektedir. `R` onay toplanamazsa `ErrYetersizKopya`.

5. `R` onay geldiyse kayıt `katalog.log` dosyasına eklenmekte → `fsync` → `nil` (istemciye `OK`).

### 6.3 Katalog

`katalog.log` yalnızca sona ekleme ile yazılmaktadır; biçimi sizin tasarımınızdır. Koordinatör `kill -9` ile öldürülüp yeniden başlatıldığında katalog ve shard haritası diskten yüklenmeli, sistem kaldığı yerden devam etmelidir. Katalogda olmayan bir id, bir düğümde bulunsa bile (ör. yarım kalmış bir ADD'den) **hiçbir cevapta görünmemelidir.**

### 6.4 GET

Katalogdaki kopyalar sırayla denenmektedir (canlılar önce, her biri 1 sn zaman aşımı). Hiçbiri cevap vermezse `ErrErisilemez`.

### 6.5 ASK (scatter-gather)

![](sekiller/11-ask-scatter-gather.png)

**Şekil 12.** ASK: bütün canlı düğümlere paralel sorgu ve sonuçların birleştirilmesi.

Soru vektörü **bütün canlı düğümlere paralel** gönderilmektedir (zaman aşımı 2 sn). Sonuçlar birleştirilmekte, aynı id bir kez sayılmakta (kopyalar aynı kaydı iki kez döndürmektedir), katalogda olmayanlar atılmakta ve en iyi `k` tanesi döndürülmektedir.

**Yapılacaklar**

- [ ] Shard haritasını ve `id → shard` eşlemesini kurgulayınız; yük dengesi ölçütünü hesaplayınız ve README'ye yazınız.
- [ ] `Ekle` fonksiyonunu yazınız: `R` düğüme paralel `Kaydet`, başarısız olanın yerine yeni düğüm, eşzamanlı aynı id koruması.
- [ ] `katalog.log` biçimini kurgulayınız; her `OK`'den önce `fsync` ediniz; açılışta katalogu ve shard haritasını diskten yükleyiniz.
- [ ] `Getir` fonksiyonunu kopya değiştirerek yazınız.
- [ ] `Sor` fonksiyonunu paralel ve zaman aşımlı yazınız; tekrarlanan id'leri ve katalogda olmayanları ayıklayınız.
- [ ] Koordinatörü yük altında `kill -9` ile öldürünüz, yeniden başlatınız ve `OK` almış her kaydın okunabildiğini gösteriniz.

## 7. Test senaryoları

Testlerin tümü `sahte-embedder` ile (`.env` dosyasında `EMBEDDER=sahte-embedder`), değerlendirmede hocanın scriptleriyle çalıştırılmaktadır. Kendi scriptlerinizle önceden doğrulayınız.

**Tablo 6.** Test senaryoları

| **#** | **Senaryo** | **Geçme koşulu** |
|---|---|---|
| T1 | `R=2`, 5 düğüm, 10.000 ADD | Hepsi `OK`; dağılım 6.1'deki ölçüte uyuyor |
| T2 | T1 sonrası 1 düğüm `kill -9` | 10.000 GET'in hepsi doğru metni döner; 20 sabit sorgunun `ASK 10` sonuçları çökmeden öncekiyle **aynı** |
| T3 | `R=2`, ADD yükü sürerken rastgele bir düğüm `kill -9`, sonra yeniden başlat | `OK` almış **her** id GET ile okunabilir; düğüm kurtarma sonrası tutarlı açılır |
| T4 | 5.000 ADD sonrası koordinatör `kill -9`, yeniden başlat | 5.000 id'nin hepsi GET ile okunabilir, yeni ADD'ler devam eder |
| T5 | Tek düğüm, 1.000.000 vektör (~1,5 GB) | `ASK 10` sıcak önbellekte 2 saniyenin altında |
| T6 | **Laboratuvar:** en az 4 fiziksel makinede T1 + T2 | Aynı koşullar |

T2'deki "aynı sonuç" ölçütü, `sahte-embedder` deterministik olduğu için mümkündür. Referans çözümün bu 20 sorgu için ürettiği beklenen id listeleri ayrıca paylaşılacaktır. T5 için 1.000.000 kaydın nasıl yükleneceği serbesttir (ör. `DiskDepo`'yu doğrudan çağıran küçük bir Go programı).

**Yapılacaklar**

- [ ] `scripts/cokme-testi.sh` scriptini yazınız: T2 ve T3 senaryolarını otomatik çalıştırmalı ve her biri için `GECTI` ya da `KALDI` basmalıdır.
- [ ] T1 sonrasındaki dağılımı (`STATS` çıktısı) README'ye ekleyiniz ve ölçüte uyup uymadığını hesaplayınız.

## 8. Ölçümler

Tahmin değil ölçüm istenmektedir. M4 ve M5 bonus ölçümlerdir; M5 için `uygulama/` klasöründeki 01, 03 ve 05 numaralı örneklerden yararlanılabilmektedir. Yük üretmek, gecikme ölçmek, bir düğümün sistem çağrılarını saymak ve bir dosyayı sayfa önbelleğinden atmak için hazır araçlar (`yuk`, `strace-dugum.sh`, `onbellek`) verilmektedir; kullanımları şablonun README dosyasında (bölüm 4.1) anlatılmaktadır. Her ölçüm için README'de şunlar bulunmalıdır: kullanılan komut, makine bilgisi (işlemci, disk, işletim sistemi, Docker Desktop mı Linux mu), en az 3 tekrarın ortalaması ve **sonucun yorumu**.

**Tablo 7.** Ölçümler

| **#** | **Ölçüm** |
|---|---|
| M1 | 1.000.000 vektörlü tek düğümde `ASK 10` süresi: `read` ile bütün dosyayı okuyarak ve `mmap` ile. Sıcak önbellekte; Linux/WSL2 kullanan varsa soğuk önbellekte de. `getrusage` ile minor/major page fault sayıları. |
| M2 | Saniyedeki `Kaydet` sayısı: her kayıtta `fsync` ve `fsync` olmadan (yalnızca ölçüm için; teslim edilen kodda `fsync` zorunludur). `fsync`'siz sürümün neden kabul edilemeyeceğini açıklayınız. |
| M3 | Bir düğüm 1.000 `Kaydet` ve 100 `Ara` isteği işlerken `strace -c -f` çıktısı. Hangi sistem çağrısı kaç kez yapılmıştır, neden? |
| M4 | *(Bonus)* `ASK 10` süresi: 1, 3 ve 5 düğümle (her düğümde eşit sayıda kayıt). Scatter-gather beklentiyi karşılamakta mıdır? |
| M5 | *(Bonus)* Hızlı disk G/Ç ve sıfır kopya. Aşağıdaki üç karşılaştırmadan en az ikisi yapılmalıdır: **(a)** `metin.dat` kaydının başlığı ve metni iki ayrı `write` ile ve tek `writev` ile; `fsync` yerine `fdatasync` ile (dosya önceden `fallocate` ile büyütülerek ve büyütülmeden). **(b)** M1'deki `mmap` aramasında `madvise(MADV_SEQUENTIAL)` ve `MADV_WILLNEED` ipucu verilerek ve verilmeden, soğuk ve sıcak önbellekte. **(c)** Bir düğümün `vektor.dat` dosyasının başka bir düğüme ham TCP ile aktarılması: `read`+`write` döngüsüyle ve `sendfile` ile; süre, çekirdek CPU süresi (`getrusage`) ve `strace -c` çağrı sayıları. Her karşılaştırmada farkın (ya da farkın çıkmamasının) nedeni açıklanmalıdır. |

## 9. Puanlama

**Tablo 8.** Puan dağılımı

| **Bölüm** | **Puan** |
|---|---|
| **A. Görev A: Diske yazma** | **45** |
| A1. Dosya biçimleri, yazma sırası, `fsync`, idempotent kayıt (5.1, 5.2) | 12 |
| A2. Çökme sonrası kurtarma: CRC doğrulama, `ftruncate`, T3 | 12 |
| A3. `mmap` ile arama, eşlemenin büyütülmesi, eşzamanlılık, T5 | 11 |
| A4. Ölçümler M1–M3 ve yorumları | 10 |
| **B. Görev B: Shard koordinasyonu** | **35** |
| B1. Shard haritası, `R` kopya, paralel Kaydet ve yedek düğüm, yük dengesi, T1 | 12 |
| B2. Kalıcı katalog, eşzamanlı ADD, koordinatör kurtarma, T4 | 11 |
| B3. GET'te kopya değiştirme, scatter-gather ASK, zaman aşımları, T2 | 12 |
| **C. Test ve laboratuvar** | **10** |
| `cokme-testi.sh`, dağılım hesabı, laboratuvar demosu T6 | 10 |
| **D. README ve süreç** | **10** |
| Mimari ve tasarım kararları, ölçüm tablosu, iş bölümü, GitHub Projects'te görev takibi | 10 |
| **Toplam** | **100** |

Tablo 8'deki puanlar grubun puanıdır. Her üyenin puanı, raporda kendi kısmı için yazdığı açıklamalara ve savunmadaki açıklamalarına göre ayrıca belirlenmektedir (bkz. 11.2); bu nedenle aynı gruptaki üyeler **farklı puanlar** alabilmektedir.

#### Bonus

Bonus puanlar ana puana eklenmektedir; bu nedenle bir öğrencinin aldığı puan 100'ü geçebilmektedir.

| **Bonus** | **Puan** |
|---|---|
| **Grup commit:** Eşzamanlı `Kaydet` isteklerini tek bir `fsync` altında toplamak. `OK` sözü bozulmadan M2'deki verimin ne kadar arttığı ölçülmelidir. | +5 |
| **Yeniden kopyalama:** 60 saniyeden uzun süre `OLU` kalan düğümün kayıtlarını diğer düğümlere kopyalayıp `R`'yi geri kazanmak. Dosya aktarımı düğümden düğüme ham TCP ve `sendfile(2)` ile yapılmalıdır. | +7 |
| **Ölçüm M4** ve yorumu. | +3 |
| **Ölçüm M5** (hızlı disk G/Ç ve sıfır kopya) ve yorumu. | +5 |

## 10. Çalışma takvimi ve iş bölümü

Ödev yaklaşık bir ayda bitirilecek biçimde planlanmıştır. Süre kısa olduğu için gruplar 3–4 kişiden oluşmakta ve işler grup içinde **paralel** yürütülmektedir. Görev B, ilk haftadan itibaren hazır `BellekDepo` ile geliştirilebilmektedir; Görev A ve Görev B ekipleri birbirini beklemek zorunda değildir.

### 10.1 Haftalık plan

**Tablo 9.** Haftalık plan

| **Hafta** | **Tarih** | **Görev A (düğüm)** | **Görev B (koordinatör)** | **Test, ölçüm ve ortak işler** |
|---|---|---|---|---|
| 1 | 30 Kasım – 6 Aralık | Dosya biçimlerinin kararlaştırılması (5.1); `metin.dat` + `vektor.dat` yazma, `fsync`, idempotent kayıt | Shard haritası tasarımı; `BellekDepo` ile `R` kopya `Ekle` | Fork, collaborator'lar, GitHub Projects; `docker compose up`, masalın yüklenmesi, hazır kodun okunması; makine dağılımı (Tablo 4) |
| 2 | 7 – 13 Aralık | Kurtarma (CRC, `ftruncate`); `mmap` ile arama | Paralel `Kaydet`, yedek düğüm; `katalog.log` (`fsync`) | `cokme-testi.sh` iskeleti; M2 |
| 3 | 14 – 20 Aralık | Eşlemenin büyütülmesi; eşzamanlı `Kaydet` ve `Ara`; T5 | GET'te kopya değiştirme, scatter-gather ASK, zaman aşımları; koordinatör kurtarma | T1, T4; M1 |
| 4 | 21 – 27 Aralık | `DEPO=disk` ile `YERLESIM=shard` birlikte çalıştırılmakta, hatalar giderilmektedir | (Görev A ile birlikte) | T2, T3 (`cokme-testi.sh`); M3; gerçek modelle deneme; çok makineli prova |
| 5 | 28 Aralık – 3 Ocak | Son düzeltmeler | Son düzeltmeler | README, ölçüm tablosu, `v1.0` etiketi. 1 Ocak tatildir. **Teslim: 3 Ocak 23.59** |
| — | Ayrıca duyurulacaktır | — | — | Laboratuvar demosu (T6) ve bireysel savunma |

### 10.2 İş bölümü

Aşağıdaki iş bölümü önerilmektedir. Her üyenin kendine ait bir **kodu**, en az bir **testi** ve en az bir **ölçümü** bulunmaktadır; savunmada her öğrenciye öncelikle bu kısımdan soru sorulmaktadır. Grup iş bölümünü değiştirebilir; uygulanan iş bölümü README'nin "İş bölümü" başlığına yazılmalı ve GitHub Projects'teki kartlarla uyumlu olmalıdır.

**Tablo 10.** Üç kişilik grupta iş bölümü

| **Üye** | **Sorumluluk** | **Kod** | **Puan bölümleri** | **Test ve ölçüm** |
|---|---|---|---|---|
| 1 | Görev A: yazma ve arama | `DiskDepo`: dosya biçimleri, yazma sırası, `fsync`, idempotent kayıt; `mmap` ile arama, eşlemenin büyütülmesi, eşzamanlılık | A1, A3 | T5; M1, M2 |
| 2 | Görev B: dağıtım ve sorgu | `ShardYerlesim`: shard haritası, `R` kopya, paralel `Kaydet`, yedek düğüm, yük dengesi; GET'te kopya değiştirme, scatter-gather ASK, zaman aşımları | B1, B3 | T1 ve dağılım hesabı; *(bonus)* M4 |
| 3 | Kalıcılık, kurtarma ve test | `DiskDepo` kurtarması (CRC doğrulama, `ftruncate`); `katalog.log` (`fsync`, eşzamanlı ADD, koordinatör kurtarma); `scripts/cokme-testi.sh` | A2, B2, C | T2, T3, T4; M3 |

Üç kişilik grupta Üye 3 her iki görevin çökme sonrası davranışından sorumludur. Bu nedenle Üye 1'in dosya biçimi ve Üye 2'nin katalog biçimi ilk hafta Üye 3 ile birlikte kararlaştırılmalıdır.

**Tablo 11.** Dört kişilik grupta iş bölümü

| **Üye** | **Sorumluluk** | **Kod** | **Puan bölümleri** | **Test ve ölçüm** |
|---|---|---|---|---|
| 1 | Görev A: yazma ve kurtarma | `DiskDepo`: dosya biçimleri, yazma sırası, `fsync`, idempotent kayıt; CRC doğrulama, `ftruncate` | A1, A2 | T3 (düğüm tarafı); M2 |
| 2 | Görev A: arama | `DiskDepo`: `mmap` ile arama, eşlemenin büyütülmesi, `Kaydet` ile eşzamanlı `Ara`; T5 için 1.000.000 kaydı yükleyen program | A3 | T5; M1 |
| 3 | Görev B: dağıtım ve sorgu | `ShardYerlesim`: shard haritası, `R` kopya, paralel `Kaydet`, yedek düğüm, yük dengesi; GET'te kopya değiştirme, scatter-gather ASK, zaman aşımları | B1, B3 | T1 ve dağılım hesabı; *(bonus)* M4 |
| 4 | Görev B: katalog ve test | `katalog.log` (`fsync`, eşzamanlı ADD, koordinatör kurtarma); `scripts/cokme-testi.sh`; çok makineli kurulum | B2, C | T2, T4; M3 |

Dört kişilik grupta Üye 1 ve Üye 2 aynı dosyalar üzerinde çalışmaktadır. Dosya biçimi (5.1) ilk hafta birlikte yazılmalıdır; Üye 2, bu biçimde dosya üreten küçük bir programla Üye 1'i beklemeden başlayabilmektedir.

Her iki grup tipinde de şu işler **ortak** yürütülmektedir:

- README: her üye kendi kısmının tasarım kararlarını ve ölçüm yorumlarını yazmaktadır.
- Çok makineli prova ve laboratuvar demosu (T6): bütün üyeler kendi bilgisayarıyla katılmaktadır.
- Bonuslar (grup commit, yeniden kopyalama, M4, M5): işini erken bitiren üye üstlenebilmektedir.
- Kod incelemesi: her pull request, sahibi dışında en az bir üye tarafından incelenmelidir.

## 11. Teslim ve savunma

### 11.1 Teslim

- Şablon repo, grubun **yalnızca bir üyesi** tarafından fork'lanmaktadır; diğer üyeler bu fork'a collaborator olarak eklenmekte ve bütün grup aynı fork üzerinde çalışmaktadır.
- Biten ödev bu fork'un `main` dalına gönderilmektedir: doğrudan push edilerek ya da dallardan pull request ile merge edilerek. Şablon repoya (`Omu-Ceng-Research/vektor-deposu`) pull request açılmamalıdır.
- Teslim, fork'un `main` dalındaki `v1.0` etiketiyle yapılmaktadır; en geç **3 Ocak 2027 Pazar 23.59**. Etiketten sonraki commit'ler değerlendirilmemektedir.
- Video gerekmemektedir; laboratuvar demosu ve savunma bunun yerine geçmektedir.

`README.md` şu başlıkları içermelidir:

1. Mimari ve tasarım kararları: shard haritası ve yerleşim stratejisi, katalog biçimi, `mmap` büyütme yöntemi, çökmeden sonra iki dosyanın uzlaştırılması

2. Kurulum ve çalıştırma

3. Ölçüm tablosu (M1–M3, varsa M4 ve M5) ve yorumları

4. Test sonuçları (T1–T5 çıktıları)

5. İş bölümü: kim hangi kısmı yazdı

### 11.2 Laboratuvar demosu ve bireysel savunma

Teslimden sonra (tarihi ayrıca duyurulacaktır) T6 laboratuvarda çalıştırılmaktadır. Ardından her öğrenciye kendi yazdığı kısımdan sorular sorulmaktadır. Grup puanı her öğrenci için **0 ile 1 arasında bir savunma katsayısıyla** çarpılmaktadır. Katsayı, öğrencinin raporda ve savunmada kendi kısmını ne kadar açıklayabildiğine göre her üye için ayrı belirlenmektedir; aynı gruptaki üyeler bu nedenle farklı puanlar alabilmektedir.

Savunmada kodunuzun her satırını ve her ölçümün nedenini açıklayabilmeniz beklenmektedir. Savunmada sorulabilecek sorulara örnekler:

- `strace` çıktısında `Kaydet` isteği sırasında yapılan `fsync` çağrısını gösteriniz.
- `fsync`'i `write`'tan önce yapsaydınız ne olurdu?
- `metin.dat` ve `vektor.dat` için yazma sırası neden bu şekildedir?
- Pipe'tan 1536 bayt okunurken neden tek `read` yeterli değildir?
- Embedder `SIGKILL` ile öldüğünde koordinatör bunu nereden anlamaktadır? Zombi process kalmakta mıdır?
- `mmap` ile okurken bir major page fault'ta çekirdek ne yapmaktadır?
- Bir düğüm öldüğünde shard haritanızda ne değişmektedir? `R` neden korunamamaktadır?
- `0.0.0.0:7100` ile `10.0.0.12:7100` arasındaki fark nedir? Neden ikisi ayrıdır?

## Ek A. Komut özeti

| **Amaç** | **Komut** |
|---|---|
| Kümeyi başlatmak | `docker compose up --build`  (arka planda: `-d`) |
| Masal yüklemek | `docker compose exec koordinator bash /kod/scripts/yukle.sh /kod/veri/grup-NN.txt` |
| Tek komut göndermek | `docker compose exec koordinator bash /kod/scripts/sor.sh "ASK 3 …"` |
| Elle bağlanmak | `docker compose exec koordinator nc localhost 7000` |
| Metni vektöre çevirmek | `docker compose exec koordinator vektorle -sor "…" /kod/veri/ornek-masal.txt` |
| Düğüm eklemek | `docker compose up -d --scale dugum=8` |
| Düğüm öldürmek / başlatmak | `docker kill -s KILL vektor-deposu-dugum-3`  ·  `docker start vektor-deposu-dugum-3` |
| strace | `docker compose exec --index 3 dugum sh -c 'strace -f -p $(pidof dugum)'` |
| strace özeti (M3) | `bash scripts/strace-dugum.sh 3 yuk ekle -n 1000 -es 1` |
| Yük ve gecikme ölçümü | `docker compose exec koordinator yuk ekle -n 10000 -es 8`  ·  `… yuk sor -n 100 -k 10` |
| Soğuk önbellek | `docker compose exec --index 3 dugum onbellek bosalt /veri/dugum-3/vektor.dat` |
| Soru testi | `docker compose exec koordinator yuk soru-testi /kod/veri/ornek-sorular.txt` |
| Docker'sız küme | `bash scripts/yerel-kume.sh 3 disk`  ·  `bash scripts/yerel-kume.sh durdur` |
| Her şeyi silmek | `docker compose down -v` |

**Tablo 12.** Ayarlar

| **Dosya** | **Ayar** | **Değerler** |
|---|---|---|
| `.env` | `DUGUM_SAYISI` | düğüm sayısı (varsayılan 5) |
| `.env` | `DEPO` | `bellek` (hazır) · `disk` (Görev A) |
| `.env` | `EMBEDDER` | `model-embedder` · `sahte-embedder` (testler) |
| `kume.conf` | `KOPYA` | `R` (varsayılan 2) |
| `kume.conf` | `YERLESIM` | `basit` (hazır) · `shard` (Görev B) |

## Değişiklik Günlüğü

| **Tarih** | **Değişiklik** |
|---|---|
| — | İlk yayın |
