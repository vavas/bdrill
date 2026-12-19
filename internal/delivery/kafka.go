package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/segmentio/kafka-go"
)

// Publisher publishes domain events to Kafka.
type Publisher interface {
	Publish(ctx context.Context, topic, key string, value []byte) error
	Close() error
}

// KafkaPublisher wraps kafka-go Writer.
type KafkaPublisher struct {
	writer *kafka.Writer
}

func NewKafkaPublisher(brokers []string) *KafkaPublisher {
	return &KafkaPublisher{
		writer: &kafka.Writer{
			Addr:         kafka.TCP(brokers...),
			Balancer:     &kafka.Hash{},
			RequiredAcks: kafka.RequireOne,
			Async:        false,
		},
	}
}

func (p *KafkaPublisher) Publish(ctx context.Context, topic, key string, value []byte) error {
	return p.writer.WriteMessages(ctx, kafka.Message{
		Topic: topic,
		Key:   []byte(key),
		Value: value,
		Time:  time.Now().UTC(),
	})
}

func (p *KafkaPublisher) Close() error {
	return p.writer.Close()
}

// OutboxRelay polls unpublished outbox rows and publishes them.
type OutboxRelay struct {
	store     Repository
	publisher Publisher
	interval  time.Duration
}

func NewOutboxRelay(store Repository, publisher Publisher) *OutboxRelay {
	return &OutboxRelay{store: store, publisher: publisher, interval: 500 * time.Millisecond}
}

func (r *OutboxRelay) Run(ctx context.Context) {
	t := time.NewTicker(r.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := r.flush(ctx); err != nil {
				log.Printf("delivery outbox relay: %v", err)
			}
		}
	}
}

func (r *OutboxRelay) flush(ctx context.Context) error {
	rows, err := r.store.ListUnpublishedOutbox(ctx, 50)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := r.publisher.Publish(ctx, row.Topic, row.PartitionKey, row.PayloadJSON); err != nil {
			return err
		}
		if err := r.store.MarkOutboxPublished(ctx, row.ID); err != nil {
			return err
		}
	}
	return nil
}

// OrderEventConsumer consumes orders.events (group delivery-service).
type OrderEventConsumer struct {
	reader *kafka.Reader
	svc    *Service
}

func NewOrderEventConsumer(brokers []string, groupID string, svc *Service) *OrderEventConsumer {
	return &OrderEventConsumer{
		reader: kafka.NewReader(kafka.ReaderConfig{
			Brokers:  brokers,
			GroupID:  groupID,
			Topic:    "orders.events",
			MinBytes: 1,
			MaxBytes: 10e6,
			MaxWait:  time.Second,
		}),
		svc: svc,
	}
}

func (c *OrderEventConsumer) Run(ctx context.Context) {
	for {
		msg, err := c.reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				_ = c.reader.Close()
				return
			}
			log.Printf("delivery kafka consume: %v", err)
			continue
		}
		backoff := 200 * time.Millisecond
		for {
			err := c.handle(ctx, msg.Value)
			if permanentKafkaError(err) {
				if err != nil {
					log.Printf("delivery kafka handle permanent: %v", err)
				}
				if cerr := c.reader.CommitMessages(ctx, msg); cerr != nil {
					log.Printf("delivery kafka commit: %v", cerr)
					if !sleepBackoff(ctx, backoff) {
						return
					}
					if backoff < 5*time.Second {
						backoff *= 2
					}
					continue
				}
				break
			}
			log.Printf("delivery kafka handle retry: %v", err)
			if !sleepBackoff(ctx, backoff) {
				return
			}
			if backoff < 5*time.Second {
				backoff *= 2
			}
		}
	}
}

func permanentKafkaError(err error) bool {
	return err == nil || errors.Is(err, ErrInvalidRequest) || errors.Is(err, ErrOrderCancelled)
}

func sleepBackoff(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (c *OrderEventConsumer) handle(ctx context.Context, raw []byte) error {
	var env EventEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmtInvalidJSON(err)
	}
	switch env.EventType {
	case "OrderCancelled":
		_, err := c.svc.CancelByOrder(ctx, env.OrderID)
		return err
	case "OrderCreated":
		return c.handleOrderCreated(ctx, env)
	default:
		return nil
	}
}

func (c *OrderEventConsumer) handleOrderCreated(ctx context.Context, env EventEnvelope) error {
	fulfillment, _ := env.Payload["fulfillment"].(string)
	if fulfillment != "" && fulfillment != "delivery" {
		return nil
	}
	req := CreateDeliveryRequest{
		OrderID:      env.OrderID,
		TenantID:     env.TenantID,
		UserID:       payloadUserID(env.Payload),
		RestaurantID: env.RestaurantID,
		Region:       env.Region,
		AutoAssign:   true,
	}
	if pickup, ok := payloadAddress(env.Payload, "pickup"); ok {
		req.Pickup = pickup
	}
	if dropoff, ok := payloadAddress(env.Payload, "dropoff"); ok {
		req.Dropoff = dropoff
	}
	if req.Pickup.Lat == 0 && req.Pickup.Lng == 0 {
		if lat, lng, ok := payloadLatLng(env.Payload, "pickup_lat", "pickup_lng"); ok {
			req.Pickup = AddressPoint{Lat: lat, Lng: lng}
		}
	}
	if req.Dropoff.Lat == 0 && req.Dropoff.Lng == 0 {
		if lat, lng, ok := payloadLatLng(env.Payload, "dropoff_lat", "dropoff_lng"); ok {
			req.Dropoff = AddressPoint{Lat: lat, Lng: lng}
		}
	}
	if !hasCoords(req.Pickup) || !hasCoords(req.Dropoff) {
		return fmt.Errorf("%w: OrderCreated missing pickup/dropoff coordinates", ErrInvalidRequest)
	}
	_, err := c.svc.CreateFromOrder(ctx, req)
	if errors.Is(err, ErrNoCourier) {
		if parkErr := c.svc.ParkPendingAssignment(ctx, req); parkErr != nil {
			return parkErr
		}
		return nil
	}
	if errors.Is(err, ErrOrderCancelled) {
		return nil
	}
	return err
}

// PendingAssigner retries parked OrderCreated requests after couriers free up.
type PendingAssigner struct {
	svc      *Service
	interval time.Duration
}

func NewPendingAssigner(svc *Service) *PendingAssigner {
	return &PendingAssigner{svc: svc, interval: time.Second}
}

func (p *PendingAssigner) Run(ctx context.Context) {
	t := time.NewTicker(p.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := p.svc.RetryPendingAssignments(ctx); err != nil {
				log.Printf("delivery pending assign: %v", err)
			}
		}
	}
}

func fmtInvalidJSON(err error) error {
	return fmt.Errorf("%w: %v", ErrInvalidRequest, err)
}

func (c *OrderEventConsumer) Close() error {
	return c.reader.Close()
}

func payloadAddress(payload map[string]any, key string) (AddressPoint, bool) {
	raw, ok := payload[key]
	if !ok || raw == nil {
		return AddressPoint{}, false
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return AddressPoint{}, false
	}
	var p AddressPoint
	if err := json.Unmarshal(b, &p); err != nil {
		return AddressPoint{}, false
	}
	return p, true
}

func payloadLatLng(payload map[string]any, latKey, lngKey string) (float64, float64, bool) {
	lat, ok1 := asFloat(payload[latKey])
	lng, ok2 := asFloat(payload[lngKey])
	return lat, lng, ok1 && ok2
}

func payloadUserID(payload map[string]any) string {
	if payload == nil {
		return ""
	}
	switch v := payload["user_id"].(type) {
	case string:
		return v
	case float64:
		return fmt.Sprintf("%.0f", v)
	case json.Number:
		return v.String()
	default:
		return ""
	}
}

func asFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}
