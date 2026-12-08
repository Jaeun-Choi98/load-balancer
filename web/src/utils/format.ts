const numberFormat = new Intl.NumberFormat('ko-KR')

export const formatNumber = (n: number) => numberFormat.format(n)

export const formatLatency = (ms: number) => (ms < 10 ? ms.toFixed(1) : formatNumber(Math.round(ms))) + ' ms'

// "10.0.0.100/24" -> "10.0.0.100"
export const vipAddress = (cidr: string) => cidr.split('/')[0] ?? ''

// ":8000" -> ["", "8000"], "[::1]:80" -> ["[::1]", "80"]
export function splitHostPort(addr: string): [string, string] {
  const i = addr.lastIndexOf(':')
  return i < 0 ? [addr, ''] : [addr.slice(0, i), addr.slice(i + 1)]
}

// 리스너 수신 주소를 표시용으로 바꾼다. 호스트가 비어 있으면 VIP(없으면 *)로 들어온다.
export function entryAddress(listenerAddr: string, vip: string): string {
  const [host, port] = splitHostPort(listenerAddr)
  const shown = host === '' || host === '0.0.0.0' || host === '[::]' ? vipAddress(vip) || '*' : host
  return `${shown}:${port}`
}

// L7 규칙을 트래픽 기록의 route 값과 같은 형태로 만든다 (proxy/l7.go: Host+PathPrefix)
export const routeKey = (host: string, pathPrefix: string) => host + pathPrefix
