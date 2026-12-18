package delivery

import (
	"context"
	"fmt"
	"time"
)

// Service contains delivery business logic.
type Service struct {
	store Repository
}

func NewService(store Repository) *Service {
	return &Service{store: store}
}

// CreateCourier registers an in-house courier.
func (s *Service) CreateCourier(ctx context.Context, req CreateCourierRequest) (*Courier, error) {
	if req.Name == "" || req.Phone == "" || req.RestaurantID == "" {
		return nil, fmt.Errorf("%w: name, phone, and restaurant_id are required", ErrInvalidRequest)
	}
	status := req.Status
	if status == "" {
		status = CourierAvailable
	}
	if err := validateCourierStatus(status); err != nil {
		return nil, err
	}
	id, err := NewCourierID()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	c := &Courier{
		CourierID:    id,
		Name:         req.Name,
		Phone:        req.Phone,
		Status:       status,
		RestaurantID: req.RestaurantID,
		Lat:          req.Lat,
		Lng:          req.Lng,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.store.CreateCourier(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

// ListCouriers lists couriers, optionally filtered by restaurant and status.
func (s *Service) ListCouriers(ctx context.Context, restaurantID, status string) ([]Courier, error) {
	return s.store.ListCouriers(ctx, restaurantID, status)
}

// PatchCourierStatus updates courier availability and optional location.
func (s *Service) PatchCourierStatus(ctx context.Context, courierID string, req PatchCourierStatusRequest) (*Courier, error) {
	if err := validateCourierStatus(req.Status); err != nil {
		return nil, err
	}
	c, err := s.store.GetCourier(ctx, courierID)
	if err != nil {
		return nil, err
	}
	if req.Status == CourierAvailable || req.Status == CourierOffline {
		active, err := s.store.HasActiveDeliveryForCourier(ctx, courierID)
		if err != nil {
			return nil, err
		}
		if active {
			return nil, fmt.Errorf("%w: courier has an active delivery", ErrConflict)
		}
	}
	c.Status = req.Status
	if req.Lat != nil {
		c.Lat = *req.Lat
	}
	if req.Lng != nil {
		c.Lng = *req.Lng
	}
	c.UpdatedAt = time.Now().UTC()
	if err := s.store.UpdateCourier(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

// GetDelivery returns a delivery by id.
func (s *Service) GetDelivery(ctx context.Context, deliveryID string) (*Delivery, error) {
	return s.store.GetDelivery(ctx, deliveryID)
}

func hasCoords(p AddressPoint) bool {
	return p.Lat != 0 || p.Lng != 0
}

// CreateFromOrder builds a delivery for OrderCreated and auto-assigns the nearest
// available courier in zone. Status is assigned (FSM start); DeliveryAssigned outbox.
func (s *Service) CreateFromOrder(ctx context.Context, req CreateDeliveryRequest) (*Delivery, error) {
	if req.OrderID == "" || req.RestaurantID == "" || req.Region == "" {
		return nil, fmt.Errorf("%w: order_id, restaurant_id, and region are required", ErrInvalidRequest)
	}
	if !hasCoords(req.Pickup) || !hasCoords(req.Dropoff) {
		return nil, fmt.Errorf("%w: pickup and dropoff coordinates are required", ErrInvalidRequest)
	}
	if existing, err := s.store.GetDeliveryByOrder(ctx, req.OrderID); err == nil {
		return existing, nil
	} else if err != ErrNotFound {
		return nil, err
	}

	zone := req.ZoneRadiusM
	if zone <= 0 {
		zone = DefaultZoneRadiusM
	}
	id, err := NewDeliveryID(req.Region, req.RestaurantID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	d := &Delivery{
		DeliveryID:   id,
		OrderID:      req.OrderID,
		TenantID:     req.TenantID,
		RestaurantID: req.RestaurantID,
		Region:       req.Region,
		Pickup:       req.Pickup,
		Dropoff:      req.Dropoff,
		ZoneRadiusM:  zone,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	courier, err := s.resolveCourier(ctx, d, "")
	if err != nil {
		return nil, err
	}
	s.applyAssignment(d, courier, StatusAssigned, now)

	env, err := s.assignmentEnvelope(d, "DeliveryAssigned", now)
	if err != nil {
		return nil, err
	}
	if err := s.store.AssignCreateAtomic(ctx, d, courier.CourierID, env, now); err != nil {
		return nil, err
	}
	return d, nil
}

// AssignCourier is a manual override: optional courier_id (empty = auto nearest).
// Only allowed while status is assigned (no FSM rewind). Releases previous courier.
func (s *Service) AssignCourier(ctx context.Context, deliveryID string, courierID string) (*Delivery, error) {
	d, err := s.store.GetDelivery(ctx, deliveryID)
	if err != nil {
		return nil, err
	}
	if d.Status != StatusAssigned {
		return nil, fmt.Errorf("%w: reassignment only allowed from assigned status", ErrConflict)
	}

	prevCourierID := d.CourierID
	courier, err := s.resolveCourier(ctx, d, courierID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	s.applyAssignment(d, courier, StatusAssigned, now)

	env, err := s.assignmentEnvelope(d, "DeliveryAssigned", now)
	if err != nil {
		return nil, err
	}
	if err := s.store.AssignUpdateAtomic(ctx, d, StatusAssigned, courier.CourierID, prevCourierID, env, now); err != nil {
		return nil, err
	}
	return d, nil
}

// CancelByOrder fails an active delivery for a cancelled order and releases the courier.
func (s *Service) CancelByOrder(ctx context.Context, orderID string) (*Delivery, error) {
	d, err := s.store.GetDeliveryByOrder(ctx, orderID)
	if err != nil {
		if err == ErrNotFound {
			return nil, nil
		}
		return nil, err
	}
	if d.Status == StatusDelivered || d.Status == StatusFailed {
		return d, nil
	}
	from := d.Status
	now := time.Now().UTC()
	d.Status = StatusFailed
	d.UpdatedAt = now
	env, err := s.assignmentEnvelope(d, TransitionEventType(StatusFailed), now)
	if err != nil {
		return nil, err
	}
	if err := s.store.UpdateDeliveryWithOutboxIfStatus(ctx, d, env, from); err != nil {
		return nil, err
	}
	if d.CourierID != "" {
		if err := s.store.ReleaseCourierAvailable(ctx, d.CourierID, now); err != nil {
			return nil, err
		}
	}
	return d, nil
}

func (s *Service) applyAssignment(d *Delivery, courier *Courier, status string, now time.Time) {
	courierLoc := GeoPoint{Lat: courier.Lat, Lng: courier.Lng}
	pickup := GeoPoint{Lat: d.Pickup.Lat, Lng: d.Pickup.Lng}
	dropoff := GeoPoint{Lat: d.Dropoff.Lat, Lng: d.Dropoff.Lng}
	d.CourierID = courier.CourierID
	d.Status = status
	d.ETASeconds = CalculateETASeconds(courierLoc, pickup, dropoff)
	d.UpdatedAt = now
}

func (s *Service) assignmentEnvelope(d *Delivery, eventType string, now time.Time) (EventEnvelope, error) {
	eventID, err := NewEventULID()
	if err != nil {
		return EventEnvelope{}, err
	}
	dID := d.DeliveryID
	return EventEnvelope{
		EventID:      eventID,
		EventType:    eventType,
		OccurredAt:   now,
		TenantID:     d.TenantID,
		Region:       d.Region,
		RestaurantID: d.RestaurantID,
		OrderID:      d.OrderID,
		DeliveryID:   &dID,
		Payload: map[string]any{
			"courier_id":  d.CourierID,
			"status":      d.Status,
			"eta_seconds": d.ETASeconds,
		},
	}, nil
}

func (s *Service) resolveCourier(ctx context.Context, d *Delivery, courierID string) (*Courier, error) {
	if courierID != "" {
		c, err := s.store.GetCourier(ctx, courierID)
		if err != nil {
			return nil, err
		}
		if c.Status != CourierAvailable && c.CourierID != d.CourierID {
			return nil, fmt.Errorf("%w: courier is not available", ErrConflict)
		}
		pickup := GeoPoint{Lat: d.Pickup.Lat, Lng: d.Pickup.Lng}
		loc := GeoPoint{Lat: c.Lat, Lng: c.Lng}
		if !WithinZone(pickup, loc, d.ZoneRadiusM) {
			return nil, fmt.Errorf("%w: courier outside delivery zone", ErrInvalidRequest)
		}
		return c, nil
	}
	return s.findNearestAvailable(ctx, d)
}

func (s *Service) findNearestAvailable(ctx context.Context, d *Delivery) (*Courier, error) {
	list, err := s.store.ListCouriers(ctx, d.RestaurantID, CourierAvailable)
	if err != nil {
		return nil, err
	}
	pickup := GeoPoint{Lat: d.Pickup.Lat, Lng: d.Pickup.Lng}
	var best *Courier
	bestDist := 0.0
	for i := range list {
		c := list[i]
		loc := GeoPoint{Lat: c.Lat, Lng: c.Lng}
		if !WithinZone(pickup, loc, d.ZoneRadiusM) {
			continue
		}
		dist := HaversineMeters(pickup, loc)
		if best == nil || dist < bestDist {
			cp := c
			best = &cp
			bestDist = dist
		}
	}
	if best == nil {
		return nil, ErrNoCourier
	}
	return best, nil
}

// Transition advances delivery FSM with status CAS and publishes the matching event.
func (s *Service) Transition(ctx context.Context, deliveryID, toStatus string) (*Delivery, error) {
	if err := validateStatus(toStatus); err != nil {
		return nil, err
	}
	d, err := s.store.GetDelivery(ctx, deliveryID)
	if err != nil {
		return nil, err
	}
	from := d.Status
	if !CanTransition(from, toStatus) {
		return nil, fmt.Errorf("%w: cannot go from %s to %s", ErrConflict, from, toStatus)
	}
	now := time.Now().UTC()
	d.Status = toStatus
	d.UpdatedAt = now

	env, err := s.assignmentEnvelope(d, TransitionEventType(toStatus), now)
	if err != nil {
		return nil, err
	}
	if err := s.store.UpdateDeliveryWithOutboxIfStatus(ctx, d, env, from); err != nil {
		return nil, err
	}

	if (toStatus == StatusDelivered || toStatus == StatusFailed) && d.CourierID != "" {
		if err := s.store.ReleaseCourierAvailable(ctx, d.CourierID, now); err != nil {
			return nil, err
		}
	}
	return d, nil
}
