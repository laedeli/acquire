// @vitest-environment jsdom
// The head of a tracked title's page: each fact once, in the head's facts; no second vocabulary beside them; "request"
// only where a request is possible.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import type { Api, LibraryStatus, PageRequest, TitlePage, TitleRow, TrackedTitle } from '../lib/api'
import { Title } from './Title'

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

const asked: PageRequest = {
  id: 'w1', status: 'following', detail: 'following', requestedAt: '2026-12-01T10:00:00Z', mine: false, requestedByName: 'Ada Example', requestedVia: 'portal',
} as PageRequest

function trackedOf(kind: 'series' | 'movie', status: LibraryStatus, page: Partial<TitlePage>, request: PageRequest | null): TrackedTitle {
  const row = {
    titleId: `${kind}:7`, kind, tmdbId: 7, tvdbId: 0, title: 'The Hollow Compass', year: 2020, runs: kind === 'series' ? 'running' : '', monitored: true, followed: !!request,
    episodes: 1, held: status === 'complete' ? 1 : 0, missing: status === 'missing' ? 1 : 0, onTheWay: 0, upcoming: 0, failed: 0, holdingsKnown: true,
    holdingsAt: '2026-12-01T10:00:00Z', nextAirAt: null, seasonsMissing: [], status,
  } as TitleRow
  const p = {
    mediaType: kind, tmdbId: 7, title: 'The Hollow Compass', year: 2020, originalTitle: '', certification: '', tagline: '', overview: 'An invented story.',
    cast: [], recommendations: [], similar: [], genres: [], voteCount: 0, voteAverage: 0, inLibrary: false, canRequest: true, request, seasons: [],
    acquire: { tracked: true }, ...page,
  } as unknown as TitlePage
  return { title: row, seasons: [], targets: [], request, page: p, pageState: '' } as unknown as TrackedTitle
}

async function show(tracked: TrackedTitle, admin: boolean, extra: Partial<Api> = {}) {
  const api = { trackedTitle: vi.fn(async () => tracked), ...extra } as unknown as Api
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  await act(async () => {
    root!.render(
      <Title api={api} trackedId="series:7" tick={0} query="" from={null} admin={admin} onBack={() => {}} onOpen={() => {}} onShown={() => {}} onNavigate={() => {}} refresh={() => {}} />,
    )
  })
  return api
}
const head = () => host!.querySelector('.acq-title__hero')!
const requestButton = () => [...host!.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'request')
const times = (text: string, what: string) => text.split(what).length - 1

describe('the head of a tracked title’s page', () => {
  test('an admin reads who asked once, in the facts, and the head has no badge and no joined line', async () => {
    await show(trackedOf('series', 'missing', {}, asked), true)
    const text = host!.textContent!
    expect(times(text, 'requested by')).toBe(1)
    expect(text).toContain('Ada Example')
    expect(head().textContent).not.toContain('following')
    expect(head().textContent).not.toContain('·')
    expect(host!.textContent).not.toMatch(/via portal/)
    expect(requestButton()).toBeUndefined()
  })

  test('a user reads no requester and no badge either', async () => {
    const request = { ...asked, requestedByName: undefined, requestedVia: undefined, mine: false } as PageRequest
    await show(trackedOf('series', 'missing', {}, request), false)
    expect(host!.textContent).not.toContain('requested by')
    expect(head().textContent).not.toContain('following')
    expect(head().textContent).not.toMatch(/asked for/)
    expect(requestButton()).toBeUndefined()
  })

  test('a held movie offers no request', async () => {
    await show(trackedOf('movie', 'complete', {}, null), true)
    expect(requestButton()).toBeUndefined()
  })

  test('a title the library holds, or an account that may not ask, is offered none', async () => {
    await show(trackedOf('series', 'missing', { inLibrary: true }, null), true)
    expect(requestButton()).toBeUndefined()
    act(() => root?.unmount())
    host?.remove()
    await show(trackedOf('series', 'missing', { canRequest: false }, null), true)
    expect(requestButton()).toBeUndefined()
    expect(host!.textContent).not.toContain('your account may not request titles')
  })

  test('a title nobody asked for, that is not held, offers it, and a click asks', async () => {
    const asks = vi.fn(async () => ({ id: 'w9', status: 'following', detail: '', requestedAt: '2026-12-02T10:00:00Z' }))
    await show(trackedOf('series', 'missing', {}, null), true, { request: asks as unknown as Api['request'] })
    expect(requestButton()).toBeTruthy()
    await act(async () => requestButton()!.click())
    expect(asks).toHaveBeenCalledTimes(1)
  })
})

describe('the about block of a title’s page', () => {
  test('dates in the one date form of the console, not as the server writes them', async () => {
    await show(trackedOf('series', 'complete', { firstAirDate: '2024-09-01', lastAirDate: '2025-12-24' }, null), true)
    const about = host!.textContent ?? ''
    expect(about).toContain('1 Sep 2024')
    expect(about).toContain('24 Dec 2025')
    expect(about).not.toContain('2024-09-01')
    expect(about).not.toContain('2025-12-24')
  })
  test('a movie’s release date in the same form', async () => {
    await show(trackedOf('movie', 'complete', { releaseDate: '2023-05-04' }, null), true)
    expect(host!.textContent).toContain('4 May 2023')
    expect(host!.textContent).not.toContain('2023-05-04')
  })
})

describe('a movie’s page', () => {
  test('has the facts that apply to a movie and a target table without number and title', async () => {
    const movie = trackedOf('movie', 'missing', {}, asked)
    movie.targets = [{ id: 'movie:7', season: null, episode: null, title: '', airDate: '2020-01-01', status: 'missing', monitored: true, progress: null, lastSearchAt: null, result: '', releases: null, bestRelease: '', detail: '', heldPlayable: false } as never]
    await show(movie, true)
    const names = [...host!.querySelectorAll('dt')].map((d) => d.textContent?.trim())
    for (const n of ['status', 'kind', 'year', 'monitored', 'requested by', 'holdings checked']) expect(names).toContain(n)
    for (const n of ['runs', 'episodes', 'held', 'missing', 'on the way', 'upcoming', 'failed', 'next air date']) expect(names).not.toContain(n)
    const table = host!.querySelector('table[aria-label="target"]')!
    const headers = [...table.querySelectorAll('thead th')].map((h) => h.textContent?.trim())
    expect(headers).not.toContain('no.')
    expect(headers).not.toContain('title')
    expect(headers).toContain('status')
  })
  test('a series’ page keeps its counts', async () => {
    await show(trackedOf('series', 'missing', {}, null), true)
    const names = [...host!.querySelectorAll('dt')].map((d) => d.textContent?.trim())
    for (const n of ['runs', 'episodes', 'held', 'missing', 'next air date']) expect(names).toContain(n)
  })
})
