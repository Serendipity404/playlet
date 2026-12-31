import { expect, it, vi } from 'vitest'
import { call } from '../src/services/core'
import { canDownload, downloadEntries, localPlayback, type DownloadJob, type Entry } from '../src/services/media'
import { activeQuality, assignCommentRows, DanmakuClock, danmakuLoader, defaultVolume, defaultVolumeKey, episodeAt, feedStepForKey, feedStepForWheel, lifetime, loadPlan, playbackUrl, playerPreferences, restrictedVolumeKey, usesHls, visibleComments } from '../src/services/playback'

vi.mock('../src/services/core', () => ({ call: vi.fn() }))
const drama = { id: 'a:d', source: 'a', sourceId: 'd', title: '天光之间', episodes: 9 }
const chapter = { id: 'a:d:sea', title: '海' }
const job: DownloadJob = { id: 'job', state: 'completed', drama, chapter, index: 9, progress: 1, bytes: 1, total: 1 }
const entries: Entry[] = [{ kind: 'progress', key: chapter.id, updated: 1,
  value: { drama, chapterId: chapter.id, index: 4, positionMs: 6020, durationMs: 12000 } }]

it('opens a single completed job using the original episode number and stable chapter, without resolve', async () => {
  const playback = localPlayback(job, entries)
  expect(playback.positionMs).toBe(6020)
  expect(episodeAt(playback, 1)).toEqual({ drama, chapter, index: 9 })
  await loadPlan(playback, 1, 0)
  expect(call).toHaveBeenCalledWith('localPlayback', { drama, chapter, index: 9 })
})

it('keeps source indices when selecting episodes and forces resolution on quality change', async () => {
  const chapters = [{ id: 'first', title: '云' }, chapter]
  expect(downloadEntries(chapters, [chapter.id])).toEqual([{ chapter, index: 2 }])
  await loadPlan({ drama, chapters, positionMs: 3000, index: 1 }, 2, 540)
  expect(call).toHaveBeenCalledWith('resolve', { drama, chapter, index: 2, quality: 540 })
})

it('uses the decrypted loopback route for CENC streams and falls back to url', () => {
  expect(playbackUrl({ url: 'http://127.0.0.1:1/a.mp4', decryptedUrl: 'http://127.0.0.1:1/a.mp4?decrypt=1' }))
    .toBe('http://127.0.0.1:1/a.mp4?decrypt=1')
  expect(playbackUrl({ url: 'http://127.0.0.1:1/a.mp4' })).toBe('http://127.0.0.1:1/a.mp4')
  expect(playbackUrl({ url: 'http://127.0.0.1:1/a.mp4', decryptedUrl: '' })).toBe('http://127.0.0.1:1/a.mp4')
})

it('selects HLS after fallback even when the loopback URL stays the same', () => {
  const loopback = new URL('http://127.0.0.1:8000/media/token/video')
  expect(usesHls({ format: 'mp4' }, loopback)).toBe(false)
  expect(usesHls({ format: 'hls' }, loopback)).toBe(true)
  expect(usesHls({}, new URL('http://127.0.0.1:8000/old.M3U8?example=1'))).toBe(true)
})

it('requires both download permission and the specific source capability', () => {
  const user = { id: 1, name: '用户', disabled: false, admin: true, download: true, sources: ['a'] }
  const source = { id: 'a', name: '源', search: true, available: true, offline: true }
  expect(canDownload(user, source)).toBe(true)
  expect(canDownload(user, { ...source, id: 'b' })).toBe(false)
  expect(canDownload({ ...user, download: false }, source)).toBe(false)
  expect(canDownload(user, { ...source, offline: false })).toBe(false)
})

it('maps feed keys and wheel deltas to previous or next episode', () => {
  expect(['ArrowUp', 'PageUp'].map(feedStepForKey)).toEqual([-1, -1])
  expect(['ArrowDown', 'PageDown'].map(feedStepForKey)).toEqual([1, 1])
  expect(['ArrowLeft', ' ', 'f'].map(feedStepForKey)).toEqual([0, 0, 0])
  expect(feedStepForWheel(-120)).toBe(-1)
  expect(feedStepForWheel(120)).toBe(1)
  expect(feedStepForWheel(4)).toBe(0)
})

it('shows the actual fallback quality when the preferred quality is unavailable', () => {
  expect(activeQuality(2160, 1080, [1080, 720, 540, 360])).toBe(1080)
  expect(activeQuality(2160, undefined, [1080, 720])).toBe(2160)
  expect(activeQuality(0, 1080, [1080, 720])).toBe(0)
})

it('reads playback defaults and rejects invalid stored values', () => {
  const pref = (key: string, value: unknown): Entry => ({ kind: 'preference', key, updated: 1, value: { value } })
  expect(playerPreferences([pref('quality', 720), pref('speed', 1.5)])).toMatchObject({ quality: 720, speed: 1.5 })
  expect(playerPreferences([pref('quality', -1), pref('speed', 9)])).toMatchObject({ quality: 0, speed: 1 })
})

it('restores a device volume percentage including zero and rejects invalid values', () => {
  const entries = (value: unknown): Entry[] => [{ kind: 'preference', key: defaultVolumeKey, updated: 1, value: { value } }]
  expect(defaultVolume([])).toBe(100)
  for (const value of [0, 35, 100]) expect(defaultVolume(entries(value))).toBe(value)
  for (const value of [-1, 101, 35.5, '35', NaN, Infinity]) expect(defaultVolume(entries(value))).toBe(100)
  expect(defaultVolume(entries(0), true)).toBe(0)
  const independent: Entry[] = [...entries(35), { kind: 'preference', key: restrictedVolumeKey, updated: 1, value: { value: 0 } }]
  expect(defaultVolume(independent)).toBe(35)
  expect(defaultVolume(independent, true)).toBe(0)
})

it('respects zero opacity and selects only live danmaku by media time after seeks', () => {
  expect(playerPreferences([{ kind: 'preference', key: 'danmakuOpacity', updated: 1, value: { value: 0 } }]).danmakuOpacity).toBe(0)
  const items = [{ id: 'one', timeMs: 1200, text: '云' }]
  expect(visibleComments(items, 1200 + lifetime)).toEqual([])
  expect(visibleComments(items, 1200)).toEqual(items)
  expect(visibleComments(items, 1199)).toEqual([])
})

it('keeps each scheduled comment on its row across frames and seeks', () => {
  const items = [0, 100, 200, lifetime].map(timeMs => ({ timeMs, text: String(timeMs) }))
  const positioned = assignCommentRows(items, 2)
  expect(positioned.map(item => [item.timeMs, item.row])).toEqual([[0, 0], [100, 1], [lifetime, 0]])
  expect(visibleComments(positioned, lifetime).map(item => item.row)).toEqual([1, 0])
  expect(visibleComments(positioned, 100)).toEqual(positioned.slice(0, 2))
})

it('advances the danmaku clock between irregular, sparse media samples and corrects smoothly', () => {
  const clock = new DanmakuClock()
  const samples = new Map([[200, 4200], [460, 4400], [1100, 5100], [3000, 7000]])
  let sample = 4000
  let previous = clock.position(sample, 0, 1)
  for (let now = 10; now <= 3200; now += 10) {
    sample = samples.get(now) ?? sample
    const position = clock.position(sample, now, 1)
    expect(position - previous).toBeGreaterThanOrEqual(8)
    expect(position - previous).toBeLessThanOrEqual(12)
    expect(Math.abs(position - (4000 + now))).toBeLessThanOrEqual(60)
    previous = position
  }
})

it('applies danmaku sample corrections gradually and stops correcting across a long gap', () => {
  const clock = new DanmakuClock()
  expect(clock.position(1000, 0, 1)).toBe(1000)
  expect(clock.position(1750, 1000, 1)).toBe(2000)
  expect(clock.position(1750, 1100, 1)).toBe(2080)
  expect(clock.position(1750, 1600, 1)).toBe(2480)
  expect(clock.position(1750, 2200, 1)).toBe(3080)
  expect(clock.position(3320, 2200, 1)).toBe(3080)
  expect(clock.position(3320, 2300, 1)).toBe(3200)
})

it('anchors the danmaku clock on pause, buffering, rate changes, seeks, and resume', () => {
  const clock = new DanmakuClock()
  expect(clock.position(1000, 0, 1)).toBe(1000)
  expect(clock.position(1000, 200, 1)).toBe(1200)
  expect(clock.position(1100, 250, 0)).toBe(1100)
  expect(clock.position(1100, 1500, 0)).toBe(1100)
  expect(clock.position(1100, 1600, 0.5)).toBe(1100)
  expect(clock.position(1100, 1800, 0.5)).toBe(1200)
  expect(clock.position(1180, 1850, 2)).toBe(1180)
  expect(clock.position(1180, 1880, 2)).toBe(1240)

  clock.reset()
  expect(clock.position(20000, 2000, 2)).toBe(20000)
  clock.reset()
  expect(clock.position(300, 2200, 2)).toBe(300)
  clock.reset()
  expect(clock.position(300, 20000, 2)).toBe(300)
  expect(clock.position(300, 20010, 2)).toBe(320)
})

it('limits visible danmaku to one comment per row under sustained dense input', () => {
  const items = Array.from({ length: 440 }, (_, index) => ({ timeMs: index * 25, text: String(index) }))
  const scheduled = assignCommentRows(items, 6)
  expect(scheduled).toHaveLength(12)
  for (const { timeMs } of items) {
    const visible = visibleComments(scheduled, timeMs)
    expect(visible.length).toBeLessThanOrEqual(6)
    expect(new Set(visible.map(item => item.row)).size).toBe(visible.length)
  }
})

it('fetches and sorts danmaku once per playback session until explicit retry', async () => {
  vi.mocked(call).mockClear().mockResolvedValue({ items: [
    { timeMs: 200, text: 'next' }, { id: 'a', timeMs: 100, text: 'first' },
    { id: 'a', timeMs: 120, text: 'duplicate' }, { timeMs: -1, text: 'invalid' },
  ] })
  const load = danmakuLoader()
  const first = load('first', 600)
  expect(load('first', 600)).toBe(first)
  expect((await first).map(item => item.text)).toEqual(['first', 'next'])
  await load('first', 600, true)
  await load('second', 600)
  expect(call).toHaveBeenCalledTimes(3)
  expect(call).toHaveBeenLastCalledWith('danmaku', { playbackSession: 'second', durationMs: 600 })
})
