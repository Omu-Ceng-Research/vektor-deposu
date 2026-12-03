// 05 — sıfır kopya (zero-copy): read+write ile sendfile karşılaştırması
//
// Bir dosyayı yerel TCP bağlantısı üzerinden karşı tarafa gönderir (Kafka'nın tüketiciye
// veri göndermesi, ödevdeki "yeniden kopyalama" bonusu).
//
//   readwrite : dosya → [read] → kullanıcı tamponu → [write] → soket   (2 kopya, 2 çağrı/parça)
//   sendfile  : dosya → [sendfile] → soket                              (veri kullanıcı alanına hiç çıkmaz)
//
// Derleme:  gcc -O2 -Wall -o kopya kopya.c
// Kullanım: ./kopya uret <dosya> <MB>
//           ./kopya readwrite <dosya>
//           ./kopya sendfile  <dosya>
//           strace -c ./kopya readwrite /tmp/buyuk.bin     # çağrı sayılarını karşılaştırınız
#include <arpa/inet.h>
#include <fcntl.h>
#include <netinet/in.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/resource.h>
#include <sys/sendfile.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

#define TAMPON (64 * 1024)

static double simdi(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return t.tv_sec + t.tv_nsec / 1e9;
}

int main(int argc, char **argv) {
    if (argc < 3) {
        fprintf(stderr, "kullanım: %s uret <dosya> <MB> | readwrite <dosya> | sendfile <dosya>\n", argv[0]);
        return 2;
    }
    const char *mod = argv[1], *yol = argv[2];

    if (strcmp(mod, "uret") == 0) {
        long mb = argc > 3 ? atol(argv[3]) : 512;
        int fd = open(yol, O_WRONLY | O_CREAT | O_TRUNC, 0644);
        char *b = malloc(1 << 20);
        for (int i = 0; i < (1 << 20); i++) b[i] = (char)(i * 31);
        for (long i = 0; i < mb; i++)
            if (write(fd, b, 1 << 20) != (1 << 20)) { perror("write"); return 1; }
        close(fd);
        printf("%ld MB dosya üretildi.\n", mb);
        return 0;
    }

    // Alıcı: yerel bir TCP sunucusu; gelen her şeyi okuyup atar.
    int dinle = socket(AF_INET, SOCK_STREAM, 0);                     // → socket
    struct sockaddr_in a = {.sin_family = AF_INET, .sin_addr.s_addr = htonl(INADDR_LOOPBACK)};
    bind(dinle, (struct sockaddr *)&a, sizeof a);                    // port 0: çekirdek seçsin
    listen(dinle, 1);
    socklen_t al = sizeof a;
    getsockname(dinle, (struct sockaddr *)&a, &al);

    pid_t alici = fork();
    if (alici == 0) {
        int c = accept(dinle, NULL, NULL);
        char *b = malloc(TAMPON);
        while (read(c, b, TAMPON) > 0) {}
        _exit(0);
    }
    close(dinle);

    int s = socket(AF_INET, SOCK_STREAM, 0);
    if (connect(s, (struct sockaddr *)&a, sizeof a) != 0) { perror("connect"); return 1; }  // → connect
    int fd = open(yol, O_RDONLY);
    struct stat st;
    fstat(fd, &st);

    struct rusage once, sonra;
    getrusage(RUSAGE_SELF, &once);
    double basla = simdi();
    long cagri = 0;

    if (strcmp(mod, "readwrite") == 0) {
        char *b = malloc(TAMPON);
        ssize_t n;
        while ((n = read(fd, b, TAMPON)) > 0) {                      // → read: çekirdek → kullanıcı
            cagri++;
            for (ssize_t y = 0; y < n;) {
                ssize_t w = write(s, b + y, n - y);                  // → write: kullanıcı → çekirdek
                if (w < 0) { perror("write"); return 1; }
                y += w; cagri++;
            }
        }
    } else if (strcmp(mod, "sendfile") == 0) {
        off_t ofset = 0;
        while (ofset < st.st_size) {
            ssize_t n = sendfile(s, fd, &ofset, st.st_size - ofset);  // → sendfile: çekirdek içinde
            if (n <= 0) { perror("sendfile"); return 1; }
            cagri++;
        }
    } else {
        fprintf(stderr, "mod readwrite ya da sendfile olmalı\n");
        return 2;
    }
    close(s);
    double sure = simdi() - basla;
    getrusage(RUSAGE_SELF, &sonra);                                  // yalnızca gönderen process
    waitpid(alici, NULL, 0);

    double kul = (sonra.ru_utime.tv_sec - once.ru_utime.tv_sec) + (sonra.ru_utime.tv_usec - once.ru_utime.tv_usec) / 1e6;
    double sis = (sonra.ru_stime.tv_sec - once.ru_stime.tv_sec) + (sonra.ru_stime.tv_usec - once.ru_stime.tv_usec) / 1e6;
    printf("%-9s: %.0f MB, %.3f sn, %.0f MB/s, %ld sistem çağrısı, CPU kullanıcı %.3f sn + çekirdek %.3f sn\n",
           mod, st.st_size / 1e6, sure, st.st_size / 1e6 / sure, cagri, kul, sis);
    return 0;
}
