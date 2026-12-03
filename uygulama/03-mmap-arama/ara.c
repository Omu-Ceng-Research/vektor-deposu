// 03 — read ile mmap: vektor.dat üzerinde brute-force arama, getrusage ile page fault sayıları
//
// vektor.dat biçimi ödevdekiyle aynı: [id: uint64][384 × float32] = 1544 bayt
//
// Derleme:  gcc -O2 -Wall -o ara ara.c -lm
// Kullanım:
//   ./ara uret <dosya> <adet>                 # adet birim vektör üretir (200000 ≈ 300 MB)
//   ./ara read <dosya> [soguk]                # bütün dosyayı malloc + read ile okuyup arar
//   ./ara mmap <dosya> [soguk] [seq]          # dosyayı mmap ile eşleyip arar
//     soguk : önce posix_fadvise(DONTNEED) ile dosyayı sayfa önbelleğinden atar (root gerekmez)
//     seq   : madvise(MADV_SEQUENTIAL) ipucu verir
#include <fcntl.h>
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/resource.h>
#include <sys/stat.h>
#include <time.h>
#include <unistd.h>

#define BOYUT 384
#define KAYIT (8 + BOYUT * 4)   // 1544
#define K 5

static uint64_t durum = 88172645463325252ull;
static float rastgele(void) {   // xorshift64: tekrarlanabilir sözde rastgele
    durum ^= durum << 13; durum ^= durum >> 7; durum ^= durum << 17;
    return (float)((durum >> 11) * (1.0 / 9007199254740992.0)) - 0.5f;
}
static double simdi(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return t.tv_sec + t.tv_nsec / 1e9;
}

static void uret(const char *yol, long adet) {
    int fd = open(yol, O_WRONLY | O_CREAT | O_TRUNC, 0644);
    uint8_t *b = malloc(KAYIT * 1024L);
    for (long i = 0; i < adet;) {
        long parti = 0;
        for (; parti < 1024 && i < adet; parti++, i++) {
            uint8_t *r = b + parti * KAYIT;
            uint64_t id = (uint64_t)i;
            float v[BOYUT], uz = 0;
            for (int j = 0; j < BOYUT; j++) { v[j] = rastgele(); uz += v[j] * v[j]; }
            uz = sqrtf(uz);
            for (int j = 0; j < BOYUT; j++) v[j] /= uz;        // birim uzunluk
            memcpy(r, &id, 8);
            memcpy(r + 8, v, sizeof v);
        }
        if (write(fd, b, parti * KAYIT) != parti * KAYIT) { perror("write"); exit(1); }
    }
    fdatasync(fd);
    close(fd);
    printf("%ld vektör yazıldı (%.0f MB).\n", adet, adet * (double)KAYIT / 1e6);
}

// Sorgu: 12345. kaydın vektörünü biraz bozarak oluşturuyoruz; en üstte 12345 çıkmalı.
static void ara(const uint8_t *veri, long adet) {
    float sorgu[BOYUT];
    long hedef = adet > 12345 ? 12345 : adet / 2;
    memcpy(sorgu, veri + hedef * KAYIT + 8, sizeof sorgu);
    for (int j = 0; j < BOYUT; j++) sorgu[j] += rastgele() * 0.01f;

    uint64_t eniyi_id[K]; float eniyi[K];
    for (int i = 0; i < K; i++) { eniyi[i] = -2; eniyi_id[i] = 0; }
    for (long i = 0; i < adet; i++) {
        const uint8_t *r = veri + i * KAYIT;
        float v[BOYUT], s = 0;
        memcpy(v, r + 8, sizeof v);                // hizasız okuma güvenli olsun diye kopya
        for (int j = 0; j < BOYUT; j++) s += v[j] * sorgu[j];   // iç çarpım = kosinüs
        if (s > eniyi[K - 1]) {
            int p = K - 1;
            while (p > 0 && eniyi[p - 1] < s) { eniyi[p] = eniyi[p - 1]; eniyi_id[p] = eniyi_id[p - 1]; p--; }
            eniyi[p] = s;
            memcpy(&eniyi_id[p], r, 8);
        }
    }
    for (int i = 0; i < K; i++) printf("  %6llu  %.4f\n", (unsigned long long)eniyi_id[i], eniyi[i]);
}

int main(int argc, char **argv) {
    if (argc < 3) {
        fprintf(stderr, "kullanım: %s uret <dosya> <adet> | read <dosya> [soguk] | mmap <dosya> [soguk] [seq]\n", argv[0]);
        return 2;
    }
    const char *komut = argv[1], *yol = argv[2];
    if (strcmp(komut, "uret") == 0) { uret(yol, argc > 3 ? atol(argv[3]) : 200000); return 0; }

    int soguk = 0, seq = 0;
    for (int i = 3; i < argc; i++) {
        if (strcmp(argv[i], "soguk") == 0) soguk = 1;
        if (strcmp(argv[i], "seq") == 0) seq = 1;
    }
    int fd = open(yol, O_RDONLY);
    if (fd < 0) { perror("open"); return 1; }
    struct stat st;
    fstat(fd, &st);
    long adet = st.st_size / KAYIT;
    if (soguk) posix_fadvise(fd, 0, 0, POSIX_FADV_DONTNEED);   // → fadvise64: önbellekten at

    struct rusage once, sonra;
    getrusage(RUSAGE_SELF, &once);                              // → getrusage
    double basla = simdi();

    if (strcmp(komut, "read") == 0) {
        uint8_t *b = malloc(st.st_size);                        // bütün dosya kadar bellek
        size_t okunan = 0;
        while (okunan < (size_t)st.st_size) {                   // read kısa dönebilir: döngü
            ssize_t n = read(fd, b + okunan, st.st_size - okunan);   // → read (çekirdekten kopya)
            if (n <= 0) { perror("read"); return 1; }
            okunan += n;
        }
        ara(b, adet);
        free(b);
    } else {
        uint8_t *m = mmap(NULL, st.st_size, PROT_READ, MAP_SHARED, fd, 0);   // → mmap
        if (m == MAP_FAILED) { perror("mmap"); return 1; }
        if (seq) madvise(m, st.st_size, MADV_SEQUENTIAL);                    // → madvise
        ara(m, adet);                       // sayfalar ilk dokunuşta page fault ile gelir
        munmap(m, st.st_size);                                               // → munmap
    }

    double sure = simdi() - basla;
    getrusage(RUSAGE_SELF, &sonra);
    printf("%s%s%s: %ld vektör, %.3f sn, minor fault %ld, major fault %ld\n",
           komut, soguk ? " soguk" : "", seq ? " seq" : "", adet, sure,
           sonra.ru_minflt - once.ru_minflt, sonra.ru_majflt - once.ru_majflt);
    close(fd);
    return 0;
}
