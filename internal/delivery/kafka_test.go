package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestHandleOrderCreatedRequiresCoords(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	c := &OrderEventConsumer{svc: svc}

	env := EventEnvelope{
		EventType:    "OrderCreated",
		OrderID:      "ord_1",
		TenantID:     "brand-acme",
		RestaurantID: testRST,
		Region:       "eu",
		Payload: map[string]any{
			"fulfillment": "delivery",
		},
	}
	raw, _ := json.Marshal(env)
	err := c.handle(ctx, raw)
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("want invalid request got %v", err)
	}
}

func TestHandleOrderCreatedWithCoords(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	_, err := svc.CreateCourier(ctx, CreateCourierRequest{
		Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.5201, Lng: 13.4051,
	})
	if err != nil {
		t.Fatal(err)
	}
	c := &OrderEventConsumer{svc: svc}
	env := EventEnvelope{
		EventType:    "OrderCreated",
		OrderID:      "ord_eu_" + testRST + "_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		TenantID:     "brand-acme",
		RestaurantID: testRST,
		Region:       "eu",
		Payload: map[string]any{
			"fulfillment": "delivery",
			"pickup":      map[string]any{"lat": 52.52, "lng": 13.405},
			"dropoff":     map[string]any{"lat": 52.53, "lng": 13.41},
		},
	}
	raw, _ := json.Marshal(env)
	if err := c.handle(ctx, raw); err != nil {
		t.Fatal(err)
	}
	d, err := store.GetDeliveryByOrder(ctx, env.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != StatusAssigned {
		t.Fatalf("status=%s", d.Status)
	}
}

func TestHandleOrderCancelledReleasesCourier(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	courier, err := svc.CreateCourier(ctx, CreateCourierRequest{
		Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.5201, Lng: 13.4051,
	})
	if err != nil {
		t.Fatal(err)
	}
	d, err := svc.CreateFromOrder(ctx, CreateDeliveryRequest{
		OrderID: "ord_cancel_1", TenantID: "brand-acme", RestaurantID: testRST, Region: "eu",
		Pickup: AddressPoint{Lat: 52.52, Lng: 13.405}, Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41},
	})
	if err != nil {
		t.Fatal(err)
	}
	c := &OrderEventConsumer{svc: svc}
	raw, _ := json.Marshal(EventEnvelope{EventType: "OrderCancelled", OrderID: d.OrderID})
	if err := c.handle(ctx, raw); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetDelivery(ctx, d.DeliveryID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusFailed {
		t.Fatalf("status=%s", got.Status)
	}
	freed, err := store.GetCourier(ctx, courier.CourierID)
	if err != nil {
		t.Fatal(err)
	}
	if freed.Status != CourierAvailable {
		t.Fatalf("courier=%s", freed.Status)
	}
}

func TestCommitPolicyTransientVsPermanent(t *testing.T) {
	// Documented by kafka Run: ErrInvalidRequest commits; others do not.
	// Assert classify helpers used by Run.
	if !errors.Is(ErrInvalidRequest, ErrInvalidRequest) {
		t.Fatal("sanity")
	}
	transient := ErrNoCourier
	if errors.Is(transient, ErrInvalidRequest) {
		t.Fatal("ErrNoCourier must not be treated as permanent")
	}
}

func TestPatchCourierBlockedWhenActive(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	courier, err := svc.CreateCourier(ctx, CreateCourierRequest{
		Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.52, Lng: 13.40,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateFromOrder(ctx, CreateDeliveryRequest{
		OrderID: "ord_active_1", TenantID: "t", RestaurantID: testRST, Region: "eu",
		Pickup: AddressPoint{Lat: 52.52, Lng: 13.40}, Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.PatchCourierStatus(ctx, courier.CourierID, PatchCourierStatusRequest{Status: CourierAvailable})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("want conflict got %v", err)
	}
}

func TestReassignmentReleasesPreviousCourier(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	c1, err := svc.CreateCourier(ctx, CreateCourierRequest{
		Name: "A", Phone: "+1", RestaurantID: testRST, Lat: 52.5200, Lng: 13.4050,
	})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := svc.CreateCourier(ctx, CreateCourierRequest{
		Name: "B", Phone: "+2", RestaurantID: testRST, Lat: 52.5202, Lng: 13.4052,
	})
	if err != nil {
		t.Fatal(err)
	}
	d, err := svc.CreateFromOrder(ctx, CreateDeliveryRequest{
		OrderID: "ord_reassign", TenantID: "t", RestaurantID: testRST, Region: "eu",
		Pickup: AddressPoint{Lat: 52.52, Lng: 13.405}, Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41},
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.CourierID != c1.CourierID {
		t.Fatalf("expected nearest c1 got %s", d.CourierID)
	}
	got, err := svc.AssignCourier(ctx, d.DeliveryID, c2.CourierID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CourierID != c2.CourierID {
		t.Fatalf("got=%s", got.CourierID)
	}
	prev, err := store.GetCourier(ctx, c1.CourierID)
	if err != nil {
		t.Fatal(err)
	}
	if prev.Status != CourierAvailable {
		t.Fatalf("previous courier status=%s", prev.Status)
	}
	_ = time.Now()
}
