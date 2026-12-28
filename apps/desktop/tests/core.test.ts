import { beforeEach, expect, it, vi } from 'vitest'
import { invoke } from '@tauri-apps/api/core'
import { call, cancelRead, channel, channelLabel, init, isFamily, setSession } from '../src/services/core'

vi.mock('@tauri-apps/api/core', () => ({ invoke: vi.fn() }))
const ipc = vi.mocked(invoke)

beforeEach(() => {
  ipc.mockReset()
  setSession('')
})

it('initializes as a personal build by default and returns the data', async () => {
  expect(channel).toBe('personal')
  expect(isFamily).toBe(false)
  expect(channelLabel).toBe('个人版')
  ipc.mockResolvedValue({ ok: true, data: { channel: 'personal', hasUsers: false } })
  expect(await init()).toEqual({ channel: 'personal', hasUsers: false })
  expect(ipc).toHaveBeenCalledWith('core_request', {
    request: { action: 'initialize', family: false, session: '' },
  })
})

it('locks the family channel into a family build from Vite env', async () => {
  vi.resetModules()
  vi.stubEnv('VITE_PLAYLET_CHANNEL', 'family')
  try {
    const family = await import('../src/services/core')
    expect(family.channel).toBe('family')
    expect(family.isFamily).toBe(true)
    expect(family.channelLabel).toBe('家庭版')
    ipc.mockResolvedValue({ ok: true, data: { channel: 'family', hasUsers: false } })
    await family.init()
    expect(ipc).toHaveBeenLastCalledWith('core_request', {
      request: { action: 'initialize', family: true, session: '' },
    })
  } finally {
    vi.unstubAllEnvs()
    vi.resetModules()
  }
})

it('rejects mismatched and unlabelled native channels', async () => {
  for (const data of [{ channel: 'family' }, {}]) {
    ipc.mockResolvedValueOnce({ ok: true, data })
    await expect(init()).rejects.toThrow('版本不匹配')
  }
})

it('uses the current session and keeps action and session separate from caller parameters', async () => {
  ipc.mockResolvedValue({ ok: true, data: false })
  setSession('first')
  expect(await call<boolean>('catalog', { query: 'abc', session: 'wrong', action: 'other' })).toBe(false)
  expect(ipc).toHaveBeenCalledWith('core_request', {
    request: { action: 'catalog', session: 'first', query: 'abc' },
  })
  setSession('second')
  await cancelRead('read-1')
  expect(ipc).toHaveBeenLastCalledWith('core_request', {
    request: { action: 'cancelRead', session: 'second', readId: 'read-1' },
  })
})

it('throws Error for native and transport failures', async () => {
  ipc.mockResolvedValueOnce({ ok: false, error: 'read failed' }).mockRejectedValueOnce('IPC failed')
  await expect(call('detail')).rejects.toEqual(new Error('read failed'))
  await expect(init()).rejects.toEqual(new Error('IPC failed'))
})
