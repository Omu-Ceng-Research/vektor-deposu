# Ödevin akışı

*Bir cümle sisteme nasıl girer, bir soru nasıl cevaplanır?*

Bu dosya [ödev metninin](ODEV-METNI.md) özetidir; ayrıntılar ve kurallar ödev metnindedir.
Her adımın yanında, o adımdaki sistem çağrılarını gösteren [uygulama örneği](../uygulama/README.md)
belirtilmiştir.

![](sekiller/01-genel-mimari-akis.png)

Sistemde beş tür program bulunmaktadır:

| Program | Nerede | Kiminle, nasıl konuşur |
|---|---|---|
| **İstemci** (`nc`, `yukle.sh`, `sor.sh`) | Herhangi bir makine | Koordinatörün **7000** portuna TCP ile, satır satır metin |
| **Koordinatör** | Küme makinesi B | Embedder ile **pipe**; düğümlerle **gRPC** (7001 ve 7100+); dil modeliyle **HTTP** (8081) |
| **Embedder** (embedding modeli) | Koordinatörün **çocuk process'i** | Yalnızca koordinatörle, iki pipe üzerinden |
| **Depolama düğümleri** | Küme makineleri B, C, D | Koordinatörle gRPC; veriyi kendi diskine yazar |
| **Dil modeli** (llama.cpp) | Grubun bilgisayarlarından biri (makine A, belleği en fazla olan) | Kimseye bağlanmaz; koordinatörün HTTP isteklerine cevap verir |

> **Sık yapılan yanlış:** Kullanıcı soruyu dil modeline sormaz; **koordinatöre** sorar. Embedding
> modeli ile cevap üreten dil modeli **iki ayrı modeldir**. Dil modeli masalı bilmez, depoya
> bağlanmaz; yalnızca koordinatörün kendisine gönderdiği birkaç cümleyi görür.

## 1. Masalın yüklenmesi (ADD)

1. Her gruba kendi masalı `grup-NN.txt` olarak verilir: her satırda bir cümle, 49–50 satır.
2. `bash scripts/yukle.sh veri/grup-07.txt` çalıştırılır. Script her satırı
   `ADD <id> <cümle>` biçimine çevirir ve `nc` ile koordinatörün **7000** portuna açılan **tek bir TCP
   bağlantısından** art arda gönderir.
3. Koordinatör satırı ayrıştırır. Id katalogda zaten varsa `ERROR VAR` döner.
4. Koordinatör cümleyi, çocuk process'i olan **embedder'ın stdin pipe'ına** yazar (`write`).
   Embedder cümleyi 384 sayılık bir vektöre çevirir ve **stdout pipe'ına tam 1536 bayt** yazar.
   Koordinatör bu baytları `io.ReadFull` ile okur (tek `read` yetmeyebilir → [örnek 04](../uygulama/04-pipe-cocuk)).
5. Koordinatör **shard haritasına** bakarak kaydın saklanacağı `R` düğümü seçer (Görev B) ve
   her birine **paralel** olarak gRPC `Kaydet(id, metin, vektör)` isteği gönderir.
6. Her düğüm kaydı kendi diskine yazar (Görev A):
   `metin.dat` sonuna ekle → `fsync` → `vektor.dat` sonuna ekle → `fsync` → onay dön (→ [örnek 01](../uygulama/01-yazma-fsync)).
7. Koordinatör `R` onay toplayınca kaydı `katalog.log` dosyasına ekler, `fsync` yapar ve
   istemciye `OK` yazar. Bu andan sonra cümle **en az R makinenin diskinde** kalıcıdır.
8. Bir düğüm bu sırada `kill -9` ile ölürse, yeniden açıldığında dosyaların yarım kalmış
   sonunu CRC ile bulup `ftruncate` ile keser (→ [örnek 02](../uygulama/02-kurtarma)).

## 2. Anlamca arama (ASK)

1. Kullanıcı `nc <koordinatör-IP> 7000` ile bağlanıp `ASK 3 Değerli eşyayı kim çaldı?` yazar
   (ya da `bash scripts/sor.sh "ASK 3 ..."`).
2. Koordinatör soruyu **embedder'a** pipe ile gönderir, sorunun vektörünü alır. (Dil modeli bu
   adımda yoktur.)
3. Koordinatör bu vektörü **bütün canlı düğümlere aynı anda** gRPC `Ara` ile gönderir
   (zaman aşımı 2 sn). Buna *scatter* denir.
4. Her düğüm `mmap` ile belleğe eşlediği `vektor.dat` üzerinde her kaydın soruyla iç çarpımını
   hesaplar, en yüksek `k` tanesini seçer, metinlerini `metin.dat`'tan okur (`pread`) ve döner
   (→ [örnek 03](../uygulama/03-mmap-arama)).
5. Koordinatör sonuçları birleştirir (*gather*): aynı id'nin kopyalarını bir kez sayar,
   katalogda olmayanları atar, en iyi `k` tanesini `RESULTS` olarak istemciye yazar.

## 3. Cevap üretme (ANSWER)

1. Kullanıcı `ANSWER 5 Değerli eşyayı kim çaldı?` yazar.
2. Koordinatör önce 0.2'deki adımlarla en yakın 5 cümleyi bulur.
3. Koordinatör dil modeli makinesine bir **HTTP POST** isteği atar:
   `http://<makine-A>:8081/v1/chat/completions`. İsteğin gövdesi JSON'dur:
   - sistem mesajı: "Yalnızca verilen BAĞLAM'daki bilgileri kullan…"
   - kullanıcı mesajı: `BAĞLAM:` altında bulunan 5 cümle, ardından `SORU: <soru>`
   - `temperature 0.2`, `max_tokens 200`
4. llama.cpp bu metni okuyup bir cevap cümlesi üretir ve JSON olarak döner.
5. Koordinatör cevabı `ANSWER <cevap>` satırı olarak istemciye yazar.

Bu yönteme **RAG** (retrieval-augmented generation) denir: önce depodan bul, sonra modele
"yalnızca bunlara bakarak cevap ver" de. Ödevde yazılacak kısım bulma (ASK) tarafıdır;
ANSWER hazırdır ve ASK doğru çalışınca kendiliğinden doğru cevap verir.

## 4. Hangi adım kimin işi?

| Adım | Kim yazıyor | Ödev metni |
|---|---|---|
| İstemci protokolü, embedder'ın pipe ile yönetimi, gRPC, küme üyeliği, ANSWER | **Hazır** (şablon) | 3, 4 |
| Düğümün diske yazması, çökme sonrası kurtarma, `mmap` ile arama | **Görev A** (`dugum/disk.go`) | 5 |
| Shard haritası, `R` kopya, `katalog.log`, GET'te kopya değiştirme, scatter-gather ASK | **Görev B** (`koordinator/yerlesim.go`) | 6 |
