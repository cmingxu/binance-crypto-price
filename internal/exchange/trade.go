package exchange

import "time"

// Trade represents a single trade from an exchange WebSocket stream.
type Trade struct {
	Exchange string    // e.g. "binance_future", "okx_spot"
	Price    float64
	Size     float64
	Side     string    // "buy" or "sell"
	Time     time.Time
}

// Exchanges is the canonical list of exchange source names.
var Exchanges = []string{
	"binance_spot", "binance_future",
	"okx_spot", "okx_swap",
	"bybit_spot", "bybit_linear",
	"gate_spot", "gate_futures",
	"bitget_spot", "bitget_usdt-futures",
}
