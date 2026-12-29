export interface User { id: number; name: string; admin: boolean; download: boolean; sources: string[]; disabled: boolean }
export interface Source {
  id: string; name: string; available: boolean; search: boolean
  description?: string; offline?: boolean; danmaku?: boolean; account?: boolean; adult?: boolean
  continuousFeed?: boolean
}
export interface Drama {
  id: string; source: string; sourceId: string; title: string; episodes: number
  description?: string; desc?: string; category?: string; categoryName?: string
  tags?: string[]; badge?: string; cover?: unknown
}
export interface Chapter { id: string; title: string; source?: string; currentEpisode?: number | string; pageUrl?: string }
export interface Detail { drama: Drama; chapters: Chapter[]; warning?: string }
export interface Playback extends Detail { index: number; positionMs: number; local?: boolean }
export interface Plan {
  url: string; decryptedUrl?: string; session: string; routeIndex: number; routeCount: number
  format?: 'hls' | 'mp4'; quality: number; qualities: number[]; danmakuId?: string
}
export interface DownloadJob {
  id: string; drama: Drama; chapter: Chapter; index: number
  state: 'queued' | 'downloading' | 'paused' | 'failed' | 'completed' | 'removing'
  bytes: number; total: number; progress: number; error?: string
}
export interface Progress { drama: Drama; chapterId: string; index: number; positionMs: number; durationMs: number }
export type Mark = 'favorite' | 'follow'
export type Theme = 'light' | 'dark'
export type Entry = { key: string; updated: number } & (
  | { kind: Mark; value: { drama: Drama } }
  | { kind: 'progress'; value: Progress }
  | { kind: 'preference'; value: { value: unknown } }
)

export function historyByDrama(entries: Entry[]) {
  const latest = new Map<string, Progress>()
  for (const entry of entries) {
    if (entry.kind !== 'progress') continue
    const id = entry.value.drama.id
    if (!latest.has(id)) latest.set(id, entry.value)
  }
  return latest
}

export function playbackAt(detail: Detail, history: Entry[], chapterId?: string): Playback | undefined {
  const { drama, chapters } = detail
  if (!chapters?.length) return
  const target = chapterId ?? historyByDrama(history).get(drama.id)?.chapterId
  const index = Math.max(0, chapters.findIndex(chapter => chapter.id === target))
  const record = history.find(entry => entry.kind === 'progress' && entry.key === chapters[index].id)
  const positionMs = record?.kind === 'progress' && record.value.drama.id === drama.id ? record.value.positionMs : 0
  return { ...detail, index: index + 1, positionMs }
}

export function localPlayback({ drama, chapter, index }: DownloadJob, entries: Entry[]): Playback {
  const record = playbackAt({ drama, chapters: [chapter] }, entries, chapter.id)!
  return { ...record, index, local: true }
}

export function canDownload(user: User, source?: Source) {
  return !!(user.download && !user.disabled && source?.offline && source.available &&
    (user.sources.includes('*') || user.sources.includes(source.id)))
}

export function downloadEntries(chapters: Chapter[], selected: string[]) {
  const ids = new Set(selected)
  return chapters.flatMap((chapter, i) => ids.has(chapter.id) ? [{ chapter, index: i + 1 }] : [])
}

export function formatBytes(bytes: number) {
  if (bytes < 1024) return `${bytes || 0} B`
  if (bytes < 1024 ** 2) return `${(bytes / 1024).toFixed(1)} KiB`
  if (bytes < 1024 ** 3) return `${(bytes / 1024 ** 2).toFixed(1)} MiB`
  return `${(bytes / 1024 ** 3).toFixed(1)} GiB`
}

export function progressPercent(p: Progress) {
  return p.durationMs > 0 ? Math.min(100, Math.max(0, Math.round(p.positionMs * 100 / p.durationMs))) : 0
}

export function elapsed(ms: number) {
  const s = Math.floor(ms / 1000)
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

export function initialSource(sources: Source[], preferred: unknown) {
  return (sources.find(s => s.id === preferred) ?? sources.find(s => s.id === 'hongguo') ?? sources[0])?.id ?? ''
}

export function catalogParams(source: string, page: number, category: string, query: string) {
  return { source, page, category: query.trim() ? '' : category, query: query.trim() }
}
