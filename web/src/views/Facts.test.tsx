import { describe, expect, test } from 'vitest'
import type { SubtitleItem, SubtitleOverview } from '../lib/api'
import { words } from '../lib/words'
import { CLIENT_STATES } from './Clients'
import { SOURCE_HEALTH, secretsOf } from './Indexers'
import { headerFacts as missingHeader, policyFacts } from './Missing'
import { grabNote, scopeOf } from './Search'
import { headerFacts as subtitlesHeader, rowName, versionOf } from './Subtitles'
import { clientStateWords, sourceHealthWords } from '../lib/words'

const policy = (more: Record<string, unknown> = {}) =>
  ({ autoGrab: true, autoGrabNew: false, newWithinDays: 14, airDelayHours: 6, airTimes: 'off', airDelayAfterAirstampMinutes: 0, ...more }) as never
const text = (f: { id: string; value: unknown }[]) => Object.fromEntries(f.map((x) => [x.id, (x.value as { text?: string }).text]))

describe('what is grabbed on its own, as facts of the missing list', () => {
  test('says only that nothing is grabbed where nothing is', () => {
    expect(policyFacts(policy({ autoGrab: false, autoGrabNew: false })).map((f) => f.id)).toEqual(['mode'])
    expect(text(policyFacts(policy({ autoGrab: false, autoGrabNew: false })))).toEqual({ mode: 'nothing' })
  })
  test('names the new window only where the new are grabbed, and counts it in days', () => {
    expect(policyFacts(policy()).map((f) => f.id)).toEqual(['mode', 'after', 'delay'])
    const t = text(policyFacts(policy({ autoGrab: false, autoGrabNew: true, newWithinDays: 1 })))
    expect(t).toEqual({ mode: 'new and requested', newWithin: '1 day', after: 'air date', delay: '6 hours' })
    expect(text(policyFacts(policy({ autoGrab: false, autoGrabNew: true, newWithinDays: 0 }))).newWithin).toBe('14 days')
  })
  test('counts the wait from the broadcast’s end where the air times are read, and keeps the delay by date apart', () => {
    const t = text(policyFacts(policy({ airTimes: 'on', airDelayAfterAirstampMinutes: 1, airDelayHours: 1 })))
    expect(t).toEqual({ mode: 'everything', after: 'broadcast end', delay: '1 minute', delayByDate: '1 hour' })
  })
  test('has no sentence and no middle dot in any value', () => {
    for (const p of [policy(), policy({ airTimes: 'on' }), policy({ autoGrab: false, autoGrabNew: true })])
      for (const f of policyFacts(p)) expect((f.value as { text: string }).text).not.toMatch(/·|\.\s/)
  })
})

describe('the facts over the missing list', () => {
  const counts = { held: 1200, series: 40, movies: 90, missing: 5000 } as never
  test('are the library’s numbers, and the share listed only where the list holds a part', () => {
    const all = missingHeader(counts, null, 5000, null)
    expect(all.map((f) => f.id)).toEqual(['held', 'series', 'movies'])
    expect(all[0].value).toEqual({ text: '1,200' })
    const part = missingHeader(counts, null, 100, null)
    expect(part.at(-1)).toMatchObject({ id: 'listed', value: { text: '100 of 5,000' } })
  })
  test('say when the catalog was asked, only where it was', () => {
    expect(missingHeader(counts, { lastAt: '2026-12-01T10:00:00Z' } as never, 5000, null).some((f) => f.id === 'holdingsAsked')).toBe(true)
    expect(missingHeader(counts, { lastAt: null } as never, 5000, null).some((f) => f.id === 'holdingsAsked')).toBe(false)
  })
  test('say nothing before the counts are in', () => {
    expect(missingHeader(null, null, 0, null)).toEqual([])
  })
})

describe('the search view', () => {
  test('names its scope in two words or a count', () => {
    expect(scopeOf(0)).toBe(words.search.scope.all)
    expect(scopeOf(3)).toBe(words.search.scope.selected.replace('{n}', '3'))
  })
  test('says what a grab does as a name and a value', () => {
    expect(grabNote()).toEqual({ name: words.search.grab.request, value: words.search.grab.created })
    expect(grabNote('Sample')).toEqual({ name: words.search.grab.forRequest, value: 'Sample' })
  })
})

describe('the sources and clients', () => {
  test('a source health and a client state each have a status of their list', () => {
    expect(Object.keys(SOURCE_HEALTH).sort()).toEqual(Object.keys(sourceHealthWords).sort())
    expect(Object.keys(CLIENT_STATES).sort()).toEqual(Object.keys(clientStateWords).sort())
  })
  test('the secrets stored are counted over those the definition needs, and nothing where it needs none', () => {
    const src = (settings: { secret: boolean; set: boolean }[] | null) => ({ definition: settings ? { settings } : undefined }) as never
    expect(secretsOf(src(null))).toBe('')
    expect(secretsOf(src([{ secret: false, set: true }]))).toBe('')
    expect(secretsOf(src([{ secret: true, set: true }, { secret: true, set: false }, { secret: false, set: false }]))).toBe('1 of 2 stored')
  })
})

describe('the subtitles view', () => {
  const item = (more: Partial<SubtitleItem> = {}) => ({ title: 'Sample', kind: 'series', season: 2, episode: 3, languageName: 'German', status: 'has', hasKind: 'plain', ...more }) as SubtitleItem
  test('names a row on its own, with its place for a series and without for a movie', () => {
    expect(rowName(item())).toBe('Sample S02E03 German')
    expect(rowName(item({ kind: 'movie' }))).toBe('Sample German')
  })
  test('names the version of a subtitle held, and nothing for the plain one or one not held', () => {
    expect(versionOf(item({ hasKind: 'ai' }))).toBe(words.subtitles.version.ai)
    expect(versionOf(item({ hasKind: 'traditional' }))).toBe(words.subtitles.version.traditional)
    expect(versionOf(item())).toBe('')
    expect(versionOf(item({ hasKind: 'ai', status: 'notfound' }))).toBe('')
  })
  test('the facts over the list: each language’s share, the day’s downloads, where the languages are set, the share listed', () => {
    const o = {
      configured: true, enabled: true,
      languages: [{ tag: 'de', name: 'German', total: 3, has: 1 }],
      budget: { used: 4, daily: 20, accountLeft: 7, account: { known: false } },
      from: { scope: 'deployment', setting: 'languages' },
    } as unknown as SubtitleOverview
    const f = subtitlesHeader(o, 100, 250)
    expect(f.map((x) => x.id)).toEqual(['language:de', 'left', 'automatic', 'from', 'listed'])
    expect(f.map((x) => x.value)).toEqual(['33%', '7', '4 of 20', `${words.subtitles.header.forAcquire} (languages)`, '100 of 250'])
    expect(subtitlesHeader(null, 5, 5)).toEqual([])
    expect(subtitlesHeader({ ...o, enabled: false } as SubtitleOverview, 5, 5).map((x) => x.id)).toEqual(['language:de', 'from'])
  })
})
