import { useEffect, useRef, useState } from 'react'

type Handlers = Record<string, (data: string) => void>

// useSSE 는 EventSource 로 서버 이벤트를 받는다. handlers 의 키가 이벤트 이름이다.
// 서버가 재시작되거나 세션이 만료되어 연결이 닫히면 3초 뒤 onRetry 를 부르고 다시 연결한다.
export function useSSE(url: string, enabled: boolean, handlers: Handlers, onRetry?: () => void): boolean {
  const handlersRef = useRef(handlers)
  const retryRef = useRef(onRetry)
  useEffect(() => {
    handlersRef.current = handlers
    retryRef.current = onRetry
  })
  const [connected, setConnected] = useState(false)

  useEffect(() => {
    if (!enabled) return
    let es: EventSource | null = null
    let timer: number | undefined
    let disposed = false

    const open = () => {
      es = new EventSource(url)
      es.onopen = () => setConnected(true)
      es.onerror = () => {
        setConnected(false)
        // CONNECTING 이면 브라우저가 스스로 재연결한다. CLOSED(응답 오류)일 때만 직접 다시 연다
        if (es?.readyState === EventSource.CLOSED && !disposed) {
          es.close()
          timer = window.setTimeout(() => {
            retryRef.current?.()
            if (!disposed) open()
          }, 3000)
        }
      }
      for (const name of Object.keys(handlersRef.current)) {
        es.addEventListener(name, (e) => handlersRef.current[name]?.((e as MessageEvent<string>).data))
      }
    }
    open()

    return () => {
      disposed = true
      window.clearTimeout(timer)
      es?.close()
      setConnected(false)
    }
  }, [url, enabled])

  return connected
}
