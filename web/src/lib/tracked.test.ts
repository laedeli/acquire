import { afterEach, describe, expect, test, vi } from 'vitest'
import { idPath } from './api'
import type { LibraryStatus, TargetStatus, TitleRow, TrackedSeason, TrackedTarget, TrackedTitle } from './api'
import { originOf } from './discover'
import {
  GRAB_LIMIT, backLabel, grabChanged, grabNotice, offersRequest, selectionAfterGrab, sendGrab, chunks, detailItems, factRows, grabbable, hasDetails, hasEpisodes, missingIds, needsConfirm, numberText,
  openSeasonKeys, opensOfItself, parseTrackedAddress, progressText, replaceable, resultText, seasonKey, seasonName,
  seasonStatusText, targetName, targetStatusText, targetsOfSeason, trackedAddress, trackedIdOf,
} from './tracked'
import { routeFromHash } from '../Console'

const row = (more: Partial<TitleRow> = {}): TitleRow => ({
  titleId: 'series:7', kind: 'series', tmdbId: 7, tvdbId: 0, title: 'The Hollow Compass', year: 2020, runs: 'running', monitored: true, followed: true,
  episodes: 20, held: 12, missing: 3, onTheWay: 2, upcoming: 2, failed: 1, holdingsKnown: true, holdingsAt: '2026-12-01T10:00:00Z',
  nextAirAt: '2027-01-05T20:00:00Z', seasonsMissing: [2], status: 'failed', ...more,
})
const page = (title: TitleRow, more: Partial<TrackedTitle> = {}): TrackedTitle => ({
  title, seasons: [], targets: [], request: null, page: null, pageState: 'none', ...more,
})
const season = (n: number, more: Partial<TrackedSeason> = {}): TrackedSeason => ({
  season: n, name: `Season ${n}`, read: true, airDate: '2020-01-01', episodes: 8, held: 8, missing: 0, onTheWay: 0, upcoming: 0, failed: 0, status: 'complete', ...more,
})
const target = (id: string, status: TargetStatus, more: Partial<TrackedTarget> = {}): TrackedTarget => ({
  id, season: 1, episode: 1, title: '', airDate: '2020-01-01', status, monitored: true, progress: null, lastSearchAt: null, result: '', releases: null,
  bestRelease: '', detail: '', heldPlayable: false, ...more,
})

describe('the address of a tracked title', () => {
  test('is #/library/<id>, the id escaped', () => {
    expect(trackedAddress('series:7')).toBe('#/library/series%3A7')
    expect(trackedAddress('a b/c')).toBe('#/library/a%20b%2Fc')
  })
  test('is read back, with or without a query', () => {
    expect(parseTrackedAddress('#/library/series%3A7')).toBe('series:7')
    expect(parseTrackedAddress('#/library/series%3A7?x=1')).toBe('series:7')
    expect(parseTrackedAddress(trackedAddress('a b/c'))).toBe('a b/c')
  })
  test('is not the library list, another view, a longer path or a broken escape', () => {
    expect(parseTrackedAddress('#/library')).toBeNull()
    expect(parseTrackedAddress('#/library?tab=series')).toBeNull()
    expect(parseTrackedAddress('#/library/')).toBeNull()
    expect(parseTrackedAddress('#/missing/series%3A7')).toBeNull()
    expect(parseTrackedAddress('#/library/a/b')).toBeNull()
    expect(parseTrackedAddress('#/library/%E0%A4%A')).toBeNull()
  })
  test('the console routes it, and only it', () => {
    vi.stubGlobal('window', { history: { state: null }, location: { hash: '' } })
    expect(routeFromHash('#/library/series%3A7')).toMatchObject({ view: 'library', trackedId: 'series:7' })
    expect(routeFromHash('#/library?tab=movies').trackedId).toBeUndefined()
    expect(routeFromHash('#/library').trackedId).toBeUndefined()
  })
  afterEach(() => vi.unstubAllGlobals())
  test('discover names a tracked title by its kind and TMDB id', () => {
    expect(trackedIdOf({ kind: 'tv', id: 1022 })).toBe('series:1022')
    expect(trackedIdOf({ kind: 'movie', id: 5 })).toBe('movie:5')
  })
  test('the way back says where the page was opened from', () => {
    expect(backLabel('library')).toBe('back to library')
    expect(backLabel('missing')).toBe('back to missing')
  })
  test('a view the page was opened from is kept in the history state', () => {
    expect(originOf({ acquireFrom: { from: 'view', view: 'missing' } })).toEqual({ from: 'view', view: 'missing' })
  })
})

describe('a title’s id in a path', () => {
  test('keeps its colons and escapes the rest', () => {
    expect(idPath('series:1396:s02e005')).toBe('series:1396:s02e005')
    expect(idPath('series:a b/c')).toBe('series:a%20b%2Fc')
    expect(idPath('movie:5')).toBe('movie:5')
  })
})

describe('the head’s facts', () => {
  test('are these, in this order, for an admin', () => {
    expect(factRows(page(row()), true).map((f) => f.name)).toEqual([
      'status', 'kind', 'year', 'runs', 'monitored', 'requested by', 'holdings asked', 'episodes', 'held', 'missing', 'on the way', 'upcoming', 'failed', 'next air date',
    ])
  })
  test('leave out who requested it for anyone else', () => {
    const names = factRows(page(row()), false).map((f) => f.name)
    expect(names).not.toContain('requested by')
    expect(names).toHaveLength(13)
  })
  test('say each fact once: a status, a word, a count, a date', () => {
    const f = Object.fromEntries(factRows(page(row()), true).map((r) => [r.id, r.value]))
    expect(f.status).toEqual({ type: 'status', status: 'failed' })
    expect(f.kind).toEqual({ type: 'text', text: 'series' })
    expect(f.year).toEqual({ type: 'text', text: '2020' })
    expect(f.runs).toEqual({ type: 'text', text: 'running' })
    expect(f.monitored).toEqual({ type: 'text', text: 'yes' })
    expect(f.holdingsChecked).toEqual({ type: 'date', at: '2026-12-01T10:00:00Z' })
    expect([f.episodes, f.held, f.missing, f.onTheWay, f.upcoming, f.failed]).toEqual([20, 12, 3, 2, 2, 1].map((n) => ({ type: 'count', n })))
    expect(f.nextAirDate).toEqual({ type: 'date', at: '2027-01-05T20:00:00Z', day: true })
  })
  test('show a count of zero as a count, not as nothing', () => {
    const f = Object.fromEntries(factRows(page(row({ held: 0, missing: 0, onTheWay: 0, upcoming: 0, failed: 0 })), true).map((r) => [r.id, r.value]))
    for (const id of ['held', 'missing', 'onTheWay', 'upcoming', 'failed']) expect(f[id]).toEqual({ type: 'count', n: 0 })
  })
  test('say "unknown" where holdings were never checked, and "no" for a title not monitored', () => {
    const f = Object.fromEntries(factRows(page(row({ holdingsAt: null, monitored: false })), true).map((r) => [r.id, r.value]))
    expect(f.holdingsChecked).toEqual({ type: 'text', text: 'unknown' })
    expect(f.monitored).toEqual({ type: 'text', text: 'no' })
  })
  test('mark no value with a dash that says what is missing', () => {
    const f = Object.fromEntries(factRows(page(row({ year: 0, runs: '', nextAirAt: null })), true).map((r) => [r.id, r.value]))
    expect(f.year).toEqual({ type: 'empty', read: 'no year' })
    expect(f.runs).toEqual({ type: 'empty', read: 'no value' })
    expect(f.requestedBy).toEqual({ type: 'empty', read: 'no name' })
    expect(f.nextAirDate).toEqual({ type: 'date', at: null, day: true })
  })
  test('name the requester an admin may see', () => {
    const t = page(row(), { request: { id: 'r', status: 'following', approval: 'approved', mine: false, requestedByName: 'Ada Examplar', detail: '', requestedAt: '2026-12-01T10:00:00Z' } })
    expect(factRows(t, true).find((f) => f.id === 'requestedBy')?.value).toEqual({ type: 'text', text: 'Ada Examplar' })
  })
  test('a movie’s are the ones that apply to it: no runs, no episodes, no counts, no next air date', () => {
    const movie = row({ kind: 'movie', runs: '', episodes: 0, held: 0, missing: 0, onTheWay: 0, upcoming: 0, failed: 0, nextAirAt: null })
    expect(factRows(page(movie), true).map((f) => f.name)).toEqual(['status', 'kind', 'year', 'monitored', 'requested by', 'holdings asked'])
    expect(factRows(page(movie), false).map((f) => f.name)).toEqual(['status', 'kind', 'year', 'monitored', 'holdings asked'])
    expect(factRows(page(movie), true).find((f) => f.id === 'kind')?.value).toEqual({ type: 'text', text: 'movie' })
  })
  test('a series’ keep all of them, whatever its counts are', () => {
    expect(factRows(page(row({ held: 0, missing: 0 })), true)).toHaveLength(14)
  })
})

describe('the seasons', () => {
  test('a name that is only the number is no name; a real one stays', () => {
    expect(seasonName(season(3, { name: 'Season 3' }))).toBe('')
    expect(seasonName(season(3, { name: 'season 12' }))).toBe('')
    expect(seasonName(season(3, { name: '  The Long Night ' }))).toBe('The Long Night')
    expect(seasonName(season(0, { name: 'Specials' }))).toBe('Specials')
    expect(seasonName(season(3, { name: 'Season 3: Winter' }))).toBe('Season 3: Winter')
    expect(seasonName(season(3, { name: '' }))).toBe('')
  })
  test('one with episodes read opens to them; one not read, or empty, does not', () => {
    expect(hasEpisodes(season(1))).toBe(true)
    expect(hasEpisodes(season(1, { read: false, episodes: 0, status: 'notRead' }))).toBe(false)
    expect(hasEpisodes(season(1, { episodes: 0 }))).toBe(false)
    expect(hasEpisodes(season(1, { read: false, episodes: 8 }))).toBe(false)
  })
  test('a season with something to look at is open; a complete one and one not monitored are closed', () => {
    const statuses: LibraryStatus[] = ['notMonitored', 'unknown', 'failed', 'missing', 'onTheWay', 'upcoming', 'complete']
    const open = statuses.filter((status) => opensOfItself(season(2, { status })))
    expect(open).toEqual(['unknown', 'failed', 'missing', 'onTheWay', 'upcoming'])
  })
  test('a season not monitored stays closed when the page opens, with its neighbours that need a look open', () => {
    const seasons = [season(3, { status: 'missing' }), season(2, { status: 'notMonitored' }), season(1)]
    expect(openSeasonKeys(seasons)).toEqual(['3'])
  })
  test('the specials stay closed, whatever their status', () => {
    expect(opensOfItself(season(0, { special: true, status: 'missing' }))).toBe(false)
  })
  test('a season not read is closed: it has nothing to open to', () => {
    expect(opensOfItself(season(4, { read: false, episodes: 0, status: 'notRead' }))).toBe(false)
  })
  test('the open ones are named by their season number', () => {
    const seasons = [season(4, { status: 'upcoming' }), season(3, { status: 'missing' }), season(2), season(1, { status: 'failed' }), season(0, { special: true, status: 'missing' })]
    expect(seasons.map(seasonKey)).toEqual(['4', '3', '2', '1', '0'])
    expect(openSeasonKeys(seasons)).toEqual(['4', '3', '1'])
    expect(openSeasonKeys([])).toEqual([])
  })
  test('a season’s targets come in the order of their episodes, and only its own', () => {
    const ts = [
      target('c', 'held', { season: 2, episode: 3 }), target('a', 'held', { season: 1, episode: 2 }),
      target('b', 'held', { season: 2, episode: 1 }), target('d', 'held', { season: 1, episode: 1 }),
    ]
    expect(targetsOfSeason(ts, 2).map((t) => t.id)).toEqual(['b', 'c'])
    expect(targetsOfSeason(ts, 1).map((t) => t.id)).toEqual(['d', 'a'])
    expect(targetsOfSeason(ts, 9)).toEqual([])
  })
  test('say a status in the list’s words', () => {
    expect(seasonStatusText('onTheWay')).toBe('on the way')
    expect(seasonStatusText('notRead')).toBe('not read')
    expect(seasonStatusText('notMonitored')).toBe('not monitored')
  })
})

describe('the actions', () => {
  const all: TargetStatus[] = ['held', 'missing', 'onTheWay', 'failed', 'upcoming', 'notMonitored', 'unknown']
  test('a grab takes what is missing or failed, nothing else', () => {
    expect(all.filter((status) => grabbable({ status }))).toEqual(['missing', 'failed'])
  })
  test('a file is replaced only where one is held', () => {
    expect(all.filter((status) => replaceable({ status }))).toEqual(['held'])
  })
  test('grab all missing takes the title’s grabbable targets, or one season’s', () => {
    const ts = [
      target('s1e1', 'held', { season: 1, episode: 1 }), target('s1e2', 'missing', { season: 1, episode: 2 }), target('s2e1', 'failed', { season: 2, episode: 1 }),
      target('s2e2', 'onTheWay', { season: 2, episode: 2 }), target('s2e3', 'missing', { season: 2, episode: 3 }), target('s3e1', 'upcoming', { season: 3, episode: 1 }),
    ]
    expect(missingIds(ts)).toEqual(['s1e2', 's2e1', 's2e3'])
    expect(missingIds(ts, 2)).toEqual(['s2e1', 's2e3'])
    expect(missingIds(ts, 3)).toEqual([])
    expect(missingIds([])).toEqual([])
  })
  test('a grab of more than one target is confirmed with its count', () => {
    expect([0, 1, 2, 10].map(needsConfirm)).toEqual([false, false, true, true])
  })
  test('the ids go to the server in calls of at most its limit', () => {
    expect(GRAB_LIMIT).toBe(200)
    const ids = Array.from({ length: 450 }, (_, i) => `t${i}`)
    expect(chunks(ids).map((c) => c.length)).toEqual([200, 200, 50])
    expect(chunks(ids.slice(0, 200)).map((c) => c.length)).toEqual([200])
    expect(chunks([])).toEqual([])
    expect(chunks(['a', 'b', 'c'], 2)).toEqual([['a', 'b'], ['c']])
    expect(chunks(ids).flat()).toEqual(ids)
  })
  test('a grab goes in calls of the limit, and what each queued and skipped is added up', async () => {
    const ids = Array.from({ length: 450 }, (_, i) => `t${i}`)
    const sizes: number[] = []
    const out = await sendGrab(async (part) => {
      sizes.push(part.length)
      return { queued: part.slice(1), skipped: 1 }
    }, ids)
    expect(sizes).toEqual([200, 200, 50])
    expect(out).toEqual({ queued: ids.filter((_, i) => ![0, 200, 400].includes(i)), skipped: 3, notSent: [], error: '' })
  })
  test('a call that fails ends the grab: what went before it stands, the rest is not sent', async () => {
    const ids = Array.from({ length: 450 }, (_, i) => `t${i}`)
    let calls = 0
    const out = await sendGrab(async (part) => {
      if (++calls === 2) throw new Error('the server did not answer')
      return { queued: part, skipped: 0 }
    }, ids)
    expect(calls).toBe(2)
    expect(out.queued).toEqual(ids.slice(0, 200))
    expect(out.notSent).toEqual(ids.slice(200))
    expect(out.notSent).toHaveLength(250)
    expect(out.skipped).toBe(0)
    expect(out.error).toBe('the server did not answer')
    expect(grabChanged(out, 450)).toBe(true)
  })
  test('a grab whose first call fails changed nothing', async () => {
    const out = await sendGrab(async () => Promise.reject(new Error('refused')), ['a', 'b'])
    expect(out).toEqual({ queued: [], skipped: 0, notSent: ['a', 'b'], error: 'refused' })
    expect(grabChanged(out, 2)).toBe(false)
  })
  test('all sent and none skipped is one fact in a toast', () => {
    expect(grabNotice({ queued: Array.from({ length: 8 }, (_, i) => `t${i}`), skipped: 0, notSent: [], error: '' })).toEqual({ kind: 'toast', text: '8 queued' })
    expect(grabNotice({ queued: [], skipped: 0, notSent: [], error: '' })).toEqual({ kind: 'toast', text: '0 queued' })
    expect(grabNotice({ queued: Array.from({ length: 1200 }, (_, i) => `t${i}`), skipped: 0, notSent: [], error: '' })).toEqual({ kind: 'toast', text: '1,200 queued' })
  })
  test('some skipped or not sent is a banner with a short title and the counts, a zero shown', () => {
    const queued = ['a', 'b', 'c']
    const skipped = grabNotice({ queued, skipped: 2, notSent: [], error: '' })
    expect(skipped).toEqual({
      kind: 'banner', state: 'warning', title: 'grab partly queued', details: '',
      facts: [{ id: 'queued', name: 'queued', value: 3 }, { id: 'skipped', name: 'skipped', value: 2 }, { id: 'notSent', name: 'not sent', value: 0 }],
    })
    const failed = grabNotice({ queued, skipped: 0, notSent: ['d', 'e'], error: 'no answer' })
    expect(failed).toMatchObject({
      kind: 'banner', state: 'warning', title: 'grab partly queued', details: 'no answer',
      facts: [{ name: 'queued', value: 3 }, { name: 'skipped', value: 0 }, { name: 'not sent', value: 2 }],
    })
    // nothing went: not "partly"
    expect(grabNotice({ queued: [], skipped: 0, notSent: ['d', 'e'], error: 'refused' })).toMatchObject({ kind: 'banner', state: 'error', title: 'grab not queued' })
    expect(grabNotice({ queued: [], skipped: 4, notSent: [], error: '' })).toMatchObject({ kind: 'banner', title: 'grab not queued' })
  })
  test('no banner holds a sentence, a joined phrase or a reason outside its details', () => {
    const n = grabNotice({ queued: ['a'], skipped: 2, notSent: ['b'], error: 'raw error' })
    if (n.kind !== 'banner') throw new Error('a banner')
    for (const text of [n.title, ...n.facts.map((f) => f.name)]) {
      expect(text).not.toMatch(/[·:.,]/)
      expect(text.split(' ').length).toBeLessThanOrEqual(3)
    }
  })
  test('a grab takes targets out of the selection: what it was, less the targets sent', () => {
    // sent from the selection: the targets not sent stay selected, so that a repeat sends only those
    const sel = new Set(['a', 'b', 'c'])
    expect([...selectionAfterGrab(sel, ['a', 'b', 'c'], { queued: ['a'], skipped: 0, notSent: ['b', 'c'], error: 'x' })]).toEqual(['b', 'c'])
    expect(selectionAfterGrab(sel, ['a', 'b', 'c'], { queued: ['a', 'b'], skipped: 1, notSent: [], error: '' }).size).toBe(0)
  })
  test('a row’s or a group’s grab never ticks a row and leaves the other ticked rows alone', () => {
    const sel = new Set(['x', 'y'])
    // sent and done: the others stay
    expect([...selectionAfterGrab(sel, ['a', 'b'], { queued: ['a', 'b'], skipped: 0, notSent: [], error: '' })]).toEqual(['x', 'y'])
    // failed: the targets not sent are not ticked
    expect([...selectionAfterGrab(sel, ['a', 'b'], { queued: [], skipped: 0, notSent: ['a', 'b'], error: 'x' })]).toEqual(['x', 'y'])
    // a grab of one that is ticked takes only it
    expect([...selectionAfterGrab(sel, ['x'], { queued: ['x'], skipped: 0, notSent: [], error: '' })]).toEqual(['y'])
    expect(sel.size).toBe(2)
  })
  test('a target is named by its episode, or as the movie', () => {
    expect(targetName({ season: 4, episode: 7 })).toBe('S04E07')
    expect(targetName({ season: 12, episode: 103 })).toBe('S12E103')
    expect(targetName({ season: null, episode: null })).toBe('the movie')
  })
})

describe('the cells of a target', () => {
  test('a status is one term of the list', () => {
    expect((['held', 'missing', 'onTheWay', 'failed', 'upcoming', 'notMonitored'] as TargetStatus[]).map(targetStatusText)).toEqual([
      'held', 'missing', 'on the way', 'failed', 'upcoming', 'not monitored',
    ])
  })
  test('progress is a whole per cent, or nothing', () => {
    expect(progressText({ progress: 62 })).toBe('62%')
    expect(progressText({ progress: 0 })).toBe('0%')
    expect(progressText({ progress: null })).toBeNull()
  })
  test('a result is found, nothing found or failed, and nothing for a target never searched', () => {
    expect(resultText({ result: 'found' })).toBe('found')
    expect(resultText({ result: 'none' })).toBe('nothing found')
    expect(resultText({ result: 'error' })).toBe('failed')
    expect(resultText({ result: '' })).toBeNull()
  })
  test('the number is the episode alone, a movie has none', () => {
    expect(numberText({ episode: 7 })).toBe('7')
    expect(numberText({ episode: 0 })).toBe('0')
    expect(numberText({ episode: null })).toBeNull()
  })
  test('a row has details where it has a reason, a best release or grabs', () => {
    expect(hasDetails(target('a', 'held'))).toBe(false)
    expect(hasDetails(target('a', 'failed', { detail: 'the release was removed' }))).toBe(true)
    expect(hasDetails(target('a', 'missing', { bestRelease: 'The.Hollow.Compass.S01E01' }))).toBe(true)
    expect(hasDetails(target('a', 'held', { grabs: [{ id: 'g', state: 'grabbed', detail: '', releaseTitle: 'x', via: '', replaces: false, createdAt: '2026-12-01T10:00:00Z' }] }))).toBe(true)
    expect(hasDetails(target('a', 'held', { grabs: [] }))).toBe(false)
  })
  test('the details name each of its facts', () => {
    expect(detailItems(target('a', 'failed', { detail: 'gone', bestRelease: 'Rel' }))).toEqual([
      { name: 'reason', value: 'gone' }, { name: 'best release', value: 'Rel' },
    ])
    expect(detailItems(target('a', 'failed', { detail: 'gone' }))).toEqual([{ name: 'reason', value: 'gone' }])
    expect(detailItems(target('a', 'held'))).toEqual([])
  })
  test('`searched from` is a fact first where the server sent it, with its moment, and absent where it did not', () => {
    const from = '2026-12-20T06:00:00Z'
    expect(hasDetails(target('a', 'missing', { searchedFrom: from }))).toBe(true)
    expect(detailItems(target('a', 'missing', { searchedFrom: from, detail: 'gone' }))).toEqual([
      { name: 'searched from', value: from, date: from }, { name: 'reason', value: 'gone' },
    ])
    expect(detailItems(target('a', 'missing', { detail: 'gone' })).map((f) => f.name)).toEqual(['reason'])
    expect(hasDetails(target('a', 'missing'))).toBe(false)
  })
})

describe('the request on a tracked title’s page', () => {
  const can = { request: null, inLibrary: false, canRequest: true }
  test('is offered where a request is possible', () => {
    expect(offersRequest(page(row({ status: 'missing' })), can)).toBe(true)
    expect(offersRequest(page(row({ status: 'unknown' })), can)).toBe(true)
  })
  test('is not offered for a title that holds all it tracks', () => {
    expect(offersRequest(page(row({ kind: 'movie', status: 'complete' })), can)).toBe(false)
  })
  test('is not offered where there is a request, where the library holds the title, or for an account that may not ask', () => {
    const asked = { id: 'w1', status: 'following', detail: '', requestedAt: '2026-12-01T10:00:00Z', mine: false }
    expect(offersRequest(page(row({ status: 'missing' }), { request: asked }), can)).toBe(false)
    expect(offersRequest(page(row({ status: 'missing' })), { ...can, request: asked })).toBe(false)
    expect(offersRequest(page(row({ status: 'missing' })), { ...can, inLibrary: true })).toBe(false)
    expect(offersRequest(page(row({ status: 'missing' })), { ...can, canRequest: false })).toBe(false)
  })
})
