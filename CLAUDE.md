# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

**Build (production):**
```bash
make build          # builds frontend (npm install + vite build) then Go binary with embedded UI assets
```

**Build Go binary only (embed build tag):**
```bash
CGO_ENABLED=0 go build -tags embed -o bin/app ./cmd/willing
```

**Development:**
```bash
make dev            # runs the Go server directly (without embed, serves webui/dist from disk)
```

For frontend-only dev with HMR proxy:
```bash
cd web && npm run dev   # Vite dev server proxying /api and /ws to :8081
```
Then start the Go server separately on port 8081: `ADMIN_ADDR=:8081 make dev`

**Testing & Linting:**
```bash
make test           # go test ./...
make vet            # go vet ./...
make web-lint       # eslint across the web/ dir
```

**Frontend (standalone):**
```bash
cd web
npm install         # install deps
npm run build       # TypeScript compile + Vite build → webui/dist/
npm run lint        # ESLint
```

## Architecture

Go backend + React frontend for real-time crypto price monitoring across multiple exchanges. The Go binary serves the REST API, WebSocket endpoint, and the frontend SPA as a single process.

### Go backend

- **`cmd/willing/main.go`** — entry point. Loads config, opens optional DB, creates the WebSocket hub, starts 10 exchange WebSocket streams, starts the 5ms tick processor, and runs the HTTP server. Accepts `-symbol` flag (default `BTCUSDT`).
- **`internal/config/`** — configuration from environment variables (`ADMIN_ADDR`, `DB_DRIVER`, `DB_DSN`, `DATABASE_URL`). Defaults to SQLite at `var/db/app.sqlite`.
- **`internal/db/`** — GORM-based data layer. Supports `sqlite` (via `glebarez/sqlite`) and `postgres`/`pgx`. Auto-migrates the `SystemConfig` model and seeds a singleton row (ID=1). Provides `GetSystemConfig` and `UpdateSystemConfig`.
- **`internal/models/`** — GORM model: `SystemConfig` (ID=1 singleton, fields: `WarnText`, `UpdatedAtUTC`).
- **`internal/admin/`** — Gin-based HTTP handler. Routes:
  - `GET /api/health` — server + DB status
  - `GET /api/system-config` — returns key-value items
  - `PUT /api/system-config` — accepts `{"key":"warn_text","value":"..."}`
  - `GET /api/latest-prices` — REST fallback returning latest tick snapshot
  - `GET /ws` — WebSocket upgrade for frontend real-time data
  - Falls back to serving the SPA `index.html` for unrecognized non-API paths.
- **`internal/exchange/`** — WebSocket clients for 10 exchange trade streams (plain goroutines, no actor framework):
  - `binance.go`: Binance spot + futures
  - `okx.go`: OKX spot + swap
  - `bybit.go`: Bybit spot + linear
  - `gate.go`: Gate spot + futures
  - `bitget.go`: Bitget spot + USDT-futures
  - `trade.go`: shared `Trade` struct and exchange name list
  - `dialer.go`: shared `gorilla/websocket` dialer with optional `SCRAPER_PROXY` support
  - All streams push to a shared buffered `chan Trade` channel (capacity 4096)
- **`internal/ticker/`** — 5ms tick processor. Drains the trade channel, accumulates trades per exchange, and runs `processTick()` on each 5ms tick. Calculates price diffs across all exchange pairs, maintains diff history (rolling 2000 samples), computes TP95 percentiles, prints tick output to stdout, and broadcasts `TickResult` to the frontend WebSocket hub.
- **`internal/hub/`** — WebSocket hub for frontend clients. Standard gorilla/websocket hub pattern: register/unregister, broadcast JSON `TickResult` to all connected clients. Stores latest snapshot for new clients joining mid-stream.

### Frontend (React SPA)

- **`web/`** — React 19 + TypeScript + Vite. Uses Tailwind CSS, Radix UI primitives, Lucide icons, and ECharts for real-time charts.
- **`web/src/App.tsx`** — dashboard: live Binance futures price (large display with green/red change indicator), top alert diffs card, ECharts real-time price line chart, and exchange prices grid.
- **`web/src/hooks/useWebSocket.ts`** — custom hook connecting to `/ws`, parsing `TickResult` JSON, accumulating `PricePoint[]` history (max 300 points), auto-reconnecting on disconnect.
- **`web/src/components/PriceChart.tsx`** — ECharts line chart component with tooltip, data zoom, and gradient area fill. Receives `PricePoint[]` data.
- **`web/src/components/ui/`** — shadcn/ui-style components (button, card, input, table, toast, alert-dialog).
- **`web/vite.config.ts`** — builds output to `../webui/dist/`, proxies `/api` and `/ws` to `localhost:8081` in dev mode.

### WebUI embedding (dual build mode)

The `webui/` package has two build-tag-gated files:
- **`webui_embed.go`** (build tag `embed`) — embeds `webui/dist/` via `//go:embed`. Used for production builds (`make build`).
- **`webui_disk.go`** (build tag `!embed`) — reads `webui/dist/` from the filesystem at runtime. Used in development (`make dev`).

### Data flow

```
Exchange WS streams → chan Trade → ticker.Processor (5ms)
                                    ├── stdout (processTick output)
                                    └── hub.Broadcast → frontend WS clients → ECharts
```

### Database

Default: SQLite at `var/db/app.sqlite` (gitignored). On first run, auto-creates the `system_config` table and seeds the singleton row. Set `DB_DRIVER=pgx` and `DB_DSN=...` (or `DATABASE_URL`) for PostgreSQL. Database is optional — set `DB_DRIVER=none` to skip.

### Key design points

- Single binary: the Go server handles API routes, WebSocket upgrades, and SPA serving. No separate frontend server in production.
- No actor framework — all exchange streams are plain goroutines sharing a channel.
- Vite proxies `/api` and `/ws` to `:8081` in dev. Run Go on `:8081` when using the Vite dev server: `ADMIN_ADDR=:8081 make dev`.
- The `web/go.mod` exists only to satisfy Go tooling when the `web/` directory sits inside the parent module — the frontend is Node, not Go.
