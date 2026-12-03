// 04 — "sahte embedder": ödevdeki pipe protokolünü konuşan çocuk process
//
//   1. Açılışta stdout'a "HAZIR 384\n" yazar.
//   2. stdin'den bir satır okur.
//   3. stdout'a TAM 1536 bayt (384 × float32) yazar — ama bilerek 3 PARÇA hâlinde,
//      aralarda bekleyerek. Böylece ebeveynde tek read'in yetmediği görülür.
//   4. stdin kapanınca (EOF) çıkar.
//
// Derleme: gcc -O2 -Wall -o cocuk cocuk.c
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>

int main(void) {
    if (write(1, "HAZIR 384\n", 10) != 10) return 1;
    char satir[4096];
    while (fgets(satir, sizeof satir, stdin)) {
        float v[384];
        uint32_t h = 2166136261u;                       // FNV-1a: aynı metin → aynı vektör
        for (char *p = satir; *p && *p != '\n'; p++) h = (h ^ (uint8_t)*p) * 16777619u;
        for (int i = 0; i < 384; i++) { h = h * 1103515245u + 12345u; v[i] = (float)(h >> 8) / 16777216.0f - 0.5f; }

        const char *b = (const char *)v;
        for (int parca = 0; parca < 3; parca++) {
            if (write(1, b + parca * 512, 512) != 512) return 1;   // 3 × 512 = 1536
            usleep(2000);
        }
    }
    return 0;                                           // stdin kapandı → çık
}
