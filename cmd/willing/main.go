package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"willing/internal/admin"
	"willing/internal/config"
	"willing/internal/db"
	"willing/internal/exchange"
	"willing/internal/hub"
	"willing/internal/ticker"
)

const defaultSymbol = "BTCUSDT"

func main() {
	cfg := config.LoadFromEnv()

	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	adminAddr := fs.String("admin-addr", cfg.AdminAddr, "admin listen address")
	dbDriver := fs.String("db-driver", cfg.DBDriver, "db driver (sqlite or pgx)")
	dbDSN := fs.String("db-dsn", cfg.DBDSN, "db dsn/connection string")
	symbol := fs.String("symbol", defaultSymbol, "trading symbol (e.g. BTCUSDT)")
	fs.Parse(os.Args[1:])

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Database (optional)
	var store *db.Store
	if strings.TrimSpace(*dbDriver) != "" && strings.ToLower(strings.TrimSpace(*dbDriver)) != "none" {
		s, err := db.Open(ctx, db.OpenConfig{Driver: *dbDriver, DSN: *dbDSN})
		if err != nil {
			log.Fatalf("db open: %v", err)
		}
		store = s
		defer store.Close()
	}

	// WebSocket hub for frontend clients
	h := hub.New()

	// Trade channel — buffered to handle bursts
	tradeCh := make(chan exchange.Trade, 4096)

	// Start exchange WebSocket streams
	sym := strings.ToUpper(strings.TrimSpace(*symbol))
	if sym == "" {
		sym = defaultSymbol
	}

	go exchange.StartBinanceSpot(ctx, sym, tradeCh)
	go exchange.StartBinanceFuture(ctx, sym, tradeCh)
	go exchange.StartOKXSpot(ctx, sym, tradeCh)
	go exchange.StartOKXSwap(ctx, sym, tradeCh)
	go exchange.StartBybitSpot(ctx, sym, tradeCh)
	go exchange.StartBybitLinear(ctx, sym, tradeCh)
	go exchange.StartGateSpot(ctx, sym, tradeCh)
	go exchange.StartGateFutures(ctx, sym, tradeCh)
	go exchange.StartBitgetSpot(ctx, sym, tradeCh)
	go exchange.StartBitgetUSDTFutures(ctx, sym, tradeCh)

	log.Printf("started 10 exchange streams for %s", sym)

	// Start 5ms tick processor
	proc := ticker.New(h)
	go proc.Start(ctx, tradeCh)
	log.Println("ticker started (5ms)")

	// HTTP handler
	adminHandler := admin.New(admin.Config{
		DB:  store,
		Hub: h,
	})

	adminSrv := &http.Server{
		Addr:              *adminAddr,
		Handler:           adminHandler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() { errCh <- adminSrv.ListenAndServe() }()

	log.Printf("listening on %s", *adminAddr)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		log.Printf("signal: %s", sig)
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("server error: %v", err)
		}
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	cancel() // stop exchange streams and ticker
	_ = adminSrv.Shutdown(shutdownCtx)
}
