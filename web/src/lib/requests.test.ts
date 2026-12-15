import { describe, expect, test } from 'vitest'
import type { Download, Wanted } from './api'
import { followsSeries, fromOf, grabbedOf, hasRequestDetails, heldBackOf, progressOf, requestFacts, requestStatusOf, telemetryFacts } from './requests'
import { grabbedFromWords, grabbedWords, heldBackWords, requestStatusWords } from './words'

const series = (more: Partial<NonNullable<Wanted['progress']>> = {}): Wanted['progress'] => ({
  kind: 'series', running: true, inventoryAt: null, holdingsKnown: true, episodes: 20, held: 15, playable: 15, onTheWay: 1, missing: 2, failed: 0, unaired: 2, ...more,
})
const movie = (more: NonNullable<Wanted['progress']>['movie'] = { state: 'wanted' }): Wanted['progress'] => ({
  kind: 'movie', running: false, inventoryAt: null, holdingsKnown: true, episodes: 0, held: 0, playable: 0, onTheWay: 0, missing: 0, failed: 0, unaired: 0, movie: more,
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
  test('is one term of the list: switched off, dated in cinemas only, releases not numbered', () => {
    expect(heldBackOf(want())).toBe('off')
    expect(heldBackOf(want({ progress: series({ handsOff: true }) }))).toBe('unnumbered')
    expect(heldBackOf(want({ status: 'pending', autoGrab: true, progress: movie({ state: 'wanted', releaseKind: 'theatrical' }) }))).toBe('cinema')
    expect(heldBackOf(want({ status: 'pending', autoGrab: false, progress: movie() }))).toBe('off')
    expect(Object.values(heldBackWords)).toEqual(['switched off in settings', 'dated in cinemas only', 'releases not numbered'])
  })
  test('is nothing where something is grabbed on its own', () => {
    expect(heldBackOf(want({ autoGrab: true }))).toBeNull()
    expect(heldBackOf(want({ status: 'waiting', autoGrab: true, progress: movie() }))).toBeNull()
    expect(heldBackOf(want({ status: 'fulfilled' }))).toBeNull()
  })
})

describe('a row’s progress', () => {
  test('is the download’s per cent where one is under way, else a series’ share held, else nothing', () => {
    expect(progressOf(want(), job({ progressPct: 62.4 }))).toBe(62)
    expect(progressOf(want(), undefined)).toBe(75)
    // a share rounds to the nearest per cent, not down
    expect(progressOf(want({ progress: series({ episodes: 3, held: 2 }) }), undefined)).toBe(67)
    expect(progressOf(want({ progress: movie() }), undefined)).toBeNull()
    expect(progressOf(want({ progress: series({ episodes: 0, held: 0 }) }), undefined)).toBeNull()
    expect(progressOf(want(), job({ progressPct: 140 }))).toBe(100)
    expect(progressOf(want(), job({ progressPct: -3 }))).toBe(0)
  })
})

describe('the facts of a download’s numbers', () => {
  test('are one each: what is done, the size, the speed, what is left, the seeders or the health, the client’s state', () => {
    const f = telemetryFacts(job({ seeders: 14, nativeState: 'Downloading' }))
    expect(f.map((x) => x.name)).toEqual(['done', 'size', 'speed', 'left', 'seeders', 'client state'])
    expect(f.find((x) => x.id === 'seeders')?.value).toBe('14')
    expect(telemetryFacts(job({ health: 980 })).map((x) => x.name)).toContain('health')
  })
  test('leave out what is not known', () => {
    expect(telemetryFacts(job({ bytesTotal: 0, speedBps: 0, etaSec: null }))).toEqual([])
  })
})

describe('what a request’s details say', () => {
  test('the reason of a failure alone is a sentence; the rest are facts', () => {
    const f = requestFacts(want({ status: 'failed', detail: 'the release was removed by its source' }), true)
    expect(f[0]).toEqual({ id: 'reason', name: 'reason', value: 'the release was removed by its source' })
    expect(requestFacts(want({ status: 'following', detail: '18 of 24 episodes in the library · 3 missing' }), true).map((x) => x.id)).not.toContain('reason')
  })
  test('a series says its counts, each once, with zero as 0', () => {
    const f = requestFacts(want({ progress: series({ onTheWay: 0, missing: 0 }) }), false)
    expect(f.map((x) => `${x.name}=${x.value}`)).toContain('on the way=0')
    expect(f.map((x) => x.name)).toEqual(expect.arrayContaining(['episodes', 'held', 'on the way', 'missing', 'upcoming', 'held back']))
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
