package model_repository

import (
	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/application/model/query"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/infrastructure/modelsdev"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestV2PricingRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := newHistorySyncDB(t)
	agg := seedModel(t, db, 99, "old-id")
	repo := repository.NewModelRepository(db)
	body, err := os.ReadFile("../modelsdev/fixtures/bands_v2.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	c := modelsdev.NewClient(srv.Client(), nil)
	c.Source = srv.URL
	h := query.NewPrefillSpecHandler(c)
	res, err := h.Handle(ctx, port.PrefillSpecQuery{UpstreamModel: "gpt-6.3-astra"})
	if err != nil || len(res.Rules) != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	for _, zero := range []bool{false, true} {
		if zero {
			v := 0.0
			res.Rules[0].CacheCreation30mPrice = &v
			res.Rules[0].CacheCreation12hPrice = nil
		}
		p, err := port.PricingFromDTO(&dto.PricingDTO{Currency: res.Currency, Rules: res.Rules})
		if err != nil {
			t.Fatal(err)
		}
		agg.UpdatePricing(p)
		if err := repo.Update(ctx, agg); err != nil {
			t.Fatal(err)
		}
		row, err := repo.FindByID(ctx, agg.AggregateID(), nil)
		if err != nil {
			t.Fatal(err)
		}
		got := port.PricingToDTO(row.Pricing())
		if got == nil || len(got.Rules) != 2 {
			t.Fatal("lost pricing")
		}
		a, b := got.Rules[0], got.Rules[1]
		if b.CacheCreation30mPrice == nil || *b.CacheCreation30mPrice != 20 || b.CacheCreation12hPrice == nil || *b.CacheCreation12hPrice != 40 {
			t.Errorf("high=%+v", b)
		}
		if a.CacheCreation30mPrice == nil {
			t.Fatal("lost explicit short price")
		}
		if zero {
			if *a.CacheCreation30mPrice != 0 || a.CacheCreation12hPrice != nil {
				t.Errorf("lost nil vs zero: %+v", a)
			}
		} else if *a.CacheCreation30mPrice != 10 || a.CacheCreation12hPrice == nil || *a.CacheCreation12hPrice != 20 {
			t.Errorf("base=%+v", a)
		}
	}
}
