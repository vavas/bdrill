package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

func TestCancelledParkedOrderIsNotAssignedOnRetry(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	req := CreateDeliveryRequest{
		OrderID: "ord_cancel_race", TenantID: "brand-acme", RestaurantID: testRST, Region: "eu",
		Pickup: AddressPoint{Lat: 52.52, Lng: 13.405}, Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41},
	}
	if err := svc.ParkPendingAssignment(ctx, req); err != nil {
		t.Fatal(err)
	}
	stale, err := store.ListPendingAssignments(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CancelByOrder(ctx, req.OrderID); err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "brand-acme", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.5201, Lng: 13.4051,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateFromOrder(ctx, stale[0]); !errors.Is(err, ErrOrderCancelled) {
		t.Fatalf("stale retry want cancelled got %v", err)
	}
	if err := svc.RetryPendingAssignments(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetDeliveryByOrder(ctx, req.OrderID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cancelled order was assigned: %v", err)
	}
}

func TestRetryRejectsCancelledActiveDelivery(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	courier, err := svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "brand-acme", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.5201, Lng: 13.4051,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := CreateDeliveryRequest{
		OrderID: "ord_cancel_active", TenantID: "brand-acme", RestaurantID: testRST, Region: "eu",
		Pickup: AddressPoint{Lat: 52.52, Lng: 13.405}, Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41},
	}
	d, err := svc.CreateFromOrder(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != StatusAssigned {
		t.Fatalf("status=%s", d.Status)
	}
	// Assignment committed, then the order was cancelled, but compensation never ran.
	if err := store.MarkOrderCancelled(ctx, req.OrderID); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertPendingAssignment(ctx, req); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateFromOrder(ctx, req); !errors.Is(err, ErrOrderCancelled) {
		t.Fatalf("retry want cancelled got %v", err)
	}
	got, err := store.GetDeliveryByOrder(ctx, req.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusFailed {
		t.Fatalf("cancelled active delivery stayed %s", got.Status)
	}
	freed, err := store.GetCourier(ctx, courier.CourierID)
	if err != nil {
		t.Fatal(err)
	}
	if freed.Status != CourierAvailable {
		t.Fatalf("courier=%s", freed.Status)
	}
	if err := svc.RetryPendingAssignments(ctx); err != nil {
		t.Fatal(err)
	}
	again, err := store.GetDelivery(ctx, d.DeliveryID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Status != StatusFailed {
		t.Fatalf("retry reactivated delivery: %s", again.Status)
	}
}

type conflictOnceTerminateStore struct {
	*MemoryStore
	conflicts int
}

func (c *conflictOnceTerminateStore) TerminateAndRelease(ctx context.Context, d *Delivery, env EventEnvelope, fromStatus string, now time.Time) error {
	if c.conflicts == 0 {
		c.conflicts++
		cur, err := c.GetDelivery(ctx, d.DeliveryID)
		if err != nil {
			return err
		}
		cur.Status = StatusPickedUp
		cur.UpdatedAt = now
		if err := c.UpdateDeliveryWithOutboxIfStatus(ctx, cur, env, fromStatus); err != nil {
			return err
		}
		return ErrConflict
	}
	return c.MemoryStore.TerminateAndRelease(ctx, d, env, fromStatus, now)
}

func TestCancelledDeliveryRetrySurvivesCancelConflict(t *testing.T) {
	ctx := context.Background()
	inner := NewMemoryStore()
	store := &conflictOnceTerminateStore{MemoryStore: inner}
	svc := NewService(store)
	courier, err := svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "brand-acme", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.5201, Lng: 13.4051,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := CreateDeliveryRequest{
		OrderID: "ord_cancel_conflict", TenantID: "brand-acme", RestaurantID: testRST, Region: "eu",
		Pickup: AddressPoint{Lat: 52.52, Lng: 13.405}, Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41},
	}
	d, err := svc.CreateFromOrder(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MarkOrderCancelled(ctx, req.OrderID); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertPendingAssignment(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := svc.RetryPendingAssignments(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := inner.GetDelivery(ctx, d.DeliveryID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusFailed {
		t.Fatalf("cancelled delivery stayed %s", got.Status)
	}
	freed, err := inner.GetCourier(ctx, courier.CourierID)
	if err != nil {
		t.Fatal(err)
	}
	if freed.Status != CourierAvailable {
		t.Fatalf("courier=%s", freed.Status)
	}
	pending, err := inner.ListPendingAssignments(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending leftover=%v", pending)
	}
}

func TestRetryPendingAssignmentsSkipsBlockedBatch(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)
	const blockedRST = "rst_eu_01BX5ZZKBKACTAV9WEVGEMMVRZ"
	for i := 0; i < 50; i++ {
		req := CreateDeliveryRequest{
			OrderID: fmt.Sprintf("ord_blocked_%02d", i), TenantID: "brand-acme", RestaurantID: blockedRST, Region: "eu",
			Pickup: AddressPoint{Lat: 52.52, Lng: 13.405}, Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41},
		}
		if err := svc.ParkPendingAssignment(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	ready := CreateDeliveryRequest{
		OrderID: "ord_ready_51", TenantID: "brand-acme", RestaurantID: testRST, Region: "eu",
		Pickup: AddressPoint{Lat: 52.52, Lng: 13.405}, Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41},
	}
	if err := svc.ParkPendingAssignment(ctx, ready); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "brand-acme", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.5201, Lng: 13.4051,
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.RetryPendingAssignments(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := store.GetDeliveryByOrder(ctx, ready.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != StatusAssigned {
		t.Fatalf("status=%s", d.Status)
	}
	pending, err := store.ListPendingAssignments(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 50 {
		t.Fatalf("blocked pending=%d", len(pending))
	}
}

type failDeleteStore struct {
	*MemoryStore
	err error
}

func (f *failDeleteStore) DeletePendingAssignment(ctx context.Context, orderID string) error {
	if f.err != nil {
		return f.err
	}
	return f.MemoryStore.DeletePendingAssignment(ctx, orderID)
}

func TestCancelByOrderSurfacesPendingDeleteFailure(t *testing.T) {
	ctx := context.Background()
	inner := NewMemoryStore()
	store := &failDeleteStore{MemoryStore: inner, err: errors.New("delete pending failed")}
	svc := NewService(store)
	req := CreateDeliveryRequest{
		OrderID: "ord_cancel_delete", TenantID: "brand-acme", RestaurantID: testRST, Region: "eu",
		Pickup: AddressPoint{Lat: 52.52, Lng: 13.405}, Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41},
	}
	if err := svc.ParkPendingAssignment(ctx, req); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CancelByOrder(ctx, req.OrderID); err == nil {
		t.Fatal("expected pending delete failure")
	}
	_, err := svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "brand-acme", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.5201, Lng: 13.4051,
	})
	if err != nil {
		t.Fatal(err)
	}
	store.err = nil
	if err := svc.RetryPendingAssignments(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := inner.GetDeliveryByOrder(ctx, req.OrderID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cancelled order assigned after delete failure: %v", err)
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
	if !permanentKafkaError(ErrOrderCancelled) {
		t.Fatal("cancelled order should commit")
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
