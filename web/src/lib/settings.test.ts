import { describe, expect, test } from 'vitest'
import type { AirTimesStatus, SubtitleOverview } from './api'
import { DOCS, airTimesFacts, docsLink, languageFacts, subtitleSourceFacts, subtitleSourceStatusOf } from './settings'
import { subtitleSourceWords } from './words'

const st = (more: Partial<AirTimesStatus> = {}): AirTimesStatus => ({ on: true, running: 814, read: 790, unknown: 20, pending: 4, held: 3, ...more })

describe('how far the air times are', () => {
  test('are counts, each a fact, with zero as 0', () => {
    const f = airTimesFacts(st({ pending: 0, held: 0 }))
    expect(f.map((x) => `${x.name}=${x.value}`)).toEqual([
      'read=790 of 814', 'not known to TVmaze=20', 'not read yet=0', 'read again=0', 'episodes held=0', 'held after a move=0', 'ended, no answer=0',
    ])
  })
  test('tell a series not read from one read again, and give the last error only with something pending', () => {
    const f = airTimesFacts(st({ pending: 5, earlier: 2, lastError: 'HTTP 503', heldMoved: 1, failingEnded: 4 }))
    const v = Object.fromEntries(f.map((x) => [x.id, x.value]))
    expect(v.notRead).toBe('3')
    expect(v.readAgain).toBe('2')
    expect(v.heldMoved).toBe('1')
    expect(v.failingEnded).toBe('4')
    expect(v.lastError).toBe('HTTP 503')
    expect(airTimesFacts(st({ pending: 0, lastError: 'HTTP 503' })).map((x) => x.id)).not.toContain('lastError')
  })
  test('are nothing where the air times are off or not known', () => {
    expect(airTimesFacts(undefined)).toEqual([])
    expect(airTimesFacts(st({ on: false }))).toEqual([])
  })
  test('no fact holds a sentence or a middle dot', () => {
    for (const f of airTimesFacts(st({ earlier: 1, lastError: 'x' }))) {
      expect(f.value).not.toContain('·')
      expect(f.name.length).toBeLessThanOrEqual(32)
    }
  })
})

const overview = (more: Partial<SubtitleOverview> = {}): SubtitleOverview =>
  ({
    source: 'Source B', enabled: true, configured: true, languages: [{ tag: 'de', name: 'German', has: 1, total: 2 }, { tag: 'fr', name: 'French', has: 0, total: 2 }],
    from: { scope: 'deployment', setting: 'subtitles.languages' },
    budget: { daily: 18, used: 11, left: 7, manual: 0, accountLeft: 9, account: { known: true, allowed: 20, remaining: 9, resetAt: '', at: '' } },
    settings: { auto: true, allowMachineTranslated: false, revision: 1 }, counts: {}, ...more,
  }) as SubtitleOverview

describe('the subtitle source', () => {
  test('has one status of the list', () => {
    expect(subtitleSourceStatusOf(overview({ enabled: false }))).toBe('off')
    expect(subtitleSourceStatusOf(overview({ configured: false }))).toBe('notSetUp')
    expect(subtitleSourceStatusOf(overview({ problem: 'HTTP 401' }))).toBe('notWorking')
    expect(subtitleSourceStatusOf(overview())).toBe('signedIn')
    expect(subtitleSourceStatusOf(overview({ budget: { ...overview().budget, account: undefined } }))).toBe('setUp')
    expect(Object.values(subtitleSourceWords)).toEqual(['disabled', 'not set up', 'not working', 'signed in', 'set up'])
  })
  test('says its name and status, then what each status needs: the account’s numbers, the settings missed, the problem', () => {
    expect(subtitleSourceFacts(overview()).map((f) => `${f.name}=${f.value}`)).toEqual([
      'source=Source B', 'status=signed in', 'account downloads a day=20', 'account left today=9', 'automatic downloads a day=18', 'automatic used today=11',
    ])
    expect(subtitleSourceFacts(overview({ configured: false, missing: ['apiKey', 'user'] })).find((f) => f.id === 'missing')?.value).toBe('subtitles.opensubtitles.apiKey, subtitles.opensubtitles.user')
    expect(subtitleSourceFacts(overview({ problem: 'HTTP 401' })).find((f) => f.id === 'problem')?.value).toBe('HTTP 401')
    expect(subtitleSourceFacts(null)).toEqual([])
  })
  test('the languages are named, where they are set is one fact of two terms, and the setting’s key is a fact of its own', () => {
    expect(languageFacts(overview()).map((f) => `${f.name}=${f.value}`)).toEqual([
      'languages=German, French',
      'languages from=acquire',
      'languages setting=subtitles.languages',
    ])
    const platform = languageFacts(overview({ from: { scope: 'platform', setting: 'Some.Key_x' } }))
    expect(platform.map((f) => `${f.name}=${f.value}`).slice(1)).toEqual(['languages from=platform', 'languages setting=Some.Key_x'])
    expect(languageFacts(overview({ from: { scope: '', setting: '' } }))).toHaveLength(1)
  })
})

describe('the docs', () => {
  test('a section’s heading leads to its part', () => {
    expect(docsLink('approval')).toBe(`${DOCS}#approval`)
    expect(DOCS.endsWith('docs/acquire.md')).toBe(true)
  })
})
