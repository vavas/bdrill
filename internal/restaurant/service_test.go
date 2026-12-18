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
	region, _, err := ParseRestaurantID(created.RestaurantID)
	if err != nil || region != "eu" {
		t.Fatalf("id parse: %v %s", err, created.RestaurantID)
	}

	got, err := svc.Get(ctx, created.RestaurantID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Pizza Roma" {
		t.Fatalf("name=%s", got.Name)
	}

	list, err := svc.List(ctx, "eu", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("list len=%d", len(list))
	}

	empty, err := svc.List(ctx, "asia", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("asia list=%d", len(empty))
	}

	inactive := StatusInactive
	updated, err := svc.Patch(ctx, created.RestaurantID, PatchRestaurantRequest{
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
	if store.outbox[0].EventType != "RestaurantCreated" || store.outbox[0].PartitionKey != "eu" {
		t.Fatalf("created event=%+v", store.outbox[0])
	}
	if store.outbox[1].EventType != "RestaurantUpdated" {
		t.Fatalf("updated event=%+v", store.outbox[1])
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
