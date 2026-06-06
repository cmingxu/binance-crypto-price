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

// StartBinanceSpot connects to Binance spot trade stream and pushes trades to ch.
func StartBinanceSpot(ctx context.Context, symbol string, ch chan<- Trade) {
	streamName := strings.ToLower(symbol) + "@trade"
	urlStr := fmt.Sprintf("wss://stream.binance.com:9443/ws/%s", streamName)
	dialer := NewDialer()

	backoff := []time.Duration{time.Second, 2 * time.Second, 5 * time.Second}
	attempt := 0

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		conn, _, err := dialer.Dial(urlStr, nil)
		if err != nil {
			log.Printf("[binance_spot] dial error: %v", err)
			time.Sleep(backoff[minInt(attempt, len(backoff)-1)])
			attempt++
			continue
		}
		attempt = 0

		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				_, msg, err := conn.ReadMessage()
				if err != nil {
					return
				}
				var trade struct {
					P string `json:"p"`
					Q string `json:"q"`
					M bool   `json:"m"`
				}
				if err := json.Unmarshal(msg, &trade); err != nil {
					continue
				}
				price, _ := strconv.ParseFloat(trade.P, 64)
				size, _ := strconv.ParseFloat(trade.Q, 64)
				side := "buy"
				if trade.M {
					side = "sell"
				}
				if price > 0 && size > 0 {
					select {
					case ch <- Trade{Exchange: "binance_spot", Price: price, Size: size, Side: side, Time: time.Now()}:
					default:
						// channel full, drop trade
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

// StartBinanceFuture connects to Binance futures trade stream and pushes trades to ch.
func StartBinanceFuture(ctx context.Context, symbol string, ch chan<- Trade) {
	streamName := strings.ToLower(symbol) + "@trade"
	urlStr := fmt.Sprintf("wss://fstream.binance.com/ws/%s", streamName)
	dialer := NewDialer()

	backoff := []time.Duration{time.Second, 2 * time.Second, 5 * time.Second}
	attempt := 0

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		conn, _, err := dialer.Dial(urlStr, nil)
		if err != nil {
			log.Printf("[binance_future] dial error: %v", err)
			time.Sleep(backoff[minInt(attempt, len(backoff)-1)])
			attempt++
			continue
		}
		attempt = 0

		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				_, msg, err := conn.ReadMessage()
				if err != nil {
					return
				}
				var trade struct {
					P string `json:"p"`
					Q string `json:"q"`
					M bool   `json:"m"`
				}
				if err := json.Unmarshal(msg, &trade); err != nil {
					continue
				}
				price, _ := strconv.ParseFloat(trade.P, 64)
				size, _ := strconv.ParseFloat(trade.Q, 64)
				side := "buy"
				if trade.M {
					side = "sell"
				}
				if price > 0 && size > 0 {
					select {
					case ch <- Trade{Exchange: "binance_future", Price: price, Size: size, Side: side, Time: time.Now()}:
					default:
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

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
