package menu

import (
	"context"
	"strings"
	"testing"
)

func TestMenuIDEmbedsRestaurant(t *testing.T) {
	rst := "rst_eu_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	id, err := NewMenuID(rst)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(id, "mnu_"+rst+"_") {
		t.Fatalf("id=%s", id)
	}
	gotRST, ulidPart, err := ParsePrefixedID("mnu", id)
	if err != nil {
		t.Fatal(err)
	}
	if gotRST != rst || len(ulidPart) != 26 {
		t.Fatalf("rst=%s ulid=%s", gotRST, ulidPart)
	}
}

func TestCRUDAndCacheInvalidation(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	cache := NewMemoryMenuCache(0)
	svc := NewService(store, cache)
	rst := "rst_eu_01ARZ3NDEKTSV4RRFFQ69G5FAV"

	menu, err := svc.Create(ctx, "brand-acme", CreateMenuRequest{
		RestaurantID: rst,
		Name:         "Lunch",
		Currency:     "EUR",
		Categories:   []CategoryInput{{Name: "Mains", SortOrder: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.OutboxLen() != 1 || store.outbox[0].PartitionKey != rst {
		t.Fatalf("outbox=%+v", store.outbox)
	}
	if len(menu.Categories) != 1 {
		t.Fatalf("categories=%d", len(menu.Categories))
	}

	// warm cache via list
	list, err := svc.ListByRestaurant(ctx, rst)
	if err != nil || len(list) != 1 {
		t.Fatalf("list=%v err=%v", list, err)
	}
	if cache.Len() != 1 {
		t.Fatalf("cache len=%d", cache.Len())
	}

	item, err := svc.AddItem(ctx, menu.MenuID, AddItemRequest{
		CategoryID: menu.Categories[0].CategoryID,
		Name:       "Pizza",
		UnitPrice:  "12.50",
		Modifiers:  []ModifierInput{{Name: "Extra cheese", PriceDelta: "1.50"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cache.Len() != 0 {
		t.Fatal("cache should invalidate on write")
	}
	if store.OutboxLen() != 2 {
		t.Fatalf("outbox after add=%d", store.OutboxLen())
	}

	stop := true
	patched, err := svc.PatchItem(ctx, menu.MenuID, item.ItemID, PatchItemRequest{
		UnitPrice:  strPtr("13.00"),
		StopListed: &stop,
	})
	if err != nil {
		t.Fatal(err)
	}
	if patched.UnitPrice != "13.00" || patched.Available {
		t.Fatalf("patched=%+v", patched)
	}

	gotItem, err := svc.GetItem(ctx, item.ItemID)
	if err != nil {
		t.Fatal(err)
	}
	if gotItem.Available {
		t.Fatal("stop-listed item must be unavailable")
	}

	if err := svc.DeleteItem(ctx, menu.MenuID, item.ItemID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetItem(ctx, item.ItemID); err != ErrNotFound {
		t.Fatalf("want not found got %v", err)
	}
	if store.OutboxLen() != 4 {
		t.Fatalf("outbox=%d", store.OutboxLen())
	}
}

func strPtr(s string) *string { return &s }
