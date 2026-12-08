import { request } from './client'
import type { EnvFile, EnvSection, LBSpec, Status, TrafficRequest } from './types'

export const login = (id: string, password: string) => request<{ id: string }>('POST', '/api/login', { id, password })
export const logout = () => request<null>('POST', '/api/logout')
export const getMe = () => request<{ id: string }>('GET', '/api/me')

export const getStatus = () => request<Status>('GET', '/api/status')
export const getConfig = () => request<LBSpec>('GET', '/api/config')
export const putConfig = (spec: LBSpec) => request<LBSpec>('PUT', '/api/config', spec)

export const getTraffic = () => request<{ requests: TrafficRequest[] }>('GET', '/api/traffic')

export const getEnv = () => request<EnvFile>('GET', '/api/env')
export const putEnv = (sections: EnvSection[]) => request<EnvFile>('PUT', '/api/env', { sections })
export const restart = () => request<null>('POST', '/api/restart')
