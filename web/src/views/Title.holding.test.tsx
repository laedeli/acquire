// @vitest-environment jsdom
// The "in acquire" box of a title's page and its seasons' table: every line a fact, the status a term of the list, the
// server's own text under details, and the seasons' columns for a title acquire tracks and for one it does not.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { renderToStaticMarkup } from 'react-dom/server'
import { afterAll, afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import { DataTable } from '@nalet/design-system'
import type { PageRequest, PageSeason, TitlePage, TitleState } from '../lib/api'
import { HOLDING_STATES, Title, askedFacts, holdingFacts, pageFacts, pageSeasonColumns, requestDetailFacts, seasonOwnName } from './Title'
import { requestFacts } from '../lib/requests'
import { titlePage } from '../../harness/titles'
import { ApiError, type Api } from '../lib/api'
import { stripTags } from '../lib/stripTags'
import { holdingStatusWords, requestStatusWords, words } from '../lib/words'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let quiet: ReturnType<typeof vi.spyOn>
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
  quiet = vi.spyOn(console, 'error').mockImplementation(() => undefined)
})
afterAll(() => quiet.mockRestore())

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
})

const totals = { episodes: 8, held: 3, playable: 3, onTheWay: 1, missing: 4, failed: 1, unaired: 0 }
// the status is the server's: one a title of these counts has, unless a test says another
const state = (more: Partial<TitleState> = {}): TitleState => ({ ...totals, tracked: true, monitored: true, followed: true, holdingsKnown: true, status: 'failed', ...more })
const pageOf = (mediaType: 'movie' | 'series', acquire: Partial<TitleState>, more: Partial<TitlePage> = {}) =>
  ({
    mediaType, tmdbId: 7, title: 'The Hollow Compass', year: 2024, overview: 'An invented story.', genres: [], voteCount: 0, voteAverage: 0, status: 'Ended',
    cast: [], recommendations: [], similar: [], posterUrl: '', backdropUrl: '', inLibrary: false, libraryState: 'not-in-library', canRequest: true, request: null,
    seasons: [], acquire: state(acquire), ...more,
  }) as unknown as TitlePage
const movie = (acquire: Partial<TitleState>, more: Partial<TitlePage> = {}) =>
  pageOf('movie', { episodes: 1, held: 0, playable: 0, onTheWay: 0, missing: 0, failed: 0, unaired: 0, movie: { state: 'wanted', playable: false }, ...acquire }, more)

/** The facts as name → value, a node value as its text. */
const asText = (p: TitlePage) =>
  holdingFacts(p).map((f) => [f.name, typeof f.value === 'string' ? f.value : stripTags(renderToStaticMarkup(<>{f.value}</>)).trim()])

describe('the facts of the "in acquire" box', () => {
  test('the next episode and the day it airs are two facts, in the console’s date form, named as the library names them', () => {
    const f = asText(pageOf('series', { next: { season: 4, episode: 3, airDate: '2026-12-20T00:00:00Z' } }))
    expect(f.filter((x) => x[0] === words.requests.facts.nextEpisode || x[0] === words.requests.facts.nextAir)).toEqual([
      ['next episode', 'S04E03'],
      ['next air date', '20 Dec 2026'],
    ])
    // when it is searched is the server's word: not sent, not said
    expect(f.map((x) => x[0])).not.toContain('searched from')
  })
  test('the search start the server sent comes right after the next air date, with the time of day', () => {
    const next = { season: 4, episode: 3, airDate: '2026-12-20T00:00:00Z', searchedFrom: '2026-12-21T06:00:00Z' }
    const f = asText(pageOf('series', { next }))
    const names = f.map((x) => x[0])
    expect(names.indexOf('searched from')).toBe(names.indexOf('next air date') + 1)
    expect(f.find((x) => x[0] === 'next air date')?.[1]).toBe('20 Dec 2026')
    expect(f.find((x) => x[0] === 'searched from')?.[1]).toMatch(/21 Dec 2026.*\d{1,2}:\d{2}/)
  })
  test('a movie with no home release date says "no date"', () => {
    expect(asText(movie({ unaired: 1, movie: { state: 'wanted', playable: false, releasePending: true } }))).toEqual([['home release', 'no date']])
  })
  test('a movie with a home release says the day', () => {
    expect(asText(movie({ unaired: 1, movie: { state: 'wanted', playable: false, airDate: '2027-01-05T00:00:00Z' } }))).toEqual([['home release', '5 Jan 2027']])
  })
  test('a movie not out with no dated release says "home release: no date"', () => {
    expect(asText(movie({ unaired: 1 }))).toEqual([['home release', 'no date']])
  })
  describe('a movie that is not held says its release as the requests list does', () => {
    const dated = (releaseKind: string | undefined, more: Partial<NonNullable<TitleState['movie']>> = {}) =>
      asText(movie({ unaired: 1, movie: { state: 'wanted', playable: false, airDate: '2026-11-21T00:00:00Z', releaseKind, ...more } }))
    test('dated in cinemas only: the cinema day, and no date for the home release', () => {
      expect(dated('theatrical')).toEqual([['cinema release', '21 Nov 2026'], ['home release', 'no date']])
    })
    test.each([
      ['digital', 'digital'],
      ['physical', 'disc'],
      ['tv', 'tv'],
    ])('a home release of kind %s: the day, and its kind %s', (kind, term) => {
      expect(dated(kind)).toEqual([['home release', '21 Nov 2026'], ['release kind', term]])
    })
    test('a home release of a kind this console has no word for: the day alone', () => {
      expect(dated('newKind')).toEqual([['home release', '21 Nov 2026']])
      expect(dated(undefined)).toEqual([['home release', '21 Nov 2026']])
    })
    test('a release the catalog dates not yet: no date, whatever the target says', () => {
      expect(dated('theatrical', { releasePending: true })).toEqual([['home release', 'no date']])
      expect(dated('digital', { releasePending: true })).toEqual([['home release', 'no date']])
    })
    test('a movie held, or one with nothing unaired: no release fact', () => {
      expect(asText(movie({ unaired: 1, movie: { state: 'held', playable: true, airDate: '2026-11-21T00:00:00Z', releaseKind: 'theatrical' } }))).toEqual([])
      expect(asText(movie({ unaired: 0, movie: { state: 'wanted', playable: false, airDate: '2026-11-21T00:00:00Z', releaseKind: 'theatrical' } }))).toEqual([])
    })
  })
  test('a title held for approval says "approval: awaiting", the requests list’s word, by reference', () => {
    expect(asText(movie({ heldForApproval: true, status: 'unknown' }))).toEqual([['approval', requestStatusWords.awaiting]])
    expect(requestStatusWords.awaiting).toBe('awaiting')
  })
  test('a title not monitored has no fact of it: the status says it', () => {
    expect(asText(movie({ monitored: false, status: 'notMonitored' }))).toEqual([])
    expect(asText(movie({ monitored: false, holdingsKnown: false, heldForApproval: true, status: 'notMonitored' }))).toEqual([])
  })
  test('holdings the catalog has not told yet are "holdings asked: unknown"', () => {
    expect(asText(movie({ holdingsKnown: false, status: 'unknown' }))).toEqual([['holdings asked', 'unknown']])
  })
  test('the status unknown has both its causes as facts', () => {
    expect(asText(movie({ holdingsKnown: false, heldForApproval: true, status: 'unknown' }))).toEqual([['holdings asked', 'unknown'], ['approval', 'awaiting']])
  })
  test('no cause is a fact where another status comes first: not read says itself', () => {
    expect(asText(movie({ episodes: 0, heldForApproval: true, holdingsKnown: false, status: 'notRead' }))).toEqual([])
  })
  test('an answer without a status has no cause either: the status is not guessed from the flags', () => {
    expect(asText(movie({ holdingsKnown: false, heldForApproval: true, status: undefined }))).toEqual([])
  })
  test('a title acquire does not track: nothing where the library holds one or a request makes acquire follow it', () => {
    expect(asText(pageOf('series', { tracked: false }, { inLibrary: true }))).toEqual([])
    expect(asText(pageOf('series', { tracked: false }))).toEqual([])
  })
  test('a title acquire does not track, and the library could not be asked: "in library: unknown"', () => {
    expect(asText(pageOf('series', { tracked: false }, { libraryState: 'unknown' }))).toEqual([[holdingStatusWords.inLibrary, 'unknown']])
  })
  test('a title that cannot be read has no fact', () => {
    expect(asText(pageOf('series', { error: 'the store said no' }))).toEqual([])
  })
  test('a series has its counts first, a zero as 0', () => {
    const f = asText(pageOf('series', { unaired: 0 }))
    expect(f).toEqual([['held', '3'], ['on the way', '1'], ['missing', '4'], ['upcoming', '0'], ['failed', '1']])
  })
})

describe('what the page’s details say of the request', () => {
  const SENTENCE = 'a sentence the server built: waiting, searched from then'
  const request = (status: string, detail: string, more: Partial<PageRequest> = {}) =>
    ({ id: 'w1', status, detail, requestedAt: '2026-12-01T10:00:00Z', mine: false, ...more }) as PageRequest
  const seriesProgress = (more: Partial<NonNullable<PageRequest['progress']>> = {}): NonNullable<PageRequest['progress']> => ({
    kind: 'series', running: true, inventoryAt: '2026-12-01T10:00:00Z', holdingsKnown: true, episodes: 8, held: 3, playable: 3, onTheWay: 1, missing: 4, failed: 1, unaired: 0, ...more,
  })
  const ids = (p: TitlePage, admin = true) => requestDetailFacts(p, admin).map((f) => f.id)

  test('a request with no typed fields says the server’s text as it did: a note, or the reason where it failed', () => {
    expect(requestDetailFacts(pageOf('movie', {}, { request: request('pending', 'out to watch at home') }), true)).toEqual([{ id: 'note', name: 'note', value: 'out to watch at home' }])
    expect(requestDetailFacts(pageOf('movie', {}, { request: request('failed', 'no release found') }), true)).toEqual([{ id: 'reason', name: 'reason', value: 'no release found' }])
  })
  test('no request, no fact', () => {
    expect(requestDetailFacts(pageOf('movie', {}), true)).toEqual([])
  })
  test('a request with progress shows no built sentence, whatever its status', () => {
    for (const status of ['awaiting', 'following', 'waiting', 'pending', 'downloading', 'fulfilled', 'declined', 'failed']) {
      for (const progress of [seriesProgress(), seriesProgress({ fromRequest: true, episodes: 0 }), { ...seriesProgress(), kind: 'movie' as const, movie: { state: 'failed' } }]) {
        const approval = status === 'declined' ? 'declined' : status === 'awaiting' ? 'awaiting' : 'approved'
        const f = requestDetailFacts(pageOf('series', {}, { request: request(status, SENTENCE, { approval, progress }) }), true)
        expect(f.map((x) => x.value), status).not.toContain(SENTENCE)
      }
    }
  })
  test('the facts are those of the list’s row, less what the page says elsewhere: a following series’ counts, next episode and runs are said in the box and the head', () => {
    const r = request('following', SENTENCE, {
      approval: 'approved', requestedVia: 'another request app', requestedByName: 'Ada Examplar', decidedBy: 'rule:r-1', ruleName: 'Trusted friends', autoGrab: true,
      progress: seriesProgress({ next: { season: 4, episode: 3, airDate: '2026-12-20T00:00:00Z' } }),
    })
    const p = pageOf('series', { next: { season: 4, episode: 3, airDate: '2026-12-20T00:00:00Z' } }, { request: r, seasonCount: 4, episodeCount: 34 })
    const listed = requestFacts(r, true).map((f) => f.id)
    expect(listed).toEqual(expect.arrayContaining(['approvedBy', 'via', 'runs', 'episodes', 'held', 'onTheWay', 'missing', 'upcoming', 'failedGrabs', 'nextEpisode', 'nextAir']))
    expect(ids(p)).toEqual(['approvedBy'])
  })
  test('a search start the server sent is said once on the page, in the box', () => {
    const next = { season: 4, episode: 3, airDate: '2026-12-20T00:00:00Z', searchedFrom: '2026-12-21T06:00:00Z' }
    const r = request('following', SENTENCE, { approval: 'approved', progress: seriesProgress({ next }) })
    const p = pageOf('series', { next }, { request: r, seasonCount: 4, episodeCount: 34 })
    expect(requestFacts(r, false).map((f) => f.id)).toContain('searchedFrom')
    expect(holdingFacts(p).map((f) => f.id)).toContain('searchedFrom')
    expect(ids(p)).not.toContain('searchedFrom')
  })
  test('a series says no search start the server did not send: not in the request’s facts, the box or the details', () => {
    const next = { season: 4, episode: 3, airDate: '2026-12-20T00:00:00Z' }
    const r = request('following', SENTENCE, { approval: 'approved', progress: seriesProgress({ next }) })
    const p = pageOf('series', { next }, { request: r, seasonCount: 4, episodeCount: 34 })
    expect(requestFacts(r, false).map((f) => f.id)).not.toContain('searchedFrom')
    expect(holdingFacts(p).map((f) => f.id)).not.toContain('searchedFrom')
    expect(ids(p)).not.toContain('searchedFrom')
    expect(ids(p)).not.toContain('nextAir')
  })
  test('a fact the page does not say stays: the status of a series that ended is the head’s only where TMDB’s status is not "released"', () => {
    const r = request('following', SENTENCE, { approval: 'approved', progress: seriesProgress({ running: false }) })
    expect(ids(pageOf('series', {}, { request: r, status: 'Ended' }))).not.toContain('runs')
    expect(ids(pageOf('series', {}, { request: r, status: '' }))).toContain('runs')
  })
  test('a release the box does not say stays in the details; one the box says does not', () => {
    const progress = { ...seriesProgress(), kind: 'movie' as const, episodes: 0, held: 0, playable: 0, onTheWay: 0, missing: 0, failed: 0, movie: { state: 'wanted', airDate: '2026-11-21T00:00:00Z', releaseKind: 'digital' } }
    const r = request('pending', SENTENCE, { approval: 'approved', autoGrab: true, progress })
    // nothing unaired: the box has no release fact
    expect(ids(movie({ unaired: 0 }, { request: r }))).toEqual(expect.arrayContaining(['homeRelease', 'releaseKind', 'lastSearch']))
    // unaired: the box says the release, and the details do not again
    const said = ids(movie({ unaired: 1, movie: { state: 'wanted', playable: false, airDate: '2026-11-21T00:00:00Z', releaseKind: 'digital' } }, { request: r }))
    expect(said).not.toContain('homeRelease')
    expect(said).not.toContain('releaseKind')
    expect(said).toContain('lastSearch')
  })
  test('who asked, and via what, are the request’s own facts: not in the details', () => {
    const r = request('pending', SENTENCE, { approval: 'approved', requestedVia: 'another request app', requestedByName: 'Ada Examplar', progress: { ...seriesProgress(), kind: 'movie' as const } })
    expect(ids(movie({}, { request: r }))).not.toContain('via')
  })
  test('the series a request created that awaits approval: why it waits, and what holds until then; its seasons are the head’s', () => {
    const r = request('awaiting', SENTENCE, {
      approval: 'awaiting', wait: { code: 'weeklyLimit', weeklyLimit: 2 },
      progress: seriesProgress({ fromRequest: true, seasons: 3, episodes: 0, held: 0, playable: 0, onTheWay: 0, missing: 0, failed: 0 }),
    })
    const p = pageOf('series', { episodes: 0, held: 0, onTheWay: 0, missing: 0, failed: 0, heldForApproval: true, status: 'unknown' }, { request: r, seasonCount: 3 })
    expect(requestDetailFacts(p, true)).toEqual([
      { id: 'waitReason', name: 'wait reason', value: 'weekly limit reached' },
      { id: 'weeklyLimit', name: 'weekly limit', value: '2' },
      { id: 'untilApproved', name: 'until approved', value: 'not searched' },
    ])
    // where the head does not say the seasons, the details do
    expect(ids(pageOf('series', {}, { request: r }))).toContain('seasons')
  })
})

describe('the facts of a page, said once', () => {
  const NAMED = [7201, 7202, 7203, 7204, 7205, 7206, 7211, 7212, 7214] as const
  const pages = (): [string, TitlePage][] => [
    ...NAMED.map((id): [string, TitlePage] => [`sample ${id}`, titlePage(id >= 7211 && id !== 7214 ? 'tv' : 'movie', id, [], new Map()) as unknown as TitlePage]),
    ...([[ 'tv', 1022 ], [ 'tv', 7101 ], [ 'tv', 7105 ], [ 'movie', 4242 ], [ 'movie', 7107 ]] as const).map(([k, id]): [string, TitlePage] => [`${k} ${id}`, titlePage(k, id, [], new Map()) as unknown as TitlePage]),
  ]
  const lists = (p: TitlePage, admin: boolean) => {
    const out: { list: string; id: string; name: string }[] = []
    const add = (list: string, facts: { id: string; name: string }[]) => facts.forEach((f) => out.push({ list, id: f.id, name: f.name }))
    add('head', pageFacts(p))
    add('box', holdingFacts(p))
    if (p.request) add('request', askedFacts(p.request, admin))
    add('details', requestDetailFacts(p, admin))
    return out
  }
  test('no fact is named twice among the head, the box, the request and the details of a page, as admin and as anyone', () => {
    for (const admin of [true, false]) {
      for (const [name, p] of pages()) {
        const all = lists(p, admin)
        const names = all.map((x) => x.name)
        expect(names.filter((n, i) => names.indexOf(n) !== i), `${name} names`).toEqual([])
        const ids = all.map((x) => x.id)
        expect(ids.filter((n, i) => ids.indexOf(n) !== i), `${name} ids`).toEqual([])
      }
    }
  })
  test('a sample that awaits approval, and one a rule approved, show the facts the list shows of them', () => {
    const by = (id: number) => Object.fromEntries(requestDetailFacts(titlePage('tv', id, [], new Map()) as unknown as TitlePage, true).map((f) => [f.id, f.value]))
    expect(by(7211)).toEqual({ waitReason: 'weekly limit reached', weeklyLimit: '2', untilApproved: 'not searched' })
    expect(by(7212)).toEqual({ approvedBy: 'Trusted friends' })
  })
  test('the sample of a cinema-only movie: the cinema day and no home date in the box, and the search start in the details', () => {
    const p = titlePage('movie', 7201, [], new Map()) as unknown as TitlePage
    expect(asText(p).map((x) => x[0])).toEqual(['cinema release', 'home release'])
    expect(requestDetailFacts(p, true).map((f) => f.id)).toEqual(['heldBack', 'searchedFrom'])
  })
})

describe('the details under the box', () => {
  test('no fact left, no disclosure; facts left, the disclosure with them', async () => {
    const following = titlePage('tv', 7212, [], new Map()) as unknown as TitlePage
    await show({ ...following, request: { ...following.request!, decidedBy: undefined, ruleName: undefined } })
    expect(box().querySelector('details')).toBeNull()
  })
  test('the awaiting series’ page opens its details on the wait reason, its value and what holds until then', async () => {
    await show(titlePage('tv', 7211, [], new Map()) as unknown as TitlePage)
    const d = box().querySelector('details.acq__details')!
    expect([...d.querySelectorAll('dt')].map((x) => x.textContent)).toEqual(['wait reason', 'weekly limit', 'until approved'])
    expect(d.textContent).not.toContain('·')
  })
})

async function show(page: TitlePage) {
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
    root!.render(<Title api={api} at={{ kind: 'tv', id: 7 }} tick={0} query="" from={null} admin onBack={() => {}} onOpen={() => {}} onShown={() => {}} onNavigate={() => {}} refresh={() => {}} />)
  })
}
const box = () => host!.querySelector('section[aria-labelledby="acq-title-acquire"]')!

describe('the state map of the statuses', () => {
  test('says each status as its list does: a term, no digit, at most three words', () => {
    for (const [key, s] of Object.entries(HOLDING_STATES)) {
      expect(s.text, key).toBe(holdingStatusWords[key as keyof typeof HOLDING_STATES])
      expect(s.text, key).not.toMatch(/\d/)
      expect(s.text.split(' ').length, key).toBeLessThanOrEqual(3)
    }
  })
})

describe('the box on the page', () => {
  test('a status of the list, without a count, and the missing count once, as its fact', async () => {
    await show(pageOf('series', {}))
    expect(box().textContent).toContain(HOLDING_STATES.failed.text)
    expect(box().textContent).not.toMatch(/\d+ missing/)
    expect([...box().querySelectorAll('dt')].filter((d) => d.textContent === 'missing')).toHaveLength(1)
  })
  test('a failure to read acquire’s records: the term, and the server’s text as the fact "reason" under details', async () => {
    await show(pageOf('series', { error: 'the store said no' }))
    expect(box().textContent).toContain("can't be read")
    expect(box().textContent).toContain('the store said no')
    expect([...box().querySelectorAll('dt')].map((d) => d.textContent)).toEqual(['reason'])
    // the banner's disclosure is named details; its heading is the term alone
    expect(box().textContent).toContain('details')
    expect(box().querySelector('[role="alert"], [role="status"]')?.textContent ?? '').not.toContain('the store said no')
  })
  const status = () => box().querySelector('.acq-title__state-head')!.textContent ?? ''
  const factNames = () => [...box().querySelectorAll('dt')].map((d) => d.textContent)
  test('a movie not monitored: the status says it, and no fact says it again', async () => {
    await show(movie({ monitored: false, status: 'notMonitored' }))
    expect(status()).toContain('not monitored')
    expect(factNames()).toEqual([])
    expect(box().textContent).not.toContain('monitored: no')
  })
  test('a series not monitored: the status says it, the counts stay, no monitored fact', async () => {
    await show(pageOf('series', { monitored: false, status: 'notMonitored' }))
    expect(status()).toContain('not monitored')
    expect(factNames()).toEqual(['held', 'on the way', 'missing', 'upcoming', 'failed'])
  })
  test('holdings not known: the status unknown, its cause "holdings asked" as the one fact', async () => {
    await show(movie({ holdingsKnown: false, status: 'unknown' }))
    expect(status()).toContain('unknown')
    expect(factNames()).toEqual(['holdings asked'])
  })
  test('the status is the server’s, not the counts’: an answer that says unknown is unknown whatever the counts say', async () => {
    await show(pageOf('series', { episodes: 8, held: 8, playable: 8, onTheWay: 0, missing: 0, failed: 0, unaired: 0, status: 'unknown' }))
    expect(status()).toBe(`warning: ${holdingStatusWords.unknown}`)
  })
  test('an answer without a status shows the dash and its word, not a guess from the counts', async () => {
    await show(pageOf('series', { status: undefined }))
    expect(status()).toBe(`—${words.titlePage.noStatus}`)
  })
  test('a status this console has no word for shows the dash too', async () => {
    await show(pageOf('series', { status: 'newTerm' as TitleState['status'] }))
    expect(status()).toBe(`—${words.titlePage.noStatus}`)
  })
  test('a movie held and not playable: packaging, the server’s term', async () => {
    await show(movie({ held: 1, status: 'packaging', movie: { state: 'held', playable: false } }))
    expect(status()).toBe(holdingStatusWords.packaging)
  })
  test('held for approval: the status unknown, its cause "approval: awaiting"', async () => {
    await show(movie({ heldForApproval: true, status: 'unknown' }))
    expect(status()).toContain('unknown')
    expect(factNames()).toEqual(['approval'])
    expect(box().querySelector('dd')!.textContent).toBe('awaiting')
  })
  test('a title the library holds, acquire does not track: the status stands in the head, and no disabled button', async () => {
    await show(pageOf('movie', { tracked: false }, { inLibrary: true }))
    expect(status()).toContain(holdingStatusWords.inLibrary)
    expect(host!.querySelector('.acq-title__actions')!.textContent).toContain(holdingStatusWords.inLibrary)
    expect([...host!.querySelectorAll('button')].filter((b) => b.disabled)).toHaveLength(0)
  })
  test('the request’s text stands under details, and the button is there', async () => {
    await show(pageOf('movie', {}, { request: { id: 'w1', status: 'pending', detail: 'out to watch at home', requestedAt: '2026-12-01T10:00:00Z', mine: true } as PageRequest }))
    const d = box().querySelector('details.acq__details')!
    expect(d.textContent).toContain('out to watch at home')
    expect(box().textContent).toContain('open requests')
  })
})

// ── the seasons ──────────────────────────────────────────────────────────────

const season = (n: number, more: Partial<PageSeason> = {}): PageSeason =>
  ({ number: n, name: `Season ${n}`, episodeCount: 8, airDate: '2024-03-02', acquire: { episodes: 8, held: 8, playable: 8, onTheWay: 0, missing: 0, failed: 0, unaired: 0 }, ...more }) as PageSeason
const SEASONS: PageSeason[] = [
  season(1, { status: 'complete' }),
  season(2, { name: 'The Long Night', status: 'failed', acquire: { episodes: 8, held: 5, playable: 5, onTheWay: 1, missing: 2, failed: 1, unaired: 0 } }),
  season(3, { status: 'upcoming', acquire: { episodes: 8, held: 0, playable: 0, onTheWay: 0, missing: 0, failed: 0, unaired: 8 } }),
  season(4, { status: 'notRead', acquire: null }),
  season(0, { name: 'Specials', special: true, acquire: null, airDate: undefined }),
]

const text = (s: string) => stripTags(s, ' ').replace(/&#x27;/g, "'").replace(/\s+/g, ' ').trim()
const table = (tracked: boolean | Partial<TitleState>, seasons = SEASONS) =>
  renderToStaticMarkup(
    <DataTable<PageSeason> columns={pageSeasonColumns(tracked === false ? null : state(tracked === true ? {} : tracked),seasons.some((s) => seasonOwnName(s)))} rows={seasons} rowKey={(s) => String(s.number)} aria-label="seasons" manualSort />,
  )
const headers = (html: string) => [...html.split('<thead')[1].split('</thead>')[0].matchAll(/<th[^>]*>([\s\S]*?)<\/th>/g)].map((m) => text(m[1]))
const rows = (html: string) =>
  html
    .split('<tbody')[1]
    .split('</tr>')
    .filter((r) => r.includes('<td') || r.includes('<th'))
    .map((r) => [...r.matchAll(/<(td|th)[^>]*>([\s\S]*?)<\/\1>/g)].map((m) => text(m[2])))
const word = (cell: string | undefined) => (cell ?? '').replace(/^(warning|error): /, '')

describe('the seasons’ table of a title acquire tracks', () => {
  test('has a column for each fact, in this order, and a row a season', () => {
    expect(headers(table(true))).toEqual(['season', 'name', 'aired', 'episodes', 'held', 'on the way', 'missing', 'upcoming', 'failed', 'status', 'progress'])
    expect(rows(table(true))).toHaveLength(5)
  })
  test('names a season by its number, the specials by "specials", and a name only where it is its own', () => {
    const r = rows(table(true))
    expect(r.map((x) => x[0])).toEqual(['1', '2', '3', '4', 'specials'])
    expect(r.map((x) => x[1])).toEqual(['— no name', 'The Long Night', '— no name', '— no name', '— no name'])
  })
  test('the name column is left out when no season has a name of its own', () => {
    expect(headers(table(true, [season(1), season(2)]))).not.toContain('name')
  })
  test('counts are numbers, a zero is a 0, the year is the year', () => {
    const r = rows(table(true))
    expect(r[1].slice(2, 9)).toEqual(['2024', '8', '5', '1', '2', '0', '1'])
    expect(r[2].slice(4, 9)).toEqual(['0', '0', '0', '8', '0'])
  })
  test('counts are the system’s number cell: a zero looks like any count, a count not known is its dash and its word, none of the console’s own', () => {
    const html = table(true)
    const zero = '<span class="nc-cell-number">0</span>'
    const none = '<span class="nc-cell-number nc-cell-number--empty"><span aria-hidden="true">—</span><span class="nc-sr-only">no value</span></span>'
    const body = html.split('<tbody')[1].split('</tr>').filter((r) => r.includes('<td'))
    // the third season: nothing held, on the way, missing or failed, beside the 8 upcoming
    expect(body[2].split(zero).length - 1).toBe(4)
    // a season with no targets and the specials: the five counts are known by nobody
    expect(body[3].split(none).length - 1).toBe(5)
    expect(body[4].split(none).length - 1).toBe(5)
    // the episodes are the season's own number, in the same cell
    expect(body[1]).toContain('<span class="nc-cell-number">8</span>')
  })
  test('the status is the server’s, as the list says it: complete, failed, upcoming, not read; not tracked for the specials', () => {
    const r = rows(table(true))
    expect(r.map((x) => word(x[9]))).toEqual(['complete', 'failed', 'upcoming', 'not read', 'not tracked'])
  })
  test('each season says what the server says of it, whatever its counts say, and the flags of the title change nothing', () => {
    const said = SEASONS.map((s) => (s.special ? s : { ...s, status: (s.number === 2 ? 'notMonitored' : 'unknown') as PageSeason['status'] }))
    expect(rows(table({ monitored: false }, said)).map((x) => word(x[9]))).toEqual(['unknown', 'not monitored', 'unknown', 'unknown', 'not tracked'])
  })
  test('a season the answer gives no status of shows the dash and its word, the specials stay not tracked', () => {
    const none = SEASONS.map((s) => ({ ...s, status: undefined }))
    expect(rows(table(true, none)).map((x) => word(x[9]))).toEqual(['— no status', '— no status', '— no status', '— no status', 'not tracked'])
  })
  test('no status of the table is a word the library list names otherwise', () => {
    const said = rows(table(true)).map((x) => word(x[9]))
    for (const gone of ['no episodes', 'not out', 'not checked', 'partly held', 'none held', 'wanted']) expect(said).not.toContain(gone)
  })
  test('a season with no targets, and the specials, show no counts', () => {
    const r = rows(table(true))
    expect(r[3].slice(4, 9).every((c) => c.includes('no value'))).toBe(true)
    expect(r[4].slice(4, 9).every((c) => c.includes('no value'))).toBe(true)
  })
  test('the bar is in a row whose episodes are not all held', () => {
    const html = table(true)
    const r = html.split('<tbody')[1].split('</tr>')
    expect(r.map((x) => x.includes('nc-progress'))).toEqual([false, true, true, false, false, false])
  })
})

describe('the seasons’ table of a title acquire does not track', () => {
  test('keeps season, name, aired and episodes, and leaves out the counts, the status and the bar', () => {
    expect(headers(table(false))).toEqual(['season', 'name', 'aired', 'episodes'])
    const r = rows(table(false))
    expect(r[1]).toEqual(['2', 'The Long Night', '2024', '8'])
    expect(r[4][0]).toBe('specials')
  })
})
