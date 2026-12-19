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
		TenantID: "brand-acme", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.5201, Lng: 13.4051,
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

func TestHandleOrderCreatedParksWhenNoCourier(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	c := &OrderEventConsumer{svc: svc}
	env := EventEnvelope{
		EventType:    "OrderCreated",
		OrderID:      "ord_pending",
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
	pending, err := store.ListPendingAssignments(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].OrderID != "ord_pending" {
		t.Fatalf("pending=%v", pending)
	}
	_, err = svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "brand-acme", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.5201, Lng: 13.4051,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RetryPendingAssignments(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := store.GetDeliveryByOrder(ctx, "ord_pending")
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != StatusAssigned {
		t.Fatalf("status=%s", d.Status)
	}
	left, err := store.ListPendingAssignments(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("pending leftover=%v", left)
	}
}

func TestCancelPendingAssignment(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	c := &OrderEventConsumer{svc: svc}
	raw, _ := json.Marshal(EventEnvelope{
		EventType:    "OrderCreated",
		OrderID:      "ord_cancel_pending",
		TenantID:     "brand-acme",
		RestaurantID: testRST,
		Region:       "eu",
		Payload: map[string]any{
			"fulfillment": "delivery",
			"pickup":      map[string]any{"lat": 52.52, "lng": 13.405},
			"dropoff":     map[string]any{"lat": 52.53, "lng": 13.41},
		},
	})
	if err := c.handle(ctx, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CancelByOrder(ctx, "ord_cancel_pending"); err != nil {
		t.Fatal(err)
	}
	pending, err := store.ListPendingAssignments(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("cancelled order still pending: %v", pending)
	}
}

func TestHealDoesNotReactivateOfflineCourier(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	courier, err := svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "t", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.52, Lng: 13.40,
	})
	if err != nil {
		t.Fatal(err)
	}
	d, err := svc.CreateFromOrder(ctx, CreateDeliveryRequest{
		OrderID: "ord_offline", TenantID: "t", RestaurantID: testRST, Region: "eu",
		Pickup: AddressPoint{Lat: 52.52, Lng: 13.40}, Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CancelByOrder(ctx, d.OrderID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PatchCourierStatus(ctx, courier.CourierID, PatchCourierStatusRequest{Status: CourierOffline}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CancelByOrder(ctx, d.OrderID); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetCourier(ctx, courier.CourierID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != CourierOffline {
		t.Fatalf("offline courier reactivated: %s", got.Status)
	}
}

func TestHandleOrderCancelledReleasesCourier(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	courier, err := svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "brand-acme", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.5201, Lng: 13.4051,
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
	if !permanentKafkaError(nil) {
		t.Fatal("success should commit")
	}
	if !permanentKafkaError(ErrInvalidRequest) {
		t.Fatal("invalid request should commit")
	}
	if permanentKafkaError(ErrNoCourier) {
		t.Fatal("ErrNoCourier is parked by the handler, not treated as a poison pill")
	}
	if permanentKafkaError(errors.New("db down")) {
		t.Fatal("transient db errors must retry the same message")
	}
}

func TestPatchCourierBlockedWhenActive(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	courier, err := svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "t", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.52, Lng: 13.40,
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
		TenantID: "t", Name: "A", Phone: "+1", RestaurantID: testRST, Lat: 52.5200, Lng: 13.4050,
	})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "t", Name: "B", Phone: "+2", RestaurantID: testRST, Lat: 52.5202, Lng: 13.4052,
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

func TestHandleOrderCreatedPersistsUserID(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	_, err := svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "brand-acme", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.5201, Lng: 13.4051,
	})
	if err != nil {
		t.Fatal(err)
	}
	c := &OrderEventConsumer{svc: svc}
	env := EventEnvelope{
		EventType:    "OrderCreated",
		OrderID:      "ord_user",
		TenantID:     "brand-acme",
		RestaurantID: testRST,
		Region:       "eu",
		Payload: map[string]any{
			"fulfillment": "delivery",
			"user_id":     "42",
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
	if d.UserID != "42" {
		t.Fatalf("user_id=%s", d.UserID)
	}
}

func TestLateReleaseDoesNotFreeReassignedCourier(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	courier, err := svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "t", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.52, Lng: 13.40,
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := svc.CreateFromOrder(ctx, CreateDeliveryRequest{
		OrderID: "ord_first", TenantID: "t", RestaurantID: testRST, Region: "eu",
		Pickup: AddressPoint{Lat: 52.52, Lng: 13.40}, Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{StatusPickedUp, StatusOutForDelivery, StatusDelivered} {
		if _, err := svc.Transition(ctx, first.DeliveryID, step); err != nil {
			t.Fatal(err)
		}
	}
	second, err := svc.CreateFromOrder(ctx, CreateDeliveryRequest{
		OrderID: "ord_second", TenantID: "t", RestaurantID: testRST, Region: "eu",
		Pickup: AddressPoint{Lat: 52.52, Lng: 13.40}, Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41},
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.CourierID != courier.CourierID {
		t.Fatalf("second courier=%s", second.CourierID)
	}
	if _, err := svc.CancelByOrder(ctx, first.OrderID); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetCourier(ctx, courier.CourierID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != CourierBusy {
		t.Fatalf("late release freed reassigned courier: %s", got.Status)
	}
}

func TestCancelRetryHealsStuckCourier(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	courier, err := svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "t", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.52, Lng: 13.40,
	})
	if err != nil {
		t.Fatal(err)
	}
	d, err := svc.CreateFromOrder(ctx, CreateDeliveryRequest{
		OrderID: "ord_heal", TenantID: "t", RestaurantID: testRST, Region: "eu",
		Pickup: AddressPoint{Lat: 52.52, Lng: 13.40}, Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CancelByOrder(ctx, d.OrderID); err != nil {
		t.Fatal(err)
	}
	stuck := *courier
	stuck.Status = CourierBusy
	if err := store.UpdateCourier(ctx, &stuck); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CancelByOrder(ctx, d.OrderID); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetCourier(ctx, courier.CourierID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != CourierAvailable {
		t.Fatalf("retry should release stuck courier, got %s", got.Status)
	}
}
