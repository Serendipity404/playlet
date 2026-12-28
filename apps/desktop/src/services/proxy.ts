import { call } from './core'

export type ProxyProtocol = 'http' | 'https' | 'socks5' | 'socks4'
export const proxyProtocols: ProxyProtocol[] = ['http', 'https', 'socks5', 'socks4']

export interface ProxyProfile {
  id: string
  name: string
  protocol: ProxyProtocol
  host: string
  port: number
  username?: string
  hasAuth: boolean
}
export interface ProxyState {
  profiles: ProxyProfile[]
  default: string
  routes: Record<string, string>
}
export interface ProxyTestResult {
  ok: boolean
  status?: number
  latencyMs: number
  ip?: string
  error?: string
}
export interface ProxyInput {
  id?: string
  name: string
  protocol: ProxyProtocol
  host: string
  port: number
  username?: string
  /** Omitted keeps the stored password when editing; an empty string clears it. */
  password?: string
}

export function proxyState() {
  return call<ProxyState>('proxyState')
}

// saveProxy preserves the existing password when the field is absent, so only
// send it when the user entered one or explicitly cleared authentication.
export function proxySaveParams(input: ProxyInput, editing = false) {
  const params: Record<string, unknown> = {
    name: input.name.trim(),
    protocol: input.protocol,
    host: input.host.trim(),
    port: Number(input.port),
    username: input.username?.trim() ?? '',
  }
  if (input.id) params.id = input.id
  // SOCKS4 has no password authentication, so always clear a stored password.
  if (input.protocol === 'socks4') params.password = ''
  else if (input.password) params.password = input.password
  else if (editing && !(input.username?.trim() ?? '')) params.password = ''
  return params
}

export function saveProxy(input: ProxyInput, editing = false) {
  return call<{ profile: ProxyProfile; state: ProxyState }>('saveProxy', proxySaveParams(input, editing))
}

export function deleteProxy(id: string) {
  return call<ProxyState>('deleteProxy', { id })
}

export function setDefaultProxy(id: string) {
  return call<ProxyState>('setDefaultProxy', { id })
}

export function setSourceProxy(source: string, route: string) {
  return call<ProxyState>('setSourceProxy', { source, route })
}

export async function testProxy(id: string, url?: string, timeoutMs?: number) {
  const params: Record<string, unknown> = { id }
  if (url?.trim()) params.url = url.trim()
  if (timeoutMs) params.timeoutMs = timeoutMs
  const response = await call<{ result: ProxyTestResult }>('testProxy', params)
  return response.result
}

export function profileRoute(id: string) {
  return `profile:${id}`
}

export function defaultRouteLabel(state?: ProxyState) {
  if (!state) return ''
  const profile = state.profiles.find(item => item.id === state.default)
  return profile ? `${profile.name}（${profile.protocol}://${profile.host}:${profile.port}）` : '直连'
}

export function sourceRouteLabel(route: string | undefined, profiles: ProxyProfile[]) {
  if (!route || route === 'inherit') return '继承默认'
  if (route === 'direct') return '直连'
  if (route.startsWith('profile:')) {
    const profile = profiles.find(item => item.id === route.slice('profile:'.length))
    return profile ? profile.name : '未知代理'
  }
  return '继承默认'
}

export function sourceRouteValue(state: ProxyState | undefined, source: string) {
  const route = state?.routes?.[source]
  if (!route || route === 'inherit') return 'inherit'
  return route
}
