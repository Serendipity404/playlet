import { ref, shallowRef } from 'vue'
import type { catalogParams, Drama } from './media'
import { useRequest } from './request'

export interface Catalog { items: Drama[]; warning?: string; hasMore?: boolean; totalPages?: number }
type BrowseMode = 'replace' | 'append' | 'refresh'
type CatalogFilters = Omit<ReturnType<typeof catalogParams>, 'page'>

export function useDiscovery() {
  const request = useRequest<Catalog>()
  const rows = shallowRef<Drama[]>([])
  const more = ref(false)
  const warning = ref('')
  let page = 0
  let emptyPages = 0
  let retryRequest: (() => Promise<void>) | undefined
  const busy = ref(false)
  const error = ref('')
  const errorCode = ref('')

  function reset() {
    request.reset()
    retryRequest = undefined
    rows.value = []
    more.value = false
    warning.value = ''
    page = emptyPages = 0
    busy.value = false
    error.value = ''
    errorCode.value = ''
  }

  async function load(filters: CatalogFilters, mode: BrowseMode = 'replace', force = false) {
    const append = mode === 'append'
    if (append && (busy.value || !more.value)) return
    if (mode === 'replace') reset()
    const next = append ? page + 1 : 1
    const retry = () => load(filters, mode, true)
    retryRequest = retry
    busy.value = true
    error.value = ''
    errorCode.value = ''
    const previous = append ? rows.value : []
    const seen = new Set(previous.map(item => item.id))
    try {
      const result = await request.run('catalog', {
        ...filters, page: next, force: force || mode === 'refresh',
      })
      if (retryRequest !== retry) return
      if (!result) {
        error.value = request.error.value || '暂时无法读取剧目，请重试'
        errorCode.value = request.errorCode.value
        return
      }
      const unique = result.items.filter(item => {
        if (seen.has(item.id)) return false
        seen.add(item.id)
        return true
      })
      rows.value = [...previous, ...unique]
      emptyPages = append && !unique.length ? emptyPages + 1 : Number(!unique.length)
      more.value = result.hasMore === true && emptyPages < 2
      warning.value = result.warning ?? ''
      page = next
      return
    } finally {
      if (retryRequest === retry) busy.value = false
    }
  }

  return { rows, more, warning, loading: busy, error, errorCode, load, reset, retry: () => retryRequest?.() }
}
