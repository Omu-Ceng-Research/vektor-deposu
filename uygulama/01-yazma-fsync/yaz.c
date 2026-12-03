// 01 — write, writev, fsync, fdatasync
//
// metin.dat biçiminde kayıtları dosyanın sonuna ekler ve saniyedeki kayıt sayısını ölçer.
// Kayıt: [id: uint64][uzunluk: uint32][crc32: uint32][metin]   (little-endian)
//
// Derleme:  gcc -O2 -Wall -o yaz yaz.c
// Kullanım: ./yaz <dosya> <adet> <yok|fsync|fdatasync> [writev]
//   ./yaz /tmp/m.dat 2000 fsync
//   strace -c -e trace=write,writev,fsync,fdatasync ./yaz /tmp/m.dat 1000 fsync writev
#include <fcntl.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/uio.h>
#include <time.h>
#include <unistd.h>

static uint32_t tablo[256];
static void crc_hazirla(void) {
    for (uint32_t i = 0; i < 256; i++) {
        uint32_t c = i;
        for (int j = 0; j < 8; j++) c = (c & 1) ? 0xEDB88320u ^ (c >> 1) : c >> 1;
        tablo[i] = c;
    }
}
static uint32_t crc32_ieee(const void *veri, size_t n) {   // Go'daki crc32.ChecksumIEEE ile aynı
    const uint8_t *p = veri;
    uint32_t c = 0xFFFFFFFFu;
    while (n--) c = tablo[(c ^ *p++) & 0xFF] ^ (c >> 8);
    return c ^ 0xFFFFFFFFu;
}

static double simdi(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return t.tv_sec + t.tv_nsec / 1e9;
}

int main(int argc, char **argv) {
    if (argc < 4) {
        fprintf(stderr, "kullanım: %s <dosya> <adet> <yok|fsync|fdatasync> [writev]\n", argv[0]);
        return 2;
    }
    const char *yol = argv[1];
    long adet = atol(argv[2]);
    const char *mod = argv[3];
    int vektorlu = argc > 4 && strcmp(argv[4], "writev") == 0;
    crc_hazirla();

    // O_APPEND: her write dosyanın o anki sonuna yapılır (append-only)
    int fd = open(yol, O_WRONLY | O_CREAT | O_APPEND, 0644);          // → openat
    if (fd < 0) { perror("open"); return 1; }

    char metin[128], tampon[16 + sizeof metin];
    double basla = simdi();
    for (long i = 0; i < adet; i++) {
        uint64_t id = (uint64_t)i;
        uint32_t uz = (uint32_t)snprintf(metin, sizeof metin, "Kayıt %ld: masaldaki bir cümle.", i);
        uint32_t crc = crc32_ieee(metin, uz);
        uint8_t baslik[16];                       // x86/ARM little-endian olduğundan memcpy yeterli
        memcpy(baslik, &id, 8);
        memcpy(baslik + 8, &uz, 4);
        memcpy(baslik + 12, &crc, 4);

        ssize_t n;
        if (vektorlu) {
            // writev: başlık ve metin ayrı yerlerde dururken TEK çağrıyla yazılır
            struct iovec iov[2] = {{baslik, 16}, {metin, uz}};
            n = writev(fd, iov, 2);                                   // → writev
        } else {
            memcpy(tampon, baslik, 16);                               // önce tek tampona kopyala
            memcpy(tampon + 16, metin, uz);
            n = write(fd, tampon, 16 + uz);                           // → write
        }
        if (n != (ssize_t)(16 + uz)) { perror("write"); return 1; }

        if (strcmp(mod, "fsync") == 0 && fsync(fd) != 0) { perror("fsync"); return 1; }
        if (strcmp(mod, "fdatasync") == 0 && fdatasync(fd) != 0) { perror("fdatasync"); return 1; }
    }
    double sure = simdi() - basla;
    close(fd);
    printf("%ld kayıt, mod=%s%s: %.3f sn, %.0f kayıt/sn\n",
           adet, mod, vektorlu ? "+writev" : "", sure, adet / sure);
    return 0;
}
