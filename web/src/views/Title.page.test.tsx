// @vitest-environment jsdom
// A title's page opened from discover, for a title acquire does not track: its facts are names and values, a request's
// state is the requests list's status, and no line joins two facts.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import { ApiError, type Api, type PageRequest, type PageSeason, type TitlePage } from '../lib/api'
import { CardFacts } from '../components/Bits'
import { discoverFacts } from '../lib/discover'
import { REQUEST_STATES } from './Requests'
import { Title, askedFacts, pageFacts, partFacts, seasonFacts } from './Title'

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
  w.matchMedia =
    w.matchMedia ??
    ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }))
})

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
})

const asked = (status: string, more: Partial<PageRequest> = {}) =>
  ({ id: 'w1', status, detail: '', requestedAt: '2026-12-01T10:00:00Z', mine: false, requestedByName: 'Ada Example', requestedVia: 'portal', ...more }) as PageRequest

const season = { number: 1, name: 'The First Tide', episodeCount: 8, airDate: '2024-03-02', acquire: { episodes: 8, held: 3, playable: 3, onTheWay: 1, missing: 4, failed: 1, unaired: 0 } } as PageSeason

const pageOf = (request: PageRequest | null, more: Partial<TitlePage> = {}) =>
  ({
    mediaType: 'series', tmdbId: 7, title: 'The Hollow Compass', year: 2024, overview: 'An invented story.', genres: ['Drama'], runtime: 45, status: 'Ended',
    lastAirDate: '2026-05-01', seasonCount: 2, episodeCount: 16, voteCount: 10, voteAverage: 7.46, cast: [], recommendations: [], similar: [], posterUrl: '', backdropUrl: '',
    inLibrary: false, libraryState: 'known', canRequest: true, request, seasons: [season],
    acquire: { tracked: true, monitored: true, followed: true, holdingsKnown: true, episodes: 8, held: 3, playable: 3, onTheWay: 1, missing: 4, failed: 1, unaired: 0 },
    ...more,
  }) as unknown as TitlePage

async function show(page: TitlePage, admin = true) {
  const api = {
    trackedTitle: vi.fn(async () => {
      throw new ApiError(404, 'not tracked')
    }),
    title: vi.fn(async () => page),
  } as unknown as Api
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  await act(async () => {
    root!.render(
      <Title api={api} at={{ kind: 'tv', id: 7 }} tick={0} query="" from={null} admin={admin} onBack={() => {}} onOpen={() => {}} onShown={() => {}} onNavigate={() => {}} refresh={() => {}} />,
    )
  })
}
const names = (scope: ParentNode) => [...scope.querySelectorAll('dt')].map((d) => d.textContent?.trim())

describe('the facts under a title’s name', () => {
  test('a series: first and last year, seasons, episodes, episode length, genres, rating, status, one name and one value each', () => {
    const f = pageFacts(pageOf(null, { firstAirDate: '2024-09-01' }))
    expect(f.map((x) => x.name)).toEqual(['first aired', 'last aired', 'seasons', 'episodes', 'episode length', 'genres', 'rating', 'status'])
    expect(f.filter((x) => typeof x.value === 'string').map((x) => [x.name, x.value])).toEqual([
      ['seasons', '2'], ['episodes', '16'], ['episode length', '45m'], ['genres', 'drama'], ['rating', '7.5'], ['status', 'ended'],
    ])
  })
  test('a series’ first and last day stand once on its page, in the head, with the full day', async () => {
    await show(pageOf(null, { firstAirDate: '2024-09-01', lastAirDate: '2026-05-01' }))
    const head = host!.querySelector('header')!
    expect(names(head).filter((n) => n === 'first aired')).toHaveLength(1)
    expect(names(head).filter((n) => n === 'last aired')).toHaveLength(1)
    expect(head.textContent).toContain('1 Sep 2024')
    expect(head.textContent).toContain('1 May 2026')
    expect(names(host!).filter((n) => n === 'first aired' || n === 'last aired')).toHaveLength(2)
  })
  test('the series’ episodes stand once in the head; the "in acquire" box keeps the other counts, a zero as 0', async () => {
    await show(pageOf(null))
    expect(names(host!.querySelector('header')!)).toContain('episodes')
    const box = host!.querySelector('section[aria-labelledby="acq-title-acquire"]')!
    expect(names(box)).toEqual(['held', 'on the way', 'missing', 'upcoming', 'failed'])
    expect([...box.querySelectorAll('dd')].map((d) => d.textContent)).toEqual(['3', '1', '4', '0', '1'])
  })
  test('a movie: its runtime, and nothing about seasons; a fact the data does not give is left out', () => {
    const f = pageFacts(pageOf(null, { mediaType: 'movie', runtime: 100, genres: [], voteCount: 0, status: 'Released' }))
    expect(f.map((x) => [x.name, x.value])).toEqual([['runtime', '1h 40m']])
  })
  test('a result and a related title say their year and kind apart, and no year where there is none', () => {
    expect(discoverFacts({ year: 2021, mediaType: 'movie' }).map((x) => [x.name, x.value])).toEqual([['year', '2021'], ['kind', 'movie']])
    expect(discoverFacts({ year: 0, mediaType: 'series' }).map((x) => [x.name, x.value])).toEqual([['kind', 'series']])
  })
  test('a card shows year and kind as two values of one list, their names for a screen reader only, and no mark between', () => {
    host = document.createElement('div')
    document.body.append(host)
    root = createRoot(host)
    act(() => root!.render(<CardFacts items={discoverFacts({ year: 2021, mediaType: 'movie' })} label="facts of x" />))
    const dl = host.querySelector('dl')!
    expect(dl.getAttribute('aria-label')).toBe('facts of x')
    expect([...dl.querySelectorAll('dt')].map((d) => [d.textContent, d.classList.contains('acq__sr')])).toEqual([['year', true], ['kind', true]])
    expect([...dl.querySelectorAll('dd')].map((d) => d.textContent)).toEqual(['2021', 'movie'])
    expect(dl.textContent).not.toMatch(/[·•,]/)
  })
  test('a season’s counts are each a fact, a zero is a 0, and its episodes stand once', () => {
    expect(partFacts(season.acquire!).map((x) => [x.name, x.value])).toEqual([
      ['episodes', '8'], ['held', '3'], ['on the way', '1'], ['missing', '4'], ['upcoming', '0'], ['failed', '1'],
    ])
    expect(partFacts(season.acquire!, false).map((x) => x.name)).toEqual(['held', 'on the way', 'missing', 'upcoming', 'failed'])
    expect(seasonFacts(season, 'The First Tide', false).map((x) => x.name)).toEqual(['name', 'aired'])
    expect(seasonFacts({ ...season, airDate: undefined }, '', true).map((x) => x.name)).toEqual(['episodes'])
  })
})

describe('the request on a title’s page', () => {
  test('an admin: when, by whom and via what, each a fact', () => {
    expect(askedFacts(asked('following'), true).map((x) => [x.id, x.name])).toEqual([['requested', 'requested'], ['requestedBy', 'requested by'], ['via', 'via']])
  })
  test('the person who asked reads "you", another user reads only when', () => {
    expect(askedFacts(asked('following', { mine: true, requestedByName: undefined, requestedVia: undefined }), false).map((x) => x.id)).toEqual(['requested', 'requestedBy'])
    expect(askedFacts(asked('following'), false).map((x) => x.id)).toEqual(['requested'])
  })

  test('is drawn as the requests list draws it, with no badge and no joined line', async () => {
    await show(pageOf(asked('awaiting')))
    const text = host!.textContent!
    expect(text).toContain(REQUEST_STATES.awaiting.text)
    expect(text).toContain('Ada Example')
    expect(text).not.toContain('·')
    expect(text).not.toMatch(/asked for|requested by Ada/)
    // the status chip stands once on the page, in the head beside the request's facts, not again in the "in acquire" box
    expect(text.split(REQUEST_STATES.awaiting.text)).toHaveLength(2)
    expect(host!.querySelector('header')!.textContent).toContain(REQUEST_STATES.awaiting.text)
    expect(host!.querySelector('section[aria-labelledby="acq-title-acquire"]')!.textContent).not.toContain(REQUEST_STATES.awaiting.text)
    expect(names(host!)).toEqual(expect.arrayContaining(['requested', 'requested by', 'via']))
  })

  test('a state the list does not know falls back to "unknown", visibly, and is never shown as the server wrote it', async () => {
    await show(pageOf(asked('sleeping')))
    expect(host!.textContent).toContain(REQUEST_STATES.unknown.text)
    expect(host!.textContent).not.toContain('sleeping')
  })
})
