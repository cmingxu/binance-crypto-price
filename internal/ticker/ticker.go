package ticker

import (
	"context"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"willing/internal/exchange"
	"willing/internal/hub"
)

// Signal configuration — tune these to adjust signal sensitivity.
const (
	signalTopN           = 8   // top N alert-diff pairs for UP/DOWN counting
	signalMinTotal       = 1   // min exchange appearances to qualify for a signal
	signalRatioThreshold = 0.7 // upRatio or downRatio must exceed this (80%)
	signalMinAlertDiff   = 12  // alertDiff must exceed this absolute value to count
)

// 5 , 2, 0.5, 10

// Processor collects trades and runs processTick every 5ms.
type Processor struct {
	mu            sync.Mutex
	latestPrices  map[string]float64
	tradeCount5ms map[string]int
	tradeSum5ms   map[string]float64
	lastPrice5ms  map[string]float64
	prevPrices    map[string]float64

	diffHistory map[string][]float64
	cachedTPs   map[string][]float64
	lastTPCalc  map[string]time.Time

	hub *hub.Hub

	// Accuracy tracking
	startTime      time.Time  // when the processor started (stats begin after 20s warmup)
	signalHist     []sigEntry // rolling last ~300ms of signals
	lastCheckPrice float64    // previous binance_future price for sharp move detection
	accStats       hub.AccuracyStats
}

type sigEntry struct {
	ts     int64  // unix millis
	signal string // "up" or "down"
}

// New creates a new Processor that broadcasts to the given hub.
func New(h *hub.Hub) *Processor {
	return &Processor{
		latestPrices:  make(map[string]float64),
		tradeCount5ms: make(map[string]int),
		tradeSum5ms:   make(map[string]float64),
		lastPrice5ms:  make(map[string]float64),
		prevPrices:    make(map[string]float64),
		diffHistory:   make(map[string][]float64),
		cachedTPs:     make(map[string][]float64),
		lastTPCalc:    make(map[string]time.Time),
		hub:           h,
		startTime:     time.Now(),
		accStats: hub.AccuracyStats{
			W30:   hub.WindowStats{},
			W100:  hub.WindowStats{},
			W250:  hub.WindowStats{},
			W1000: hub.WindowStats{},
		},
	}
}

// Start begins the main processing loop.
func (p *Processor) Start(ctx context.Context, tradeCh <-chan exchange.Trade) {
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case t := <-tradeCh:
				p.addTrade(t)
			}
		}
	}()

	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.processTick()
		}
	}
}

func (p *Processor) addTrade(t exchange.Trade) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.latestPrices[t.Exchange] = t.Price
	p.tradeCount5ms[t.Exchange]++
	p.tradeSum5ms[t.Exchange] += t.Price * t.Size
	p.lastPrice5ms[t.Exchange] = t.Price
}

func (p *Processor) processTick() {
	p.mu.Lock()
	defer p.mu.Unlock()

	exchanges := exchange.Exchanges

	// Build current prices map (use latest known price as fallback)
	prices := make(map[string]float64)
	for _, ex := range exchanges {
		if count := p.tradeCount5ms[ex]; count > 0 {
			prices[ex] = p.lastPrice5ms[ex]
		} else {
			if lp, ok := p.latestPrices[ex]; ok {
				prices[ex] = lp
			}
		}
	}

	// Update diff history for all pairs that have prices
	for i := 0; i < len(exchanges); i++ {
		exA := exchanges[i]
		priceA, okA := prices[exA]
		if !okA {
			continue
		}
		for j := i + 1; j < len(exchanges); j++ {
			exB := exchanges[j]
			priceB, okB := prices[exB]
			if !okB {
				continue
			}

			pair1 := exA + "-" + exB
			diff1 := priceA - priceB
			p.diffHistory[pair1] = append(p.diffHistory[pair1], diff1)
			if len(p.diffHistory[pair1]) > 2000 {
				p.diffHistory[pair1] = p.diffHistory[pair1][len(p.diffHistory[pair1])-2000:]
			}

			pair2 := exB + "-" + exA
			diff2 := priceB - priceA
			p.diffHistory[pair2] = append(p.diffHistory[pair2], diff2)
			if len(p.diffHistory[pair2]) > 2000 {
				p.diffHistory[pair2] = p.diffHistory[pair2][len(p.diffHistory[pair2])-2000:]
			}
		}
	}

	// Print per-pair diffs (only for exchanges with new trades)
	hasTrades := false
	headerPrinted := false

	for _, exA := range exchanges {
		if p.tradeCount5ms[exA] > 0 {
			hasTrades = true
			for _, exB := range exchanges {
				if exA == exB {
					continue
				}
				pair := exA + "-" + exB
				hist := p.diffHistory[pair]
				if len(hist) == 0 {
					continue
				}

				var sum float64
				for _, v := range hist {
					sum += v
				}
				avg := sum / float64(len(hist))

				now := time.Now()
				if now.Sub(p.lastTPCalc[pair]) >= 200*time.Millisecond {
					p.cachedTPs[pair] = percentiles(hist, 95)
					p.lastTPCalc[pair] = now
				}
				pVals := p.cachedTPs[pair]
				if len(pVals) < 1 {
					pVals = []float64{0}
				}

				diff := prices[exA] - prices[exB]

				if !headerPrinted {
					fmt.Printf("\n--- 5ms Tick: %s ---\n", time.Now().Format("15:04:05.000"))
					headerPrinted = true
				}

				tradeCount := p.tradeCount5ms[exA]
				alertDiff := math.Abs(diff - pVals[0])

				priceChangeA := 0.0
				if prevA, ok := p.prevPrices[exA]; ok && prevA > 0 {
					priceChangeA = prices[exA] - prevA
				}

				priceChangeB := 0.0
				if prevB, ok := p.prevPrices[exB]; ok && prevB > 0 {
					priceChangeB = prices[exB] - prevB
				}

				signA := ""
				if priceChangeA > 0 {
					signA = "+"
				}
				signB := ""
				if priceChangeB > 0 {
					signB = "+"
				}

				str := fmt.Sprintf("[%s] %s(%.4f, %s%.4f, %dt) vs %s(%.4f, %s%.4f) | Diff: %.4f | Avg: %.4f | TP95: %.4f | AlertDiff: %.4f",
					time.Now().Format("15:04:05.000"), exA, prices[exA], signA, priceChangeA, tradeCount, exB, prices[exB], signB, priceChangeB, diff, avg, pVals[0], alertDiff)

				if alertDiff > 15 {
					fmt.Printf("⚠️  %s\n", str)
				} else {
					fmt.Println(str)
				}
			}
		}
	}

	// Compute all alert diffs (uses cached TP95 from pairs with history)
	var allAlertDiffs []alertDiffResult

	for i := 0; i < len(exchanges); i++ {
		exA := exchanges[i]
		priceA, okA := prices[exA]
		if !okA {
			continue
		}
		for j := 0; j < len(exchanges); j++ {
			if i == j {
				continue
			}
			exB := exchanges[j]
			priceB, okB := prices[exB]
			if !okB {
				continue
			}

			pair := exA + "-" + exB
			pVals, ok := p.cachedTPs[pair]
			if !ok || len(pVals) == 0 {
				continue
			}
			tp95 := pVals[0]
			diff := priceA - priceB
			alertDiff := math.Abs(diff - tp95)

			allAlertDiffs = append(allAlertDiffs, alertDiffResult{
				Pair:      pair,
				ExA:       exA,
				ExB:       exB,
				PriceA:    priceA,
				PriceB:    priceB,
				Diff:      diff,
				TP95:      tp95,
				AlertDiff: alertDiff,
			})
		}
	}

	sort.Slice(allAlertDiffs, func(i, j int) bool {
		return allAlertDiffs[i].AlertDiff > allAlertDiffs[j].AlertDiff
	})

	// Print top 15 alert diffs (only when there are trades)
	if hasTrades && len(allAlertDiffs) > 0 {
		fmt.Printf("\n--- Top 10 AlertDiffs (%s) ---\n", time.Now().Format("15:04:05.000"))
		limit := 10
		if len(allAlertDiffs) < limit {
			limit = len(allAlertDiffs)
		}
		for i := 0; i < limit; i++ {
			res := allAlertDiffs[i]
			trendA := "-"
			trendB := "-"
			if res.Diff > res.TP95 {
				trendA = "DOWN"
				trendB = "UP"
			} else if res.Diff < res.TP95 {
				trendA = "UP"
				trendB = "DOWN"
			}

			fmt.Printf("%d. %s(%.4f, %s) vs %s(%.4f, %s) | Diff: %.4f | TP95: %.4f | AlertDiff: %.4f\n",
				i+1, res.ExA, res.PriceA, trendA, res.ExB, res.PriceB, trendB, res.Diff, res.TP95, res.AlertDiff)
		}
	}

	// Accumulated signals from this tick (used later in broadcast)
	var pendingSignals []hub.SignalPoint

	// Count UP/DOWN per exchange from top 20 alert diffs
	if len(allAlertDiffs) > 0 {
		type exTrend struct {
			up   int
			down int
		}
		counts := make(map[string]*exTrend)

		topN := signalTopN
		if len(allAlertDiffs) < topN {
			topN = len(allAlertDiffs)
		}

		for i := 0; i < topN; i++ {
			r := allAlertDiffs[i]
			// Only count pairs where alert is significant (> 50% of TP95)
			if r.AlertDiff <= signalMinAlertDiff {
				continue
			}
			if counts[r.ExA] == nil {
				counts[r.ExA] = &exTrend{}
			}
			if counts[r.ExB] == nil {
				counts[r.ExB] = &exTrend{}
			}

			if r.Diff > r.TP95 {
				counts[r.ExA].down++
				counts[r.ExB].up++
			} else if r.Diff < r.TP95 {
				counts[r.ExA].up++
				counts[r.ExB].down++
			}
		}

		type kv struct {
			ex       string
			up, down int
		}
		var sorted []kv
		for ex, c := range counts {
			sorted = append(sorted, kv{ex, c.up, c.down})
		}
		sort.Slice(sorted, func(i, j int) bool {
			return (sorted[i].up + sorted[i].down) > (sorted[j].up + sorted[j].down)
		})

		fmt.Printf("\n--- Exchange UP/DOWN (top %d pairs, %s) ---\n", topN, time.Now().Format("15:04:05.000"))
		for _, s := range sorted {
			total := s.up + s.down
			fmt.Printf("  %-22s  UP=%-3d  DOWN=%-3d  total=%d\n", s.ex, s.up, s.down, total)
		}

		// Compute top alertDiff per exchange from top pairs
		topAlert := make(map[string]float64)
		for i := 0; i < topN; i++ {
			r := allAlertDiffs[i]
			if r.AlertDiff > topAlert[r.ExA] {
				topAlert[r.ExA] = r.AlertDiff
			}
			if r.AlertDiff > topAlert[r.ExB] {
				topAlert[r.ExB] = r.AlertDiff
			}
		}

		// Derive signals: UP >= 80% of total → UP signal, DOWN >= 80% → DOWN signal (min total 3)
		var signals []hub.SignalPoint
		ts := time.Now().UnixMilli()

		for _, s := range sorted {
			total := s.up + s.down
			if total < signalMinTotal {
				continue
			}
			exPrice := prices[s.ex]
			// Trend value: top alertDiff / 2
			trendVal := topAlert[s.ex] / 2.0
			upRatio := float64(s.up) / float64(total)
			downRatio := float64(s.down) / float64(total)
			if upRatio >= signalRatioThreshold {
				signals = append(signals, hub.SignalPoint{
					Exchange:   s.ex,
					Signal:     "up",
					Price:      exPrice,
					Ts:         ts,
					TrendValue: trendVal,
				})
			} else if downRatio >= signalRatioThreshold {
				signals = append(signals, hub.SignalPoint{
					Exchange:   s.ex,
					Signal:     "down",
					Price:      exPrice,
					Ts:         ts,
					TrendValue: trendVal,
				})
			}
		}

		// Filter to binance_future only
		var bfSignals []hub.SignalPoint
		for _, sig := range signals {
			if sig.Exchange == "binance_future" {
				bfSignals = append(bfSignals, sig)
			}
		}

		if len(signals) > 0 {
			fmt.Printf("\n--- Signals (%s) ---\n", time.Now().Format("15:04:05.000"))
			for _, sig := range signals {
				fmt.Printf("  %-22s  %s @ %.4f\n", sig.Exchange, sig.Signal, sig.Price)
			}
			pendingSignals = bfSignals
		}
	}
	// Send binance_future price (+ signals + accuracy) to frontend
	if p.hub != nil {
		if bfPrice, ok := prices["binance_future"]; ok {
			nowTs := time.Now().UnixMilli()

			// Record signals into history for accuracy tracking
			for _, sig := range pendingSignals {
				p.signalHist = append(p.signalHist, sigEntry{ts: nowTs, signal: sig.Signal})
			}
			// Prune entries older than 300ms
			cutoff := nowTs - 1100
			keep := 0
			for i, e := range p.signalHist {
				if e.ts >= cutoff {
					keep = i
					break
				}
			}
			p.signalHist = p.signalHist[keep:]

			// Check sharp price movement (> 0.5) for accuracy (after 20s warmup)
			if time.Since(p.startTime) >= 20*time.Second && p.lastCheckPrice > 0 && math.Abs(bfPrice-p.lastCheckPrice) > 0.01 {
				diff := bfPrice - p.lastCheckPrice
				expectedSignal := "up"
				if diff < 0 {
					expectedSignal = "down"
				}

				checkWindow := func(lookbackMs int64, ws *hub.WindowStats) {
					// Find the last (most recent) signal within the lookback window
					var lastSig *sigEntry
					for i := len(p.signalHist) - 1; i >= 0; i-- {
						e := &p.signalHist[i]
						if nowTs-e.ts <= lookbackMs {
							lastSig = e
							break
						}
					}
					if lastSig == nil {
						ws.Miss++
					} else if lastSig.signal == expectedSignal {
						ws.Success++
					} else {
						ws.Fail++
					}
				}

				checkWindow(30, &p.accStats.W30)
				checkWindow(100, &p.accStats.W100)
				checkWindow(250, &p.accStats.W250)
				checkWindow(1000, &p.accStats.W1000)

				fmt.Printf("\n--- Accuracy --- 30ms: +%d/-%d/?%d | 100ms: +%d/-%d/?%d | 250ms: +%d/-%d/?%d | 1000ms: +%d/-%d/?%d\n",
					p.accStats.W30.Success, p.accStats.W30.Fail, p.accStats.W30.Miss,
					p.accStats.W100.Success, p.accStats.W100.Fail, p.accStats.W100.Miss,
					p.accStats.W250.Success, p.accStats.W250.Fail, p.accStats.W250.Miss,
					p.accStats.W1000.Success, p.accStats.W1000.Fail, p.accStats.W1000.Miss)
			}
			p.lastCheckPrice = bfPrice

			accCopy := p.accStats
			p.hub.BroadcastPrice(hub.PriceTick{
				Ts:      nowTs,
				Price:   bfPrice,
				Signals: pendingSignals,
				Acc:     &accCopy,
			})
		}
	}

	// Reset 5ms window
	for k := range p.tradeCount5ms {
		p.prevPrices[k] = prices[k]
		delete(p.tradeCount5ms, k)
		delete(p.tradeSum5ms, k)
		delete(p.lastPrice5ms, k)
	}
}

type alertDiffResult struct {
	Pair      string
	ExA       string
	ExB       string
	PriceA    float64
	PriceB    float64
	Diff      float64
	TP95      float64
	AlertDiff float64
}

func percentiles(data []float64, ps ...float64) []float64 {
	if len(data) == 0 {
		return make([]float64, len(ps))
	}
	sorted := make([]float64, len(data))
	copy(sorted, data)
	sort.Float64s(sorted)

	res := make([]float64, len(ps))
	for i, p := range ps {
		idx := int(math.Ceil(float64(len(sorted))*p/100.0)) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sorted) {
			idx = len(sorted) - 1
		}
		res[i] = sorted[idx]
	}
	return res
}
