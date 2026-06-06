import { useEffect, useRef } from 'react'
import * as echarts from 'echarts/core'
import 'echarts-gl'
import { LineChart, ScatterChart } from 'echarts/charts'
import {
  GridComponent,
  TooltipComponent,
  TitleComponent,
  DataZoomComponent,
  MarkPointComponent,
} from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'

echarts.use([
  LineChart,
  ScatterChart,
  GridComponent,
  TooltipComponent,
  TitleComponent,
  DataZoomComponent,
  MarkPointComponent,
  CanvasRenderer,
])

interface PricePoint {
  time: string
  price: number
}

interface SignalMarker {
  time: string
  price: number
  exchange: string
  signal: string
  trendValue: number
}

interface PriceChartProps {
  data: PricePoint[]
  signals?: SignalMarker[]
  paused?: boolean
  title?: string
  color?: string
  height?: number | string
}

export function PriceChart({
  data,
  signals = [],
  paused = false,
  title = 'Binance Future Price',
  color = '#e11d48',
}: PriceChartProps) {
  const containerRef = useRef<HTMLDivElement>(null)
  const chartRef = useRef<echarts.ECharts | null>(null)

  // Init chart once on mount
  useEffect(() => {
    if (!containerRef.current) return
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const instance = echarts.init(containerRef.current, null, { renderer: 'webgl' as any })
    chartRef.current = instance

    instance.setOption({
      title: { text: title, left: 'center', textStyle: { color: '#64748b', fontSize: 14 } },
      tooltip: { trigger: 'axis' },
      grid: { top: 40, right: 20, bottom: 60, left: 60 },
      xAxis: { type: 'category', data: [], axisLabel: { color: '#94a3b8', fontSize: 11 } },
      yAxis: { type: 'value', min: 0, max: 100, axisLabel: { color: '#94a3b8', fontSize: 11 }, splitLine: { lineStyle: { color: '#f1f5f9' } } },
      dataZoom: [{ type: 'inside', start: 0, end: 100 }],
      series: [{ name: 'Price', type: 'line', data: [], symbol: 'none', lineStyle: { color, width: 1.5 }, areaStyle: { color: 'rgba(225, 29, 72, 0.08)' } }],
    })

    const handleResize = () => instance.resize()
    window.addEventListener('resize', handleResize)

    return () => {
      window.removeEventListener('resize', handleResize)
      instance.dispose()
      chartRef.current = null
    }
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  // Update data on every 200ms flush (skip if paused)
  useEffect(() => {
    const instance = chartRef.current
    if (!instance || paused) return

    const times = data.map((d) => d.time)
    const prices = data.map((d) => d.price)

    // Y-axis range: last price ± 50
    const lastPrice = prices.length > 0 ? prices[prices.length - 1] : 0
    const yMin = lastPrice - 50
    const yMax = lastPrice + 50

    const upMarkers = signals
      .filter((s) => s.signal === 'up')
      .map((s) => ({
        coord: [s.time, s.price] as [string, number],
        symbol: 'arrow' as const,
        symbolRotate: 0,
        symbolSize: 16,
        symbolOffset: [0, '-50%'],
        itemStyle: { color: '#10b981' },
        label: {
          show: true,
          position: 'top' as const,
          fontSize: 9,
          color: '#10b981',
          formatter: `+${s.trendValue.toFixed(2)}`,
        },
      }))

    const downMarkers = signals
      .filter((s) => s.signal === 'down')
      .map((s) => ({
        coord: [s.time, s.price] as [string, number],
        symbol: 'arrow' as const,
        symbolRotate: 180,
        symbolSize: 16,
        symbolOffset: [0, '50%'],
        itemStyle: { color: '#ef4444' },
        label: {
          show: true,
          position: 'bottom' as const,
          fontSize: 9,
          color: '#ef4444',
          formatter: `-${s.trendValue.toFixed(2)}`,
        },
      }))

    instance.setOption({
      xAxis: { data: times, axisLabel: { interval: Math.max(Math.floor(times.length / 10), 1) } },
      yAxis: { min: yMin, max: yMax },
      series: [{
        data: prices,
        markPoint: times.length > 0 ? { silent: false, symbol: 'arrow', data: [...upMarkers, ...downMarkers] } : undefined,
      }],
    })
  }, [data, signals, paused])

  return (
    <div className="bg-white rounded-lg border shadow-sm p-2 h-full">
      <div ref={containerRef} style={{ width: '100%', height: '100%' }} />
    </div>
  )
}
