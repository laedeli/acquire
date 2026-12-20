// @vitest-environment jsdom
// The five lists that keep their place while a title's page is open: opened with a kept place of more rows than a page,
// their rows arriving AFTER the first draw (as they do coming back: the view mounts, then reads), each draws the rows it was
// left with. The design system's table reads its start count at its first draw only, so a loading table drawn without the
// same growing settings as the table of rows made the list come back with one page.
import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import { until } from '../../harness/until'
import type { Api, Counts, Download, MissingAnswer, MissingRow, SubtitleItem, SubtitleOverview, TitleRow, Wanted } from '../lib/api'
import { LOADING, READ } from '../lib/states'
import { Downloads } from './Downloads'
import { Library } from './Library'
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

/** More than a page (100) and than the rows kept, so that the count drawn is the kept one and not all there is. */
const KEPT = 250
const ALL = 300

const keep = (view: string, state: Record<string, unknown>) =>
  window.history.replaceState({ acquireView: { view, state, shown: KEPT, top: 0, opened: '' } }, '')

const mount = () => {
  host = document.createElement('div')
  host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
  document.body.append(host)
  root = createRoot(host.querySelector('.acq__main')!)
}
const show = (node: ReactNode) => act(async () => root!.render(node))
const rowsShown = () => host!.querySelectorAll('tbody tr[data-kind="row"]').length

/** A promise the test settles when it says: the read that has not come back yet. */
function gate<T>() {
  let open!: (v: T) => void
  const promise = new Promise<T>((r) => (open = r))
  return { promise, open }
}

const many = <T,>(make: (i: number) => T) => Array.from({ length: ALL }, (_, i) => make(i))
const LONG = 30000 // a table of 250 rows, drawn twice, in jsdom

describe('a list comes back with the rows it was left with, the rows arriving after the first draw', () => {
  test('missing', async () => {
    keep('missing', {})
    const rows = many<MissingRow>((i) => ({
      targetId: `t${i}`, titleId: `x${i}`, title: `Movie ${i}`, kind: 'movie', season: null, episode: null, airDate: '2020-01-01T00:00:00Z',
      state: 'wanted', detail: '', searchOutcome: '', searchDetail: '', lastSearchAt: null, searchFailures: 0, backoffUntil: null,
      grabQueued: false, searchable: true,
    }))
    const answer: MissingAnswer = { missing: rows, holdings: { known: ALL, unknown: 0, lastAt: null }, autoGrab: false, autoGrabNew: false, newWithinDays: 7 }
    const counts = { titles: ALL, series: 0, movies: ALL, targets: ALL, held: 0, missing: ALL, inFlight: 0, failed: 0, unaired: 0, inBackoff: 0, holdingsUnknown: 0, unknownTargets: 0 } as Counts
    const read = gate<MissingAnswer>()
    const api = { missing: () => read.promise, counts: async () => counts } as unknown as Api
    mount()
    await show(<Missing api={api} admin tick={0} />)
    expect(rowsShown()).toBe(0)
    await act(async () => read.open(answer))
    await until(() => rowsShown() > 0, 'the rows')
    expect(rowsShown()).toBe(KEPT)
  }, LONG)

  test('requests', async () => {
    keep('requests', { tab: 'open', q: '', status: '' })
    const rows = many<Wanted>((i) => ({
      id: `r${i}`, tmdbId: 1, mediaType: 'tv', title: `Title ${i}`, year: 2020, posterUrl: '', requestedBy: 'x', requestedByName: 'Ada Example',
      requestedAt: '2026-12-01T10:00:00Z', status: 'pending', detail: '', itemId: '', updatedAt: '', approval: 'approved',
    }))
    const view = (r: Wanted[], load = READ) => <Requests api={{} as Api} rows={r} load={load} downloads={[]} admin autoGrab refresh={() => undefined} />
    mount()
    await show(view([], LOADING))
    expect(rowsShown()).toBe(0)
    await show(view(rows))
    await until(() => rowsShown() > 0, 'the rows')
    expect(rowsShown()).toBe(KEPT)
  }, LONG)

  test('downloads', async () => {
    keep('downloads', { tab: 'active', q: '', state: '' })
    const rows = many<Download>((i) => ({
      adapter: 'client-a', clientJobId: `j${i}`, wantedId: `w${i}`, title: `Job.${i}.S01E01.1080p`, state: 'downloading', nativeState: '', progressPct: 40,
      bytesDone: 400, bytesTotal: 1000, speedBps: 1000, etaSec: 60, seeders: 3, leechers: 1, health: null, error: '', startedAt: '', updatedAt: '', finishedAt: null,
    }))
    const view = (r: Download[], load = READ) => <Downloads api={{} as Api} rows={r} load={load} clients={[]} admin refresh={() => undefined} />
    mount()
    await show(view([], LOADING))
    expect(rowsShown()).toBe(0)
    await show(view(rows))
    await until(() => rowsShown() > 0, 'the rows')
    expect(rowsShown()).toBe(KEPT)
  }, LONG)

  test('library', async () => {
    keep('library', {})
    const rows = many<TitleRow>((i) => ({
      titleId: `title-${i}`, kind: 'movie', tmdbId: 900 + i, tvdbId: 0, title: `Title ${i}`, year: 2019, runs: '', monitored: true, followed: false,
      episodes: 1, held: 1, missing: 0, onTheWay: 0, upcoming: 0, failed: 0, holdingsKnown: true, holdingsAt: '2026-12-01T10:00:00Z',
      nextAirAt: null, seasonsMissing: [], status: 'complete',
    }))
    const read = gate<TitleRow[]>()
    const api = { titles: () => read.promise } as unknown as Api
    mount()
    await show(<Library api={api} tick={0} />)
    expect(rowsShown()).toBe(0)
    await act(async () => read.open(rows))
    await until(() => rowsShown() > 0, 'the rows')
    expect(rowsShown()).toBe(KEPT)
  }, LONG)

  test('subtitles', async () => {
    keep('subtitles', { tab: 'attention', language: '', q: '' })
    const rows = many<SubtitleItem>((i) => ({
      itemId: `m${i}`, kind: 'movie', title: `Movie ${i}`, titleId: `m-${i}`, year: 2020, season: 0, episode: 0, airedAt: null, language: 'de',
      languageName: 'German', status: 'waiting', failures: 0, nextAt: null, removable: false, preview: false, asked: false,
    }))
    const overview: SubtitleOverview = {
      source: 'a source', enabled: true, configured: true, languages: [{ tag: 'de', name: 'German', has: 1, total: 2 }],
      from: { scope: 'platform', setting: 'x' }, budget: { daily: 10, used: 1, left: 9, manual: 0, accountLeft: 5 },
      settings: { auto: true, allowMachineTranslated: false, revision: 1 }, counts: { attention: ALL, notfound: 0, waiting: 0, way: 0, has: 0 },
    }
    const read = gate<SubtitleItem[]>()
    const api = { subtitleOverview: async () => overview, subtitles: () => read.promise, subtitleSearch: () => new Promise<never>(() => undefined) } as unknown as Api
    mount()
    await show(<Subtitles api={api} admin tick={0} />)
    expect(rowsShown()).toBe(0)
    await act(async () => read.open(rows))
    await until(() => rowsShown() > 0, 'the rows')
    expect(rowsShown()).toBe(KEPT)
  }, LONG)
})

// A list that comes back to a row is hidden while its place is held (a table in jsdom has read no width, so its first layout
// is not known to be final): the box then shows the design system's loading table, and after the reveal the rows.
describe('a list that is hidden while its place comes back shows a loading list, then its rows', () => {
  const HELD = 100
  const keepRow = (view: string, state: Record<string, unknown>) =>
    window.history.replaceState({ acquireView: { view, state, shown: HELD, top: 0, opened: '#/library/x1', offset: 100, which: 0 } }, '')
  const viewOf = () => host!.querySelector<HTMLElement>('.acq__view')!
  /** The tables a reader sees: those not under a hidden view, unless they stand in the holding place. */
  const loadingList = () => viewOf().querySelector('.acq__holding .nc-dt--loading')

  test('missing', async () => {
    keepRow('missing', {})
    const rows = Array.from({ length: HELD }, (_, i) => ({
      targetId: `t${i}`, titleId: `x${i}`, title: `Movie ${i}`, kind: 'movie', season: null, episode: null, airDate: '2020-01-01T00:00:00Z',
      state: 'wanted', detail: '', searchOutcome: '', searchDetail: '', lastSearchAt: null, searchFailures: 0, backoffUntil: null,
      grabQueued: false, searchable: true,
    })) as MissingRow[]
    const answer: MissingAnswer = { missing: rows, holdings: { known: HELD, unknown: 0, lastAt: null }, autoGrab: false, autoGrabNew: false, newWithinDays: 7 }
    const counts = { titles: HELD, series: 0, movies: HELD, targets: HELD, held: 0, missing: HELD, inFlight: 0, failed: 0, unaired: 0, inBackoff: 0, holdingsUnknown: 0, unknownTargets: 0 } as Counts
    const read = gate<MissingAnswer>()
    const api = { missing: () => read.promise, counts: async () => counts } as unknown as Api
    mount()
    await show(<Missing api={api} admin tick={0} />)
    await act(async () => read.open(answer))
    await until(() => rowsShown() > 0, 'the rows')
    // hidden, and a loading list stands in the place
    expect(viewOf().style.visibility).toBe('hidden')
    expect(loadingList()).not.toBeNull()
    await until(() => viewOf().style.visibility === '', 'the view shown')
    expect(viewOf().querySelector('.acq__holding')).toBeNull()
    expect(viewOf().querySelector('.nc-dt--loading')).toBeNull()
    expect(rowsShown()).toBe(HELD)
  }, LONG)

  test('requests, one flat list', async () => {
    keepRow('requests', { tab: 'open', q: '', status: '' })
    const rows = Array.from({ length: HELD }, (_, i) => ({
      id: `r${i}`, tmdbId: 1, mediaType: 'tv', title: `Title ${i}`, year: 2020, posterUrl: '', requestedBy: 'x', requestedByName: 'Ada Example',
      requestedAt: '2026-12-01T10:00:00Z', status: 'pending', detail: '', itemId: '', updatedAt: '', approval: 'approved',
    })) as Wanted[]
    const view = (r: Wanted[], load = READ) => <Requests api={{} as Api} rows={r} load={load} downloads={[]} admin autoGrab refresh={() => undefined} />
    mount()
    await show(view([], LOADING))
    await show(view(rows))
    await until(() => rowsShown() > 0, 'the rows')
    expect(viewOf().style.visibility).toBe('hidden')
    expect(loadingList()).not.toBeNull()
    await until(() => viewOf().style.visibility === '', 'the view shown')
    expect(viewOf().querySelector('.acq__holding')).toBeNull()
    expect(viewOf().querySelector('.nc-dt--loading')).toBeNull()
    expect(rowsShown()).toBe(HELD)
  }, LONG)
})
