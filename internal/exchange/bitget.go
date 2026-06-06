package exchange

import (
	"context"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-json"
)

// StartBitgetSpot connects to Bitget spot trade stream.
func StartBitgetSpot(ctx context.Context, symbol string, ch chan<- Trade) {
	startBitget(ctx, symbol, "SPOT", "bitget_spot", ch)
}

// StartBitgetUSDTFutures connects to Bitget USDT futures trade stream.
func StartBitgetUSDTFutures(ctx context.Context, symbol string, ch chan<- Trade) {
	startBitget(ctx, symbol, "USDT-FUTURES", "bitget_usdt-futures", ch)
}

func startBitget(ctx context.Context, symbol, instType, sourceName string, ch chan<- Trade) {
	dialer := NewDialer()
	backoff := []time.Duration{time.Second, 2 * time.Second, 5 * time.Second}
	attempt := 0

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		conn, _, err := dialer.Dial("wss://ws.bitget.com/v2/ws/public", nil)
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
				{
					"instType": instType,
					"channel":  "trade",
					"instId":   symbol,
				},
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
					Action string `json:"action"`
					Data   []struct {
						Price string `json:"price"`
						Size  string `json:"size"`
						Side  string `json:"side"`
					} `json:"data"`
				}
				if err := json.Unmarshal(msg, &update); err == nil && (update.Action == "snapshot" || update.Action == "update") {
					for _, t := range update.Data {
						price, _ := strconv.ParseFloat(t.Price, 64)
						size, _ := strconv.ParseFloat(t.Size, 64)
						side := strings.ToLower(t.Side)
						if price > 0 && size > 0 {
							select {
							case ch <- Trade{Exchange: sourceName, Price: price, Size: size, Side: side, Time: time.Now()}:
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
