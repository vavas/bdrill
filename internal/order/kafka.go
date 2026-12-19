package order

import (
	"context"
	"encoding/json"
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

// MemoryPublisher records published messages for tests.
type MemoryPublisher struct {
	Messages []kafka.Message
}

func (m *MemoryPublisher) Publish(_ context.Context, topic, key string, value []byte) error {
	m.Messages = append(m.Messages, kafka.Message{
		Topic: topic,
		Key:   []byte(key),
		Value: append([]byte(nil), value...),
	})
	return nil
}

func (m *MemoryPublisher) Close() error { return nil }

// OutboxRelay polls unpublished outbox rows and publishes them.
type OutboxRelay struct {
	store     *Store
	publisher Publisher
	interval  time.Duration
}

func NewOutboxRelay(store *Store, publisher Publisher) *OutboxRelay {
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
				log.Printf("outbox relay: %v", err)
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

// EventConsumer consumes payments.events / delivery.events to mirror order FSM.
type EventConsumer struct {
	reader *kafka.Reader
	store  *Store
}

func NewEventConsumer(brokers []string, groupID string, topics []string, store *Store) *EventConsumer {
	return &EventConsumer{
		reader: kafka.NewReader(kafka.ReaderConfig{
			Brokers:     brokers,
			GroupID:     groupID,
			GroupTopics: topics,
			MinBytes:    1,
			MaxBytes:    10e6,
			MaxWait:     time.Second,
		}),
		store: store,
	}
}

func (c *EventConsumer) Run(ctx context.Context) {
	for {
		msg, err := c.reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				_ = c.reader.Close()
				return
			}
			log.Printf("kafka consume: %v", err)
			continue
		}
		if err := c.handle(ctx, msg.Value); err != nil {
			log.Printf("kafka handle: %v", err)
		}
		if err := c.reader.CommitMessages(ctx, msg); err != nil {
			log.Printf("kafka commit: %v", err)
		}
	}
}

func (c *EventConsumer) handle(ctx context.Context, raw []byte) error {
	var env EventEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return err
	}
	var to string
	switch env.EventType {
	case "DeliveryPickedUp", "DeliveryEnRoute":
		to = StatusOutForDelivery
	case "DeliveryDelivered":
		to = StatusDelivered
	case "DeliveryFailed":
		to = StatusCancelled
	case "PaymentAuthorized":
		to = StatusConfirmed
	case "PaymentVoided", "PaymentFailed":
		to = StatusCancelled
	default:
		return nil
	}
	if env.OrderID == "" {
		return nil
	}
	if env.EventType == "DeliveryFailed" {
		eventID, err := NewEventULID()
		if err != nil {
			return err
		}
		out := EventEnvelope{
			EventID:      eventID,
			EventType:    TransitionEventType(StatusCancelled),
			OccurredAt:   time.Now().UTC(),
			TenantID:     env.TenantID,
			Region:       env.Region,
			RestaurantID: env.RestaurantID,
			OrderID:      env.OrderID,
			Payload: map[string]any{
				"status":      StatusCancelled,
				"source":      env.EventType,
				"cause_event": env.EventID,
			},
		}
		_, err = c.store.CancelFromDeliveryFailure(ctx, env.OrderID, out)
		if err != nil && err != ErrConflict && err != ErrNotFound {
			return err
		}
		return nil
	}
	eventID, err := NewEventULID()
	if err != nil {
		return err
	}
	out := EventEnvelope{
		EventID:      eventID,
		EventType:    TransitionEventType(to),
		OccurredAt:   time.Now().UTC(),
		TenantID:     env.TenantID,
		Region:       env.Region,
		RestaurantID: env.RestaurantID,
		OrderID:      env.OrderID,
		Payload: map[string]any{
			"status":      to,
			"source":      env.EventType,
			"cause_event": env.EventID,
		},
	}
	_, err = c.store.Transition(ctx, env.OrderID, to, out)
	if err != nil && err != ErrConflict && err != ErrNotFound {
		return err
	}
	return nil
}

func (c *EventConsumer) Close() error {
	return c.reader.Close()
}
