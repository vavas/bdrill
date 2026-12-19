package pricing

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Service contains pricing business logic.
type Service struct {
	store Repository
}

func NewService(store Repository) *Service {
	return &Service{store: store}
}

// SetPrice creates or replaces the active base price for a menu item.
func (s *Service) SetPrice(ctx context.Context, req SetPriceRequest) (*Price, error) {
	if err := validateRestaurantItem(req.RestaurantID, req.ItemID); err != nil {
		return nil, err
	}
	if _, err := parseAmount(req.BaseAmount); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = "EUR"
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}

	now := time.Now().UTC()
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		id, err := NewPriceID(req.RestaurantID)
		if err != nil {
			return nil, err
		}
		createdAt := now
		// If an active price exists, update it in place (keep price_id stable for GET).
		if existing, err := s.store.FindActivePrice(ctx, req.RestaurantID, req.ItemID); err == nil {
			id = existing.PriceID
			createdAt = existing.CreatedAt
		} else if err != ErrNotFound {
			return nil, err
		}
		p := &Price{
			PriceID:      id,
			RestaurantID: req.RestaurantID,
			ItemID:       req.ItemID,
			BaseAmount:   formatAmount(mustParse(req.BaseAmount)),
			Currency:     currency,
			Active:       active,
			CreatedAt:    createdAt,
			UpdatedAt:    now,
		}
		env, err := s.priceEnvelope(p, "PriceUpdated", now)
		if err != nil {
			return nil, err
		}
		if err := s.store.UpsertPriceWithOutbox(ctx, p, env); err != nil {
			if err == ErrConflict {
				last = err
				continue
			}
			return nil, err
		}
		return p, nil
	}
	return nil, last
}

func (s *Service) GetPrice(ctx context.Context, priceID string) (*Price, error) {
	return s.store.GetPrice(ctx, priceID)
}

func (s *Service) LookupActive(ctx context.Context, restaurantID, itemID string) (*Price, error) {
	if restaurantID == "" || itemID == "" {
		return nil, fmt.Errorf("%w: restaurant_id and item_id are required", ErrInvalidRequest)
	}
	return s.store.FindActivePrice(ctx, restaurantID, itemID)
}

// CreatePromotion registers a time-bounded promo and emits PriceUpdated.
func (s *Service) CreatePromotion(ctx context.Context, req CreatePromoRequest) (*Promotion, error) {
	if err := validateRestaurantItem(req.RestaurantID, req.ItemID); err != nil {
		return nil, err
	}
	if req.PromoAmount == "" && req.DiscountPercent == "" {
		return nil, fmt.Errorf("%w: promo_amount or discount_percent required", ErrInvalidRequest)
	}
	if req.PromoAmount != "" {
		if _, err := parseAmount(req.PromoAmount); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
		}
	}
	if req.DiscountPercent != "" {
		pct, err := parseAmount(req.DiscountPercent)
		if err != nil || pct <= 0 || pct > 100 {
			return nil, fmt.Errorf("%w: discount_percent must be 0-100", ErrInvalidRequest)
		}
	}
	region := strings.ToLower(strings.TrimSpace(req.Region))
	if region != "" {
		if _, err := normalizeRegion(region); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
		}
	}
	starts, err := time.Parse(time.RFC3339, req.StartsAt)
	if err != nil {
		return nil, fmt.Errorf("%w: starts_at must be RFC3339", ErrInvalidRequest)
	}
	ends, err := time.Parse(time.RFC3339, req.EndsAt)
	if err != nil {
		return nil, fmt.Errorf("%w: ends_at must be RFC3339", ErrInvalidRequest)
	}
	if !ends.After(starts) {
		return nil, fmt.Errorf("%w: ends_at must be after starts_at", ErrInvalidRequest)
	}

	id, err := NewPromoID(req.RestaurantID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	promo := &Promotion{
		PromoID:         id,
		RestaurantID:    req.RestaurantID,
		ItemID:          req.ItemID,
		Region:          region,
		PromoAmount:     req.PromoAmount,
		DiscountPercent: req.DiscountPercent,
		StartsAt:        starts.UTC(),
		EndsAt:          ends.UTC(),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	env, err := s.promoEnvelope(promo, "PriceUpdated", now)
	if err != nil {
		return nil, err
	}
	if err := s.store.CreatePromoWithOutbox(ctx, promo, env); err != nil {
		return nil, err
	}
	return promo, nil
}

// SetRegionalOverride upserts a restaurant/region multiplier.
func (s *Service) SetRegionalOverride(ctx context.Context, req SetOverrideRequest) (*RegionalOverride, error) {
	region, err := normalizeRegion(req.Region)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	if !strings.HasPrefix(req.RestaurantID, "rst_") {
		return nil, fmt.Errorf("%w: restaurant_id must start with rst_", ErrInvalidRequest)
	}
	mult, err := parseAmount(req.Multiplier)
	if err != nil || mult <= 0 {
		return nil, fmt.Errorf("%w: multiplier must be > 0", ErrInvalidRequest)
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = DefaultCurrencies[region]
	}
	now := time.Now().UTC()
	id, err := NewOverrideID(req.RestaurantID)
	if err != nil {
		return nil, err
	}
	if existing, err := s.store.GetOverride(ctx, req.RestaurantID, region); err == nil {
		id = existing.OverrideID
	} else if err != ErrNotFound {
		return nil, err
	}
	o := &RegionalOverride{
		OverrideID:   id,
		RestaurantID: req.RestaurantID,
		Region:       region,
		Multiplier:   formatMultiplier(mult),
		Currency:     currency,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if existing, err := s.store.GetOverride(ctx, req.RestaurantID, region); err == nil {
		o.CreatedAt = existing.CreatedAt
	}
	env, err := s.overrideEnvelope(o, "PriceUpdated", now)
	if err != nil {
		return nil, err
	}
	if err := s.store.UpsertOverrideWithOutbox(ctx, o, env); err != nil {
		return nil, err
	}
	return o, nil
}

// Calculate computes final price: base × regional multiplier, then best active promo.
func (s *Service) Calculate(ctx context.Context, restaurantID, itemID, region string, at time.Time) (*CalculatedPrice, error) {
	region, err := normalizeRegion(region)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	if restaurantID == "" || itemID == "" {
		return nil, fmt.Errorf("%w: restaurant_id and item_id are required", ErrInvalidRequest)
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}

	price, err := s.store.FindActivePrice(ctx, restaurantID, itemID)
	if err != nil {
		return nil, err
	}
	base, err := parseAmount(price.BaseAmount)
	if err != nil {
		return nil, err
	}

	mult := DefaultMultipliers[region]
	currency := DefaultCurrencies[region]
	if o, err := s.store.GetOverride(ctx, restaurantID, region); err == nil {
		if m, err := parseAmount(o.Multiplier); err == nil {
			mult = m
		}
		if o.Currency != "" {
			currency = o.Currency
		}
	} else if err != ErrNotFound {
		return nil, err
	}

	regional := base * mult
	out := &CalculatedPrice{
		RestaurantID:   restaurantID,
		ItemID:         itemID,
		Region:         region,
		BaseAmount:     formatAmount(base),
		Multiplier:     formatAmount(mult),
		RegionalAmount: formatAmount(regional),
		FinalAmount:    formatAmount(regional),
		Currency:       currency,
		PriceID:        price.PriceID,
	}

	promos, err := s.store.ListActivePromos(ctx, restaurantID, itemID, region, at)
	if err != nil {
		return nil, err
	}
	best := regional
	var bestPromo *Promotion
	for i := range promos {
		p := &promos[i]
		candidate := regional
		if p.PromoAmount != "" {
			if amt, err := parseAmount(p.PromoAmount); err == nil {
				candidate = amt
			}
		} else if p.DiscountPercent != "" {
			if pct, err := parseAmount(p.DiscountPercent); err == nil {
				candidate = regional * (1 - pct/100)
			}
		}
		if candidate < regional && (bestPromo == nil || candidate < best) {
			best = candidate
			bestPromo = p
		}
	}
	if bestPromo != nil {
		out.PromoApplied = true
		out.PromoID = bestPromo.PromoID
		out.FinalAmount = formatAmount(best)
	}
	return out, nil
}

func validateRestaurantItem(restaurantID, itemID string) error {
	if !strings.HasPrefix(restaurantID, "rst_") {
		return fmt.Errorf("%w: restaurant_id must start with rst_", ErrInvalidRequest)
	}
	embedded, _, err := ParsePrefixedID("mit", itemID)
	if err != nil {
		return fmt.Errorf("%w: item_id must be mit_{restaurant_id}_{ulid}", ErrInvalidRequest)
	}
	if embedded != restaurantID {
		return fmt.Errorf("%w: item_id does not belong to restaurant_id", ErrInvalidRequest)
	}
	return nil
}

const (
	quoteTaxRate          = 0.10
	quoteDeliveryFeeCents = 2.99
)

// Quote prices a basket for order-service POST /quotes.
func (s *Service) Quote(ctx context.Context, req QuoteRequest) (*Quote, error) {
	region, err := normalizeRegion(req.Region)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	if !strings.HasPrefix(req.RestaurantID, "rst_") {
		return nil, fmt.Errorf("%w: restaurant_id must start with rst_", ErrInvalidRequest)
	}
	if len(req.Items) == 0 {
		return nil, fmt.Errorf("%w: items required", ErrInvalidRequest)
	}
	now := time.Now().UTC()
	var subtotal float64
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	for _, it := range req.Items {
		if it.Quantity <= 0 {
			return nil, fmt.Errorf("%w: invalid quantity", ErrInvalidRequest)
		}
		calc, err := s.Calculate(ctx, req.RestaurantID, it.MenuItemID, region, now)
		if err != nil {
			return nil, err
		}
		unit, err := parseAmount(calc.FinalAmount)
		if err != nil {
			return nil, err
		}
		subtotal += unit * float64(it.Quantity)
		if currency == "" {
			currency = calc.Currency
		}
	}
	if currency == "" {
		currency = DefaultCurrencies[region]
	}
	tax := subtotal * quoteTaxRate
	fee := 0.0
	if req.Fulfillment == "delivery" {
		fee = quoteDeliveryFeeCents
	}
	return &Quote{
		Subtotal:    formatAmount(subtotal),
		Tax:         formatAmount(tax),
		DeliveryFee: formatAmount(fee),
		Total:       formatAmount(subtotal + tax + fee),
		Currency:    currency,
	}, nil
}

func (s *Service) priceEnvelope(p *Price, eventType string, now time.Time) (EventEnvelope, error) {
	eventID, err := NewEventULID()
	if err != nil {
		return EventEnvelope{}, err
	}
	return EventEnvelope{
		EventID:      eventID,
		EventType:    eventType,
		OccurredAt:   now,
		RestaurantID: p.RestaurantID,
		Payload: map[string]any{
			"price_id":    p.PriceID,
			"item_id":     p.ItemID,
			"base_amount": p.BaseAmount,
			"currency":    p.Currency,
			"active":      p.Active,
		},
	}, nil
}

func (s *Service) promoEnvelope(p *Promotion, eventType string, now time.Time) (EventEnvelope, error) {
	eventID, err := NewEventULID()
	if err != nil {
		return EventEnvelope{}, err
	}
	return EventEnvelope{
		EventID:      eventID,
		EventType:    eventType,
		OccurredAt:   now,
		RestaurantID: p.RestaurantID,
		Region:       p.Region,
		Payload: map[string]any{
			"promo_id":         p.PromoID,
			"item_id":          p.ItemID,
			"promo_amount":     p.PromoAmount,
			"discount_percent": p.DiscountPercent,
			"starts_at":        p.StartsAt,
			"ends_at":          p.EndsAt,
		},
	}, nil
}

func (s *Service) overrideEnvelope(o *RegionalOverride, eventType string, now time.Time) (EventEnvelope, error) {
	eventID, err := NewEventULID()
	if err != nil {
		return EventEnvelope{}, err
	}
	return EventEnvelope{
		EventID:      eventID,
		EventType:    eventType,
		OccurredAt:   now,
		RestaurantID: o.RestaurantID,
		Region:       o.Region,
		Payload: map[string]any{
			"override_id": o.OverrideID,
			"multiplier":  o.Multiplier,
			"currency":    o.Currency,
		},
	}, nil
}

func mustParse(s string) float64 {
	v, _ := parseAmount(s)
	return v
}
