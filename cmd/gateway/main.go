package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"github.com/vavas/bdrill/internal/gateway"
)

func main() {
	_ = godotenv.Load()

	cfg, err := gateway.LoadConfig()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	srv, err := gateway.NewServer(cfg)
	if err != nil {
		log.Fatalf("gateway: %v", err)
	}

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("gateway listening on %s (shop=%s auth=%s)", cfg.HTTPAddr, cfg.ShopAPIURL, cfg.AuthURL)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}
