import { effectScope } from 'vue'
import { expect, it, vi } from 'vitest'
import { call, cancelRead } from '../src/services/core'
import { useRequest } from '../src/services/request'

vi.mock('../src/services/core', () => ({ call: vi.fn(), cancelRead: vi.fn(async () => true) }))

it('cancels only the superseded read and discards its late result', async () => {
  const scope = effectScope()
  const [catalog, shorts] = scope.run(() => [useRequest<string>(), useRequest<string>()])!
  let finish!: (result: string) => void
  vi.mocked(call).mockReturnValueOnce(new Promise<string>(resolve => { finish = resolve }))
    .mockResolvedValueOnce('film').mockResolvedValueOnce('new')
  const stale = catalog.run('catalog', { query: 'old' })
  await shorts.run('catalog', { source: 'playlet' })
  await catalog.run('catalog', { query: 'new' })
  const reads = vi.mocked(call).mock.calls.map(([, params]) => params?.readId)
  expect(new Set(reads).size).toBe(3)
  expect(cancelRead).toHaveBeenCalledExactlyOnceWith(reads[0])
  finish('old')
  await stale
  expect(catalog.data.value).toBe('new')
  expect(shorts.data.value).toBe('film')
  scope.stop()
})
