package dugum

import (
	"context" // Context
	"fmt"     // Sprintf

	"google.golang.org/grpc/codes"  // InvalidArgument, Internal
	"google.golang.org/grpc/status" // Error

	"vektordeposu/kumepb" // DugumServer ve mesajlar
	"vektordeposu/vektor" // Bayt, Coz
)

// Sunucu, kumepb.DugumServer arayüzünü gerçekleştirmektedir. Gelen her gRPC
// isteği ayrı bir goroutine'de çalışmaktadır; bu yüzden Depo eşzamanlı
// çağrılara dayanıklı olmalıdır.
type Sunucu struct {
	kumepb.UnimplementedDugumServer
	Depo   Depo
	Uyelik *Uyelik
}

func (s *Sunucu) Kaydet(ctx context.Context, r *kumepb.KaydetIstek) (*kumepb.KaydetCevap, error) {
	if len(r.Vektor) != vektor.Bayt {
		return nil, status.Error(codes.InvalidArgument, "vektör 1536 bayt olmalıdır")
	}
	if err := s.Depo.Kaydet(r.Id, r.Metin, r.Vektor); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &kumepb.KaydetCevap{}, nil
}

func (s *Sunucu) Getir(ctx context.Context, r *kumepb.GetirIstek) (*kumepb.GetirCevap, error) {
	m, ok, err := s.Depo.Getir(r.Id)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &kumepb.GetirCevap{Bulundu: ok, Metin: m}, nil
}

func (s *Sunucu) Ara(ctx context.Context, r *kumepb.AraIstek) (*kumepb.AraCevap, error) {
	sorgu, err := vektor.Coz(r.Vektor)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if r.K == 0 || r.K > 100 {
		return nil, status.Error(codes.InvalidArgument, "k 1-100 arasında olmalıdır")
	}
	sonuclar, err := s.Depo.Ara(sorgu, int(r.K))
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	c := &kumepb.AraCevap{}
	for _, x := range sonuclar {
		c.Sonuclar = append(c.Sonuclar, &kumepb.Sonuc{Id: x.ID, Skor: x.Skor, Metin: x.Metin})
	}
	return c, nil
}

// Selam, başka bir düğümden gelen basit mesajı karşılamaktadır.
func (s *Sunucu) Selam(ctx context.Context, r *kumepb.SelamIstek) (*kumepb.SelamCevap, error) {
	ben := s.Uyelik.ID()
	logf("mesaj geldi ← dugum-%d: %q", r.Gonderen, r.Mesaj)
	return &kumepb.SelamCevap{Cevaplayan: ben, Mesaj: fmt.Sprintf("hoş geldin dugum-%d, ben dugum-%d", r.Gonderen, ben)}, nil
}
