# Bütün örnekleri derler:  make        Temizler:  make temizle
CC = gcc
CFLAGS = -O2 -Wall
GO ?= go

hepsi:
	cd 01-yazma-fsync && $(CC) $(CFLAGS) -o yaz yaz.c && $(GO) build -o yaz-go ./go
	cd 02-kurtarma   && $(CC) $(CFLAGS) -o kurtar kurtar.c && $(GO) build -o kurtar-go ./go
	cd 03-mmap-arama && $(CC) $(CFLAGS) -o ara ara.c -lm && $(GO) build -o ara-go ./go
	cd 04-pipe-cocuk && $(CC) $(CFLAGS) -o cocuk cocuk.c && $(CC) $(CFLAGS) -o ebeveyn ebeveyn.c && $(GO) build -o ebeveyn-go ./go
	cd 05-sifir-kopya && $(CC) $(CFLAGS) -o kopya kopya.c && $(GO) build -o kopya-go ./go
	cd 06-mini-kafka && $(GO) build -o kafka-go ./go

temizle:
	rm -f 01-yazma-fsync/yaz 01-yazma-fsync/yaz-go 02-kurtarma/kurtar 02-kurtarma/kurtar-go \
	      03-mmap-arama/ara 03-mmap-arama/ara-go 04-pipe-cocuk/cocuk 04-pipe-cocuk/ebeveyn \
	      04-pipe-cocuk/ebeveyn-go 05-sifir-kopya/kopya 05-sifir-kopya/kopya-go 06-mini-kafka/kafka-go
