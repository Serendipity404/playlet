import { call } from './core'
import { preference } from './library'
import type { Entry, Plan, Playback } from './media'

export function episodeAt(playback: Playback, cursor: number) {
  const { drama, chapters, local, index } = playback
  return { drama, chapter: chapters[cursor - 1], index: local ? index : cursor }
}

export function loadPlan(playback: Playback, cursor: number, quality: number) {
  const episode = episodeAt(playback, cursor)
  return playback.local ? call<Plan>('localPlayback', episode)
    : call<Plan>('resolve', { ...episode, quality })
}

// CENC media is only decodable through the core's decrypt route; plain HLS
// and progressive streams have no decryptedUrl and keep using url.
export function playbackUrl(plan: Pick<Plan, 'url' | 'decryptedUrl'>) {
  return plan.decryptedUrl || plan.url
}

export function usesHls(plan: Pick<Plan, 'format'>, url: URL) {
  return plan.format === 'hls' || (!plan.format && /\.m3u8$/i.test(url.pathname))
}

export function activeQuality(requested: number, actual: number | undefined, available: number[]): number {
  if (requested === 0) return 0
  return actual && available.includes(actual) ? actual : requested
}

export const defaultVolumeKey = 'defaultVolume'
export const restrictedVolumeKey = 'restrictedDefaultVolume'

function savedVolume(entries: Entry[], key: string) {
  const value = preference(entries, key)
  return typeof value === 'number' && Number.isInteger(value) && value >= 0 && value <= 100 ? value : undefined
}

export function defaultVolume(entries: Entry[], restricted = false) {
  return (restricted ? savedVolume(entries, restrictedVolumeKey) : undefined) ?? savedVolume(entries, defaultVolumeKey) ?? 100
}

export function playerPreferences(entries: Entry[]) {
  function numeric(key: string, min: number, max: number, fallback: number) {
    const value = preference(entries, key)
    return typeof value === 'number' && value >= min && value <= max ? value : fallback
  }
  return {
    quality: Math.round(numeric('quality', 0, 4320, 0)),
    speed: numeric('speed', 0.25, 4, 1), danmaku: preference(entries, 'danmaku') === true,
    danmakuSize: numeric('danmakuSize', 12, 36, 22), danmakuOpacity: numeric('danmakuOpacity', 0, 1, 0.85),
  }
}

export function feedStepForKey(key: string): -1 | 0 | 1 {
  const lower = key.toLowerCase()
  if (lower === 'arrowup' || lower === 'pageup') return -1
  if (lower === 'arrowdown' || lower === 'pagedown') return 1
  return 0
}

export function feedStepForWheel(deltaY: number): -1 | 0 | 1 {
  if (Math.abs(deltaY) < 8) return 0
  return deltaY > 0 ? 1 : -1
}

export interface Comment { id?: string; text: string; timeMs: number }
interface DanmakuPage { items: Comment[] }
export const lifetime = 5500
const correctionMs = 600

export class DanmakuClock {
  private anchor?: { sample: number; time: number; position: number; rate: number; correction: number }

  reset() {
    this.anchor = undefined
  }

  position(sample: number, now: number, rate: number): number {
    const anchor = this.anchor
    if (!anchor || rate === 0 || rate !== anchor.rate) {
      this.anchor = { sample, time: now, position: sample, rate, correction: 0 }
      return sample
    }

    // Smooth over quantized samples without carrying a correction through a long gap.
    const elapsed = Math.max(0, now - anchor.time)
    const position = anchor.position + elapsed * rate + anchor.correction * Math.min(1, elapsed / correctionMs)
    if (sample !== anchor.sample) {
      const limit = rate * correctionMs * 0.2
      const correction = Math.max(-limit, Math.min(limit, sample - position))
      this.anchor = { sample, time: now, position, rate, correction }
    }
    return position
  }
}

export function danmakuLoader() {
  let current = ''
  let request: Promise<Comment[]> | undefined
  return (session: string, duration: number, retry = false) => {
    if (session !== current || retry) {
      current = session
      request = undefined
    }
    return request ??= call<DanmakuPage>('danmaku', { playbackSession: session, durationMs: duration }).then(page => {
      const seen = new Set<string>()
      return (page.items ?? []).filter(item => {
        if (!Number.isFinite(item.timeMs) || item.timeMs < 0 || !item.text?.trim()) return false
        const id = item.id ?? `${item.timeMs}:${item.text}`
        if (seen.has(id)) return false
        seen.add(id)
        return true
      }).sort((a, b) => a.timeMs - b.timeMs)
    })
  }
}

export function assignCommentRows(items: Comment[], rows: number) {
  const endTimes = Array<number>(rows).fill(0)
  const scheduled: Array<Comment & { row: number }> = []
  for (const item of items) {
    const row = endTimes.findIndex(end => end <= item.timeMs)
    if (row === -1) continue
    scheduled.push({ ...item, row })
    endTimes[row] = item.timeMs + lifetime
  }
  return scheduled
}

export function visibleComments<T extends Comment>(items: T[], position: number): T[] {
  function after(time: number) {
    let low = 0, high = items.length
    while (low < high) {
      const middle = (low + high) >>> 1
      if (items[middle].timeMs <= time) low = middle + 1
      else high = middle
    }
    return low
  }
  return items.slice(after(position - lifetime), after(position))
}
