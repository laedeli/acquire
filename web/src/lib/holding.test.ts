import { describe, expect, test } from 'vitest'
import type { PageSeason, TitlePage, TitlePart, TitleState } from './api'
import { holdingOf, partHolding, seasonHolding, type ShownStatus } from './holding'
import { holdingStatusWords, requestStatusWords, titleStatusWords } from './words'

const part = (more: Partial<TitlePart> = {}): TitlePart => ({ episodes: 8, held: 3, playable: 3, onTheWay: 0, missing: 0, failed: 0, unaired: 0, ...more })
const state = (more: Partial<TitleState> = {}): TitleState => ({ ...part(), tracked: true, monitored: true, followed: true, holdingsKnown: true, ...more })
const page = (mediaType: 'movie' | 'series', acquire: Partial<TitleState>, more: Partial<TitlePage> = {}) =>
  ({ mediaType, inLibrary: false, libraryState: 'not-in-library', acquire: state(acquire), ...more }) as TitlePage
const movie = (m: Partial<NonNullable<TitleState['movie']>> & { state: string }, acquire: Partial<TitleState> = {}) =>
  page('movie', { ...part({ episodes: 1, held: 0 }), movie: { playable: false, ...m }, ...acquire })
const season = (acquire: TitlePart | null, more: Partial<PageSeason> = {}) => ({ number: 2, name: 'Season 2', episodeCount: 8, acquire, ...more }) as PageSeason

const ok = { monitored: true, holdingsKnown: true, heldForApproval: false }
/** Every cause that moves a status at once: a rung is shown by taking away the ones above it. */
const everything = part({ failed: 1, missing: 1, onTheWay: 1, unaired: 1 })

describe('the status of a series, and of a season: the library’s order of checks', () => {
  test('rung 1: not monitored beats everything', () => {
    expect(partHolding(part({ ...everything, episodes: 0 }), { ...ok, monitored: false, holdingsKnown: false, heldForApproval: true })).toBe('notMonitored')
  })
  test('rung 2: no targets is not read', () => {
    expect(partHolding(part({ ...everything, episodes: 0 }), { ...ok, holdingsKnown: false })).toBe('notRead')
  })
  test('rung 3: holdings not known is unknown', () => {
    expect(partHolding(everything, { ...ok, holdingsKnown: false })).toBe('unknown')
  })
  test('rung 3: held for approval is unknown too', () => {
    expect(partHolding(everything, { ...ok, heldForApproval: true })).toBe('unknown')
  })
  test('rung 4: failed', () => {
    expect(partHolding(everything, ok)).toBe('failed')
  })
  test('rung 5: missing', () => {
    expect(partHolding({ ...everything, failed: 0 }, ok)).toBe('missing')
  })
  test('rung 6: on the way', () => {
    expect(partHolding({ ...everything, failed: 0, missing: 0 }, ok)).toBe('onTheWay')
  })
  test('rung 7: upcoming', () => {
    expect(partHolding({ ...everything, failed: 0, missing: 0, onTheWay: 0 }, ok)).toBe('upcoming')
  })
  test('rung 8: complete, held or not: nothing is counted against it', () => {
    expect(partHolding(part({ held: 8 }), ok)).toBe('complete')
    expect(partHolding(part({ held: 0 }), ok)).toBe('complete')
  })
  test('a status is one term without a count', () => {
    for (const x of [part({ missing: 12 }), part({ onTheWay: 4 }), part({ held: 8 }), part({ unaired: 6 })]) expect(holdingStatusWords[partHolding(x, ok)]).not.toMatch(/\d/)
  })
  test('the series says it as its seasons do, by the same function', () => {
    const x = part({ missing: 5 })
    expect(holdingOf(page('series', x))).toBe(partHolding(x, ok))
    expect(seasonHolding(season(x), state())).toBe(partHolding(x, ok))
  })
})

describe('the status of a season', () => {
  const tracked = state()
  test('a title acquire does not track has no status to give', () => {
    expect(seasonHolding(season(part()), null)).toBeNull()
    expect(seasonHolding(season(null, { special: true }), null)).toBeNull()
  })
  test('the specials are not tracked', () => {
    expect(seasonHolding(season(part(), { number: 0, special: true }), tracked)).toBe('notTracked')
    expect(seasonHolding(season(null, { number: 0, special: true }), { ...tracked, monitored: false })).toBe('notTracked')
  })
  test('rung 1: a title not monitored: every season says it', () => {
    expect(seasonHolding(season(part()), { ...tracked, monitored: false })).toBe('notMonitored')
    expect(seasonHolding(season(null), { ...tracked, monitored: false })).toBe('notMonitored')
  })
  test('rung 2: a season acquire has no episodes of, or with none, is not read', () => {
    expect(seasonHolding(season(null), tracked)).toBe('notRead')
    expect(seasonHolding(season(part({ episodes: 0, held: 0 })), tracked)).toBe('notRead')
  })
  test('rung 3: holdings not known, or held for approval, is unknown', () => {
    expect(seasonHolding(season(part({ missing: 1 })), { ...tracked, holdingsKnown: false })).toBe('unknown')
    expect(seasonHolding(season(part({ missing: 1 })), { ...tracked, heldForApproval: true })).toBe('unknown')
  })
  test('rungs 4 to 8: failed, missing, on the way, upcoming, complete', () => {
    expect(seasonHolding(season(everything), tracked)).toBe('failed')
    expect(seasonHolding(season({ ...everything, failed: 0 }), tracked)).toBe('missing')
    expect(seasonHolding(season({ ...everything, failed: 0, missing: 0 }), tracked)).toBe('onTheWay')
    expect(seasonHolding(season(part({ held: 0, unaired: 8 })), tracked)).toBe('upcoming')
    expect(seasonHolding(season(part({ held: 8 })), tracked)).toBe('complete')
  })
})

describe('the status of a title', () => {
  test('acquire cannot read its own records', () => {
    expect(holdingOf(page('series', { error: 'the database said no' }))).toBe('cantRead')
  })
  test('acquire does not track it: the library holds one of the name, or not', () => {
    expect(holdingOf(page('movie', { tracked: false }, { inLibrary: true }))).toBe('inLibrary')
    expect(holdingOf(page('series', { tracked: false }))).toBe('notTracked')
  })
  test('a series with no episodes is not read, held for approval or not', () => {
    expect(holdingOf(page('series', { ...part({ episodes: 0, held: 0 }), heldForApproval: true }))).toBe('notRead')
    expect(holdingOf(page('series', { ...part({ episodes: 0, held: 0 }) }))).toBe('notRead')
  })
  test('a series held for approval is unknown', () => {
    expect(holdingOf(page('series', { heldForApproval: true }))).toBe('unknown')
  })
  test('the word an untracked title the library holds says is the request button’s', () => {
    expect(holdingStatusWords.inLibrary).toBe('in library')
  })
})

describe('the status of a movie: the same order, with packaging', () => {
  const all = { missing: 1, unaired: 1 }
  test('rung 1: not monitored', () => {
    expect(holdingOf(movie({ state: 'failed' }, { ...all, monitored: false, holdingsKnown: false }))).toBe('notMonitored')
    expect(holdingOf(movie({ state: 'wanted' }, { monitored: false }))).toBe('notMonitored')
  })
  test('rung 2: no target is not read', () => {
    expect(holdingOf(page('movie', { movie: undefined, heldForApproval: true }))).toBe('notRead')
    expect(holdingOf(movie({ state: 'wanted' }, { episodes: 0 }))).toBe('notRead')
  })
  test('rung 3: holdings not known, or held for approval, is unknown', () => {
    expect(holdingOf(movie({ state: 'failed' }, { ...all, holdingsKnown: false }))).toBe('unknown')
    expect(holdingOf(movie({ state: 'held', playable: true }, { heldForApproval: true }))).toBe('unknown')
  })
  test('a movie held: complete when it plays, packaging when it does not', () => {
    expect(holdingOf(movie({ state: 'held', playable: true }))).toBe('complete')
    expect(holdingOf(movie({ state: 'held', playable: false }))).toBe('packaging')
  })
  test('rung 4: a failed grab', () => {
    expect(holdingOf(movie({ state: 'failed' }, all))).toBe('failed')
  })
  test('rung 5: missing', () => {
    expect(holdingOf(movie({ state: 'wanted' }, all))).toBe('missing')
  })
  test('rung 6: on the way, by the movie’s state', () => {
    for (const s of ['grabbed', 'downloaded', 'waiting']) expect(holdingOf(movie({ state: s }, { unaired: 1 }))).toBe('onTheWay')
  })
  test('rung 7: upcoming, not out', () => {
    expect(holdingOf(movie({ state: 'wanted' }, { unaired: 1 }))).toBe('upcoming')
  })
  test('rung 8: a monitored movie of known holdings that none of these says is complete, as the library says it', () => {
    expect(holdingOf(movie({ state: 'wanted' }))).toBe('complete')
  })
})

describe('the list', () => {
  test('says what another list says for the same thing, in its word, by reference', () => {
    for (const k of ['notMonitored', 'notRead', 'unknown', 'failed', 'missing', 'onTheWay', 'upcoming', 'complete'] as const) expect(holdingStatusWords[k]).toBe(titleStatusWords[k])
    expect(holdingStatusWords.packaging).toBe(requestStatusWords.packaging)
  })
  test('has none of the words the library list names otherwise', () => {
    const shown: ShownStatus[] = Object.keys(holdingStatusWords).filter((k) => k !== 'cantRead') as ShownStatus[]
    const words = shown.map((k) => holdingStatusWords[k])
    for (const gone of ['no episodes', 'not out', 'not checked', 'partly held', 'none held', 'wanted']) expect(words).not.toContain(gone)
  })
})
