// @vitest-environment jsdom
// The choice of the order in the filter bar, in each list that sorts (requests, downloads, missing, subtitles), with the design
// system's real table and filter bar: the choice and the headers are one state; choosing a column sets what a first press on its
// header sets; "clear all" brings the opening order back, and in it the choice counts as not set; the kept place brings it back.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import type { Api, Download, MissingRow, SubtitleItem, SubtitleOverview, Wanted } from '../lib/api'
import { READ } from '../lib/states'
import { keepView } from '../lib/viewstate'
import { words } from '../lib/words'
import { Downloads } from './Downloads'
import { Missing } from './Missing'
import { Requests } from './Requests'
import { Subtitles } from './Subtitles'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

beforeAll(() => {
  class RO {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  const g = globalThis as unknown as Record<string, unknown>
  g.ResizeObserver = g.ResizeObserver ?? RO
  const w = window as unknown as Record<string, unknown>
  w.matchMedia = w.matchMedia ?? ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }))
  vi.spyOn(console, 'error').mockImplementation(() => undefined)
})

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
  window.history.replaceState(null, '')
})

const settle = () => act(async () => void (await new Promise((r) => setTimeout(r, 20))))
async function mount(node: React.ReactNode) {
  host = document.createElement('div')
  host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
  document.body.append(host)
  root = createRoot(host.querySelector('.acq__main')!)
  await act(async () => root!.render(node))
  await settle()
}

// ---- the data of each list
const want = (id: string, title: string, status: string, requestedAt: string): Wanted => ({
  id, tmdbId: 1, mediaType: 'tv', title, year: 2020, posterUrl: '', requestedBy: 'x', requestedByName: 'Ada Example', requestedAt,
  status, detail: '', itemId: '', updatedAt: '', approval: 'approved',
})
const REQUESTS: Wanted[] = [
  want('r1', 'Charlie', 'following', '2026-12-02T10:00:00Z'),
  want('r2', 'alpha', 'pending', '2026-12-05T10:00:00Z'),
  want('r3', 'Bravo', 'failed', ''),
  want('r4', 'Delta', 'fulfilled', '2026-11-01T10:00:00Z'),
]
const job = (id: string, title: string, state: string, more: Partial<Download> = {}): Download => ({
  adapter: 'client-a', clientJobId: id, wantedId: 'w1', title, state, nativeState: '', progressPct: 40, bytesDone: 400, bytesTotal: 1000,
  speedBps: 1000, etaSec: 60, seeders: 3, leechers: 1, health: null, error: '', startedAt: '', updatedAt: '', finishedAt: null, ...more,
})
const DOWNLOADS: Download[] = [
  job('j1', 'Charlie', 'downloading'),
  job('j2', 'Echo', 'completed', { finishedAt: '2026-12-05T10:00:00Z' }),
  job('j3', 'Bravo', 'failed'),
  job('j4', 'alpha', 'imported', { finishedAt: '2026-12-09T10:00:00Z' }),
]
const target = (n: number, more: Partial<MissingRow> = {}): MissingRow => ({
  targetId: `t${n}`, titleId: `s-${n}`, title: `Series ${'DBCA'[n]}`, kind: 'series', season: 1, episode: n + 1, airDate: `2026-12-0${n + 1}T00:00:00Z`, state: 'wanted',
  detail: '', searchOutcome: '', searchDetail: '', lastSearchAt: null, searchFailures: 0, backoffUntil: null, grabQueued: false, searchable: true, ...more,
})
const TARGETS = [target(0), target(1, { state: 'failed' }), target(2, { searchOutcome: 'found' }), target(3, { state: 'grabbed' })]
const missingApi = {
  missing: async () => ({ missing: TARGETS, holdings: { unknown: 0, lastAt: null }, autoGrab: true, autoGrabNew: false, newWithinDays: 14 }),
  counts: async () => ({ titles: 4, series: 4, movies: 0, targets: 4, held: 0, missing: 4, inFlight: 0, failed: 1, unaired: 0, inBackoff: 0, holdingsUnknown: 0 }),
} as unknown as Api
const sub = (n: number, more: Partial<SubtitleItem> = {}): SubtitleItem => ({
  itemId: `i${n}`, kind: 'episode', title: `Series ${'DBCA'[n]}`, titleId: `t${n}`, year: 2020, season: 1, episode: n + 1, airedAt: `2026-12-0${n + 1}T00:00:00Z`, language: n % 2 ? 'de' : 'en',
  languageName: n % 2 ? 'German' : 'English', status: 'waiting', failures: 0, nextAt: null, removable: false, preview: false, asked: false, ...more,
})
const OVERVIEW: SubtitleOverview = {
  source: 'a source', enabled: true, configured: true, languages: [{ tag: 'de', name: 'German', has: 1, total: 2 }, { tag: 'en', name: 'English', has: 1, total: 2 }],
  from: { scope: 'platform', setting: 'x' }, budget: { daily: 10, used: 1, left: 9, manual: 0, accountLeft: 5 },
  settings: { auto: true, allowMachineTranslated: false, revision: 1 }, counts: { attention: 0, notfound: 0, waiting: 4, way: 0, has: 0 },
}
const subtitlesApi = { subtitleOverview: async () => OVERVIEW, subtitles: async () => [sub(0), sub(1), sub(2), sub(3)], subtitleSearch: () => new Promise<never>(() => undefined) } as unknown as Api

// ---- what each list offers: the option, the header it reads as (by reference), the direction its first press sets
type Option = [value: string, label: string, first: 'ascending' | 'descending']
const FIRST = 'ascending'
const LISTS: { name: string; draw: () => Promise<void>; empty: string; options: Option[]; opening: string[] }[] = [
  {
    name: 'requests',
    draw: () => mount(<Requests api={{} as Api} rows={REQUESTS} load={READ} downloads={[]} admin autoGrab refresh={() => undefined} />),
    empty: '',
    options: [
      ['', words.sort.default, FIRST],
      ['title', words.requests.columns.title, FIRST],
      ['requested', words.requests.columns.requested, 'descending'],
      ['status', words.requests.columns.status, FIRST],
    ],
    opening: [],
  },
  {
    name: 'downloads',
    draw: () => mount(<Downloads api={{} as Api} rows={DOWNLOADS} load={READ} clients={[]} admin refresh={() => undefined} />),
    empty: '',
    options: [
      ['', words.sort.default, FIRST],
      ['title', words.downloads.columns.title, FIRST],
      ['state', words.downloads.columns.state, FIRST],
      ['finished', words.downloads.columns.finished, 'descending'],
    ],
    opening: [],
  },
  {
    name: 'missing',
    draw: () => mount(<Missing api={missingApi} admin tick={0} />),
    empty: 'aired',
    options: [
      ['item', words.missing.columns.episode, FIRST],
      ['aired', words.titlePage.episodes.columns.aired, 'descending'],
      ['state', words.missing.columns.status, FIRST],
      ['grab', words.missing.columns.grab, FIRST],
      ['search', words.missing.columns.search, FIRST],
      ['searchAgain', words.missing.columns.searchAgain, FIRST],
    ],
    opening: ['aired:descending'],
  },
  {
    name: 'subtitles',
    draw: () => mount(<Subtitles api={subtitlesApi} admin tick={0} start={{ tab: 'waiting' }} />),
    empty: '',
    options: [
      ['', words.sort.default, FIRST],
      ['item', words.missing.columns.episode, FIRST],
      ['language', words.subtitles.columns.language, FIRST],
      ['version', words.subtitles.columns.version, FIRST],
      ['state', words.missing.columns.status, FIRST],
      ['nextTry', words.subtitles.columns.nextTry, FIRST],
      ['aired', words.titlePage.episodes.columns.aired, 'descending'],
    ],
    opening: [],
  },
]

// ---- reading and doing
const facet = () => [...host!.querySelectorAll<HTMLElement>('.nc-filterbar__facet')].find((f) => f.querySelector('.nc-filterbar__facet-label')?.textContent === words.library.sort.label)!
const select = () => facet().querySelector('select')!
const optionsOf = () => [...select().options].map((o) => [o.value, o.textContent])
const choose = (value: string) =>
  act(async () => {
    Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value')!.set!.call(select(), value)
    select().dispatchEvent(new Event('change', { bubbles: true }))
  })
const header = (name: string) => [...host!.querySelectorAll<HTMLElement>('thead th')].find((th) => th.textContent!.trim() === name)!
const press = (name: string) => act(async () => void header(name).querySelector('button')!.click())
const ordered = () => [...host!.querySelectorAll('thead th[aria-sort]')].map((th) => `${th.textContent!.trim()}:${th.getAttribute('aria-sort')}`)
const rows = () => [...host!.querySelectorAll('tbody tr[data-kind="row"]')].map((r) => r.textContent)
const clearAll = () => act(async () => void [...host!.querySelectorAll('button')].find((b) => b.textContent!.trim() === 'clear all')!.click())
const isSet = () => facet().classList.contains('nc-filterbar__facet--active')

describe.each(LISTS)('the sort choice of the $name list', (list) => {
  const pressable = list.options.filter(([value]) => value !== '')

  test('is the library’s label and one option for each order the columns offer, each as its column’s header', async () => {
    await list.draw()
    expect(facet().querySelector('.nc-filterbar__facet-label')!.textContent).toBe(words.library.sort.label)
    expect(optionsOf()).toEqual(list.options.map(([value, label]) => [value, label]))
    // by reference: the very strings of the words
    const labels = [...select().options].map((o) => o.textContent)
    list.options.forEach(([, label], i) => expect(labels[i]).toBe(label))
    expect(select().value).toBe(list.empty)
  })

  test('shows no filter as set in the opening order, and the headers show that order', async () => {
    await list.draw()
    expect(isSet()).toBe(false)
    expect(ordered()).toEqual(list.opening)
  })

  // the opening order's own column is the choice already: a press on its header turns it, and there is nothing to choose
  test.each(pressable.filter(([value]) => value !== list.empty).map((o) => [o[1], o]))('choosing %s orders the rows as a first press on its header does', async (_label, [value, label, first]) => {
    await list.draw()
    await press(label)
    const byPress = { ordered: ordered(), rows: rows() }
    expect(byPress.ordered).toEqual([`${label}:${first}`])
    act(() => root!.unmount())
    host!.remove()
    await list.draw()
    await choose(value)
    expect({ ordered: ordered(), rows: rows() }).toEqual(byPress)
    expect(select().value).toBe(value)
  })

  test('moves to the column of a header that is pressed: one state, not two', async () => {
    await list.draw()
    for (const [value, label] of pressable) {
      await press(label)
      expect(select().value).toBe(value)
    }
  })

  test('is brought back to the opening order by clear all, and is then not set', async () => {
    await list.draw()
    const last = pressable[pressable.length - 1]
    await choose(last[0])
    expect(ordered()).not.toEqual(list.opening)
    await clearAll()
    expect(select().value).toBe(list.empty)
    expect(ordered()).toEqual(list.opening)
    expect(isSet()).toBe(false)
  })

  test('is set where another order is chosen', async () => {
    await list.draw()
    const other = pressable.find(([value]) => value !== list.empty)!
    await choose(other[0])
    expect(isSet()).toBe(true)
  })

  test('is read back from the kept place as it was left', async () => {
    await list.draw()
    const other = pressable[pressable.length - 1]
    await choose(other[0])
    const was = ordered()
    window.history.replaceState({}, '')
    act(() => keepView('t1'))
    const kept = window.history.state
    act(() => root!.unmount())
    host!.remove()
    window.history.replaceState(kept, '')
    await list.draw()
    expect(select().value).toBe(other[0])
    expect(ordered()).toEqual(was)
  })
})

describe('the new word', () => {
  test('default is the one new entry, and sits where the lists that sort share it, not with the library’s own', () => {
    expect(words.sort.default).toBe('default')
    expect(Object.keys(words.sort)).toEqual(['default'])
    expect('default' in words.library.sort).toBe(false)
  })
})
