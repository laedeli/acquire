import { describe, expect, test } from 'vitest'
import type { PageSeason, TitlePage, TitlePart, TitleState } from './api'
import { holdingOf, partHolding, seasonHolding } from './holding'
import { holdingStatusWords, requestStatusWords, titleStatusWords } from './words'

const part = (more: Partial<TitlePart> = {}): TitlePart => ({ episodes: 8, held: 3, playable: 3, onTheWay: 0, missing: 0, failed: 0, unaired: 0, ...more })
const state = (more: Partial<TitleState> = {}): TitleState => ({ ...part(), tracked: true, monitored: true, followed: true, holdingsKnown: true, ...more })
const page = (mediaType: 'movie' | 'series', acquire: Partial<TitleState>, more: Partial<TitlePage> = {}) =>
  ({ mediaType, inLibrary: false, libraryState: 'not-in-library', acquire: state(acquire), ...more }) as TitlePage
const movie = (m: Partial<NonNullable<TitleState['movie']>> & { state: string }, acquire: Partial<TitleState> = {}) =>
  page('movie', { ...part({ episodes: 1, held: 0 }), movie: { playable: false, ...m }, ...acquire })

describe('the status of a series, and of a season', () => {
  test('no episodes; all held; missing before on the way; then partly or none held', () => {
    expect(partHolding(part({ episodes: 0, held: 0 }))).toBe('noEpisodes')
    expect(partHolding(part({ held: 8 }))).toBe('complete')
    expect(partHolding(part({ missing: 2, onTheWay: 1 }))).toBe('missing')
    expect(partHolding(part({ onTheWay: 1 }))).toBe('onTheWay')
    expect(partHolding(part())).toBe('partlyHeld')
    expect(partHolding(part({ held: 0 }))).toBe('noneHeld')
  })
  test('a status is one term without a count', () => {
    for (const x of [part({ missing: 12 }), part({ onTheWay: 4 }), part({ held: 8 })]) expect(holdingStatusWords[partHolding(x)]).not.toMatch(/\d/)
  })
  test('the series says it as its seasons do, by the same function', () => {
    const x = part({ missing: 5 })
    expect(holdingOf(page('series', x))).toBe(partHolding(x))
    expect(seasonHolding({ number: 1, name: '', episodeCount: 8, acquire: x }, true)).toBe(partHolding(x))
  })
  test('a season: the specials are not tracked; one without targets has no episodes; a title not tracked has no status', () => {
    const s = { number: 2, name: 'Season 2', episodeCount: 8, acquire: null } as PageSeason
    expect(seasonHolding({ ...s, number: 0, special: true, acquire: part() }, true)).toBe('notTracked')
    expect(seasonHolding(s, true)).toBe('noEpisodes')
    expect(seasonHolding(s, false)).toBeNull()
    expect(seasonHolding({ ...s, special: true }, false)).toBeNull()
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
  test('a series with no episodes, held for approval or not, is no episodes: the approval is its own fact', () => {
    expect(holdingOf(page('series', { ...part({ episodes: 0, held: 0 }), heldForApproval: true }))).toBe('noEpisodes')
    expect(holdingOf(page('series', { ...part({ episodes: 0, held: 0 }) }))).toBe('noEpisodes')
  })
  test('a movie without a target is not read', () => {
    expect(holdingOf(page('movie', { movie: undefined, heldForApproval: true }))).toBe('notRead')
  })
  test('a movie held: complete when it plays, packaging when it does not', () => {
    expect(holdingOf(movie({ state: 'held', playable: true }))).toBe('complete')
    expect(holdingOf(movie({ state: 'held', playable: false }))).toBe('packaging')
  })
  test('a movie on the way, failed, missing, not out, not checked, wanted, not monitored: in this order', () => {
    for (const s of ['grabbed', 'downloaded', 'waiting']) expect(holdingOf(movie({ state: s }))).toBe('onTheWay')
    expect(holdingOf(movie({ state: 'failed' }, { missing: 1 }))).toBe('failed')
    expect(holdingOf(movie({ state: 'wanted' }, { missing: 1, unaired: 1 }))).toBe('missing')
    expect(holdingOf(movie({ state: 'wanted' }, { unaired: 1, holdingsKnown: false }))).toBe('notOut')
    expect(holdingOf(movie({ state: 'wanted' }, { holdingsKnown: false }))).toBe('notChecked')
    expect(holdingOf(movie({ state: 'wanted' }))).toBe('wanted')
    expect(holdingOf(movie({ state: 'wanted' }, { monitored: false }))).toBe('notMonitored')
  })
  test('says what another list says for the same thing, in its word', () => {
    expect(holdingStatusWords.missing).toBe(titleStatusWords.missing)
    expect(holdingStatusWords.complete).toBe(titleStatusWords.complete)
    expect(holdingStatusWords.onTheWay).toBe(titleStatusWords.onTheWay)
    expect(holdingStatusWords.packaging).toBe(requestStatusWords.packaging)
  })
})
