package restaurant

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Service holds restaurant business logic.
type Service struct {
	store Repository
}

func NewService(store Repository) *Service {
	return &Service{store: store}
}

func (s *Service) Create(ctx context.Context, tenantID string, req CreateRestaurantRequest) (*Restaurant, error) {
	if strings.TrimSpace(tenantID) == "" {
		return nil, fmt.Errorf("%w: tenant_id is required", ErrInvalidRequest)
	}
	if strings.TrimSpace(req.Name) == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalidRequest)
	}
	region := strings.TrimSpace(strings.ToLower(req.Region))
	if region == "" {
		return nil, fmt.Errorf("%w: region is required", ErrInvalidRequest)
	}
	status := req.Status
	if status == "" {
		status = StatusActive
	}
	if status != StatusActive && status != StatusInactive {
		return nil, fmt.Errorf("%w: status must be active or inactive", ErrInvalidRequest)
	}
	if strings.TrimSpace(req.Location.City) == "" || strings.TrimSpace(req.Location.Country) == "" {
		return nil, fmt.Errorf("%w: location.city and location.country are required", ErrInvalidRequest)
	}

	id, err := NewRestaurantID(region)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	r := &Restaurant{
		RestaurantID: id,
		TenantID:     tenantID,
		Name:         strings.TrimSpace(req.Name),
		Region:       region,
		Status:       status,
		Cuisines:     req.Cuisines,
		Timezone:     req.Timezone,
		CountryCode:  strings.ToUpper(strings.TrimSpace(req.CountryCode)),
		Location:     req.Location,
		Hours:        req.Hours,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if r.Cuisines == nil {
		r.Cuisines = []string{}
	}
	if r.Hours == nil {
		r.Hours = []OpeningHours{}
	}

	eventID, err := newEventULID()
	if err != nil {
		return nil, err
	}
	env := EventEnvelope{
		EventID:      eventID,
		EventType:    "RestaurantCreated",
		OccurredAt:   now,
		TenantID:     tenantID,
		Region:       region,
		RestaurantID: id,
		Payload: map[string]any{
			"name":     r.Name,
			"status":   r.Status,
			"city":     r.Location.City,
			"cuisines": r.Cuisines,
		},
	}
	if err := s.store.CreateWithOutbox(ctx, r, env); err != nil {
		return nil, err
	}
	return r, nil
}

func (s *Service) Get(ctx context.Context, tenantID, restaurantID string) (*Restaurant, error) {
	if strings.TrimSpace(tenantID) == "" {
		return nil, fmt.Errorf("%w: tenant_id is required", ErrInvalidRequest)
	}
	r, err := s.store.Get(ctx, restaurantID)
	if err != nil {
		return nil, err
	}
	if r.TenantID != tenantID {
		return nil, ErrForbidden
	}
	return r, nil
}

func (s *Service) List(ctx context.Context, tenantID, region, city, cuisine string) ([]Restaurant, error) {
	if strings.TrimSpace(tenantID) == "" {
		return nil, fmt.Errorf("%w: tenant_id is required", ErrInvalidRequest)
	}
	return s.store.List(ctx, tenantID, strings.ToLower(strings.TrimSpace(region)), strings.TrimSpace(city), strings.TrimSpace(cuisine))
}

func (s *Service) Patch(ctx context.Context, tenantID, restaurantID string, req PatchRestaurantRequest) (*Restaurant, error) {
	if strings.TrimSpace(tenantID) == "" {
		return nil, fmt.Errorf("%w: tenant_id is required", ErrInvalidRequest)
	}
	cur, err := s.store.Get(ctx, restaurantID)
	if err != nil {
		return nil, err
	}
	if cur.TenantID != tenantID {
		return nil, ErrForbidden
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, fmt.Errorf("%w: name cannot be empty", ErrInvalidRequest)
		}
		cur.Name = name
	}
	if req.Status != nil {
		if *req.Status != StatusActive && *req.Status != StatusInactive {
			return nil, fmt.Errorf("%w: status must be active or inactive", ErrInvalidRequest)
		}
		cur.Status = *req.Status
	}
	if req.Cuisines != nil {
		cur.Cuisines = req.Cuisines
	}
	if req.Location != nil {
		cur.Location = *req.Location
	}
	if req.Hours != nil {
		cur.Hours = req.Hours
	}
	if req.Timezone != nil {
		cur.Timezone = *req.Timezone
	}
	cur.UpdatedAt = time.Now().UTC()

	eventID, err := newEventULID()
	if err != nil {
		return nil, err
	}
	env := EventEnvelope{
		EventID:      eventID,
		EventType:    "RestaurantUpdated",
		OccurredAt:   cur.UpdatedAt,
		TenantID:     cur.TenantID,
		Region:       cur.Region,
		RestaurantID: cur.RestaurantID,
		Payload: map[string]any{
			"name":   cur.Name,
			"status": cur.Status,
			"city":   cur.Location.City,
		},
	}
	if err := s.store.UpdateWithOutbox(ctx, cur, env); err != nil {
		return nil, err
	}
	return cur, nil
}
