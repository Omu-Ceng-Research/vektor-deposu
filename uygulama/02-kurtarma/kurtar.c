// 02 — çökme sonrası kurtarma: pread, CRC doğrulama, ftruncate
//
// Derleme:  gcc -O2 -Wall -o kurtar kurtar.c
// Kullanım:
//   ./kurtar yaz   <dosya> <adet>   # adet kayıt yazar (her biri fsync'li)
//   ./kurtar yarim <dosya>          # kill -9 anını taklit eder: sona YARIM bir kayıt ekler
//   ./kurtar ac    <dosya> [id]     # baştan tarar, CRC'yi doğrular, bozuk sonu ftruncate ile keser;
//                                   # id verilirse metni id→ofset haritasından pread ile okur
#include <fcntl.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <unistd.h>

static uint32_t tablo[256];
static void crc_hazirla(void) {
    for (uint32_t i = 0; i < 256; i++) {
        uint32_t c = i;
        for (int j = 0; j < 8; j++) c = (c & 1) ? 0xEDB88320u ^ (c >> 1) : c >> 1;
        tablo[i] = c;
    }
}
static uint32_t crc32_ieee(const void *veri, size_t n) {
    const uint8_t *p = veri;
    uint32_t c = 0xFFFFFFFFu;
    while (n--) c = tablo[(c ^ *p++) & 0xFF] ^ (c >> 8);
    return c ^ 0xFFFFFFFFu;
}

static int kayit_yaz(int fd, uint64_t id, const char *metin, uint32_t uz) {
    uint8_t b[16 + 4096];
    uint32_t crc = crc32_ieee(metin, uz);
    memcpy(b, &id, 8);
    memcpy(b + 8, &uz, 4);
    memcpy(b + 12, &crc, 4);
    memcpy(b + 16, metin, uz);
    return write(fd, b, 16 + uz) == (ssize_t)(16 + uz) ? 0 : -1;
}

int main(int argc, char **argv) {
    if (argc < 3) {
        fprintf(stderr, "kullanım: %s yaz|yarim|ac <dosya> [adet|id]\n", argv[0]);
        return 2;
    }
    crc_hazirla();
    const char *komut = argv[1], *yol = argv[2];

    if (strcmp(komut, "yaz") == 0) {
        int fd = open(yol, O_WRONLY | O_CREAT | O_APPEND, 0644);
        long adet = argc > 3 ? atol(argv[3]) : 10;
        char m[128];
        for (long i = 0; i < adet; i++) {
            uint32_t uz = (uint32_t)snprintf(m, sizeof m, "Cümle %ld: ejderha kuleye uçtu.", i);
            if (kayit_yaz(fd, (uint64_t)i, m, uz) || fsync(fd)) { perror("yaz"); return 1; }
        }
        close(fd);
        printf("%ld kayıt yazıldı.\n", adet);
        return 0;
    }

    if (strcmp(komut, "yarim") == 0) {
        // Gerçekte: write'ın ortasında kill -9 ya da elektrik kesintisi.
        int fd = open(yol, O_WRONLY | O_APPEND);
        uint8_t b[16 + 64];
        uint64_t id = 999999;
        uint32_t uz = 64, crc = 0;
        memcpy(b, &id, 8); memcpy(b + 8, &uz, 4); memcpy(b + 12, &crc, 4);
        memset(b + 16, 'x', 64);
        if (write(fd, b, 16 + 20) != 36) perror("write");   // başlık tam, metnin yalnızca 20 baytı
        close(fd);
        printf("Dosyanın sonuna yarım kayıt eklendi (36 bayt).\n");
        return 0;
    }

    if (strcmp(komut, "ac") == 0) {
        int fd = open(yol, O_RDWR);
        if (fd < 0) { perror("open"); return 1; }
        struct stat st;
        fstat(fd, &st);                                               // → fstat: dosya boyu
        off_t boy = st.st_size, ofset = 0;

        // id → ofset haritası (bu örnekte id'ler 0'dan sıralı; ödevde map gerekir)
        size_t kap = 1024, say = 0;
        off_t *harita = malloc(kap * sizeof *harita);
        char metin[4096];

        while (ofset < boy) {
            uint8_t b[16];
            if (pread(fd, b, 16, ofset) != 16) break;                 // → pread: başlık
            uint64_t id; uint32_t uz, crc;
            memcpy(&id, b, 8); memcpy(&uz, b + 8, 4); memcpy(&crc, b + 12, 4);
            if (uz == 0 || uz > sizeof metin) break;                  // saçma uzunluk
            if (pread(fd, metin, uz, ofset + 16) != (ssize_t)uz) break;   // dosya erken bitti
            if (crc32_ieee(metin, uz) != crc) break;                  // içerik bozuk
            if (say == kap) harita = realloc(harita, (kap *= 2) * sizeof *harita);
            harita[say++] = ofset;
            ofset += 16 + uz;
        }
        if (ofset < boy) {
            printf("Bozuk/yarım son: %lld bayt kesiliyor (ofset %lld).\n",
                   (long long)(boy - ofset), (long long)ofset);
            if (ftruncate(fd, ofset) != 0 || fsync(fd) != 0) {         // → ftruncate + fsync
                perror("ftruncate"); return 1;
            }
        }
        printf("%zu geçerli kayıt, dosya boyu %lld bayt.\n", say, (long long)ofset);

        if (argc > 3) {
            size_t id = (size_t)atol(argv[3]);
            if (id >= say) { printf("NOT_FOUND\n"); return 0; }
            uint32_t uz;
            if (pread(fd, &uz, 4, harita[id] + 8) != 4 ||                // → pread: rastgele erişim
                pread(fd, metin, uz, harita[id] + 16) != (ssize_t)uz) { perror("pread"); return 1; }
            printf("TEXT %.*s\n", (int)uz, metin);
        }
        free(harita);
        close(fd);
        return 0;
    }
    fprintf(stderr, "bilinmeyen komut: %s\n", komut);
    return 2;
}
