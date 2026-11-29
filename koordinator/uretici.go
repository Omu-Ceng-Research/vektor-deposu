package koordinator

import (
	"bytes"         // NewReader
	"context"       // Context
	"encoding/json" // Marshal, NewDecoder
	"errors"        // New
	"fmt"           // Sprintf, Fprintf
	"net/http"      // NewRequestWithContext, DefaultClient
	"strings"       // Builder, Join, Fields

	"vektordeposu/vektor" // Sonuc
)

// SistemMesaji, küçük dil modelinin bağlam dışına taşmasını azaltmaktadır.
const SistemMesaji = "Sen bir soru cevaplama asistanısın. Yalnızca verilen BAĞLAM'daki bilgileri " +
	"kullan. Cevap bağlamda yoksa sadece 'Bu bilgi depoda yok.' yaz. Kısa ve düzgün Türkçe ile cevap ver."

var ErrUreticiYok = errors.New("URETICI_YOK")

// Uretici, cevap üreten dil modeliyle (Qwen3.5-0.8B, llama.cpp sunucusu) HTTP
// üzerinden konuşmaktadır. Sunucu OpenAI uyumlu /v1/chat/completions uç noktasını
// sunmaktadır. ANSWER komutu, ASK'in bulduğu cümleleri BAĞLAM olarak modele vermektedir
// (RAG: retrieval-augmented generation).
type Uretici struct {
	adres string // ör. "http://uretici:8081"
}

func YeniUretici(adres string) *Uretici { return &Uretici{adres: strings.TrimRight(adres, "/")} }

// Cevapla, soruyu ve bağlam cümlelerini modele göndermekte, cevabı tek satır
// olarak döndürmektedir.
func (u *Uretici) Cevapla(ctx context.Context, soru string, baglam []vektor.Sonuc) (string, error) {
	if u == nil || u.adres == "" {
		return "", ErrUreticiYok
	}
	var b strings.Builder
	b.WriteString("BAĞLAM:\n")
	for _, s := range baglam {
		fmt.Fprintf(&b, "- %s\n", s.Metin)
	}
	fmt.Fprintf(&b, "\nSORU: %s", soru)

	istek, _ := json.Marshal(map[string]any{
		"messages": []map[string]string{
			{"role": "system", "content": SistemMesaji},
			{"role": "user", "content": b.String()},
		},
		"temperature": 0.2,
		"max_tokens":  200,
	})
	r, err := http.NewRequestWithContext(ctx, "POST", u.adres+"/v1/chat/completions", bytes.NewReader(istek))
	if err != nil {
		return "", err
	}
	r.Header.Set("Content-Type", "application/json")
	cevap, err := http.DefaultClient.Do(r)
	if err != nil {
		return "", err
	}
	defer cevap.Body.Close()
	if cevap.StatusCode != http.StatusOK {
		return "", fmt.Errorf("uretici HTTP %d", cevap.StatusCode)
	}
	var c struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(cevap.Body).Decode(&c); err != nil {
		return "", err
	}
	if len(c.Choices) == 0 {
		return "", errors.New("uretici boş cevap döndürdü")
	}
	// Protokol satır tabanlı olduğu için cevaptaki satır sonları boşluğa çevrilmektedir.
	return strings.Join(strings.Fields(c.Choices[0].Message.Content), " "), nil
}
