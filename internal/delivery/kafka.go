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
		if err := c.handle(ctx, msg.Value); err != nil {
			log.Printf("delivery kafka handle: %v", err)
			// Permanent validation errors: commit to avoid poison-pill loops.
			// Transient errors (DB, no courier): do NOT commit so the message is retried.
			if !errors.Is(err, ErrInvalidRequest) {
				continue
			}
		}
		if err := c.reader.CommitMessages(ctx, msg); err != nil {
			log.Printf("delivery kafka commit: %v", err)
		}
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
	return err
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
