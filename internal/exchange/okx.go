package exchange

import (
	"context"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-json"
)

// StartOKXSpot connects to OKX spot trade stream.
func StartOKXSpot(ctx context.Context, symbol string, ch chan<- Trade) {
	startOKX(ctx, symbol, "SPOT", "okx_spot", ch)
}

// StartOKXSwap connects to OKX swap (perpetual) trade stream.
func StartOKXSwap(ctx context.Context, symbol string, ch chan<- Trade) {
	startOKX(ctx, symbol, "SWAP", "okx_swap", ch)
}

func startOKX(ctx context.Context, symbol, instType, sourceName string, ch chan<- Trade) {
	dialer := NewDialer()
	backoff := []time.Duration{time.Second, 2 * time.Second, 5 * time.Second}
	attempt := 0

	instID := symbol
	if instID == "BTCUSDT" {
		instID = "BTC-USDT"
	} else if instID == "ETHUSDT" {
		instID = "ETH-USDT"
	}
	if instType == "SWAP" {
		instID += "-SWAP"
	}

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		conn, _, err := dialer.Dial("wss://ws.okx.com:8443/ws/v5/public", nil)
		if err != nil {
			log.Printf("[%s] dial error: %v", sourceName, err)
			time.Sleep(backoff[minInt(attempt, len(backoff)-1)])
			attempt++
			continue
		}
		attempt = 0

		sub := map[string]interface{}{
			"op": "subscribe",
			"args": []map[string]string{
				{"channel": "trades", "instId": instID},
			},
		}
		if err := conn.WriteJSON(sub); err != nil {
			conn.Close()
			continue
		}

		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				_, msg, err := conn.ReadMessage()
				if err != nil {
					return
				}
				var update struct {
					Data []struct {
						Px   string `json:"px"`
						Sz   string `json:"sz"`
						Side string `json:"side"`
					} `json:"data"`
				}
				if err := json.Unmarshal(msg, &update); err == nil && len(update.Data) > 0 {
					for _, t := range update.Data {
						price, _ := strconv.ParseFloat(t.Px, 64)
						size, _ := strconv.ParseFloat(t.Sz, 64)
						if instType == "SWAP" {
							if strings.HasPrefix(instID, "BTC") {
								size *= 0.001
							} else if strings.HasPrefix(instID, "ETH") {
								size *= 0.001
							}
						}
						if price > 0 && size > 0 {
							select {
							case ch <- Trade{Exchange: sourceName, Price: price, Size: size, Side: t.Side, Time: time.Now()}:
							default:
							}
						}
					}
				}
			}
		}()

		select {
		case <-ctx.Done():
			conn.Close()
			return
		case <-done:
			conn.Close()
			time.Sleep(time.Second)
		}
	}
}
