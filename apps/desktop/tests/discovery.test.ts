import { effectScope } from 'vue'
import { beforeEach, expect, it, vi } from 'vitest'
import { call, cancelRead } from '../src/services/core'
import { useDiscovery, type Catalog } from '../src/services/discovery'
import type { Drama } from '../src/services/media'

vi.mock('../src/services/core', () => ({
  call: vi.fn(),
  cancelRead: vi.fn(async () => true),
  CoreError: class CoreError extends Error { constructor(message: string, readonly code?: string) { super(message) } },
}))
const filters = { source: 'station', category: '', query: '' }
function page(ids: string[], hasMore: boolean): Catalog {
  return { items: ids.map(id => ({ id, title: id } as Drama)), hasMore }
}

beforeEach(() => vi.clearAllMocks())

it('preserves earlier rows, retries the same page and stops on the last page', async () => {
  const scope = effectScope()
  const discovery = scope.run(useDiscovery)!
  vi.mocked(call).mockResolvedValueOnce(page(['a'], true)).mockRejectedValueOnce(new Error('未连接'))
    .mockResolvedValueOnce(page(['a', 'b', 'b'], true)).mockResolvedValueOnce(page(['c'], false))
  await discovery.load(filters)
  await Promise.all([discovery.load(filters, 'append'), discovery.load(filters, 'append')])
  expect(discovery.rows.value.map(item => item.id)).toEqual(['a'])
  expect(discovery.error.value).toBe('未连接')
  await discovery.retry()
  expect(discovery.rows.value.map(item => item.id)).toEqual(['a', 'b'])
  expect(call).toHaveBeenLastCalledWith('catalog', expect.objectContaining({ page: 2, force: true }))
  await discovery.load(filters, 'append')
  await discovery.load(filters, 'append')
  expect(discovery.rows.value.map(item => item.id)).toEqual(['a', 'b', 'c'])
  expect(discovery.more.value).toBe(false)
  expect(vi.mocked(call).mock.calls.map(([, params]) => params?.page)).toEqual([1, 2, 2, 3])
  scope.stop()
})

it('bounds duplicate and empty pages and drops a cancelled append when search changes', async () => {
  const scope = effectScope()
  const discovery = scope.run(useDiscovery)!
  let finish!: (result: Catalog) => void
  vi.mocked(call).mockResolvedValueOnce(page(['old'], true))
    .mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    .mockResolvedValueOnce(page(['new'], true)).mockResolvedValueOnce(page(['new'], true))
    .mockResolvedValueOnce(page([], true))
  await discovery.load(filters)
  const stale = discovery.load(filters, 'append')
  const reading = vi.mocked(call).mock.calls[1]?.[1]?.readId
  const search = { ...filters, query: '戏' }
  await discovery.load(search)
  finish(page(['late'], true))
  await stale
  expect(cancelRead).toHaveBeenCalledExactlyOnceWith(reading)
  await discovery.load(search, 'append')
  await discovery.load(search, 'append')
  await discovery.load(search, 'append')
  expect(discovery.rows.value.map(item => item.id)).toEqual(['new'])
  expect(vi.mocked(call).mock.calls.map(([, params]) => params?.page)).toEqual([1, 2, 1, 2, 3])
  expect(discovery.more.value).toBe(false)
  scope.stop()
})

it('refreshes from page one, replaces rows and keeps the last list on failure', async () => {
  const scope = effectScope()
  const discovery = scope.run(useDiscovery)!
  const home = { ...filters, source: 'hongguo' }
  const batch = (ids: string[]) => ({ ...page(ids, true), totalPages: 6 })
  vi.mocked(call).mockResolvedValueOnce(batch(['a'])).mockResolvedValueOnce(batch(['a', 'b']))
    .mockResolvedValueOnce(batch(['b']))
    .mockResolvedValueOnce(batch(['c']))
    .mockRejectedValueOnce(new Error('暂时离线')).mockResolvedValueOnce(batch(['d']))
  await discovery.load(home)
  await discovery.load(home, 'append')
  expect(discovery.rows.value.map(item => item.id)).toEqual(['a', 'b'])
  await discovery.load(home, 'refresh')
  expect(discovery.rows.value.map(item => item.id)).toEqual(['b'])
  expect(call).toHaveBeenLastCalledWith('catalog', expect.objectContaining({ page: 1, force: true }))
  expect(discovery.more.value).toBe(true)
  await discovery.load(home, 'refresh')
  expect(discovery.rows.value.map(item => item.id)).toEqual(['c'])
  await discovery.load(home, 'refresh')
  expect(discovery.rows.value.map(item => item.id)).toEqual(['c'])
  expect(discovery.error.value).toBe('暂时离线')
  expect(discovery.more.value).toBe(true)
  await discovery.load(home, 'append')
  expect(discovery.rows.value.map(item => item.id)).toEqual(['c', 'd'])
  expect(vi.mocked(call).mock.calls.map(([, params]) => params?.page)).toEqual([1, 2, 1, 1, 1, 2])
  scope.stop()
})

it('refreshes a classification from page one and keeps classification refresh on page one', async () => {
  const scope = effectScope()
  const discovery = scope.run(useDiscovery)!
  const category = { ...filters, source: 'hongguo', category: 'short_play' }
  vi.mocked(call).mockResolvedValueOnce(page(['a'], true)).mockResolvedValueOnce(page(['a', 'b'], true))
    .mockResolvedValueOnce(page(['c'], false))
  await discovery.load(category)
  await discovery.load(category, 'append')
  expect(discovery.rows.value.map(item => item.id)).toEqual(['a', 'b'])
  await discovery.load(category, 'refresh')
  expect(discovery.rows.value.map(item => item.id)).toEqual(['c'])
  expect(discovery.more.value).toBe(false)
  expect(vi.mocked(call).mock.calls.map(([, params]) => params?.page)).toEqual([1, 2, 1])
  scope.stop()
})
