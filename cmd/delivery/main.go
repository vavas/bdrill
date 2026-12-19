package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"

	"github.com/vavas/bdrill/internal/delivery"
)

func main() {
	_ = godotenv.Load()

	cfg, err := delivery.LoadConfig()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("db ping: %v", err)
	}

	store := delivery.NewStore(pool)
	if err := store.EnsureSchema(ctx); err != nil {
		log.Fatalf("schema: %v", err)
	}

	svc := delivery.NewService(store)
	srv := delivery.NewServer(svc, delivery.AuthConfig{
		JWTSecret: cfg.JWTSecret,
		OpsAPIKey: cfg.OpsAPIKey,
	})

	publisher := delivery.NewKafkaPublisher(cfg.KafkaBrokers)
	defer publisher.Close()
	relay := delivery.NewOutboxRelay(store, publisher)
	go relay.Run(ctx)

	consumer := delivery.NewOrderEventConsumer(cfg.KafkaBrokers, "delivery-service", svc)
	go consumer.Run(ctx)
	defer consumer.Close()

	pending := delivery.NewPendingAssigner(svc)
	go pending.Run(ctx)

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("delivery-service listening on %s", cfg.HTTPAddr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	cancel()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}
