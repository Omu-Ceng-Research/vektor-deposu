// 04 — pipe2, fork, dup2, execve, read döngüsü, kill, waitpid ve zombi process
//
// Ödevdeki koordinatör ↔ embedder ilişkisinin C'deki karşılığıdır (koordinator/embedder.go).
//
// Derleme:  gcc -O2 -Wall -o cocuk cocuk.c && gcc -O2 -Wall -o ebeveyn ebeveyn.c
// Kullanım: ./ebeveyn           # normal: soru gönder, 1536 bayt al, stdin'i kapat, çocuğu bekle
//           ./ebeveyn oldur     # çocuğu SIGKILL ile öldür, waitpid'den önce zombiyi göster
//           strace -f -e trace=pipe2,clone,clone3,execve,read,write,kill,wait4 ./ebeveyn
#define _GNU_SOURCE
#include <fcntl.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/wait.h>
#include <unistd.h>

int main(int argc, char **argv) {
    setvbuf(stdout, NULL, _IONBF, 0);       // çıktı sırası karışmasın (fork + system)
    int oldur = argc > 1 && strcmp(argv[1], "oldur") == 0;
    int giris[2], cikis[2];                     // [0] okuma ucu, [1] yazma ucu
    if (pipe2(giris, O_CLOEXEC) || pipe2(cikis, O_CLOEXEC)) {   // → pipe2
        perror("pipe2"); return 1;
    }

    pid_t pid = fork();                                          // → clone
    if (pid == 0) {                                              // ÇOCUK
        dup2(giris[0], 0);                                       // → dup2: stdin = giris pipe'ı
        dup2(cikis[1], 1);                                       //          stdout = cikis pipe'ı
        execl("./cocuk", "cocuk", (char *)NULL);                 // → execve: program değişir
        perror("execve"); _exit(127);
    }
    close(giris[0]);                                             // EBEVEYN: kullanmadığı uçları kapatır
    close(cikis[1]);
    printf("[ebeveyn] çocuk pid=%d\n", pid);

    char satir[64]; int i = 0;                                   // "HAZIR 384\n" satırını oku
    while (i < 63 && read(cikis[0], &satir[i], 1) == 1 && satir[i] != '\n') i++;
    satir[i] = 0;
    printf("[ebeveyn] çocuktan: \"%s\"\n", satir);

    const char *soru = "Değerli eşyayı kim çaldı?\n";
    if (write(giris[1], soru, strlen(soru)) < 0) perror("write"); // → write: çocuğun stdin'ine

    char vektor[1536];
    size_t alinan = 0; int cagri = 0;
    while (alinan < sizeof vektor) {                             // io.ReadFull'un yaptığı iş
        ssize_t n = read(cikis[0], vektor + alinan, sizeof vektor - alinan);   // → read
        if (n <= 0) { perror("read"); break; }
        cagri++;
        printf("[ebeveyn] %d. read %zd bayt döndürdü\n", cagri, n);
        alinan += n;
    }
    printf("[ebeveyn] 1536 bayt %d read çağrısıyla alındı; ilk float = %f\n",
           cagri, *(float *)vektor);

    if (oldur) {
        kill(pid, SIGKILL);                                      // → kill
        usleep(100000);
        printf("[ebeveyn] SIGKILL gönderildi, waitpid'den ÖNCE çocuğun durumu (Z = zombi):\n");
        char komut[64];
        snprintf(komut, sizeof komut, "ps -o pid,stat,cmd -p %d", pid);
        if (system(komut) != 0) printf("(ps çalıştırılamadı)\n");
    } else {
        close(giris[1]);                                         // stdin EOF → çocuk kendisi çıkar
    }

    int durum;
    waitpid(pid, &durum, 0);                                     // → wait4: zombiyi topla
    if (WIFEXITED(durum)) printf("[ebeveyn] çocuk çıktı, kod %d\n", WEXITSTATUS(durum));
    if (WIFSIGNALED(durum)) printf("[ebeveyn] çocuk sinyalle öldü: %s\n", strsignal(WTERMSIG(durum)));
    return 0;
}
