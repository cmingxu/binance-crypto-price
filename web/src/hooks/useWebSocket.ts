import { useEffect, useRef, useState, useCallback } from 'react'

const MAX_POINTS = 300
const MAX_SIGNALS = 200
const FLUSH_MS = 200

// Lightweight payload from backend (binance_future only)
export interface WindowStats {
  success: number
  fail: number
  miss: number
}

export interface AccuracyStats {
  w30: WindowStats
  w100: WindowStats
  w250: WindowStats
  w1000: WindowStats
}

export interface PriceTick {
  ts: number
  price: number
  signals: SignalPoint[]
  acc?: AccuracyStats
}

export interface SignalPoint {
  exchange: string
  signal: string // "up" or "down"
  price: number
  ts: number
  trend_value: number
}

export interface PricePoint {
  time: string
  price: number
}

export interface SignalMarker {
  time: string
  price: number
  exchange: string
  signal: string
  trendValue: number
}

interface UseWebSocketReturn {
  latestPrice: number | null
  chartData: PricePoint[]
  signalMarkers: SignalMarker[]
  accuracy: AccuracyStats | null
  connected: boolean
  reconnect: () => void
  pause: () => void
  resume: () => void
}

function formatTimestamp(tsMs: number): string {
  const d = new Date(tsMs)
  return (
    d.toLocaleTimeString('en-US', {
      hour12: false,
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    }) +
    '.' +
    String(d.getMilliseconds()).padStart(3, '0')
  )
}

export function useWebSocket(url: string): UseWebSocketReturn {
  const [latestPrice, setLatestPrice] = useState<number | null>(null)
  const [chartData, setChartData] = useState<PricePoint[]>([])
  const [signalMarkers, setSignalMarkers] = useState<SignalMarker[]>([])
  const [accuracy, setAccuracy] = useState<AccuracyStats | null>(null)
  const [connected, setConnected] = useState(false)
  const wsRef = useRef<WebSocket | null>(null)
  const reconnectTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const connectRef = useRef<() => void>(() => {})

  // Mutable refs for batched chart data (avoid React re-render on every tick)
  const priceBufRef = useRef<PricePoint[]>([])
  const signalBufRef = useRef<SignalMarker[]>([])
  const intervalRef = useRef<ReturnType<typeof setInterval> | null>(null)
  const pausedRef = useRef(false)

  const flushNow = useCallback(() => {
    if (priceBufRef.current.length > 0) {
      setChartData((prev) => {
        const next = [...prev, ...priceBufRef.current]
        priceBufRef.current = []
        if (next.length > MAX_POINTS) return next.slice(-MAX_POINTS)
        return next
      })
    }
    if (signalBufRef.current.length > 0) {
      setSignalMarkers((prev) => {
        const next = [...prev, ...signalBufRef.current]
        signalBufRef.current = []
        if (next.length > MAX_SIGNALS) return next.slice(-MAX_SIGNALS)
        return next
      })
    }
  }, [])

  // Flush buffered data every 200ms (skip if paused)
  useEffect(() => {
    intervalRef.current = setInterval(() => {
      if (pausedRef.current) return
      flushNow()
    }, FLUSH_MS)
    return () => {
      if (intervalRef.current) clearInterval(intervalRef.current)
    }
  }, [flushNow])

  const pause = useCallback(() => {
    pausedRef.current = true
  }, [])

  const resume = useCallback(() => {
    pausedRef.current = false
    // Flush all accumulated data immediately on resume
    flushNow()
  }, [flushNow])

  const connect = useCallback(() => {
    if (wsRef.current?.readyState === WebSocket.OPEN) return

    const ws = new WebSocket(url)
    wsRef.current = ws

    ws.onopen = () => {
      console.log('[ws] connected')
      setConnected(true)
    }

    ws.onmessage = (event) => {
      try {
        const tick: PriceTick = JSON.parse(event.data)
        if (!tick.price || tick.price <= 0) return

        setLatestPrice(tick.price)
        if (tick.acc) setAccuracy(tick.acc)

        const timeStr = formatTimestamp(tick.ts)
        priceBufRef.current.push({ time: timeStr, price: tick.price })

        if (tick.signals && tick.signals.length > 0) {
          for (const s of tick.signals) {
            signalBufRef.current.push({
              time: timeStr,
              price: s.price,
              exchange: s.exchange,
              signal: s.signal,
              trendValue: s.trend_value,
            })
          }
        }
      } catch (err) {
        console.log('[ws] parse error:', err)
      }
    }

    ws.onclose = (e) => {
      console.log('[ws] closed', e.code)
      setConnected(false)
      reconnectTimerRef.current = setTimeout(() => connectRef.current(), 1000)
    }

    ws.onerror = () => ws.close()
  }, [url])

  useEffect(() => { connectRef.current = connect }, [connect])

  useEffect(() => {
    connect()
    return () => {
      if (reconnectTimerRef.current) clearTimeout(reconnectTimerRef.current)
      if (intervalRef.current) clearInterval(intervalRef.current)
      if (wsRef.current) wsRef.current.close()
    }
  }, [connect])

  const reconnect = useCallback(() => {
    if (wsRef.current) wsRef.current.close()
    connect()
  }, [connect])

  return { latestPrice, chartData, signalMarkers, accuracy, connected, reconnect, pause, resume }
}
