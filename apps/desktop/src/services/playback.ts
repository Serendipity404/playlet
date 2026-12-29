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
export interface DanmakuPage { items: Comment[] }
export const lifetime = 6000
export function visibleComments(items: Comment[], position: number) {
  return items.filter(item => item.timeMs <= position && item.timeMs > position - lifetime).slice(-6)
}
