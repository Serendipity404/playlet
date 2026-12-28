import { beforeEach, expect, it, vi } from 'vitest'
import { call } from '../src/services/core'
import { marked, preference, useLibrary } from '../src/services/library'

vi.mock('../src/services/core', () => ({ call: vi.fn() }))
const core = vi.mocked(call)
const drama = { id: 'playlet:light', source: 'playlet', sourceId: 'light', title: '天光之间', episodes: 2 }
beforeEach(() => { core.mockReset() })

it('saves and removes independent marks using the stable drama ID', async () => {
  const lib = useLibrary()
  core.mockResolvedValue(true)
  await lib.mark('favorite', drama)
  expect(core).toHaveBeenCalledWith('save', { kind: 'favorite', key: drama.id, value: { drama } })
  await lib.mark('follow', drama)
  await lib.mark('favorite', drama, true)
  expect(core).toHaveBeenLastCalledWith('forget', { kind: 'favorite', key: drama.id })
  expect(lib.has('favorite', drama)).toBe(false)
  expect(marked(lib.entries.value, 'follow')).toEqual([drama])
})

it('retains stored preferences after rejection and reports the error', async () => {
  const lib = useLibrary()
  core.mockResolvedValueOnce({ items: [{ kind: 'preference', key: 'theme', value: { value: 'dark' }, updated: 8 }] })
  await lib.load()
  core.mockRejectedValueOnce(new Error('写入失败'))
  await lib.prefer('theme', 'light')
  expect(core).toHaveBeenLastCalledWith('save', { kind: 'preference', key: 'theme', value: { value: 'light' } })
  expect(preference(lib.entries.value, 'theme')).toBe('dark')
  expect(lib.error.value).toBe('写入失败')
  expect(lib.busy.value).toBe(false)
})
