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
	"github.com/redis/go-redis/v9"

	"github.com/vavas/bdrill/internal/order"
)

func main() {
	_ = godotenv.Load()

	cfg, err := order.LoadConfig()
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

	store := order.NewStore(pool)
	if err := store.EnsureSchema(ctx); err != nil {
		log.Fatalf("schema: %v", err)
	}

	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr})
	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Fatalf("redis: %v", err)
	}
	defer rdb.Close()

	var menu order.MenuClient
	var pricing order.PricingClient
	if cfg.UseStubClients {
		menu, pricing = order.StubMenuClient{}, order.StubPricingClient{}
		log.Printf("using stub menu/pricing clients")
	} else {
		menu = order.NewHTTPMenuClient(cfg.MenuServiceURL)
		pricing = order.NewHTTPPricingClient(cfg.PricingURL)
	}

	svc := order.NewService(store, order.NewRedisIdempotency(rdb), menu, pricing)
	srv := order.NewServer(svc)

	publisher := order.NewKafkaPublisher(cfg.KafkaBrokers)
	defer publisher.Close()
	relay := order.NewOutboxRelay(store, publisher)
	go relay.Run(ctx)

	consumer := order.NewEventConsumer(
		cfg.KafkaBrokers,
		"order-service",
		[]string{"payments.events", "delivery.events"},
		store,
	)
	go consumer.Run(ctx)
	defer consumer.Close()

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("order-service listening on %s", cfg.HTTPAddr)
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
