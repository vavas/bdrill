package pricing

import (
	"context"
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

// OutboxRelay polls unpublished outbox rows and publishes them to pricing.events.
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
				log.Printf("pricing outbox relay: %v", err)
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
