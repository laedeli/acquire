import { describe, expect, test } from 'vitest'
import type { LibraryStatus, PageSeason, TitlePage, TitlePart, TitleState } from './api'
import { holdingOf, seasonHolding, type ShownStatus } from './holding'
import { holdingStatusWords, titleStatusWords } from './words'

const part = (more: Partial<TitlePart> = {}): TitlePart => ({ episodes: 8, held: 3, playable: 3, onTheWay: 0, missing: 0, failed: 0, unaired: 0, ...more })
const state = (more: Partial<TitleState> = {}): TitleState => ({ ...part(), tracked: true, monitored: true, followed: true, holdingsKnown: true, ...more })
const page = (mediaType: 'movie' | 'series', acquire: Partial<TitleState>, more: Partial<TitlePage> = {}) =>
  ({ mediaType, inLibrary: false, libraryState: 'not-in-library', acquire: state(acquire), ...more }) as TitlePage
const season = (acquire: TitlePart | null, more: Partial<PageSeason> = {}) => ({ number: 2, name: 'Season 2', episodeCount: 8, acquire, ...more }) as PageSeason

// The server's list, in the order of its rule: every term has a status of the page, said as it is said.
const TERMS: LibraryStatus[] = ['notMonitored', 'notRead', 'unknown', 'packaging', 'failed', 'missing', 'onTheWay', 'upcoming', 'complete']

describe('the status of a tracked title is the server’s', () => {
  test('each term of the rule is shown as the server says it, whatever the counts say', () => {
    for (const status of TERMS) {
      // the counts say the opposite: everything held
      expect(holdingOf(page('series', { ...part({ held: 8 }), status }))).toBe(status)
      expect(holdingOf(page('movie', { ...part({ episodes: 1, held: 0, missing: 1 }), status, movie: { state: 'wanted', playable: false } }))).toBe(status)
    }
  })
  test('the console does not work the status out: counts, flags and the movie’s state change nothing', () => {
    const counts = part({ failed: 1, missing: 1, onTheWay: 1, unaired: 1 })
    expect(holdingOf(page('series', { ...counts, status: 'complete', monitored: false, holdingsKnown: false, heldForApproval: true }))).toBe('complete')
    expect(holdingOf(page('movie', { ...counts, status: 'complete', movie: { state: 'held', playable: false } }))).toBe('complete')
  })
  test('an answer without a status (a server that does not say it) has none: not a guess from the counts', () => {
    expect(holdingOf(page('series', { ...part({ missing: 5 }) }))).toBeNull()
    expect(holdingOf(page('movie', { ...part({ episodes: 1, held: 1 }), movie: { state: 'held', playable: true } }))).toBeNull()
  })
  test('acquire cannot read its own records', () => {
    expect(holdingOf(page('series', { error: 'the database said no', status: 'complete' }))).toBe('cantRead')
  })
  test('acquire does not track it: the library holds one of the name, or not', () => {
    expect(holdingOf(page('movie', { tracked: false }, { inLibrary: true }))).toBe('inLibrary')
    expect(holdingOf(page('series', { tracked: false }))).toBe('notTracked')
  })
})

describe('the three cases in which the counts and the library differ', () => {
  test('an aired, monitored episode added since the holdings were read: the counts say complete, the server says unknown', () => {
    expect(holdingOf(page('series', { ...part({ held: 8 }), status: 'unknown' }))).toBe('unknown')
  })
  test('a season none of whose targets is monitored: the counts say missing, the server says not monitored', () => {
    expect(seasonHolding(season(part({ missing: 3 }), { status: 'notMonitored' }), state())).toBe('notMonitored')
  })
  test('a movie held and not playable: the server says packaging', () => {
    expect(holdingOf(page('movie', { status: 'packaging', movie: { state: 'held', playable: false } }))).toBe('packaging')
  })
})

describe('the status of a season is the server’s', () => {
  const tracked = state()
  test('each term of the rule is shown as the server says it', () => {
    for (const status of TERMS) expect(seasonHolding(season(part({ held: 8 }), { status }), tracked)).toBe(status)
  })
  test('a title acquire does not track has no status to give', () => {
    expect(seasonHolding(season(part(), { status: 'complete' }), null)).toBeNull()
    expect(seasonHolding(season(null, { special: true }), null)).toBeNull()
  })
  test('the specials are not tracked, whatever else the answer says', () => {
    expect(seasonHolding(season(part(), { number: 0, special: true }), tracked)).toBe('notTracked')
    expect(seasonHolding(season(null, { number: 0, special: true, status: 'complete' }), { ...tracked, monitored: false })).toBe('notTracked')
  })
  test('a season the answer gives no status of has none: not a guess from its counts', () => {
    expect(seasonHolding(season(part({ missing: 1 })), tracked)).toBeNull()
    expect(seasonHolding(season(null), tracked)).toBeNull()
  })
})

describe('the list', () => {
  test('says what another list says for the same thing, in its word, by reference', () => {
    for (const k of TERMS) expect(holdingStatusWords[k]).toBe(titleStatusWords[k])
  })
  test('has none of the words the library list names otherwise', () => {
    const shown: ShownStatus[] = Object.keys(holdingStatusWords).filter((k) => k !== 'cantRead') as ShownStatus[]
    const words = shown.map((k) => holdingStatusWords[k])
    for (const gone of ['no episodes', 'not out', 'not checked', 'partly held', 'none held', 'wanted']) expect(words).not.toContain(gone)
  })
  test('the word an untracked title the library holds says is the request button’s', () => {
    expect(holdingStatusWords.inLibrary).toBe('in library')
  })
})
