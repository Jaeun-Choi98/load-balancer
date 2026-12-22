import { useCallback, useEffect, useRef, useState } from 'react'
import { errorMessage } from '../api/client'
import { getStatus, getTraffic } from '../api/lb'
import type { Status, TrafficRequest, TrafficState } from '../api/types'
import { useSSE } from './useSSE'

// 서버 보관 수와 같다 (lb-service/traffic.go: recentMax, errorsMax)
const REQUESTS_MAX = 500
const ERRORS_MAX = 200
// HA 상대 노드 상태(마지막 하트비트)는 이벤트가 없어서 주기적으로 다시 읽는다
const STATUS_REFRESH_MS = 5000

export interface LiveData {
  status: Status | null
  statusError: string | null
  traffic: TrafficState | null // 가장 최근 1초 집계
  requests: TrafficRequest[] // 최근 요청, 최신 것부터
  errors: TrafficRequest[] // 최근 오류, 최신 것부터 (성공 요청에 밀려나지 않음)
  connected: boolean
  refreshStatus: () => void
}

// merge 는 새 요청을 앞에 붙인다. 처음 읽은 목록과 SSE 가 겹칠 수 있어 id 로 중복을 뺀다.
// 노드가 재시작해 id 가 다시 작아지면 이전 목록은 버린다.
function merge(prev: TrafficRequest[], next: TrafficRequest[], max: number): TrafficRequest[] {
  if (next.length === 0) return prev
  const top = prev[0]?.id ?? 0
  if (next[0].id < top && next.every((r) => r.id < top)) return next.slice(0, max)
  return [...next.filter((r) => r.id > top), ...prev].slice(0, max)
}

// useLiveData 는 상태(GET /api/status)와 SSE(traffic, ha, backend)를 묶어 제공한다.
export function useLiveData(enabled: boolean): LiveData {
  const [status, setStatus] = useState<Status | null>(null)
  const [statusError, setStatusError] = useState<string | null>(null)
  const [traffic, setTraffic] = useState<TrafficState | null>(null)
  const [requests, setRequests] = useState<TrafficRequest[]>([])
  const [errors, setErrors] = useState<TrafficRequest[]>([])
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

  // 처음 연결할 때와 다시 연결될 때(노드 재시작, VIP 전환) 목록 전체를 다시 읽는다
  const reload = useCallback(() => {
    refreshStatus()
    getTraffic()
      .then((t) => {
        setRequests(t.requests)
        setErrors(t.errors)
      })
      .catch(() => {})
  }, [refreshStatus])

  useEffect(() => {
    if (!enabled) return
    reload()
    const timer = window.setInterval(refreshStatus, STATUS_REFRESH_MS)
    return () => {
      window.clearInterval(timer)
      window.clearTimeout(debounce.current)
    }
  }, [enabled, reload, refreshStatus])

  const connected = useSSE(
    '/sse/connect',
    enabled,
    {
      traffic: (data) => {
        const t = JSON.parse(data) as TrafficState
        setTraffic(t)
        setRequests((prev) => merge(prev, t.requests, REQUESTS_MAX))
        setErrors((prev) => merge(prev, t.errors ?? [], ERRORS_MAX))
      },
      ha: refreshSoon,
      backend: refreshSoon,
    },
    reload,
  )

  return { status, statusError, traffic, requests, errors, connected, refreshStatus }
}
