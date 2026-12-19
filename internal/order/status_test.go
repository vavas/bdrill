package order

import "testing"

func TestCanTransitionHappyPath(t *testing.T) {
	path := []string{
		StatusPlaced,
		StatusConfirmed,
		StatusPreparing,
		StatusReady,
		StatusOutForDelivery,
		StatusDelivered,
	}
	for i := 0; i < len(path)-1; i++ {
		if !CanTransition(path[i], path[i+1]) {
			t.Fatalf("expected %s → %s", path[i], path[i+1])
		}
	}
}

func TestCanTransitionCancelFromEarlyStates(t *testing.T) {
	for _, from := range []string{StatusPlaced, StatusConfirmed, StatusPreparing, StatusReady} {
		if !CanTransition(from, StatusCancelled) {
			t.Fatalf("expected cancel from %s", from)
		}
	}
	if CanTransition(StatusOutForDelivery, StatusCancelled) {
		t.Fatal("customer/payment cancel after out_for_delivery should be forbidden")
	}
	if !CanFailFromDelivery(StatusOutForDelivery) {
		t.Fatal("DeliveryFailed should cancel from out_for_delivery")
	}
	if CanTransition(StatusDelivered, StatusCancelled) {
		t.Fatal("cancel from delivered should be forbidden")
	}
}

func TestCanTransitionIllegalSkips(t *testing.T) {
	illegal := [][2]string{
		{StatusPlaced, StatusPreparing},
		{StatusPlaced, StatusReady},
		{StatusPlaced, StatusDelivered},
		{StatusConfirmed, StatusReady},
		{StatusReady, StatusDelivered},
		{StatusCancelled, StatusPlaced},
		{StatusDelivered, StatusPreparing},
	}
	for _, pair := range illegal {
		if CanTransition(pair[0], pair[1]) {
			t.Fatalf("unexpected allow %s → %s", pair[0], pair[1])
		}
	}
}

func TestTransitionEventType(t *testing.T) {
	if TransitionEventType(StatusReady) != "OrderReady" {
		t.Fatalf("got %s", TransitionEventType(StatusReady))
	}
	if TransitionEventType(StatusCancelled) != "OrderCancelled" {
		t.Fatalf("got %s", TransitionEventType(StatusCancelled))
	}
}

func TestNewOrderIDEmbedsRegionAndRestaurant(t *testing.T) {
	id, err := NewOrderID("eu", "1268213655063093248")
	if err != nil {
		t.Fatal(err)
	}
	region, rst, ulidPart, err := ParseOrderID(id)
	if err != nil {
		t.Fatal(err)
	}
	if region != "eu" || rst != "1268213655063093248" {
		t.Fatalf("parsed %s %s from %s", region, rst, id)
	}
	if err := ValidateULID(ulidPart); err != nil {
		t.Fatal(err)
	}
}
