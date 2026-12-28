import { beforeEach, expect, it, vi } from 'vitest'
import { call } from '../src/services/core'
import {
  defaultRouteLabel, deleteProxy, profileRoute, proxySaveParams, proxyState, saveProxy, setDefaultProxy,
  setSourceProxy, sourceRouteLabel, sourceRouteValue, testProxy,
  type ProxyProfile, type ProxyState,
} from '../src/services/proxy'

vi.mock('../src/services/core', () => ({ call: vi.fn() }))
const request = vi.mocked(call)
const profile: ProxyProfile = {
  id: 'p1', name: '公司代理', protocol: 'http', host: '127.0.0.1', port: 8080, username: 'me', hasAuth: true,
}
const state: ProxyState = { profiles: [profile], default: '', routes: { playlet: 'direct' } }

beforeEach(() => { request.mockReset() })

it('loads and mutates proxy profiles and routes with backend actions', async () => {
  request.mockResolvedValueOnce(state)
  expect(await proxyState()).toEqual(state)
  expect(request).toHaveBeenLastCalledWith('proxyState')

  request.mockResolvedValueOnce(state)
  await deleteProxy('p1')
  expect(request).toHaveBeenLastCalledWith('deleteProxy', { id: 'p1' })

  request.mockResolvedValueOnce(state)
  await setDefaultProxy('p1')
  expect(request).toHaveBeenLastCalledWith('setDefaultProxy', { id: 'p1' })

  request.mockResolvedValueOnce(state)
  await setDefaultProxy('')
  expect(request).toHaveBeenLastCalledWith('setDefaultProxy', { id: '' })

  request.mockResolvedValueOnce(state)
  await setSourceProxy('playlet', 'profile:p1')
  expect(request).toHaveBeenLastCalledWith('setSourceProxy', { source: 'playlet', route: 'profile:p1' })

  request.mockResolvedValueOnce(state)
  await setSourceProxy('playlet', 'inherit')
  expect(request).toHaveBeenLastCalledWith('setSourceProxy', { source: 'playlet', route: 'inherit' })
})

it('builds saveProxy parameters and preserves stored passwords when omitted', async () => {
  request.mockResolvedValueOnce({ profile, state })
  await saveProxy({ name: ' 公司代理 ', protocol: 'http', host: ' 127.0.0.1 ', port: 8080, username: ' me ', password: '' })
  expect(request).toHaveBeenLastCalledWith('saveProxy', {
    name: '公司代理', protocol: 'http', host: '127.0.0.1', port: 8080, username: 'me',
  })
  expect(proxySaveParams({ id: 'p1', name: '公司代理', protocol: 'https', host: '127.0.0.1', port: 8443, username: 'me', password: '' }, true)).toEqual({
    id: 'p1', name: '公司代理', protocol: 'https', host: '127.0.0.1', port: 8443, username: 'me',
  })
  expect(proxySaveParams({ id: 'p1', name: '公司代理', protocol: 'http', host: '127.0.0.1', port: 8080, username: 'me', password: 'secret' }, true)).toMatchObject({ id: 'p1', password: 'secret' })
  expect(proxySaveParams({ id: 'p1', name: '公司代理', protocol: 'http', host: '127.0.0.1', port: 8080, username: '', password: '' }, true)).toMatchObject({ username: '', password: '' })
  expect(proxySaveParams({ name: '旧代理', protocol: 'socks4', host: '10.0.0.1', port: '1080' as unknown as number })).toEqual({
    name: '旧代理', protocol: 'socks4', host: '10.0.0.1', port: 1080, username: '', password: '',
  })
  expect(proxySaveParams({ id: 'p1', name: '旧代理', protocol: 'socks4', host: '10.0.0.1', port: 1080, username: 'me', password: 'secret' }, true)).toMatchObject({ password: '' })
})

it('tests a proxy and unwraps the result payload', async () => {
  request.mockResolvedValueOnce({ result: { ok: true, status: 200, latencyMs: 42, ip: '1.2.3.4' } })
  expect(await testProxy('p1')).toEqual({ ok: true, status: 200, latencyMs: 42, ip: '1.2.3.4' })
  expect(request).toHaveBeenLastCalledWith('testProxy', { id: 'p1' })

  request.mockResolvedValueOnce({ result: { ok: false, latencyMs: 10, error: '连接失败' } })
  await testProxy('p1', ' https://example.org ', 5000)
  expect(request).toHaveBeenLastCalledWith('testProxy', { id: 'p1', url: 'https://example.org', timeoutMs: 5000 })
})

it('renders default and per-source route labels', () => {
  expect(defaultRouteLabel()).toBe('')
  expect(defaultRouteLabel({ ...state, default: '' })).toBe('直连')
  expect(defaultRouteLabel({ ...state, default: 'p1' })).toBe('公司代理（http://127.0.0.1:8080）')

  expect(sourceRouteLabel(undefined, state.profiles)).toBe('继承默认')
  expect(sourceRouteLabel('inherit', state.profiles)).toBe('继承默认')
  expect(sourceRouteLabel('direct', state.profiles)).toBe('直连')
  expect(sourceRouteLabel(profileRoute('p1'), state.profiles)).toBe('公司代理')
  expect(sourceRouteLabel('profile:missing', state.profiles)).toBe('未知代理')

  expect(sourceRouteValue(undefined, 'playlet')).toBe('inherit')
  expect(sourceRouteValue(state, 'playlet')).toBe('direct')
  expect(sourceRouteValue({ ...state, routes: { playlet: 'inherit' } }, 'playlet')).toBe('inherit')
})
