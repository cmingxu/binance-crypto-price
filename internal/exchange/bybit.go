package exchange

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-json"
)

// StartBybitSpot connects to Bybit spot trade stream.
func StartBybitSpot(ctx context.Context, symbol string, ch chan<- Trade) {
	startBybit(ctx, symbol, "spot", "bybit_spot", ch)
}

// StartBybitLinear connects to Bybit linear (USDT perpetual) trade stream.
func StartBybitLinear(ctx context.Context, symbol string, ch chan<- Trade) {
	startBybit(ctx, symbol, "linear", "bybit_linear", ch)
}

func startBybit(ctx context.Context, symbol, marketType, sourceName string, ch chan<- Trade) {
	dialer := NewDialer()
	backoff := []time.Duration{time.Second, 2 * time.Second, 5 * time.Second}
	attempt := 0
	urlStr := fmt.Sprintf("wss://stream.bybit.com/v5/public/%s", marketType)

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		conn, _, err := dialer.Dial(urlStr, nil)
		if err != nil {
			log.Printf("[%s] dial error: %v", sourceName, err)
			time.Sleep(backoff[minInt(attempt, len(backoff)-1)])
			attempt++
			continue
		}
		attempt = 0

		sub := map[string]interface{}{
			"op":   "subscribe",
			"args": []string{"publicTrade." + symbol},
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
						V      string `json:"v"`
						P      string `json:"p"`
						S      string `json:"S"`
						Symbol string `json:"s"`
					} `json:"data"`
				}
				if err := json.Unmarshal(msg, &update); err == nil && len(update.Data) > 0 {
					for _, t := range update.Data {
						price, _ := strconv.ParseFloat(t.P, 64)
						size, _ := strconv.ParseFloat(t.V, 64)
						if price > 0 && size > 0 {
							select {
							case ch <- Trade{Exchange: sourceName, Price: price, Size: size, Side: strings.ToLower(t.S), Time: time.Now()}:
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
