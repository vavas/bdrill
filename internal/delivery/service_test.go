package delivery

import (
	"context"
	"strings"
	"testing"
	"time"
)

const testRST = "rst_eu_01ARZ3NDEKTSV4RRFFQ69G5FAV"

func TestDeliveryIDEmbedsRestaurant(t *testing.T) {
	id, err := NewDeliveryID("eu", testRST)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(id, "del_eu_"+testRST+"_") {
		t.Fatalf("id=%s", id)
	}
	region, rst, ulidPart, err := ParseDeliveryID(id)
	if err != nil {
		t.Fatal(err)
	}
	if region != "eu" || rst != testRST || len(ulidPart) != 26 {
		t.Fatalf("region=%s rst=%s ulid=%s", region, rst, ulidPart)
	}
}

func TestETACalculation(t *testing.T) {
	courier := GeoPoint{Lat: 52.5200, Lng: 13.4050} // Berlin center
	pickup := GeoPoint{Lat: 52.5205, Lng: 13.4055}  // ~70m away
	dropoff := GeoPoint{Lat: 52.5300, Lng: 13.4200} // ~1.5km from pickup

	eta := CalculateETASeconds(courier, pickup, dropoff)
	if eta < 60 {
		t.Fatalf("eta too small: %d", eta)
	}
	// ~1.6km at 25 km/h ≈ 230s
	if eta > 3600 {
		t.Fatalf("eta unrealistically large: %d", eta)
	}

	zero := CalculateETASeconds(pickup, pickup, pickup)
	if zero != 0 {
		t.Fatalf("zero distance eta=%d", zero)
	}
}

func TestHaversineAndZone(t *testing.T) {
	center := GeoPoint{Lat: 48.8566, Lng: 2.3522}
	near := GeoPoint{Lat: 48.8570, Lng: 2.3530}
	far := GeoPoint{Lat: 49.5, Lng: 2.5}
	if !WithinZone(center, near, 500) {
		t.Fatal("near point should be in zone")
	}
	if WithinZone(center, far, 5000) {
		t.Fatal("far point should be outside 5km zone")
	}
}

func TestCourierAssignmentNearestInZone(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)

	near, err := svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "brand-acme", Name: "Near", Phone: "+100", RestaurantID: testRST,
		Lat: 52.5201, Lng: 13.4051,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "brand-acme", Name: "Far", Phone: "+200", RestaurantID: testRST,
		Lat: 52.5400, Lng: 13.4500,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "brand-acme", Name: "Outside", Phone: "+300", RestaurantID: testRST,
		Lat: 53.0, Lng: 14.0, // outside default 15km? actually ~60km — outside
	})
	if err != nil {
		t.Fatal(err)
	}

	d, err := svc.CreateFromOrder(ctx, CreateDeliveryRequest{
		OrderID:      "ord_eu_" + testRST + "_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		TenantID:     "brand-acme",
		RestaurantID: testRST,
		Region:       "eu",
		Pickup:       AddressPoint{Address: "Rest", Lat: 52.5200, Lng: 13.4050},
		Dropoff:      AddressPoint{Address: "Cust", Lat: 52.5250, Lng: 13.4100},
		ZoneRadiusM:  5000,
		AutoAssign:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.CourierID != near.CourierID {
		t.Fatalf("want nearest %s got %s", near.CourierID, d.CourierID)
	}
	if d.Status != StatusAssigned {
		t.Fatalf("status=%s want assigned", d.Status)
	}
	if d.ETASeconds <= 0 {
		t.Fatal("eta should be set")
	}
	if store.OutboxLen() != 1 {
		t.Fatalf("outbox=%d", store.OutboxLen())
	}
	row := store.outbox[0]
	if row.EventType != "DeliveryAssigned" || row.PartitionKey != testRST || row.Topic != "delivery.events" {
		t.Fatalf("outbox row=%+v", row)
	}

	busy, err := svc.ListCouriers(ctx, "brand-acme", testRST, CourierBusy)
	if err != nil || len(busy) != 1 || busy[0].CourierID != near.CourierID {
		t.Fatalf("busy=%v err=%v", busy, err)
	}
}

func TestStateTransitions(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	svc := NewService(store)

	courier, err := svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "brand-acme", Name: "C1", Phone: "+1", RestaurantID: testRST, Lat: 52.52, Lng: 13.40,
	})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	id, err := NewDeliveryID("eu", testRST)
	if err != nil {
		t.Fatal(err)
	}
	d := &Delivery{
		DeliveryID:   id,
		OrderID:      "ord_eu_" + testRST + "_01BX5ZZKBKACTAV9WEVGEMMVRZ",
		TenantID:     "brand-acme",
		RestaurantID: testRST,
		Region:       "eu",
		CourierID:    courier.CourierID,
		Status:       StatusAssigned,
		Pickup:       AddressPoint{Lat: 52.52, Lng: 13.40},
		Dropoff:      AddressPoint{Lat: 52.53, Lng: 13.41},
		ZoneRadiusM:  DefaultZoneRadiusM,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	env, err := svc.assignmentEnvelope(d, "DeliveryAssigned", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateDeliveryWithOutbox(ctx, d, env); err != nil {
		t.Fatal(err)
	}

	for _, step := range []string{StatusPickedUp, StatusOutForDelivery, StatusDelivered} {
		got, err := svc.Transition(ctx, id, step)
		if err != nil {
			t.Fatalf("transition to %s: %v", step, err)
		}
		if got.Status != step {
			t.Fatalf("want %s got %s", step, got.Status)
		}
	}

	if _, err := svc.Transition(ctx, id, StatusPickedUp); err == nil {
		t.Fatal("expected conflict from delivered")
	}

	c, err := svc.GetDelivery(ctx, id) // re-check via store
	_ = c
	freed, err := store.GetCourier(ctx, courier.CourierID)
	if err != nil {
		t.Fatal(err)
	}
	if freed.Status != CourierAvailable {
		t.Fatalf("courier should be available after delivered, got %s", freed.Status)
	}
}

func TestManualAssignOverride(t *testing.T) {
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

	now := time.Now().UTC()
	id, _ := NewDeliveryID("eu", testRST)
	d := &Delivery{
		DeliveryID: id, OrderID: "ord_manual_1", TenantID: "t", RestaurantID: testRST, Region: "eu",
		Status: StatusAssigned, Pickup: AddressPoint{Lat: 52.52, Lng: 13.405},
		Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41}, ZoneRadiusM: 5000,
		CreatedAt: now, UpdatedAt: now,
	}
	env, _ := svc.assignmentEnvelope(d, "DeliveryCreated", now)
	_ = store.CreateDeliveryWithOutbox(ctx, d, env)

	got, err := svc.AssignCourier(ctx, id, c2.CourierID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CourierID != c2.CourierID || got.Status != StatusAssigned {
		t.Fatalf("got=%+v", got)
	}
	_ = c1
}
