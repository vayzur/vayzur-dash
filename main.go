package main

import (
	"context"
	"embed"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

var version = "dev"

//go:embed html
var htmlFS embed.FS

//go:embed conf
var confFS embed.FS

//go:embed static
var staticFS embed.FS

func main() {
	cfg, err := LoadConfig()
	if err != nil {
		log.Fatal(err)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	store, err := NewStore(cfg.DataDir)
	if err != nil {
		log.Fatal(err)
	}

	if err := store.DeleteExpiredSessions(context.Background()); err != nil {
		log.Println("delete expired sessions:", err)
	}

	client := NewClient(cfg.APIServerURL, cfg.APIServerToken, 10*time.Second)

	server, err := NewServer(cfg, store, client)
	if err != nil {
		log.Fatal(err)
	}

	listenAddr := fmt.Sprintf("%s:%s", cfg.ListenHost, cfg.ListenPort)
	log.Printf("vayzur-dash (%s) is running on %s\n", version, listenAddr)

	httpServer := &http.Server{
		Addr:              listenAddr,
		Handler:           server.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Fatal(httpServer.ListenAndServe())
	}()

	<-ctx.Done()
	log.Println("shutting down gracefully...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("failed to shutdown server: %v", err)
	}
}
