import { request } from './client'
import type { ConfigSaveResult, EnvFile, EnvSaveResult, EnvSection, LBSpec, Status, TrafficRequest } from './types'

export const login = (id: string, password: string) => request<{ id: string }>('POST', '/api/login', { id, password })
export const logout = () => request<null>('POST', '/api/logout')
export const getMe = () => request<{ id: string }>('GET', '/api/me')

export const getStatus = () => request<Status>('GET', '/api/status')
export const getConfig = () => request<LBSpec>('GET', '/api/config')
export const putConfig = (spec: LBSpec) => request<ConfigSaveResult>('PUT', '/api/config', spec)
export const pushConfig = () => request<null>('POST', '/api/config/push')

export const getTraffic = () => request<{ requests: TrafficRequest[]; errors: TrafficRequest[] }>('GET', '/api/traffic')

export const getEnv = () => request<EnvFile>('GET', '/api/env')
// 두 노드 env.ini 를 함께 저장한다 (양쪽 검사 후). null 인 쪽은 저장하지 않는다
export const putClusterEnv = (self: EnvSection[] | null, peer: EnvSection[] | null) =>
  request<EnvSaveResult>('PUT', '/api/cluster/env', { self, peer })
export const restart = () => request<null>('POST', '/api/restart')

// 상대 노드 (이 노드가 대신 호출)
export const getPeerEnv = () => request<EnvFile>('GET', '/api/peer/env')
export const restartPeer = () => request<null>('POST', '/api/peer/restart')
