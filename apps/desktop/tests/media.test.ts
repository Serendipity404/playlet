import { expect, it } from 'vitest'
import {
  catalogParams, elapsed, historyByDrama, initialSource, playbackAt, progressPercent,
  type Detail, type Entry, type Progress,
} from '../src/services/media'

const drama = { id: 'playlet:light', source: 'playlet', sourceId: 'light', title: '天光之间', episodes: 2 }
const detail: Detail = { drama, chapters: [
  { id: 'playlet:light:sea', title: '海' },
  { id: 'playlet:light:cloud', title: '云' },
] }
const last: Progress = { drama, chapterId: detail.chapters[1].id, index: 1, positionMs: 6050, durationMs: 12000 }
const older = { ...last, index: 2, chapterId: detail.chapters[0].id, positionMs: 1300 }
const entries: Entry[] = [last, older].map((value, i) => ({ kind: 'progress', updated: 2 - i, key: value.chapterId, value }))

it('resumes the latest chapter by ID after the source reorders episodes', () => {
  expect([...historyByDrama(entries).values()]).toEqual([last])
  expect(playbackAt(detail, entries)).toEqual({ ...detail, index: 2, positionMs: 6050 })
  expect(playbackAt(detail, entries, older.chapterId)).toEqual({ ...detail, index: 1, positionMs: 1300 })
})

it('never transfers a missing chapter’s timestamp or a different drama’s progress', () => {
  const current = { drama, chapters: [detail.chapters[0]] }
  expect(playbackAt(current, entries.slice(0, 1))?.positionMs).toBe(0)
  expect(playbackAt({ ...current, drama: { ...drama, id: 'playlet:other' } }, entries)?.positionMs).toBe(0)
  expect(playbackAt({ drama, chapters: [] }, entries)).toBeUndefined()
})

it('formats progress safely for unknown durations and out-of-range timestamps', () => {
  expect(elapsed(65000)).toBe('1:05')
  expect(progressPercent(last)).toBe(50)
  expect(progressPercent({ ...last, durationMs: 0 })).toBe(0)
  expect(progressPercent({ ...last, positionMs: 20000 })).toBe(100)
})

it('clears category on search, preserving the selected source and page', () => {
  expect(catalogParams('hongguo', 2, 'story', ' 城市 ')).toEqual({ source: 'hongguo', page: 2, category: '', query: '城市' })
  expect(catalogParams('playlet', 1, 'animation', ' ').category).toBe('animation')
})

it('prefers a saved source, then Hongguo, then the remaining permitted source', () => {
  const sources = ['playlet', 'hongguo'].map(id => ({ id, name: id, available: true, search: true }))
  expect(initialSource(sources, 'playlet')).toBe('playlet')
  expect(initialSource(sources, 'removed')).toBe('hongguo')
  expect(initialSource(sources.slice(0, 1), 'hongguo')).toBe('playlet')
  expect(initialSource([], '')).toBe('')
})
