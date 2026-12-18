package restaurant

import (
	"context"
	"strings"
	"testing"
)

func TestNewRestaurantIDEmbedsRegion(t *testing.T) {
	id, err := NewRestaurantID("eu")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(id, "rst_eu_") {
		t.Fatalf("id=%s", id)
	}
	region, ulidPart, err := ParseRestaurantID(id)
	if err != nil {
		t.Fatal(err)
	}
	if region != "eu" || len(ulidPart) != 26 {
		t.Fatalf("region=%s ulid=%s", region, ulidPart)
	}
}

func TestParseRestaurantIDRejectsBadPrefix(t *testing.T) {
	if _, _, err := ParseRestaurantID("ord_eu_01ARZ3NDEKTSV4RRFFQ69G5FAV"); err == nil {
		t.Fatal("expected error")
	}
}

func TestCreateListUpdate(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)

	created, err := svc.Create(ctx, "brand-acme", CreateRestaurantRequest{
		Name:        "Pizza Roma",
		Region:      "eu",
		CountryCode: "IT",
		Timezone:    "Europe/Rome",
		Cuisines:    []string{"italian", "pizza"},
		Location: Location{
			Address: "Via Roma 1",
			City:    "Rome",
			Country: "Italy",
			Lat:     41.9,
			Lng:     12.5,
		},
		Hours: []OpeningHours{{Weekday: 1, OpenLocal: "11:00", CloseLocal: "23:00"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != StatusActive {
		t.Fatalf("status=%s", created.Status)
	}
	if store.OutboxLen() != 1 {
		t.Fatalf("outbox=%d", store.OutboxLen())
	}

	got, err := svc.Get(ctx, "brand-acme", created.RestaurantID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Pizza Roma" {
		t.Fatalf("name=%s", got.Name)
	}

	list, err := svc.List(ctx, "brand-acme", "eu", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("list len=%d", len(list))
	}

	empty, err := svc.List(ctx, "other-brand", "eu", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("other tenant list=%d", len(empty))
	}

	inactive := StatusInactive
	updated, err := svc.Patch(ctx, "brand-acme", created.RestaurantID, PatchRestaurantRequest{
		Status: &inactive,
		Hours:  []OpeningHours{{Weekday: 2, OpenLocal: "12:00", CloseLocal: "22:00"}},
		Location: &Location{
			Address: "Via Milano 2",
			City:    "Milan",
			Country: "Italy",
			Lat:     45.46,
			Lng:     9.19,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != StatusInactive || updated.Location.City != "Milan" {
		t.Fatalf("updated=%+v", updated)
	}
	if store.OutboxLen() != 2 {
		t.Fatalf("outbox after update=%d", store.OutboxLen())
	}
}

func TestCreateRequiresNameAndRegion(t *testing.T) {
	svc := NewService(NewMemoryStore())
	_, err := svc.Create(context.Background(), "t", CreateRestaurantRequest{
		Region:   "eu",
		Location: Location{City: "Rome", Country: "Italy"},
	})
	if err == nil {
		t.Fatal("expected name error")
	}
}

func TestGetForbiddenForOtherTenant(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryStore())
	created, err := svc.Create(ctx, "brand-a", CreateRestaurantRequest{
		Name: "A", Region: "eu",
		Location: Location{City: "Rome", Country: "Italy"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Get(ctx, "brand-b", created.RestaurantID)
	if err != ErrForbidden {
		t.Fatalf("want ErrForbidden got %v", err)
	}
	_, err = svc.Patch(ctx, "brand-b", created.RestaurantID, PatchRestaurantRequest{})
	if err != ErrForbidden {
		t.Fatalf("patch want ErrForbidden got %v", err)
	}
}
