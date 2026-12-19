package order

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCreateIdempotencyReplaysOriginalResponse(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	idem := NewMemoryIdempotency()
	svc := NewService(store, idem, StubMenuClient{}, StubPricingClient{})

	key, err := NewEventULID()
	if err != nil {
		t.Fatal(err)
	}
	req := CreateOrderRequest{
		RestaurantID: "1001",
		Region:       "eu",
		Fulfillment:  "pickup",
		Items:        []OrderItem{{MenuItemID: "m1", Quantity: 2}},
	}

	first, err := svc.Create(ctx, key, "brand-acme", "user-1", req)
	if err != nil {
		t.Fatal(err)
	}
	if first.Cached || first.StatusCode != 201 || first.Order == nil {
		t.Fatalf("first create: %+v", first)
	}
	if store.OutboxLen() != 1 {
		t.Fatalf("expected 1 outbox row, got %d", store.OutboxLen())
	}

	second, err := svc.Create(ctx, key, "brand-acme", "user-1", req)
	if err != nil {
		t.Fatal(err)
	}
	if !second.Cached || second.StatusCode != 201 {
		t.Fatalf("second create should replay: %+v", second)
	}
	if store.OutboxLen() != 1 {
		t.Fatalf("replay must not create duplicate outbox, got %d", store.OutboxLen())
	}

	var replayed Order
	if err := json.Unmarshal(second.Body, &replayed); err != nil {
		t.Fatal(err)
	}
	if replayed.OrderID != first.Order.OrderID {
		t.Fatalf("replay order_id %s != %s", replayed.OrderID, first.Order.OrderID)
	}
}

func TestCreateRejectsNonULIDIdempotencyKey(t *testing.T) {
	svc := NewService(NewMemoryStore(), NewMemoryIdempotency(), StubMenuClient{}, StubPricingClient{})
	_, err := svc.Create(context.Background(), "not-a-ulid", "t", "u", CreateOrderRequest{
		RestaurantID: "1",
		Region:       "eu",
		Fulfillment:  "pickup",
		Items:        []OrderItem{{MenuItemID: "m1", Quantity: 1}},
	})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestTransitionWritesOutbox(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store, NewMemoryIdempotency(), StubMenuClient{}, StubPricingClient{})
	key, _ := NewEventULID()
	created, err := svc.Create(ctx, key, "t", "u", CreateOrderRequest{
		RestaurantID: "1",
		Region:       "eu",
		Fulfillment:  "delivery",
		Items:        []OrderItem{{MenuItemID: "pizza", Quantity: 1}},
		Pickup:       &Dropoff{Lat: 52.52, Lng: 13.40},
		Dropoff:      &Dropoff{Lat: 52.53, Lng: 13.41},
	})
	if err != nil {
		t.Fatal(err)
	}
	o, err := svc.Transition(ctx, created.Order.OrderID, StatusConfirmed, "t")
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != StatusConfirmed {
		t.Fatalf("status=%s", o.Status)
	}
	if store.OutboxLen() != 2 {
		t.Fatalf("outbox=%d want 2", store.OutboxLen())
	}
	_, err = svc.Transition(ctx, created.Order.OrderID, StatusReady, "t")
	if err == nil {
		t.Fatal("skip preparing should fail")
	}
}

func TestCreateDeliveryRequiresCoords(t *testing.T) {
	svc := NewService(NewMemoryStore(), NewMemoryIdempotency(), StubMenuClient{}, StubPricingClient{})
	key, _ := NewEventULID()
	_, err := svc.Create(context.Background(), key, "t", "u", CreateOrderRequest{
		RestaurantID: "1",
		Region:       "eu",
		Fulfillment:  "delivery",
		Items:        []OrderItem{{MenuItemID: "pizza", Quantity: 1}},
	})
	if err == nil {
		t.Fatal("delivery without coords should fail")
	}
}

func TestCreatePersistsPickup(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store, NewMemoryIdempotency(), StubMenuClient{}, StubPricingClient{})
	key, _ := NewEventULID()
	created, err := svc.Create(ctx, key, "t", "u", CreateOrderRequest{
		RestaurantID: "1",
		Region:       "eu",
		Fulfillment:  "delivery",
		Items:        []OrderItem{{MenuItemID: "pizza", Quantity: 1}},
		Pickup:       &Dropoff{Lat: 52.52, Lng: 13.40},
		Dropoff:      &Dropoff{Lat: 52.53, Lng: 13.41},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(ctx, created.Order.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Pickup == nil || got.Pickup.Lat != 52.52 {
		t.Fatalf("pickup not persisted: %+v", got.Pickup)
	}
}
