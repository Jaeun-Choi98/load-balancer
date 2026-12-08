import { useCallback, useEffect, useRef, useState } from 'react'
import { errorMessage } from '../api/client'
import { getStatus, getTraffic } from '../api/lb'
import type { Status, TrafficRequest, TrafficState } from '../api/types'
import { useSSE } from './useSSE'

const RECENT_MAX = 100
// HA 상대 노드 상태(마지막 하트비트)는 이벤트가 없어서 주기적으로 다시 읽는다
const STATUS_REFRESH_MS = 5000

// RecentRequest 는 목록 key 로 쓸 순번을 붙인 요청이다 (1초마다 목록이 밀려도 행이 다시 만들어지지 않게)
export interface RecentRequest extends TrafficRequest {
  seq: number
}

let seq = 0
const withSeq = (rs: TrafficRequest[]): RecentRequest[] => rs.map((r) => ({ ...r, seq: ++seq }))

export interface LiveData {
  status: Status | null
  statusError: string | null
  traffic: TrafficState | null // 가장 최근 1초 집계
  requests: RecentRequest[] // 최신 것부터
  connected: boolean
  refreshStatus: () => void
}

// useLiveData 는 상태(GET /api/status)와 SSE(traffic, ha, backend)를 묶어 제공한다.
export function useLiveData(enabled: boolean): LiveData {
  const [status, setStatus] = useState<Status | null>(null)
  const [statusError, setStatusError] = useState<string | null>(null)
  const [traffic, setTraffic] = useState<TrafficState | null>(null)
  const [requests, setRequests] = useState<RecentRequest[]>([])
  const debounce = useRef<number | undefined>(undefined)

  const refreshStatus = useCallback(() => {
    getStatus()
      .then((s) => {
        setStatus(s)
        setStatusError(null)
      })
      .catch((e: unknown) => setStatusError(errorMessage(e)))
  }, [])

  // ha/backend 이벤트가 몰려 와도 한 번만 다시 읽는다
  const refreshSoon = useCallback(() => {
    window.clearTimeout(debounce.current)
    debounce.current = window.setTimeout(refreshStatus, 200)
  }, [refreshStatus])

  useEffect(() => {
    if (!enabled) return
    refreshStatus()
    getTraffic()
      .then((t) => setRequests(withSeq(t.requests)))
      .catch(() => {})
    const timer = window.setInterval(refreshStatus, STATUS_REFRESH_MS)
    return () => {
      window.clearInterval(timer)
      window.clearTimeout(debounce.current)
    }
  }, [enabled, refreshStatus])

  const connected = useSSE(
    '/sse/connect',
    enabled,
    {
      traffic: (data) => {
        const t = JSON.parse(data) as TrafficState
        setTraffic(t)
        if (t.requests.length > 0) {
          setRequests((prev) => [...withSeq(t.requests), ...prev].slice(0, RECENT_MAX))
        }
      },
      ha: refreshSoon,
      backend: refreshSoon,
    },
    refreshStatus,
  )

  return { status, statusError, traffic, requests, connected, refreshStatus }
}
