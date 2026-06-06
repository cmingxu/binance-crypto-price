package exchange

import (
	"context"
	"log"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/goccy/go-json"
)

// StartGateSpot connects to Gate spot trade stream.
func StartGateSpot(ctx context.Context, symbol string, ch chan<- Trade) {
	startGate(ctx, symbol, "spot", "gate_spot", ch)
}

// StartGateFutures connects to Gate futures trade stream.
func StartGateFutures(ctx context.Context, symbol string, ch chan<- Trade) {
	startGate(ctx, symbol, "futures", "gate_futures", ch)
}

func startGate(ctx context.Context, symbol, marketType, sourceName string, ch chan<- Trade) {
	dialer := NewDialer()
	backoff := []time.Duration{time.Second, 2 * time.Second, 5 * time.Second}
	attempt := 0

	sym := symbol
	if sym == "BTCUSDT" {
		sym = "BTC_USDT"
	} else if sym == "ETHUSDT" {
		sym = "ETH_USDT"
	}

	urlStr := "wss://api.gateio.ws/ws/v4/"
	channel := "spot.trades"
	if marketType == "futures" {
		urlStr = "wss://fx-ws.gateio.ws/v4/ws/usdt"
		channel = "futures.trades"
	}

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		header := http.Header{}
		header.Add("X-Gate-Size-Decimal", "1")
		conn, _, err := dialer.Dial(urlStr, header)
		if err != nil {
			log.Printf("[%s] dial error: %v", sourceName, err)
			time.Sleep(backoff[minInt(attempt, len(backoff)-1)])
			attempt++
			continue
		}
		attempt = 0

		sub := map[string]interface{}{
			"time":    time.Now().Unix(),
			"channel": channel,
			"event":   "subscribe",
			"payload": []string{sym},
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

				if marketType == "spot" {
					var update struct {
						Event  string `json:"event"`
						Result struct {
							Side   string `json:"side"`
							Amount string `json:"amount"`
							Price  string `json:"price"`
						} `json:"result"`
					}
					if err := json.Unmarshal(msg, &update); err == nil && update.Event == "update" {
						price, _ := strconv.ParseFloat(update.Result.Price, 64)
						size, _ := strconv.ParseFloat(update.Result.Amount, 64)
						if price > 0 && size > 0 {
							select {
							case ch <- Trade{Exchange: sourceName, Price: price, Size: size, Side: update.Result.Side, Time: time.Now()}:
							default:
							}
						}
					}
				} else {
					var update struct {
						Event  string `json:"event"`
						Result []struct {
							Size  interface{} `json:"size"`
							Price string      `json:"price"`
						} `json:"result"`
					}
					if err := json.Unmarshal(msg, &update); err == nil && update.Event == "update" {
						for _, t := range update.Result {
							price, _ := strconv.ParseFloat(t.Price, 64)
							var size float64
							switch v := t.Size.(type) {
							case string:
								size, _ = strconv.ParseFloat(v, 64)
							case float64:
								size = v
							}
							side := "buy"
							if size < 0 {
								side = "sell"
								size = math.Abs(size)
							}
							if sym == "BTC_USDT" {
								size *= 0.0001
							} else if sym == "ETH_USDT" {
								size *= 0.01
							}
							if price > 0 && size > 0 {
								select {
								case ch <- Trade{Exchange: sourceName, Price: price, Size: size, Side: side, Time: time.Now()}:
								default:
								}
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
