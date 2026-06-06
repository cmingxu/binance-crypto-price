import { useState, useEffect, useRef, useMemo } from 'react'
import { useWebSocket, type WindowStats } from './hooks/useWebSocket'
import { PriceChart } from './components/PriceChart'

function rates(ws: WindowStats) {
  const total = ws.success + ws.fail + ws.miss
  if (total === 0) return { s: '—', f: '—', m: '—' }
  return {
    s: ((ws.success / total) * 100).toFixed(0) + '%',
    f: ((ws.fail / total) * 100).toFixed(0) + '%',
    m: ((ws.miss / total) * 100).toFixed(0) + '%',
  }
}

function fmtWindow(ws: WindowStats, label: string): string {
  const r = rates(ws)
  return `${label} S:${r.s} F:${r.f} M:${r.m}`
}

export default function App() {
  const { latestPrice, chartData, signalMarkers, accuracy, connected, pause, resume } = useWebSocket(
    `${location.protocol === 'https:' ? 'wss:' : 'ws:'}//${location.host}/ws`
  )

  const [paused, setPaused] = useState(false)
  const pausedRef = useRef(false)

  const togglePause = () => {
    if (pausedRef.current) {
      resume()
      pausedRef.current = false
      setPaused(false)
    } else {
      pause()
      pausedRef.current = true
      setPaused(true)
    }
  }

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.code === 'Space') {
        e.preventDefault()
        togglePause()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  const accText = useMemo(() => {
    if (!accuracy) return null
    const r30 = rates(accuracy.w30)
    const r100 = rates(accuracy.w100)
    const r250 = rates(accuracy.w250)
    const r1000 = rates(accuracy.w1000)
    return (
      <span className="flex items-center gap-2">
        <span className="text-[10px] text-muted-foreground">Acc:</span>
        <span className="text-[10px] tabular-nums" title={fmtWindow(accuracy.w30, '30ms')}>
          30ms <span className="text-emerald-600">S:{r30.s}</span>{' '}
          <span className="text-red-500">F:{r30.f}</span>{' '}
          <span className="text-slate-400">M:{r30.m}</span>
        </span>
        <span className="text-slate-300">|</span>
        <span className="text-[10px] tabular-nums" title={fmtWindow(accuracy.w100, '100ms')}>
          100ms <span className="text-emerald-600">S:{r100.s}</span>{' '}
          <span className="text-red-500">F:{r100.f}</span>{' '}
          <span className="text-slate-400">M:{r100.m}</span>
        </span>
        <span className="text-slate-300">|</span>
        <span className="text-[10px] tabular-nums" title={fmtWindow(accuracy.w250, '250ms')}>
          250ms <span className="text-emerald-600">S:{r250.s}</span>{' '}
          <span className="text-red-500">F:{r250.f}</span>{' '}
          <span className="text-slate-400">M:{r250.m}</span>
        </span>
        <span className="text-slate-300">|</span>
        <span className="text-[10px] tabular-nums" title={fmtWindow(accuracy.w1000, '1000ms')}>
          1s <span className="text-emerald-600">S:{r1000.s}</span>{' '}
          <span className="text-red-500">F:{r1000.f}</span>{' '}
          <span className="text-slate-400">M:{r1000.m}</span>
        </span>
      </span>
    )
  }, [accuracy])

  return (
    <div className="h-screen bg-slate-50 flex flex-col">
      {/* Status bar */}
      <div className="flex items-center justify-between px-4 py-1.5 bg-white border-b text-xs">
        <span className="text-muted-foreground">
          BTC/USDT Binance Futures
          {latestPrice !== null && (
            <span className="ml-2 font-mono font-semibold text-foreground">
              ${latestPrice.toFixed(2)}
            </span>
          )}
        </span>
        <div className="flex items-center gap-3">
          {accText}
          <button
            onClick={togglePause}
            className={`px-2 py-0.5 rounded text-[11px] font-medium border ${paused ? 'bg-amber-50 text-amber-700 border-amber-300' : 'bg-slate-50 text-slate-500 border-slate-200 hover:bg-slate-100'}`}
          >
            {paused ? '▶ Resume' : '⏸ Pause'}
          </button>
          <span className={connected ? 'text-emerald-600' : 'text-red-500'}>
            {connected ? '● live' : '○ connecting...'}
          </span>
        </div>
      </div>

      {/* Chart */}
      <div className="flex-1 min-h-0 p-4">
        <PriceChart data={chartData} signals={signalMarkers} paused={paused} />
      </div>
    </div>
  )
}
