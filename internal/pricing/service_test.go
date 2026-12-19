package pricing

import (
	"context"
	"strings"
	"testing"
	"time"
)

const (
	testRST  = "rst_eu_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	testItem = "mit_rst_eu_01ARZ3NDEKTSV4RRFFQ69G5FAV_01BX5ZZKBKACTAV9WEVGEMMVRR"
)

func TestPriceIDEmbedsRestaurant(t *testing.T) {
	id, err := NewPriceID(testRST)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(id, "prc_"+testRST+"_") {
		t.Fatalf("id=%s", id)
	}
	rst, ulidPart, err := ParsePrefixedID("prc", id)
	if err != nil {
		t.Fatal(err)
	}
	if rst != testRST || len(ulidPart) != 26 {
		t.Fatalf("rst=%s ulid=%s", rst, ulidPart)
	}
}

func TestRegionalOverrideAndCalculate(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)

	_, err := svc.SetPrice(ctx, SetPriceRequest{
		RestaurantID: testRST,
		ItemID:       testItem,
		BaseAmount:   "10.00",
		Currency:     "EUR",
	})
	if err != nil {
		t.Fatal(err)
	}

	// default latam multiplier 0.85 → 8.50
	calc, err := svc.Calculate(ctx, testRST, testItem, RegionLatAm, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if calc.FinalAmount != "8.50" || calc.Currency != "USD" {
		t.Fatalf("default latam calc=%+v", calc)
	}

	_, err = svc.SetRegionalOverride(ctx, SetOverrideRequest{
		RestaurantID: testRST,
		Region:       RegionLatAm,
		Multiplier:   "1.20",
		Currency:     "USD",
	})
	if err != nil {
		t.Fatal(err)
	}
	calc, err = svc.Calculate(ctx, testRST, testItem, RegionLatAm, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if calc.FinalAmount != "12.00" || calc.Multiplier != "1.20" {
		t.Fatalf("override calc=%+v", calc)
	}
	if store.OutboxLen() < 2 {
		t.Fatalf("expected PriceUpdated outbox events, got %d", store.OutboxLen())
	}
	if store.outbox[0].Topic != "pricing.events" || store.outbox[0].PartitionKey != testRST {
		t.Fatalf("outbox=%+v", store.outbox[0])
	}
}

func TestPromoApplication(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)

	_, err := svc.SetPrice(ctx, SetPriceRequest{
		RestaurantID: testRST,
		ItemID:       testItem,
		BaseAmount:   "20.00",
		Currency:     "EUR",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.SetRegionalOverride(ctx, SetOverrideRequest{
		RestaurantID: testRST,
		Region:       RegionEU,
		Multiplier:   "1.00",
		Currency:     "EUR",
	})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	promo, err := svc.CreatePromotion(ctx, CreatePromoRequest{
		RestaurantID:    testRST,
		ItemID:          testItem,
		Region:          RegionEU,
		DiscountPercent: "25",
		StartsAt:        now.Add(-time.Hour).Format(time.RFC3339),
		EndsAt:          now.Add(time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatal(err)
	}

	calc, err := svc.Calculate(ctx, testRST, testItem, RegionEU, now)
	if err != nil {
		t.Fatal(err)
	}
	if !calc.PromoApplied || calc.PromoID != promo.PromoID || calc.FinalAmount != "15.00" {
		t.Fatalf("promo calc=%+v", calc)
	}

	// fixed promo amount wins if lower
	_, err = svc.CreatePromotion(ctx, CreatePromoRequest{
		RestaurantID: testRST,
		ItemID:       testItem,
		Region:       RegionEU,
		PromoAmount:  "10.00",
		StartsAt:     now.Add(-time.Hour).Format(time.RFC3339),
		EndsAt:       now.Add(time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatal(err)
	}
	calc, err = svc.Calculate(ctx, testRST, testItem, RegionEU, now)
	if err != nil {
		t.Fatal(err)
	}
	if calc.FinalAmount != "10.00" {
		t.Fatalf("best promo calc=%+v", calc)
	}

	// expired promo ignored
	expiredCalc, err := svc.Calculate(ctx, testRST, testItem, RegionEU, now.Add(48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if expiredCalc.PromoApplied || expiredCalc.FinalAmount != "20.00" {
		t.Fatalf("expired calc=%+v", expiredCalc)
	}
}

func TestLookupActivePrice(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)

	p, err := svc.SetPrice(ctx, SetPriceRequest{
		RestaurantID: testRST,
		ItemID:       testItem,
		BaseAmount:   "9.99",
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.LookupActive(ctx, testRST, testItem)
	if err != nil || got.PriceID != p.PriceID {
		t.Fatalf("lookup=%v err=%v", got, err)
	}
	byID, err := svc.GetPrice(ctx, p.PriceID)
	if err != nil || byID.BaseAmount != "9.99" {
		t.Fatalf("get=%v err=%v", byID, err)
	}
}

func TestPromoDoesNotRaisePrice(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryStore())
	_, err := svc.SetPrice(ctx, SetPriceRequest{
		RestaurantID: testRST, ItemID: testItem, BaseAmount: "10.00", Currency: "EUR",
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	_, err = svc.CreatePromotion(ctx, CreatePromoRequest{
		RestaurantID: testRST, ItemID: testItem, Region: RegionEU,
		PromoAmount: "25.00",
		StartsAt:    now.Add(-time.Hour).Format(time.RFC3339),
		EndsAt:      now.Add(time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatal(err)
	}
	calc, err := svc.Calculate(ctx, testRST, testItem, RegionEU, now)
	if err != nil {
		t.Fatal(err)
	}
	if calc.PromoApplied || calc.FinalAmount != "10.00" {
		t.Fatalf("raising promo should be ignored: %+v", calc)
	}
}

func TestMultiplierKeepsPrecision(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	_, err := svc.SetPrice(ctx, SetPriceRequest{
		RestaurantID: testRST, ItemID: testItem, BaseAmount: "10.00",
	})
	if err != nil {
		t.Fatal(err)
	}
	o, err := svc.SetRegionalOverride(ctx, SetOverrideRequest{
		RestaurantID: testRST, Region: RegionEU, Multiplier: "1.125", Currency: "EUR",
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.Multiplier != "1.125" {
		t.Fatalf("stored multiplier=%s", o.Multiplier)
	}
	calc, err := svc.Calculate(ctx, testRST, testItem, RegionEU, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if calc.FinalAmount != "11.25" {
		t.Fatalf("calc=%+v", calc)
	}
}

func TestRejectsItemFromOtherRestaurant(t *testing.T) {
	svc := NewService(NewMemoryStore())
	otherRST := "rst_eu_01BX5ZZKBKACTAV9WEVGEMMVRZ"
	_, err := svc.SetPrice(context.Background(), SetPriceRequest{
		RestaurantID: otherRST, ItemID: testItem, BaseAmount: "10.00",
	})
	if err == nil {
		t.Fatal("expected ownership error")
	}
}

func TestQuoteBasket(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryStore())
	_, err := svc.SetPrice(ctx, SetPriceRequest{
		RestaurantID: testRST, ItemID: testItem, BaseAmount: "10.00", Currency: "EUR",
	})
	if err != nil {
		t.Fatal(err)
	}
	q, err := svc.Quote(ctx, QuoteRequest{
		RestaurantID: testRST,
		Region:       RegionEU,
		Currency:     "EUR",
		Fulfillment:  "delivery",
		Items:        []QuoteItem{{MenuItemID: testItem, Quantity: 2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if q.Subtotal != "20.00" || q.Tax != "2.00" || q.DeliveryFee != "2.99" || q.Total != "24.99" || q.Currency != "EUR" {
		t.Fatalf("quote=%+v", q)
	}
}
