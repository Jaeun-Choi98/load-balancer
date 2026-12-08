import type { BaseResponse } from './types'

// internal/transport/http-rest/response/base_response.go
export const RESULT = {
  SUCCESS: 0,
  INVALID_TOKEN: 6,
} as const

export class ApiError extends Error {
  readonly result: number | null
  readonly status: number

  constructor(message: string, status: number, result: number | null) {
    super(message)
    this.status = status
    this.result = result
  }
}

let onUnauthorized: () => void = () => {}

// 세션이 없거나 만료되면 호출된다. App 이 로그인 화면으로 보낸다.
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn
}

// request 는 BaseResponse 를 풀어 data 를 돌려준다. result 가 성공이 아니면 ApiError 를 던진다.
export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError('서버에 연결할 수 없습니다.', 0, null)
  }

  let parsed: BaseResponse<unknown> | null = null
  try {
    parsed = (await res.json()) as BaseResponse<unknown>
  } catch {
    parsed = null
  }

  if (parsed?.result === RESULT.INVALID_TOKEN || res.status === 401) {
    onUnauthorized()
    throw new ApiError('로그인이 필요합니다.', res.status, RESULT.INVALID_TOKEN)
  }
  if (!res.ok || parsed === null || parsed.result !== RESULT.SUCCESS) {
    const msg = typeof parsed?.data === 'string' && parsed.data !== '' ? parsed.data : `요청에 실패했습니다. (HTTP ${res.status})`
    throw new ApiError(msg, res.status, parsed?.result ?? null)
  }
  return parsed.data as T
}

export function errorMessage(e: unknown): string {
  return e instanceof Error ? e.message : String(e)
}
