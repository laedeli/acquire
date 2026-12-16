// @vitest-environment jsdom
// A day without a time of day (a release day, an air date) reads as that day for a viewer west of UTC: every view that
// draws one is drawn here in America/New_York, where midnight UTC is the evening before.
import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { renderToStaticMarkup } from 'react-dom/server'
import { afterAll, afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import { DataTable } from '@nalet/design-system'
import { ApiError, type Api, type MissingRow, type SubtitleItem, type SubtitleOverview, type TitlePage, type TitleRow, type TrackedSeason, type TrackedTarget, type TrackedTitle, type Wanted } from '../lib/api'
import { LIBRARY_COLUMNS } from './Library'
import { Missing } from './Missing'
import { RequestFacts } from './Requests'
import { Subtitles } from './Subtitles'
import { Title, holdingFacts, pageFacts } from './Title'
import { TitleFacts, seasonColumns, targetColumns } from './Tracked'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let quiet: ReturnType<typeof vi.spyOn>
beforeAll(() => {
  vi.stubEnv('TZ', 'America/New_York')
  quiet = vi.spyOn(console, 'error').mockImplementation(() => undefined)
  class RO {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  const g = globalThis as unknown as Record<string, unknown>
  g.ResizeObserver = g.ResizeObserver ?? RO
  const w = window as unknown as Record<string, unknown>
  w.matchMedia = w.matchMedia ?? ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }))
})
afterAll(() => {
  quiet.mockRestore()
  vi.unstubAllEnvs()
})

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
  window.history.replaceState(null, '')
})

const DAY = '2026-12-20'
const MIDNIGHT = '2026-12-20T00:00:00Z'
const SHOWN = '20 Dec 2026'
const DAY_BEFORE = '19 Dec 2026'

const noop = () => undefined
const dom = (html: string) => {
  const d = document.createElement('div')
  d.innerHTML = html
  return d
}
const text = (node: ReactNode) => dom(renderToStaticMarkup(<div>{node}</div>)).textContent ?? ''
const cellOf = (html: string, column: number) => [...dom(html).querySelectorAll('tbody tr')].map((tr) => tr.querySelectorAll('td, th')[column]?.textContent ?? '')

describe('a title’s page', () => {
  const movie = (more: Record<string, unknown> = {}) =>
    ({
      mediaType: 'movie', tmdbId: 5, title: 'Amber Coast', year: 2026, overview: '', genres: [], runtime: 100, status: 'Released', releaseDate: DAY, voteCount: 0, voteAverage: 0,
      cast: [], recommendations: [], similar: [], posterUrl: '', backdropUrl: '', inLibrary: false, libraryState: 'known', canRequest: true, request: null, seasons: [],
      acquire: { tracked: true, monitored: true, followed: false, holdingsKnown: true, episodes: 1, held: 0, playable: 0, onTheWay: 0, missing: 0, failed: 0, unaired: 1, movie: { state: 'wanted', playable: false, releaseKind: 'digital', airDate: MIDNIGHT } },
      ...more,
    }) as unknown as TitlePage

  test('the head says a series’ first and last day as the days they are', () => {
    const p = { ...movie(), mediaType: 'series', firstAirDate: DAY, lastAirDate: '2026-12-27' } as unknown as TitlePage
    const f = pageFacts(p)
    expect(text(f.find((x) => x.id === 'firstAired')!.value)).toBe(SHOWN)
    expect(text(f.find((x) => x.id === 'lastAired')!.value)).toBe('27 Dec 2026')
  })
  test('the box says a movie’s home release as its day', () => {
    const f = holdingFacts(movie())
    expect(text(f.find((x) => x.id === 'homeRelease')!.value)).toBe(SHOWN)
  })
  test('the box says a movie’s cinema release as its day', () => {
    const p = movie()
    p.acquire = { ...p.acquire!, movie: { state: 'wanted', playable: false, releaseKind: 'theatrical', airDate: MIDNIGHT } }
    const f = holdingFacts(p)
    expect(text(f.find((x) => x.id === 'cinemaRelease')!.value)).toBe(SHOWN)
  })
  test('the about box says the day a movie was released', async () => {
    const api = {
      trackedTitle: vi.fn(async () => {
        throw new ApiError(404, 'not tracked')
      }),
      title: vi.fn(async () => movie()),
    } as unknown as Api
    host = document.createElement('div')
    document.body.append(host)
    root = createRoot(host)
    await act(async () => {
      root!.render(<Title api={api} at={{ kind: 'movie', id: 5 }} tick={0} query="" from={null} admin onBack={noop} onOpen={noop} onShown={noop} onNavigate={noop} refresh={noop} />)
    })
    const released = [...host.querySelectorAll('dt')].find((d) => d.textContent === 'released')
    expect(released?.nextElementSibling?.textContent).toBe(SHOWN)
    expect(host.textContent).not.toContain(DAY_BEFORE)
  })
})

describe('a request’s details', () => {
  test('say a movie’s home release as its day', () => {
    const w = {
      id: 'w1', tmdbId: 1, mediaType: 'movie', title: 'Amber Coast', year: 2026, posterUrl: '', requestedBy: 'x', requestedByName: 'Ada Example', requestedAt: '2026-12-01T10:00:00Z',
      status: 'waiting', detail: '', itemId: '', updatedAt: '', approval: 'approved',
      progress: { kind: 'movie', running: false, inventoryAt: '2026-12-01T10:00:00Z', holdingsKnown: true, episodes: 0, held: 0, playable: 0, onTheWay: 0, missing: 0, failed: 0, unaired: 0, movie: { state: 'wanted', airDate: MIDNIGHT, releaseKind: 'digital' } },
    } as unknown as Wanted
    const d = dom(renderToStaticMarkup(<RequestFacts w={w} admin />))
    const value = (name: string) => [...d.querySelectorAll('.nc-facts__item')].find((i) => i.querySelector('dt')?.textContent === name)?.querySelector('dd')?.textContent ?? ''
    expect(value('home release')).toBe(SHOWN)
  })
})

describe('a series’ next episode, in a zone west of UTC', () => {
  const next = { season: 2, episode: 5, airDate: MIDNIGHT, windowAt: '2026-12-21T06:00:00Z' }
  test('the request’s details say the day it airs, not the evening before, and where the search starts after it', () => {
    const w = {
      id: 'w2', tmdbId: 2, mediaType: 'tv', title: 'The Hollow Compass', year: 2020, posterUrl: '', requestedBy: 'x', requestedByName: 'Ada Example', requestedAt: '2026-12-01T10:00:00Z',
      status: 'following', detail: '', itemId: '', updatedAt: '', approval: 'approved',
      progress: { kind: 'series', running: true, inventoryAt: '2026-12-01T10:00:00Z', holdingsKnown: true, episodes: 8, held: 3, playable: 3, onTheWay: 0, missing: 0, failed: 0, unaired: 5, next },
    } as unknown as Wanted
    const d = dom(renderToStaticMarkup(<RequestFacts w={w} admin />))
    const value = (name: string) => [...d.querySelectorAll('.nc-facts__item')].find((i) => i.querySelector('dt')?.textContent === name)?.querySelector('dd')?.textContent ?? ''
    expect(value('next air date')).toBe(SHOWN)
    expect(value('searched from')).toContain('21 Dec 2026')
  })
  test('the box says the day it airs, not the evening before', () => {
    const p = {
      mediaType: 'series', tmdbId: 2, title: 'The Hollow Compass', request: null, seasons: [],
      acquire: { tracked: true, monitored: true, followed: true, holdingsKnown: true, episodes: 8, held: 3, playable: 3, onTheWay: 0, missing: 0, failed: 0, unaired: 5, next },
    } as unknown as TitlePage
    const f = holdingFacts(p)
    expect(text(f.find((x) => x.id === 'nextAir')!.value)).toBe(SHOWN)
    expect(text(f.find((x) => x.id === 'nextAir')!.value)).not.toContain(DAY_BEFORE)
  })
})

describe('a tracked title’s page', () => {
  const target = { id: 'e1', season: 1, episode: 1, title: 'Low Tide', airDate: MIDNIGHT, status: 'upcoming', monitored: true, progress: null, lastSearchAt: null, result: '', releases: null, bestRelease: '', detail: '', heldPlayable: false } as TrackedTarget
  const season = { season: 1, name: 'Season 1', read: true, airDate: DAY, episodes: 8, held: 0, missing: 0, onTheWay: 0, upcoming: 8, failed: 0, status: 'upcoming' } as TrackedSeason

  test('the episodes say the day each aired', () => {
    const html = renderToStaticMarkup(<DataTable<TrackedTarget> columns={targetColumns({ admin: false, busy: '', onPick: noop, onGrab: noop, onReplace: noop })} rows={[target]} rowKey={(t) => t.id} aria-label="episodes" />)
    expect(cellOf(html, 2)).toEqual([SHOWN])
  })
  test('the seasons say the day each aired', () => {
    const html = renderToStaticMarkup(<DataTable<TrackedSeason> columns={seasonColumns(false, '', noop, () => 0)} rows={[season]} rowKey={(s) => String(s.season)} aria-label="seasons" manualSort />)
    expect(cellOf(html, 2)).toEqual([SHOWN])
  })
  test('the facts say the next air date as its day', () => {
    const row = { titleId: 'series:7', kind: 'series', tmdbId: 7, tvdbId: 0, title: 'The Hollow Compass', year: 2020, runs: 'running', monitored: true, followed: true, episodes: 20, held: 12, missing: 0, onTheWay: 0, upcoming: 8, failed: 0, holdingsKnown: true, holdingsAt: '2026-12-01T10:00:00Z', nextAirAt: MIDNIGHT, seasonsMissing: [], status: 'upcoming' } as TitleRow
    const t: TrackedTitle = { title: row, seasons: [], targets: [], request: null, page: null, pageState: 'none' }
    const d = dom(renderToStaticMarkup(<TitleFacts title={t} admin />))
    const dt = [...d.querySelectorAll('dt')].find((x) => x.textContent === 'next air date')
    expect(dt?.nextElementSibling?.textContent).toBe(SHOWN)
  })
})

describe('the library', () => {
  test('says the next air date as its day', () => {
    const row = { titleId: 't1', kind: 'series', tmdbId: 7, tvdbId: 0, title: 'The Hollow Compass', year: 2020, runs: 'running', monitored: true, followed: true, episodes: 20, held: 12, missing: 0, onTheWay: 0, upcoming: 8, failed: 0, holdingsKnown: true, holdingsAt: null, nextAirAt: MIDNIGHT, seasonsMissing: [], status: 'upcoming' } as TitleRow
    const html = renderToStaticMarkup(<DataTable columns={LIBRARY_COLUMNS} rows={[row]} rowKey={(r) => r.titleId} aria-label="titles" />)
    const at = LIBRARY_COLUMNS.findIndex((c) => c.id === 'nextAir')
    expect(cellOf(html, at)).toEqual([SHOWN])
  })
})

describe('the missing list', () => {
  test('says the day each missing thing aired', async () => {
    const rows: MissingRow[] = [
      { targetId: 'm1', titleId: 'm-1', title: 'Amber Coast', kind: 'movie', season: null, episode: null, airDate: MIDNIGHT, state: 'wanted', detail: '', searchOutcome: '', searchDetail: '', lastSearchAt: null, searchFailures: 0, backoffUntil: null, grabQueued: false, searchable: true },
    ]
    const api = {
      missing: async () => ({ missing: rows, holdings: { unknown: 0, lastAt: null }, autoGrab: true, autoGrabNew: false, newWithinDays: 14 }),
      counts: async () => ({ titles: 1, series: 0, movies: 1, targets: 1, held: 0, missing: 1, inFlight: 0, failed: 0, unaired: 0, inBackoff: 0, holdingsUnknown: 0 }),
    } as unknown as Api
    host = document.createElement('div')
    host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
    document.body.append(host)
    root = createRoot(host.querySelector('.acq__main')!)
    await act(async () => root!.render(<Missing api={api} admin tick={0} />))
    await act(async () => void (await new Promise((r) => setTimeout(r, 20))))
    expect(host.textContent).toContain(SHOWN)
    expect(host.textContent).not.toContain(DAY_BEFORE)
  })
})

describe('the subtitles list', () => {
  test('says the day each title aired', async () => {
    const overview = {
      source: 'a source', enabled: true, configured: true, languages: [{ tag: 'de', name: 'German', has: 0, total: 1 }], from: { scope: 'platform', setting: 'x' },
      budget: { daily: 10, used: 1, left: 9, manual: 0, accountLeft: 5 }, settings: { auto: true, allowMachineTranslated: false, revision: 1 }, counts: { attention: 0, notfound: 0, waiting: 1, way: 0, has: 0 },
    } as unknown as SubtitleOverview
    const rows: SubtitleItem[] = [
      { itemId: 'm1', kind: 'movie', title: 'Amber Coast', titleId: 'm-1', year: 2026, season: 0, episode: 0, airedAt: MIDNIGHT, language: 'de', languageName: 'German', status: 'waiting', failures: 0, nextAt: null, removable: false, preview: false, asked: false } as SubtitleItem,
    ]
    const api = { subtitleOverview: async () => overview, subtitles: async () => rows, subtitleSearch: () => new Promise<never>(() => undefined) } as unknown as Api
    host = document.createElement('div')
    host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
    document.body.append(host)
    root = createRoot(host.querySelector('.acq__main')!)
    await act(async () => root!.render(<Subtitles api={api} admin tick={0} start={{ tab: 'waiting' }} />))
    await act(async () => void (await new Promise((r) => setTimeout(r, 20))))
    expect(host.textContent).toContain(SHOWN)
    expect(host.textContent).not.toContain(DAY_BEFORE)
  })
})
