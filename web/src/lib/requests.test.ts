import { describe, expect, test } from 'vitest'
import type { Download, Wanted } from './api'
import { followsSeries, fromOf, grabbedOf, hasRequestDetails, heldBackOf, progressOf, requestFacts, requestStatusOf, telemetryFacts } from './requests'
import {
  airTimesErrorWords,
  airTimesWords,
  grabbedFromWords,
  grabbedWords,
  heldBackWords,
  lastSearchWords,
  readErrorWords,
  releaseKindWords,
  requestStatusWords,
  titleDataWords,
  untilApprovedWords,
  waitReasonWords,
} from './words'

const series = (more: Partial<NonNullable<Wanted['progress']>> = {}): NonNullable<Wanted['progress']> => ({
  kind: 'series', running: true, inventoryAt: '2026-12-01T10:00:00Z', holdingsKnown: true, episodes: 20, held: 15, playable: 15, onTheWay: 1, missing: 2, failed: 0, unaired: 2, ...more,
})
const movie = (more: NonNullable<Wanted['progress']>['movie'] = { state: 'wanted' }): NonNullable<Wanted['progress']> => ({
  kind: 'movie', running: false, inventoryAt: '2026-12-01T10:00:00Z', holdingsKnown: true, episodes: 0, held: 0, playable: 0, onTheWay: 0, missing: 0, failed: 0, unaired: 0, movie: more,
})
const want = (more: Partial<Wanted> = {}): Wanted => ({
  id: 'w1', tmdbId: 1, mediaType: 'tv', title: 'The Quiet Harbour', year: 2020, posterUrl: '', requestedBy: 'x', requestedAt: '2026-12-01T10:00:00Z', status: 'following',
  detail: '', itemId: '', updatedAt: '2026-12-01T10:00:00Z', approval: 'approved', progress: series(), ...more,
})
const job = (more: Partial<Download> = {}): Download => ({
  adapter: 'client-1', clientJobId: 'j1', wantedId: 'w1', title: 'x', state: 'downloading', nativeState: '', progressPct: 40, bytesDone: 2e9, bytesTotal: 4e9, speedBps: 5e6,
  etaSec: 600, seeders: null, leechers: null, health: null, error: '', startedAt: '', updatedAt: '', finishedAt: null, ...more,
})

describe('a request’s status', () => {
  test('is a term of the list, and "unknown" for one the list does not have', () => {
    for (const s of Object.keys(requestStatusWords).filter((k) => k !== 'unknown')) expect(requestStatusOf(s)).toBe(s)
    expect(requestStatusOf('something new')).toBe('unknown')
    expect(requestStatusOf('')).toBe('unknown')
    expect(Object.values(requestStatusWords)).toEqual(['following', 'waiting', 'pending', 'downloading', 'packaging', 'fulfilled', 'failed', 'awaiting', 'declined', 'unknown'])
  })
})

describe('who grabs a request, and from where', () => {
  test('a series grabbed on its own: on its own, from the new episodes, or from every episode', () => {
    expect(grabbedOf(want({ autoGrab: true }))).toBe('own')
    expect(fromOf(want({ autoGrab: true }))).toBe('new')
    expect(fromOf(want({ autoGrab: true, autoGrabAired: true }))).toBe('all')
    expect(grabbedWords.own).toBe('on its own')
    expect(grabbedFromWords.new).toBe('new episodes')
    expect(grabbedFromWords.all).toBe('every episode')
  })
  test('a series that is not: by an admin, and from nothing', () => {
    expect(grabbedOf(want())).toBe('admin')
    expect(fromOf(want())).toBeNull()
  })
  test('a movie waiting, pending or failed is grabbed on its own where it may be, else by an admin', () => {
    for (const status of ['waiting', 'pending', 'failed']) {
      expect(grabbedOf(want({ status, autoGrab: true, progress: movie() })), status).toBe('own')
      expect(grabbedOf(want({ status, autoGrab: false, progress: movie() })), status).toBe('admin')
    }
    expect(fromOf(want({ status: 'waiting', autoGrab: true, progress: movie() }))).toBeNull()
  })
  test('a movie dated in cinemas only is an admin’s, whatever the setting says', () => {
    expect(grabbedOf(want({ status: 'pending', autoGrab: true, progress: movie({ state: 'wanted', releaseKind: 'theatrical' }) }))).toBe('admin')
  })
  test('nobody is named for a request that is fulfilled, declined, awaiting, following nothing, or a movie already on its way', () => {
    expect(grabbedOf(want({ status: 'fulfilled', autoGrab: true }))).toBeNull()
    expect(grabbedOf(want({ approval: 'declined', status: 'declined' }))).toBeNull()
    expect(grabbedOf(want({ approval: 'awaiting', status: 'awaiting' }))).toBeNull()
    expect(grabbedOf(want({ progress: undefined }))).toBeNull()
    expect(grabbedOf(want({ status: 'downloading', autoGrab: true, progress: movie({ state: 'grabbed' }) }))).toBeNull()
  })
  test('a series is followed episode by episode, never grabbed whole', () => {
    expect(followsSeries(want())).toBe(true)
    expect(followsSeries(want({ progress: movie() }))).toBe(false)
  })
})

describe('why nothing is grabbed on its own', () => {
  test('is one term of the list: disabled, dated in cinemas only, releases not numbered', () => {
    expect(heldBackOf(want())).toBe('off')
    expect(heldBackOf(want({ progress: series({ handsOff: true }) }))).toBe('unnumbered')
    expect(heldBackOf(want({ status: 'pending', autoGrab: true, progress: movie({ state: 'wanted', releaseKind: 'theatrical' }) }))).toBe('cinema')
    expect(heldBackOf(want({ status: 'pending', autoGrab: false, progress: movie() }))).toBe('off')
    expect(Object.values(heldBackWords)).toEqual(['disabled in settings', 'dated in cinemas only', 'releases not numbered'])
  })
  test('is nothing where something is grabbed on its own', () => {
    expect(heldBackOf(want({ autoGrab: true }))).toBeNull()
    expect(heldBackOf(want({ status: 'waiting', autoGrab: true, progress: movie() }))).toBeNull()
    expect(heldBackOf(want({ status: 'fulfilled' }))).toBeNull()
  })
})

describe('a row’s progress', () => {
  test('is the download’s per cent where one is under way, else a series’ share held, else nothing', () => {
    expect(progressOf(want(), 62.4)).toBe(62)
    expect(progressOf(want(), null)).toBe(75)
    // a share rounds to the nearest per cent, not down
    expect(progressOf(want({ progress: series({ episodes: 3, held: 2 }) }), null)).toBe(67)
    expect(progressOf(want({ progress: movie() }), null)).toBeNull()
    expect(progressOf(want({ progress: series({ episodes: 0, held: 0 }) }), null)).toBeNull()
    expect(progressOf(want(), 140)).toBe(100)
    expect(progressOf(want(), -3)).toBe(0)
  })
})

describe('the facts of a download’s numbers', () => {
  test('are one each: what is done, the size, the speed, what is left, the seeders or the health, the client’s state', () => {
    const f = telemetryFacts(job({ seeders: 14, nativeState: 'Downloading' }))
    expect(f.map((x) => x.name)).toEqual(['done', 'size', 'speed', 'time left', 'seeders', 'client status'])
    expect(f.find((x) => x.id === 'seeders')?.value).toBe('14')
    expect(telemetryFacts(job({ health: 980 })).map((x) => x.name)).toContain('health')
  })
  test('leave out what is not known', () => {
    expect(telemetryFacts(job({ bytesTotal: 0, speedBps: 0, etaSec: null }))).toEqual([])
  })
})

describe('what a request’s details say', () => {
  test('a request that follows no title: the reason of a failure is the "reason" fact, once', () => {
    const f = requestFacts(want({ status: 'failed', detail: 'the release was removed by its source', progress: undefined }), true)
    expect(f[0]).toEqual({ id: 'reason', name: 'reason', value: 'the release was removed by its source' })
    expect(f.map((x) => x.id)).not.toContain('note')
  })
  test('a request that follows no title: the server’s own explanation is a "note" for every other status that has one, and none where it has none', () => {
    const note = (status: string, detail: string, more: Partial<Wanted> = {}) => requestFacts(want({ status, detail, progress: undefined, ...more }), true).find((x) => x.id === 'note')
    const text = 'waiting for an admin’s approval (over the weekly limit): until then nothing of it is searched or grabbed'
    for (const status of ['awaiting', 'declined', 'waiting', 'following', 'pending', 'downloading', 'packaging', 'fulfilled', 'unknown-new']) {
      expect(note(status, text)).toEqual({ id: 'note', name: 'note', value: text })
    }
    expect(note('declined', 'an admin declined it', { approval: 'declined' })?.value).toBe('an admin declined it')
    expect(note('waiting', 'approved by a rule: trusted friends')?.value).toBe('approved by a rule: trusted friends')
    expect(note('following', '')).toBeUndefined()
    expect(hasRequestDetails(want({ status: 'waiting', detail: 'comes out digitally on 2026-12-20; searched from 2026-12-21 on', progress: movie({ state: 'wanted' }) }), true)).toBe(true)
  })
  test('a series says its failed grabs as a count, 0 included', () => {
    const f = (failed: number) => requestFacts(want({ progress: series({ failed }) }), false).find((x) => x.id === 'failedGrabs')
    expect(f(0)).toEqual({ id: 'failedGrabs', name: 'failed grabs', value: '0' })
    expect(f(3)?.value).toBe('3')
    expect(requestFacts(want({ progress: movie() }), false).map((x) => x.id)).not.toContain('failedGrabs')
  })
  test('a series with an episode to come says which and the day, the day as a date for the view to draw; one without leaves both out', () => {
    const next = { season: 2, episode: 5, title: 'The Bell', airDate: '2026-12-20T00:00:00Z' }
    const f = requestFacts(want({ progress: series({ next }) }), false)
    expect(f.find((x) => x.id === 'nextEpisode')).toEqual({ id: 'nextEpisode', name: 'next episode', value: 'S02E05' })
    expect(f.find((x) => x.id === 'nextAir')).toEqual({ id: 'nextAir', name: 'next air date', value: '2026-12-20T00:00:00Z', date: '2026-12-20T00:00:00Z', day: true })
    // none sent: none drawn, the console works none out
    expect(f.map((x) => x.id)).not.toContain('searchedFrom')
    const none = requestFacts(want({ progress: series() }), false).map((x) => x.id)
    expect(none).not.toContain('nextEpisode')
    expect(none).not.toContain('nextAir')
    expect(requestFacts(want({ progress: movie() }), false).map((x) => x.id)).not.toContain('nextEpisode')
  })
  test('a series with an exact air time says it as the next air date, and says no search start the server did not send', () => {
    const next = { season: 2, episode: 5, airDate: '2026-12-20T21:00:00Z' }
    const f = requestFacts(want({ progress: series({ next }) }), false)
    expect(f.find((x) => x.id === 'nextAir')?.date).toBe('2026-12-20T21:00:00Z')
    expect(f.map((x) => x.id)).not.toContain('searchedFrom')
  })
  test('a series says the next episode’s search start right after its next air date, with the time, as the server sent it', () => {
    const next = { season: 2, episode: 5, airDate: '2026-12-20T00:00:00Z', searchedFrom: '2026-12-21T06:00:00Z' }
    const f = requestFacts(want({ progress: series({ next }) }), false)
    const ids = f.map((x) => x.id)
    expect(ids.indexOf('searchedFrom')).toBe(ids.indexOf('nextAir') + 1)
    expect(f.find((x) => x.id === 'searchedFrom')).toEqual({ id: 'searchedFrom', name: 'searched from', value: '2026-12-21T06:00:00Z', date: '2026-12-21T06:00:00Z', time: true })
    expect(f.find((x) => x.id === 'nextAir')).toMatchObject({ day: true })
  })
  test('a series says its counts, each once, with zero as 0', () => {
    const f = requestFacts(want({ progress: series({ onTheWay: 0, missing: 0 }) }), false)
    expect(f.map((x) => `${x.name}=${x.value}`)).toContain('on the way=0')
    expect(f.map((x) => x.name)).toEqual(expect.arrayContaining(['episodes', 'held', 'on the way', 'missing', 'upcoming', 'failed grabs', 'held back']))
  })
  test('where an admin’s request came from is an admin’s to read', () => {
    expect(requestFacts(want({ requestedVia: 'another request app' }), true).find((x) => x.id === 'via')?.value).toBe('another request app')
    expect(requestFacts(want({ requestedVia: 'another request app' }), false).map((x) => x.id)).not.toContain('via')
  })
  test('a movie not downloading has nothing to open, a downloading one has its numbers', () => {
    expect(hasRequestDetails(want({ status: 'fulfilled', progress: movie({ state: 'held' }) }), true)).toBe(false)
    expect(hasRequestDetails(want({ status: 'downloading', autoGrab: true, progress: movie({ state: 'grabbed' }) }), true, job())).toBe(true)
  })
  test('no fact holds a middle dot', () => {
    const all = [...requestFacts(want({ status: 'failed', detail: 'x' }), true, job({ seeders: 3, nativeState: 'Queued' }))]
    for (const f of all) expect(f.value).not.toContain('·')
  })
})

describe('what the details of a request that follows a title say, from its typed fields', () => {
  const NOW = new Date('2026-12-16T12:00:00Z')
  const day = (n: number) => new Date(NOW.getTime() + n * 86_400_000).toISOString()
  const facts = (w: Wanted, admin = true) => requestFacts(w, admin)
  const by = (w: Wanted, id: string) => facts(w).find((x) => x.id === id)
  const ids = (w: Wanted) => facts(w).map((x) => x.id)
  const SENTENCE = 'a sentence the server built: waiting, searched from then, a release was found'
  /** A series the request created, awaiting approval, its data read. */
  const created = (more: Partial<NonNullable<Wanted['progress']>> = {}) =>
    series({ fromRequest: true, seasons: 3, episodes: 0, held: 0, playable: 0, onTheWay: 0, missing: 0, unaired: 0, inventoryAt: day(-1), ...more })
  const awaiting = (more: Partial<Wanted> = {}) => want({ status: 'awaiting', approval: 'awaiting', detail: SENTENCE, progress: created(), ...more })
  /** A movie that is searched and not on the way. */
  const searched = (more: NonNullable<NonNullable<Wanted['progress']>['movie']> = { state: 'wanted' }, w: Partial<Wanted> = {}) =>
    want({ status: 'pending', detail: SENTENCE, progress: movie(more), ...w })

  test('no built sentence is shown, whatever the status; a request without progress shows its text as before', () => {
    for (const status of ['awaiting', 'following', 'waiting', 'pending', 'downloading', 'fulfilled', 'declined', 'failed']) {
      for (const progress of [series(), created(), movie(), movie({ state: 'failed' })]) {
        const w = want({ status, detail: SENTENCE, progress, approval: status === 'declined' ? 'declined' : status === 'awaiting' ? 'awaiting' : 'approved' })
        expect(facts(w).map((x) => x.value), status).not.toContain(SENTENCE)
      }
    }
    expect(facts(want({ status: 'pending', detail: SENTENCE, progress: undefined }))).toEqual([{ id: 'note', name: 'note', value: SENTENCE }])
    expect(facts(want({ status: 'failed', detail: SENTENCE, progress: undefined }))).toEqual([{ id: 'reason', name: 'reason', value: SENTENCE }])
  })

  test('declined: no further fact beside the ones the details have always had', () => {
    const w = want({ status: 'declined', approval: 'declined', detail: SENTENCE, decidedBy: 'rule:r', ruleName: 'Friends', wait: { code: 'weeklyLimit', weeklyLimit: 2 }, progress: series() })
    expect(ids(w)).toEqual(['episodes', 'held', 'onTheWay', 'missing', 'upcoming', 'failedGrabs'])
    expect(ids({ ...w, progress: movie() })).toEqual([])
  })

  test('approved by: the rule’s name as it is, else "a rule"; not for a fulfilled request, nor one an admin approved', () => {
    const rule = (more: Partial<Wanted> = {}) => by(want({ decidedBy: 'rule:r-1', ruleName: 'Trusted FRIENDS', ...more }), 'approvedBy')
    expect(rule()).toEqual({ id: 'approvedBy', name: 'approved by', value: 'Trusted FRIENDS' })
    expect(rule({ ruleName: undefined })?.value).toBe('a rule')
    expect(rule({ ruleName: '' })?.value).toBe('a rule')
    expect(rule({ status: 'fulfilled' })).toBeUndefined()
    expect(rule({ decidedBy: 'someone' })).toBeUndefined()
    expect(rule({ approval: 'awaiting', status: 'awaiting' })).toBeUndefined()
  })

  test('wait reason: one term of the list for each code, while it awaits approval and a reason is stored', () => {
    const term = (code: string) => by(awaiting({ wait: { code } }), 'waitReason')
    expect(term('seasonsUnknown')).toEqual({ id: 'waitReason', name: 'wait reason', value: 'seasons unknown' })
    expect(term('seasonsOverRule')?.value).toBe('too many seasons')
    expect(term('weeklyLimit')?.value).toBe('weekly limit reached')
    expect(term('startFailed')?.value).toBe('start failed')
    expect(term('releasesOverRule')?.value).toBe('releases over limit')
    expect(term('heldHidden')?.value).toBe('held, not for requester')
    expect(term('other')?.value).toBe('other')
    expect(Object.values(waitReasonWords)).toEqual(['seasons unknown', 'too many seasons', 'weekly limit reached', 'start failed', 'releases over limit', 'held, not for requester', 'other'])
    // the library that holds it stands beside the reason, where the server could name it
    expect(by(awaiting({ wait: { code: 'heldHidden', itemId: 'item-1', library: 'Films' } }), 'library')).toEqual({ id: 'library', name: 'library', value: 'Films' })
    expect(by(awaiting({ wait: { code: 'heldHidden', itemId: 'item-1' } }), 'library')).toBeUndefined()
    // a code the list has no term for is "other"
    expect(term('somethingNew')?.value).toBe('other')
    expect(by(awaiting(), 'waitReason')).toBeUndefined()
    expect(by(want({ wait: { code: 'weeklyLimit' } }), 'waitReason')).toBeUndefined()
    expect(by(awaiting({ wait: { code: 'weeklyLimit' }, status: 'fulfilled' }), 'waitReason')).toBeUndefined()
  })

  test('wait reason: its values are facts of their own, each only where the server sent it', () => {
    const f = (wait: NonNullable<Wanted['wait']>, more: Partial<Wanted> = {}) => facts(awaiting({ wait, ...more }))
    // too many seasons: the number the rule approves; the series' own number is the fact seasons
    expect(by(awaiting({ wait: { code: 'seasonsOverRule', seasons: 5, seasonsAllowed: 2 } }), 'seasonsAllowed')).toEqual({ id: 'seasonsAllowed', name: 'seasons allowed', value: '2' })
    expect(by(awaiting({ wait: { code: 'seasonsOverRule', seasonsAllowed: 2 } }), 'seasonsAllowed')?.value).toBe('2')
    expect(by(awaiting({ wait: { code: 'seasonsOverRule' } }), 'seasonsAllowed')).toBeUndefined()
    // weekly limit
    expect(by(awaiting({ wait: { code: 'weeklyLimit', weeklyLimit: 2 } }), 'weeklyLimit')).toEqual({ id: 'weeklyLimit', name: 'weekly limit', value: '2' })
    expect(by(awaiting({ wait: { code: 'weeklyLimit' } }), 'weeklyLimit')).toBeUndefined()
    // releases over limit: the size as the rule has it, in MB, the quality as it is, each where the rule sets it
    expect(by(awaiting({ wait: { code: 'releasesOverRule', sizeAllowedMb: 4000, qualityAllowed: '1080p' } }), 'sizeAllowed')).toEqual({ id: 'sizeAllowed', name: 'size allowed', value: '4,000 MB' })
    expect(by(awaiting({ wait: { code: 'releasesOverRule', sizeAllowedMb: 500 } }), 'sizeAllowed')?.value).toBe('500 MB')
    expect(by(awaiting({ wait: { code: 'releasesOverRule', sizeAllowedMb: 4000, qualityAllowed: '1080p' } }), 'qualityAllowed')).toEqual({ id: 'qualityAllowed', name: 'quality allowed', value: '1080p' })
    expect(by(awaiting({ wait: { code: 'releasesOverRule', qualityAllowed: '720p' } }), 'sizeAllowed')).toBeUndefined()
    expect(by(awaiting({ wait: { code: 'releasesOverRule', sizeAllowedMb: 2000 } }), 'qualityAllowed')).toBeUndefined()
    // other: the stored text as it is, never re-cased
    expect(by(awaiting({ wait: { code: 'other', text: 'Something an OLDER version said' } }), 'waitReasonText')).toEqual({
      id: 'waitReasonText', name: 'wait reason text', value: 'Something an OLDER version said',
    })
    expect(by(awaiting({ wait: { code: 'other' } }), 'waitReasonText')).toBeUndefined()
    // a value belongs to its code only
    const foreign = f({ code: 'weeklyLimit', weeklyLimit: 2, seasonsAllowed: 3, sizeAllowedMb: 1, qualityAllowed: '720p', text: 't' }).map((x) => x.id)
    for (const id of ['seasonsAllowed', 'sizeAllowed', 'qualityAllowed', 'waitReasonText']) expect(foreign, id).not.toContain(id)
    expect(f({ code: 'startFailed', weeklyLimit: 2 }).map((x) => x.id)).not.toContain('weeklyLimit')
  })

  test('wait reason: the series’ own number of seasons is said once, where the row does not say it already', () => {
    const over = { code: 'seasonsOverRule', seasons: 5, seasonsAllowed: 2 }
    // a series the request created, its data read: the row says its seasons (the data's), so the wait adds none
    const said = facts(awaiting({ wait: over }))
    expect(said.filter((x) => x.id === 'seasons')).toEqual([{ id: 'seasons', name: 'seasons', value: '3' }])
    // and it stands directly before seasons allowed: the row's own fact moved there
    const ids = said.map((x) => x.id)
    expect(ids[ids.indexOf('seasonsAllowed') - 1]).toBe('seasons')
    // its data not read, a title tracked before, a movie: the row says none, the wait does
    const unread = facts(awaiting({ wait: over, progress: created({ inventoryAt: null }) }))
    expect(unread.filter((x) => x.id === 'seasons')).toEqual([{ id: 'seasons', name: 'seasons', value: '5' }])
    expect(unread.map((x) => x.id).slice(0, 3)).toEqual(['waitReason', 'seasons', 'seasonsAllowed'])
    expect(facts(awaiting({ wait: over, progress: series() })).filter((x) => x.id === 'seasons').map((x) => x.value)).toEqual(['5'])
    const tracked = facts(awaiting({ wait: over, progress: series() })).map((x) => x.id)
    expect(tracked[tracked.indexOf('seasonsAllowed') - 1]).toBe('seasons')
    // not for another code
    expect(by(awaiting({ wait: { code: 'weeklyLimit', seasons: 5 }, progress: created({ inventoryAt: null }) }), 'seasons')).toBeUndefined()
  })

  test('until approved: not searched for a title the request created, tracked as before for one tracked before; not once decided', () => {
    expect(by(awaiting(), 'untilApproved')).toEqual({ id: 'untilApproved', name: 'until approved', value: 'not searched' })
    expect(by(awaiting({ progress: series() }), 'untilApproved')).toEqual({ id: 'untilApproved', name: 'until approved', value: 'tracked as before' })
    expect(by(want(), 'untilApproved')).toBeUndefined()
    expect(by(awaiting({ status: 'fulfilled' }), 'untilApproved')).toBeUndefined()
    expect(untilApprovedWords).toEqual({ notSearched: 'not searched', trackedBefore: 'tracked as before' })
  })

  test('seasons: a number, 0 included, for a series the request created that awaits approval', () => {
    expect(by(awaiting(), 'seasons')).toEqual({ id: 'seasons', name: 'seasons', value: '3' })
    expect(by(awaiting({ progress: created({ seasons: 0 }) }), 'seasons')?.value).toBe('0')
    expect(by(awaiting({ progress: series({ seasons: 3 }) }), 'seasons')).toBeUndefined()
    expect(by(want({ progress: created() }), 'seasons')).toBeUndefined()
    expect(by(awaiting({ progress: movie({ state: 'wanted' }) }), 'seasons')).toBeUndefined()
  })

  test('title data: reading, or read failed with its error as it is and the day of the next read', () => {
    const reading = awaiting({ progress: created({ inventoryAt: null }) })
    expect(by(reading, 'titleData')).toEqual({ id: 'titleData', name: 'title data', value: 'reading' })
    expect(ids(reading)).not.toContain('seasons')
    const failed = awaiting({ progress: created({ readError: { code: 'unknownTitle' }, readDated: true, inventoryRetryAt: day(4) }) })
    expect(by(failed, 'titleData')?.value).toBe('read failed')
    expect(by(failed, 'readError')).toEqual({ id: 'readError', name: 'read error', value: 'title unknown' })
    expect(by(failed, 'readAgain')).toEqual({ id: 'readAgain', name: 'read again', value: day(4), date: day(4) })
    // no next read dated: no date; an error with the data read and no next read dated is no failure of the first read
    const undated = awaiting({ progress: created({ inventoryAt: null, readError: { code: 'noAnswer' } }) })
    expect(by(undated, 'titleData')?.value).toBe('read failed')
    expect(by(undated, 'readAgain')).toBeUndefined()
    expect(by(awaiting({ progress: created({ readError: { code: 'noAnswer' } }) }), 'titleData')).toBeUndefined()
    // a followed series: its episodes not read yet, or not readable; a movie whose release dates are not
    expect(by(want({ progress: series({ inventoryAt: null }) }), 'titleData')?.value).toBe('reading')
    expect(by(want({ progress: series({ episodes: 0, seasons: 2, episodesRead: false }) }), 'titleData')?.value).toBe('reading')
    expect(by(want({ progress: series({ episodes: 0, readError: { code: 'noAnswer' } }) }), 'titleData')?.value).toBe('read failed')
    expect(by(want({ progress: series({ readError: { code: 'unknownTitle' }, readDated: true, inventoryRetryAt: day(1) }) }), 'readAgain')?.date).toBe(day(1))
    expect(by(want({ progress: series({ readError: { code: 'noAnswer' } }) }), 'titleData')).toBeUndefined()
    expect(by(want({ status: 'pending', progress: { ...movie(), movie: undefined } }), 'titleData')?.value).toBe('reading')
    expect(by(want({ status: 'pending', progress: { ...movie(), movie: undefined, readError: { code: 'noAnswer' } } }), 'readError')?.value).toBe('no answer')
    expect(titleDataWords).toEqual({ reading: 'reading', failed: 'read failed' })
  })

  test('read error: one term of the list for each code, "other" for one the list has no term for', () => {
    const term = (code: string) => by(awaiting({ progress: created({ inventoryAt: null, readError: { code } }) }), 'readError')
    expect(term('notConfigured')).toEqual({ id: 'readError', name: 'read error', value: 'not configured' })
    expect(term('noAnswer')?.value).toBe('no answer')
    expect(term('unknownTitle')?.value).toBe('title unknown')
    expect(term('unreadable')?.value).toBe('unreadable')
    expect(term('saveFailed')?.value).toBe('save failed')
    expect(term('other')?.value).toBe('other')
    expect(term('somethingNew')?.value).toBe('other')
    expect(Object.values(readErrorWords)).toEqual(['not configured', 'no answer', 'title unknown', 'unreadable', 'save failed', 'other'])
  })

  test('read error text: the other system’s text as it is, where the server sent it (an admin’s alone)', () => {
    const text = (readError: NonNullable<NonNullable<Wanted['progress']>['readError']>, w: Partial<Wanted> = {}) =>
      by(awaiting({ progress: created({ inventoryAt: null, readError }), ...w }), 'readErrorText')
    expect(text({ code: 'unreadable', text: 'Invalid character in the ANSWER' })).toEqual({ id: 'readErrorText', name: 'read error text', value: 'Invalid character in the ANSWER' })
    for (const code of ['noAnswer', 'saveFailed', 'other']) expect(text({ code, text: 'x' })?.value, code).toBe('x')
    // a person who is not an admin gets the term alone
    expect(text({ code: 'unreadable' })).toBeUndefined()
    // it stands right after the term, and before the date
    const f = ids(awaiting({ progress: created({ readError: { code: 'unreadable', text: 'x' }, readDated: true, inventoryRetryAt: day(7) }) }))
    expect(f.slice(f.indexOf('readError'), f.indexOf('readError') + 3)).toEqual(['readError', 'readErrorText', 'readAgain'])
  })

  test('read again: a date only where the server sent one; the condition of a failed read is the server’s readDated', () => {
    const failed = (more: Partial<NonNullable<Wanted['progress']>>) => by(want({ progress: series({ episodes: 5, ...more }) }), 'titleData')
    // a code that names no next read: the server sends no date, and a failed read still shows where one is dated
    expect(failed({ readError: { code: 'notConfigured' } })).toBeUndefined()
    expect(failed({ readError: { code: 'noAnswer' }, readDated: true })?.value).toBe('read failed')
    expect(by(want({ progress: series({ episodes: 5, readError: { code: 'noAnswer' }, readDated: true }) }), 'readAgain')).toBeUndefined()
    expect(by(want({ progress: series({ episodes: 0, readError: { code: 'notConfigured' } }) }), 'readAgain')).toBeUndefined()
    // a date without readDated is no condition: the console compares no date
    expect(failed({ readError: { code: 'unknownTitle' }, inventoryRetryAt: day(7) })).toBeUndefined()
    expect(failed({ readError: { code: 'unknownTitle' }, readDated: true, inventoryRetryAt: day(7) })?.value).toBe('read failed')
  })

  test('runs: running or ended for a series whose data is read; not while it is read, nor for a movie', () => {
    expect(by(want({ progress: series({ running: true }) }), 'runs')).toEqual({ id: 'runs', name: 'runs', value: 'running' })
    expect(by(want({ progress: series({ running: false }) }), 'runs')?.value).toBe('ended')
    expect(by(want({ status: 'fulfilled', progress: series({ running: false, held: 20 }) }), 'runs')?.value).toBe('ended')
    expect(by(want({ progress: series({ inventoryAt: null }) }), 'runs')).toBeUndefined()
    expect(by(awaiting(), 'runs')).toBeUndefined()
    expect(by(want({ progress: movie() }), 'runs')).toBeUndefined()
  })

  test('holdings asked: unknown while the catalog has not said what the library holds, of a series and of a searched movie', () => {
    expect(by(want({ progress: series({ holdingsKnown: false }) }), 'holdingsAsked')).toEqual({ id: 'holdingsAsked', name: 'holdings asked', value: 'unknown' })
    expect(by(want({ progress: series({ holdingsKnown: true }) }), 'holdingsAsked')).toBeUndefined()
    expect(by(want({ status: 'fulfilled', progress: series({ holdingsKnown: false, running: false, held: 20 }) }), 'holdingsAsked')).toBeUndefined()
    expect(by(searched({ state: 'wanted' }, { progress: { ...movie(), holdingsKnown: false } }), 'holdingsAsked')?.value).toBe('unknown')
    expect(by(searched(), 'holdingsAsked')).toBeUndefined()
    expect(by(searched({ state: 'failed' }, { progress: { ...movie({ state: 'failed' }), holdingsKnown: false } }), 'holdingsAsked')).toBeUndefined()
  })

  test('air times: not read, with the last error as it is, while they are on, not read and episodes wait for them', () => {
    const on = (more: Partial<NonNullable<Wanted['progress']>> = {}, w: Partial<Wanted> = {}) =>
      want({ exactAirTimes: true, progress: series({ airTimesRead: false, ...more }), ...w })
    expect(by(on(), 'airTimes')).toEqual({ id: 'airTimes', name: 'air times', value: 'not read' })
    expect(by(on(), 'airTimesError')).toBeUndefined()
    expect(by(on({ airTimesError: { code: 'noAnswer' } }), 'airTimesError')).toEqual({ id: 'airTimesError', name: 'air times error', value: 'no answer' })
    expect(by(on({}, { exactAirTimes: false }), 'airTimes')).toBeUndefined()
    expect(by(on({ airTimesRead: true }), 'airTimes')).toBeUndefined()
    expect(by(on({ missing: 0, unaired: 0 }), 'airTimes')).toBeUndefined()
    expect(by(on({ handsOff: true }), 'airTimes')).toBeUndefined()
    expect(by(on({ airTimesError: { code: 'noAnswer' }, airTimesRead: true }), 'airTimesError')).toBeUndefined()
    expect(airTimesWords).toEqual({ notRead: 'not read' })
  })

  test('air times error: one term of the list for each code, "other" for one the list has no term for', () => {
    const term = (code: string) => by(want({ exactAirTimes: true, progress: series({ airTimesRead: false, airTimesError: { code } }) }), 'airTimesError')
    expect(term('noLookupId')).toEqual({ id: 'airTimesError', name: 'air times error', value: 'no lookup id' })
    expect(term('unknownSeries')?.value).toBe('series unknown')
    expect(term('seriesGone')?.value).toBe('series gone')
    expect(term('noAnswer')?.value).toBe('no answer')
    expect(term('unreadable')?.value).toBe('unreadable')
    expect(term('otherSeries')?.value).toBe('other series')
    expect(term('other')?.value).toBe('other')
    expect(term('somethingNew')?.value).toBe('other')
    expect(Object.values(airTimesErrorWords)).toEqual(['no lookup id', 'series unknown', 'series gone', 'no answer', 'unreadable', 'other series', 'other'])
  })

  test('air times error: the other series’ name as it is, and the other system’s own text where the server sent it (an admin’s alone)', () => {
    const f = (airTimesError: NonNullable<NonNullable<Wanted['progress']>['airTimesError']>) =>
      requestFacts(want({ exactAirTimes: true, progress: series({ airTimesRead: false, airTimesError }) }), true)
    expect(f({ code: 'otherSeries', matchedSeries: 'The Other SHOW (US)' }).find((x) => x.id === 'matchedSeries')).toEqual({
      id: 'matchedSeries', name: 'matched series', value: 'The Other SHOW (US)',
    })
    expect(f({ code: 'otherSeries' }).map((x) => x.id)).not.toContain('matchedSeries')
    expect(f({ code: 'unreadable', text: 'Answer That CANNOT be read' }).find((x) => x.id === 'airTimesErrorText')).toEqual({
      id: 'airTimesErrorText', name: 'air times error text', value: 'Answer That CANNOT be read',
    })
    for (const code of ['noAnswer', 'other']) expect(f({ code, text: 'x' }).find((x) => x.id === 'airTimesErrorText')?.value, code).toBe('x')
    expect(f({ code: 'unreadable' }).map((x) => x.id)).not.toContain('airTimesErrorText')
    const all = f({ code: 'otherSeries', matchedSeries: 'm', text: 't' }).map((x) => x.id)
    expect(all.slice(all.indexOf('airTimesError'), all.indexOf('airTimesError') + 3)).toEqual(['airTimesError', 'matchedSeries', 'airTimesErrorText'])
  })

  test('held for air time: a number of episodes while air times are on and read; not where they are not read, off or an anime', () => {
    const held = (more: Partial<NonNullable<Wanted['progress']>> = {}, w: Partial<Wanted> = {}) =>
      want({ exactAirTimes: true, progress: series({ airTimesRead: true, airTimeHolds: 2, ...more }), ...w })
    expect(by(held(), 'heldForAirTime')).toEqual({ id: 'heldForAirTime', name: 'held for air time', value: '2' })
    expect(by(held({ airTimeHolds: 0 }), 'heldForAirTime')).toBeUndefined()
    expect(by(held({}, { exactAirTimes: false }), 'heldForAirTime')).toBeUndefined()
    expect(by(held({ handsOff: true }), 'heldForAirTime')).toBeUndefined()
    // not read and held: the air times are the one thing said
    expect(by(held({ airTimesRead: false }), 'heldForAirTime')).toBeUndefined()
    expect(by(held({ airTimesRead: false }), 'airTimes')?.value).toBe('not read')
  })

  test('cinema release and home release: a movie dated in cinemas only has the first and no date for the second', () => {
    const cinema = searched({ state: 'wanted', releaseKind: 'theatrical', airDate: day(-20), windowAt: day(70) }, { status: 'waiting', searchedFrom: day(70), searchAhead: true })
    expect(by(cinema, 'cinemaRelease')).toEqual({ id: 'cinemaRelease', name: 'cinema release', value: day(-20), date: day(-20), day: true })
    expect(by(cinema, 'homeRelease')).toEqual({ id: 'homeRelease', name: 'home release', value: 'no date' })
    expect(by(cinema, 'releaseKind')).toBeUndefined()
    expect(by(searched({ state: 'wanted', releaseKind: 'digital', airDate: day(5) }), 'cinemaRelease')).toBeUndefined()
  })

  test('home release: a date, or no date for a movie with none, and for one TMDB dates nothing for yet', () => {
    expect(by(searched({ state: 'wanted', releaseKind: 'digital', airDate: day(-5) }), 'homeRelease')).toEqual({ id: 'homeRelease', name: 'home release', value: day(-5), date: day(-5), day: true })
    expect(by(searched({ state: 'wanted' }), 'homeRelease')?.value).toBe('no date')
    expect(by(searched({ state: 'wanted', releasePending: true }, { status: 'waiting' }), 'homeRelease')?.value).toBe('no date')
    expect(ids(searched({ state: 'wanted', releasePending: true }, { status: 'waiting' }))).not.toContain('lastSearch')
    // a movie on the way or failed says its own text alone
    const onTheWay = ids(searched({ state: 'grabbed', airDate: day(-5), releaseKind: 'digital', detail: 'x' }))
    expect(onTheWay).toContain('note')
    expect(onTheWay).not.toContain('homeRelease')
    expect(ids(searched({ state: 'failed', airDate: day(-5), releaseKind: 'digital' }))).not.toContain('homeRelease')
  })

  test('release kind: digital, disc or tv, one term of the list, for a dated home release of a known kind', () => {
    const kind = (releaseKind?: string, airDate = day(3)) => by(searched({ state: 'wanted', releaseKind, airDate: airDate || undefined }), 'releaseKind')
    expect(kind('digital')).toEqual({ id: 'releaseKind', name: 'release kind', value: 'digital' })
    expect(kind('physical')?.value).toBe('disc')
    expect(kind('tv')?.value).toBe('tv')
    expect(kind('something new')).toBeUndefined()
    expect(kind(undefined)).toBeUndefined()
    expect(kind('digital', '')).toBeUndefined()
    expect(releaseKindWords).toEqual({ digital: 'digital', physical: 'disc', tv: 'tv' })
  })

  test('searched from: a date with the time of day, for a movie with a search start; the last search only once it is open', () => {
    const noHoldings = { holdingsKnown: false }
    const waiting = searched({ state: 'wanted', releaseKind: 'digital', airDate: day(3), windowAt: day(3) }, { status: 'waiting', searchedFrom: day(4), searchAhead: true })
    expect(by(waiting, 'searchedFrom')).toEqual({ id: 'searchedFrom', name: 'searched from', value: day(4), date: day(4), time: true })
    expect(ids(waiting)).not.toContain('lastSearch')
    // holdings asked stays out while the start is ahead, also where the catalog has not said
    expect(ids({ ...waiting, progress: { ...waiting.progress!, ...noHoldings } })).not.toContain('holdingsAsked')
    // the server's word decides, not a date against a clock: a start in the past that the server says is ahead is ahead, and the other way round
    expect(by({ ...waiting, searchedFrom: day(-4) }, 'searchedFrom')?.date).toBe(day(-4))
    expect(ids({ ...waiting, searchAhead: false })).not.toContain('searchedFrom')
    expect(ids({ ...waiting, searchAhead: undefined })).toContain('lastSearch')
    const open = searched({ state: 'wanted', releaseKind: 'digital', airDate: day(-3), windowAt: day(-3) }, { searchedFrom: day(-2) })
    expect(by(open, 'searchedFrom')).toBeUndefined()
    expect(by(open, 'lastSearch')).toBeDefined()
    // the last movie case says holdings asked where the catalog has not said
    expect(by({ ...open, progress: { ...open.progress!, ...noHoldings } }, 'holdingsAsked')?.value).toBe('unknown')
    // in cinemas only it is searched from a day that has passed too
    const cinema = searched({ state: 'wanted', releaseKind: 'theatrical', airDate: day(-100), windowAt: day(-10) }, { searchedFrom: day(-10) })
    expect(by(cinema, 'searchedFrom')?.date).toBe(day(-10))
    expect(by(cinema, 'lastSearch')).toBeDefined()
    expect(by(searched({ state: 'wanted' }), 'searchedFrom')).toBeUndefined()
    // the release pending case: no search start, no last search, no holdings asked
    const pending = searched({ state: 'wanted', releasePending: true }, { status: 'waiting', searchedFrom: day(4), searchAhead: true, progress: { ...movie({ state: 'wanted', releasePending: true }), ...noHoldings } })
    expect(ids(pending)).toContain('homeRelease')
    for (const id of ['searchedFrom', 'lastSearch', 'holdingsAsked']) expect(ids(pending), id).not.toContain(id)
    // a movie on the way or failed that carries a search start says neither it nor a last search
    for (const state of ['grabbed', 'downloaded', 'waiting', 'failed', 'held']) {
      const w = searched({ state, detail: 'x', airDate: day(3) }, { status: state === 'failed' ? 'failed' : 'downloading', searchedFrom: day(4), searchAhead: true })
      expect(ids(w), state).not.toContain('searchedFrom')
      expect(ids(w), state).not.toContain('lastSearch')
      expect(ids(w), state).not.toContain('holdingsAsked')
    }
  })

  test('the series gate: with no episodes, or fulfilled, no air times, no held for air time and no holdings asked', () => {
    const open = (more: Partial<NonNullable<Wanted['progress']>>, w: Partial<Wanted> = {}) =>
      want({ exactAirTimes: true, ...w, progress: series({ holdingsKnown: false, airTimesRead: false, airTimeHolds: 2, ...more }) })
    expect(ids(open({}))).toEqual(expect.arrayContaining(['airTimes', 'holdingsAsked']))
    const none = ids(open({ episodes: 0, held: 0, missing: 0, unaired: 0 }))
    for (const id of ['airTimes', 'heldForAirTime', 'holdingsAsked']) expect(none, id).not.toContain(id)
    const done = ids(open({ running: false, held: 20, missing: 1, unaired: 1 }, { status: 'fulfilled' }))
    for (const id of ['airTimes', 'heldForAirTime', 'holdingsAsked']) expect(done, id).not.toContain(id)
  })

  test('a series’ counts are shown only where it has episodes, and then all six; none is a zero of a title not read', () => {
    const counts = ['episodes', 'held', 'onTheWay', 'missing', 'upcoming', 'failedGrabs']
    expect(ids(want({ progress: series({ episodes: 1, held: 0, onTheWay: 0, missing: 0, unaired: 0 }) }))).toEqual(expect.arrayContaining(counts))
    for (const progress of [series({ episodes: 0, held: 0 }), created(), created({ inventoryAt: null }), created({ readError: { code: 'unknownTitle' }, readDated: true, inventoryRetryAt: day(1) }), series({ inventoryAt: null, episodes: 0 })]) {
      for (const id of counts) expect(ids(awaiting({ progress })), id).not.toContain(id)
    }
    // runs, seasons and next episode keep their own conditions
    expect(by(want({ progress: series({ episodes: 0, held: 0, seasons: 0, running: true }) }), 'runs')?.value).toBe('running')
    expect(by(awaiting(), 'seasons')?.value).toBe('3')
    expect(by(want({ progress: series({ episodes: 0, held: 0, next: { season: 1, episode: 1, airDate: day(2) } }) }), 'nextEpisode')?.value).toBe('S01E01')
  })

  test('last search: found, nothing found, failed, seen in list or not searched; only for a movie that is searched and not on the way', () => {
    const last = (searchOutcome?: string, more: Partial<Wanted> = {}) => by(searched({ state: 'wanted', airDate: day(-3), releaseKind: 'digital', searchOutcome }, more), 'lastSearch')
    expect(last('found')).toEqual({ id: 'lastSearch', name: 'last search', value: 'found' })
    expect(last('none')?.value).toBe('nothing found')
    expect(last('error')?.value).toBe('failed')
    expect(last('seen')?.value).toBe('seen in list')
    expect(last(undefined)?.value).toBe('not searched')
    expect(last('')?.value).toBe('not searched')
    expect(last('something new')?.value).toBe('not searched')
    expect(lastSearchWords).toEqual({ found: 'found', none: 'nothing found', error: 'failed', seen: 'seen in list', notSearched: 'not searched' })
    expect(by(searched({ state: 'grabbed', searchOutcome: 'found', detail: 'x' }), 'lastSearch')).toBeUndefined()
    expect(by(searched({ state: 'held', searchOutcome: 'found' }), 'lastSearch')).toBeUndefined()
    expect(by(want({ progress: series() }), 'lastSearch')).toBeUndefined()
  })

  test('a movie awaiting approval of a title the request created says what is known: its release, and not what it searched', () => {
    const w = want({
      status: 'awaiting', approval: 'awaiting', detail: SENTENCE,
      progress: { ...movie({ state: 'wanted', airDate: day(20), releaseKind: 'physical' }), fromRequest: true },
    })
    expect(ids(w)).toEqual(['untilApproved', 'homeRelease', 'releaseKind'])
    expect(by(w, 'untilApproved')?.value).toBe('not searched')
    // tracked before: it goes on as it was
    const before = { ...w, progress: { ...w.progress!, fromRequest: false } }
    expect(ids(before)).toContain('lastSearch')
    expect(by(before, 'untilApproved')?.value).toBe('tracked as before')
  })

  test('note and reason: the target’s own stored text, for a movie on the way and for a failed one; as it is', () => {
    for (const state of ['grabbed', 'downloaded', 'waiting']) {
      const w = want({ status: 'downloading', detail: SENTENCE, progress: movie({ state, detail: 'Grabbed from A via B' }) })
      expect(facts(w)[0]).toEqual({ id: 'note', name: 'note', value: 'Grabbed from A via B' })
    }
    const failed = want({ status: 'failed', detail: SENTENCE, progress: movie({ state: 'failed', detail: 'the release FAILED to import' }) })
    expect(facts(failed)[0]).toEqual({ id: 'reason', name: 'reason', value: 'the release FAILED to import' })
    expect(ids(failed)).not.toContain('note')
    expect(ids(want({ status: 'downloading', progress: movie({ state: 'grabbed' }) }))).not.toContain('note')
    expect(ids(want({ status: 'fulfilled', detail: SENTENCE, progress: movie({ state: 'held', detail: 'x' }) }))).toEqual([])
  })

  test('the target’s text is a reason only on a row that failed; on any other row it is a note', () => {
    const target = (state: string, w: Partial<Wanted>) => want({ progress: movie({ state, detail: 'the stored text' }), ...w })
    expect(facts(target('failed', { status: 'failed' }))[0]).toEqual({ id: 'reason', name: 'reason', value: 'the stored text' })
    expect(facts(target('failed', { status: 'awaiting', approval: 'awaiting' }))[0]).toEqual({ id: 'note', name: 'note', value: 'the stored text' })
    expect(facts(target('failed', { status: 'pending' }))[0]).toEqual({ id: 'note', name: 'note', value: 'the stored text' })
    expect(facts(target('grabbed', { status: 'failed' }))[0].id).toBe('note')
  })

  test('the note of a movie on the way leads, on a row awaiting a title tracked before and on a row a rule approved', () => {
    const way = movie({ state: 'grabbed', detail: 'the stored text' })
    const awaitingBefore = want({ status: 'awaiting', approval: 'awaiting', wait: { code: 'weeklyLimit', weeklyLimit: 2 }, progress: way })
    expect(ids(awaitingBefore).slice(0, 4)).toEqual(['note', 'waitReason', 'weeklyLimit', 'untilApproved'])
    expect(by(awaitingBefore, 'untilApproved')?.value).toBe('tracked as before')
    expect(by(awaitingBefore, 'waitReason')?.value).toBe('weekly limit reached')
    const rule = want({ status: 'downloading', decidedBy: 'rule:r', ruleName: 'Friends', progress: way })
    expect(ids(rule).slice(0, 2)).toEqual(['note', 'approvedBy'])
  })

  test('runs: shown for a series with no episodes whose data is read', () => {
    expect(by(want({ progress: series({ episodes: 0, held: 0, seasons: 0 }) }), 'runs')?.value).toBe('running')
    expect(by(want({ progress: series({ episodes: 0, held: 0, seasons: 0, running: false }) }), 'runs')?.value).toBe('ended')
  })

  test('the facts stand in their order', () => {
    const w = want({
      status: 'following', detail: SENTENCE, decidedBy: 'rule:r', ruleName: 'Friends', exactAirTimes: true, requestedVia: 'another request app', autoGrab: false,
      progress: series({ holdingsKnown: false, airTimesRead: false, airTimesError: { code: 'noAnswer' }, next: { season: 1, episode: 2, airDate: day(2) } }),
    })
    expect(ids(w)).toEqual([
      'approvedBy', 'via', 'heldBack', 'runs', 'episodes', 'held', 'onTheWay', 'missing', 'upcoming', 'failedGrabs', 'nextEpisode', 'nextAir',
      'airTimes', 'airTimesError', 'holdingsAsked',
    ])
    const a = awaiting({ wait: { code: 'startFailed' }, progress: created({ inventoryAt: null }), requestedVia: 'v' })
    expect(ids(a).slice(0, 4)).toEqual(['waitReason', 'untilApproved', 'titleData', 'via'])
    const m = want({ status: 'pending', decidedBy: 'rule:r', progress: movie({ state: 'wanted', airDate: day(-3), releaseKind: 'digital', searchOutcome: 'none' }), searchedFrom: day(-2) })
    expect(ids({ ...m, progress: { ...m.progress!, holdingsKnown: false } })).toEqual(['approvedBy', 'heldBack', 'homeRelease', 'releaseKind', 'lastSearch', 'holdingsAsked'])
  })

  test('no fact holds a sentence’s joint, a middle dot or a semicolon, and a count of zero reads "0"', () => {
    const w = awaiting({ wait: { code: 'weeklyLimit', weeklyLimit: 2 }, progress: created({ seasons: 0 }) })
    for (const f of facts(w)) expect(f.value).not.toMatch(/[·;]/)
    expect(by(w, 'seasons')?.value).toBe('0')
  })
})
