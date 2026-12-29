// acquire's API at the fetch level, for the whole console in the stand-in
// shell (shell.html): the console builds its own Api on fetch, so this answers
// fetch itself. Every read a view makes when it opens answers from made-up
// data — the backlog and the library of mock.ts, and the lists below. A grab
// and a find are queued in that data, and saved settings answer what was sent;
// any other write is accepted and changes nothing. The event stream stays open
// and silent. Discover finds invented titles, and a title's page answers for
// each of them (titles.ts); a request made there is remembered while the page
// is open. Every name is invented, as in mock.ts.
import type {
  Candidate,
  ClientList,
  ClientStatus,
  ClientType,
  Download,
  PageRequest,
  SetupStatus,
  Source,
  SourceList,
  SubtitleCandidate,
  SubtitleKey,
  SubtitleSearch,
  SubtitleStatus,
  Wanted,
} from '../src/lib/api'
import { makeBacklog, makeLibrary, makeLibraryStatuses, mockSubtitlesApi, type LibraryScenario, type SubtitleScenario } from './mock'
import { CAUSE_TITLE, causeRequests, causeRows, causeTargets, untitledRequests } from './causes'
import { discoverHits, titlePage } from './titles'
import { trackedFor } from './tracked'

/** The realm role the stub's config names as the admin's. */
const ADMIN_ROLE = 'acquire-admin'

/** An access token as the shell hands one over, as far as the console reads it: the realm roles in its payload. */
export function stubToken(admin: boolean): string {
  return `stub.${btoa(JSON.stringify({ realm_access: { roles: admin ? ['user', ADMIN_ROLE] : ['user'] } }))}.stub`
}

const NOW = Math.floor(Date.now() / 3600_000) * 3600_000
/** The people who asked for the requests, all invented; the signed-in person asks as the first. */
const ASKERS = ['Pim Placeholm', 'Mira Samplewood', 'Jarno Fictorius', 'Ines Draftley', 'Kira Mockridge', 'Lio Examplar']
const HOUR = 3600_000
const DAY = 24 * HOUR
const iso = (t: number) => new Date(t).toISOString()
/** A movie's release day from a `date` column as the server sends it: midnight UTC. */
const midnight = (t: number) => iso(t).slice(0, 10) + 'T00:00:00Z'

const backlog = makeBacklog()
const SERIES = backlog.seriesRows.slice(0, 120)
const MOVIES = backlog.rows.filter((r) => r.kind === 'movie').map((r) => r.title.replace(/ \(\d+\)$/, ''))

function wanted(causes = true, admin = true): Wanted[] {
  const base = (i: number, title: string, mediaType: string, status: string, detail: string, more: Partial<Wanted> = {}): Wanted => ({
    id: `request-${i}`, tmdbId: 9000 + i, mediaType, title, year: 2015 + (i % 11), posterUrl: '', requestedBy: 'someone',
    requestedAt: iso(NOW - (i * 9 + 2) * HOUR), status, detail, itemId: '', updatedAt: iso(NOW - i * HOUR), ...asked(i), ...more,
  })
  const series = (held: number, episodes: number, more: Partial<NonNullable<Wanted['progress']>> = {}): NonNullable<Wanted['progress']> => ({
    kind: 'series', running: true, inventoryAt: iso(NOW - 5 * HOUR), holdingsKnown: true, episodes, held, playable: held,
    onTheWay: 1, missing: Math.max(0, episodes - held - 3), failed: 0, unaired: 2,
    // (request 2 of the list is a title with a grace, request 47 has an exact air time: see `delayed` and `exact` below)
    // its next episode as the server sends it: the day it airs
    next: { season: 3, episode: 7, airDate: midnight(NOW + 3 * DAY) }, ...more,
  })
  const movie = (state: string, more: Partial<NonNullable<NonNullable<Wanted['progress']>['movie']>> = {}): NonNullable<Wanted['progress']> => ({
    kind: 'movie', running: false, inventoryAt: iso(NOW - 5 * HOUR), holdingsKnown: true, episodes: 0, held: 0, playable: 0,
    onTheWay: 0, missing: 0, failed: 0, unaired: 0, movie: { state, ...more },
  })
  // who asked: someone signed in here, someone an admin script handed over from another request app, nobody (a request from before)
  const asked = (i: number): Partial<Wanted> =>
    i % 5 === 0 ? {} : i % 2 === 0 ? { requestedByName: ASKERS[i % ASKERS.length], requestedVia: 'another request app' } : { requestedByName: ASKERS[i % ASKERS.length] }
  // a title with a grace: the day it airs, as for any (the console does not see the grace)
  // (searchedFrom as the server sends it: the air day at 00:00 UTC and the air delay, 30 h)
  const delayed = { season: 3, episode: 7, airDate: midnight(NOW + 3 * DAY), searchedFrom: iso(Date.parse(midnight(NOW + 3 * DAY)) + 30 * HOUR) }
  // an exact air time: searched from it, a broadcast length (60 min where none is known) and the delay after it (60 min)
  const exact = {
    season: 3, episode: 7, airDate: iso(Date.parse(midnight(NOW + 4 * DAY)) + 21 * HOUR),
    searchedFrom: iso(Date.parse(midnight(NOW + 4 * DAY)) + 21 * HOUR + 2 * HOUR),
  }
  const out: Wanted[] = [
    base(1, SERIES[3].title, 'series', 'awaiting', 'awaits an admin’s approval · nothing of it is searched or grabbed until then', {
      titleId: SERIES[3].titleId, approval: 'awaiting', progress: series(0, 16, { onTheWay: 0, missing: 14 }),
    }),
    base(2, SERIES[0].title, 'series', 'following', '18 of 24 episodes in the library · 1 on its way · 3 missing · 2 not aired yet · next S03E07 in 3 days', {
      titleId: SERIES[0].titleId, approval: 'approved', autoGrab: true, autoGrabAired: true, progress: series(18, 24, { next: delayed }),
    }),
    base(3, MOVIES[0], 'movie', 'downloading', 'grabbed from source-a via client-1', {
      titleId: 'movie-3', approval: 'approved', autoGrab: true, progress: movie('grabbed', { grabId: 'grab-3', detail: 'grabbed from source-a via client-1' }),
    }),
    base(4, MOVIES[1], 'movie', 'pending', 'out to watch at home · not searched yet', {
      titleId: 'movie-4', approval: 'approved', progress: movie('wanted'),
    }),
    base(5, MOVIES[2], 'movie', 'waiting', 'comes out to watch at home in 12 days · searched from then', {
      titleId: 'movie-5', approval: 'approved', autoGrab: true,
      progress: movie('wanted', { releasePending: true, releaseKind: 'digital', airDate: midnight(NOW + 12 * DAY) }),
    }),
    base(6, MOVIES[3], 'movie', 'failed', 'the download finished but the file did not match the movie', {
      titleId: 'movie-6', approval: 'approved', progress: movie('failed', { detail: 'the download finished but the file did not match the movie' }),
    }),
    base(7, SERIES[5].title, 'series', 'declined', 'declined by an admin', {
      titleId: SERIES[5].titleId, approval: 'declined', progress: series(0, 10, { onTheWay: 0 }),
    }),
  ]
  // the rest of a long list: series that are followed, movies that arrived
  for (let i = 8; i <= 34; i++) {
    out.push(
      i % 3 === 0
        ? base(i, MOVIES[i], 'movie', 'fulfilled', 'in the library', { itemId: `item-${i}`, approval: 'approved', progress: movie('held') })
        : base(i, SERIES[i].title, 'series', 'following', `${10 + i} of ${14 + i} episodes in the library · 4 missing`, {
            titleId: SERIES[i].titleId, approval: 'approved', autoGrab: true, progress: series(10 + i, 14 + i, { onTheWay: 0, unaired: 0, running: i % 2 === 0 }),
          }),
    )
  }
  // what a request that follows a title says in its details, case by case (the facts of requestFacts); each ends in its own sentence as the server sends it
  const noNext = { next: undefined }
  const created = { fromRequest: true, episodesRead: false, episodes: 0, held: 0, playable: 0, onTheWay: 0, missing: 0, unaired: 0, ...noNext }
  const rule = { decidedBy: 'rule:r-1', ruleName: 'Trusted friends' }
  const movieNew = (state: string, more: Partial<NonNullable<NonNullable<Wanted['progress']>['movie']>> = {}, extra: Partial<NonNullable<Wanted['progress']>> = {}) => {
    const p = movie(state, more)!
    return { ...p, ...extra }
  }
  const sample: Wanted[] = [
    base(40, SERIES[10].title, 'series', 'awaiting', 'waiting for an admin’s approval (over the weekly limit): until then nothing of it is searched or grabbed · TMDB lists 3 seasons of it', {
      titleId: SERIES[10].titleId, approval: 'awaiting', wait: { code: 'weeklyLimit', weeklyLimit: 2 }, progress: series(0, 0, { ...created, seasons: 3 }),
    }),
    base(41, SERIES[11].title, 'series', 'awaiting', 'waiting for an admin’s approval: until then nothing of it is searched or grabbed · reading what TMDB says of it', {
      titleId: SERIES[11].titleId, approval: 'awaiting', progress: series(0, 0, { ...created, inventoryAt: null }),
    }),
    base(42, SERIES[12].title, 'series', 'awaiting', 'waiting for an admin’s approval: until then nothing of it is searched or grabbed · what TMDB says of it could not be read from TMDB: the catalog answered 503; read again on 2026-12-20', {
      titleId: SERIES[12].titleId, approval: 'awaiting',
      progress: series(0, 0, { ...created, readError: { code: 'unknownTitle' }, readDated: true, inventoryRetryAt: iso(NOW + 4 * DAY) }),
    }),
    base(43, SERIES[13].title, 'series', 'awaiting', 'waiting for an admin’s approval (a season over the limit); until then acquire goes on with it as before the request · 12 of 20 episodes in the library', {
      titleId: SERIES[13].titleId, approval: 'awaiting', wait: { code: 'seasonsOverRule', seasons: 5, seasonsAllowed: 4 }, progress: series(12, 20),
    }),
    base(44, MOVIES[4], 'movie', 'awaiting', 'waiting for an admin’s approval: until then nothing of it is searched or grabbed · comes out digitally on 2027-01-08', {
      titleId: 'movie-44', approval: 'awaiting',
      progress: movieNew('wanted', { airDate: midnight(NOW + 24 * DAY), releaseKind: 'digital' }, { fromRequest: true }),
    }),
    base(45, MOVIES[5], 'movie', 'awaiting', 'waiting for an admin’s approval: until then nothing of it is searched or grabbed · reading what TMDB says of it', {
      titleId: 'movie-45', approval: 'awaiting', progress: { ...movieNew('wanted'), fromRequest: true, inventoryAt: null, movie: undefined },
    }),
    base(46, SERIES[14].title, 'series', 'following', 'approved by a rule: Trusted friends · 20 episodes: 9 in the library, 3 missing; nothing of it is grabbed on its own until air times of it are read (the schedule did not answer)', {
      titleId: SERIES[14].titleId, approval: 'approved', autoGrab: true, ...rule, exactAirTimes: true,
      progress: series(9, 20, { running: false, airTimesRead: false, airTimesError: { code: 'noAnswer', text: 'HTTP 503' }, missing: 3, unaired: 0, ...noNext }),
    }),
    base(47, SERIES[15].title, 'series', 'following', 'approved by a rule · 20 episodes: 9 in the library, 3 missing; the catalog has not said yet what the library holds of it; 2 episodes held', {
      titleId: SERIES[15].titleId, approval: 'approved', autoGrab: true, decidedBy: 'rule:r-2', exactAirTimes: true,
      progress: series(9, 20, { holdingsKnown: false, airTimesRead: true, airTimeHolds: 2, missing: 3, next: exact }),
    }),
    base(48, SERIES[16].title, 'series', 'following', 'reading its episodes', {
      titleId: SERIES[16].titleId, approval: 'approved', progress: series(0, 0, { inventoryAt: null, missing: 0, unaired: 0, ...noNext }),
    }),
    base(49, SERIES[17].title, 'series', 'following', 'its episodes could not be read from TMDB: the catalog answered 503; read again on 2026-12-20', {
      titleId: SERIES[17].titleId, approval: 'approved',
      progress: series(0, 0, { readError: { code: 'unreadable', text: 'invalid character in the answer' }, readDated: true, inventoryRetryAt: iso(NOW + 4 * DAY), missing: 0, unaired: 0, ...noNext }),
    }),
    base(50, MOVIES[6], 'movie', 'waiting', 'in cinemas since 2026-11-20, and TMDB dates no release to watch at home; searched from 2027-02-18 00:00 UTC on', {
      titleId: 'movie-50', approval: 'approved', searchedFrom: iso(NOW + 65 * DAY), searchAhead: true,
      progress: movie('wanted', { airDate: midnight(NOW - 25 * DAY), windowAt: iso(NOW + 65 * DAY), releaseKind: 'theatrical' }),
    }),
    base(51, MOVIES[7], 'movie', 'pending', 'out digitally since 2026-12-01; not searched yet', {
      titleId: 'movie-51', approval: 'approved', autoGrab: true, searchedFrom: iso(NOW - 14 * DAY),
      progress: movie('wanted', { airDate: midnight(NOW - 15 * DAY), windowAt: iso(NOW - 15 * DAY), releaseKind: 'digital' }),
    }),
    base(52, MOVIES[8], 'movie', 'waiting', 'comes out on disc on 2027-01-15; searched from 2027-01-16 06:00 UTC on', {
      titleId: 'movie-52', approval: 'approved', autoGrab: true, searchedFrom: iso(NOW + 30 * DAY + 6 * HOUR), searchAhead: true,
      progress: movie('wanted', { airDate: midnight(NOW + 30 * DAY), windowAt: iso(NOW + 30 * DAY), releaseKind: 'physical' }),
    }),
    base(53, MOVIES[9], 'movie', 'waiting', 'comes out on TV on 2026-12-28; searched from 2026-12-29 on', {
      titleId: 'movie-53', approval: 'approved', autoGrab: true, searchedFrom: iso(NOW + 12 * DAY + 30 * HOUR), searchAhead: true,
      progress: movie('wanted', { airDate: midnight(NOW + 12 * DAY), windowAt: iso(NOW + 12 * DAY), releaseKind: 'tv' }),
    }),
    base(54, MOVIES[10], 'movie', 'waiting', 'TMDB dates no release of it yet: it is read again daily', {
      titleId: 'movie-54', approval: 'approved', progress: movie('wanted', { releasePending: true }),
    }),
    base(55, MOVIES[11], 'movie', 'pending', 'out; not searched yet', {
      titleId: 'movie-55', approval: 'approved', autoGrab: true, progress: movie('wanted'),
    }),
    base(56, MOVIES[12], 'movie', 'pending', 'out digitally since 2026-12-01; a release was found', {
      titleId: 'movie-56', approval: 'approved', autoGrab: true, searchedFrom: iso(NOW - 14 * DAY),
      progress: movie('wanted', { airDate: midnight(NOW - 15 * DAY), windowAt: iso(NOW - 15 * DAY), releaseKind: 'digital', searchOutcome: 'found' }),
    }),
    base(57, MOVIES[13], 'movie', 'pending', 'out digitally since 2026-12-01; searched, nothing found yet', {
      titleId: 'movie-57', approval: 'approved', autoGrab: true, searchedFrom: iso(NOW - 14 * DAY),
      progress: movie('wanted', { airDate: midnight(NOW - 15 * DAY), windowAt: iso(NOW - 15 * DAY), releaseKind: 'digital', searchOutcome: 'none' }),
    }),
    base(58, MOVIES[14], 'movie', 'pending', 'out on disc since 2026-11-02; the last search failed', {
      titleId: 'movie-58', approval: 'approved', autoGrab: true, searchedFrom: iso(NOW - 43 * DAY), progress: movie('wanted', { airDate: midnight(NOW - 44 * DAY), windowAt: iso(NOW - 44 * DAY), releaseKind: 'physical', searchOutcome: 'error' }),
    }),
    base(59, MOVIES[15], 'movie', 'pending', 'out on TV since 2026-12-05; a release turned up in a source’s newest releases: searched first', {
      titleId: 'movie-59', approval: 'approved', autoGrab: true, searchedFrom: iso(NOW - 10 * DAY), progress: movie('wanted', { airDate: midnight(NOW - 11 * DAY), windowAt: iso(NOW - 11 * DAY), releaseKind: 'tv', searchOutcome: 'seen' }),
    }),
    base(60, MOVIES[16], 'movie', 'pending', 'in cinemas since 2026-08-01, and TMDB dates no release to watch at home; searched since 2026-11-01; the catalog has not said yet whether the library holds it', {
      titleId: 'movie-60', approval: 'approved', searchedFrom: iso(NOW - 45 * DAY),
      progress: { ...movie('wanted', { airDate: midnight(NOW - 137 * DAY), windowAt: iso(NOW - 45 * DAY), releaseKind: 'theatrical', searchOutcome: 'none' }), holdingsKnown: false },
    }),
    base(61, MOVIES[17], 'movie', 'downloading', 'waiting for a free slot', {
      titleId: 'movie-61', approval: 'approved', autoGrab: true, progress: movie('waiting', { detail: 'waiting for a free download slot' }),
    }),
    base(62, MOVIES[18], 'movie', 'failed', 'approved by a rule · the release failed to import', {
      titleId: 'movie-62', approval: 'approved', ...rule, progress: movie('failed', { detail: 'the release failed to import' }),
    }),
    base(63, SERIES[18].title, 'series', 'fulfilled', 'approved by a rule · complete: all 20 episodes are in the library', {
      titleId: SERIES[18].titleId, approval: 'approved', ...rule, progress: series(20, 20, { running: false, onTheWay: 0, missing: 0, unaired: 0, ...noNext }),
    }),
    base(64, MOVIES[19], 'movie', 'pending', 'its release dates could not be read: the catalog answered 503', {
      titleId: 'movie-64', approval: 'approved',
      progress: { ...movie('wanted'), movie: undefined, readError: { code: 'saveFailed', text: 'the store was busy' }, readDated: true, inventoryRetryAt: iso(NOW + 2 * DAY) },
    }),
    base(65, SERIES[19].title, 'series', 'following', '20 episodes: 9 in the library; nothing of it is grabbed on its own until air times are read', {
      titleId: SERIES[19].titleId, approval: 'approved', autoGrab: true, exactAirTimes: true,
      progress: series(9, 20, { airTimesRead: false, missing: 3 }),
    }),
    // one request for each term of the causes the server names by a code, with the values it sends beside it
    // (the text of another system is what an admin gets)
    base(70, SERIES[40].title, 'series', 'awaiting', 'waiting for an admin’s approval: until then nothing of it is searched or grabbed', {
      titleId: SERIES[40].titleId, approval: 'awaiting', wait: { code: 'seasonsUnknown' }, progress: series(0, 0, { ...created, inventoryAt: null }),
    }),
    base(71, SERIES[41].title, 'series', 'awaiting', 'waiting for an admin’s approval: until then nothing of it is searched or grabbed', {
      titleId: SERIES[41].titleId, approval: 'awaiting', wait: { code: 'seasonsOverRule', seasons: 3, seasonsAllowed: 2 }, progress: series(0, 0, { ...created, seasons: 3 }),
    }),
    base(72, SERIES[42].title, 'series', 'awaiting', 'waiting for an admin’s approval; until then acquire goes on with it as before the request', {
      titleId: SERIES[42].titleId, approval: 'awaiting', wait: { code: 'releasesOverRule', sizeAllowedMb: 4000, qualityAllowed: '1080p' }, progress: series(12, 20),
    }),
    base(73, MOVIES[20], 'movie', 'awaiting', 'waiting for an admin’s approval: until then nothing of it is searched or grabbed', {
      titleId: 'movie-73', approval: 'awaiting', wait: { code: 'startFailed' }, progress: { ...movieNew('wanted'), fromRequest: true, movie: undefined },
    }),
    base(74, MOVIES[21], 'movie', 'awaiting', 'waiting for an admin’s approval; until then acquire goes on with it as before the request', {
      titleId: 'movie-74', approval: 'awaiting', wait: { code: 'other', text: 'it waits for another reason an older version gave' }, progress: movie('wanted'),
    }),
    base(75, SERIES[43].title, 'series', 'awaiting', 'waiting for an admin’s approval: until then nothing of it is searched or grabbed', {
      titleId: SERIES[43].titleId, approval: 'awaiting', progress: series(0, 0, { ...created, inventoryAt: null, readError: { code: 'notConfigured' } }),
    }),
    base(76, SERIES[44].title, 'series', 'awaiting', 'waiting for an admin’s approval: until then nothing of it is searched or grabbed', {
      titleId: SERIES[44].titleId, approval: 'awaiting', progress: series(0, 0, { ...created, inventoryAt: null, readError: { code: 'noAnswer', text: 'HTTP 503' } }),
    }),
    base(77, SERIES[45].title, 'series', 'awaiting', 'waiting for an admin’s approval: until then nothing of it is searched or grabbed', {
      titleId: SERIES[45].titleId, approval: 'awaiting',
      progress: series(0, 0, { ...created, readError: { code: 'other', text: 'season 2: unexpected end of input' }, readDated: true, inventoryRetryAt: iso(NOW + 6 * DAY) }),
    }),
    // a failed read with no date beside it: the older date of another failure is the server's to keep, and it shows none
    base(78, SERIES[46].title, 'series', 'awaiting', 'waiting for an admin’s approval: until then nothing of it is searched or grabbed', {
      titleId: SERIES[46].titleId, approval: 'awaiting', progress: series(0, 0, { ...created, readError: { code: 'noAnswer', text: 'HTTP 503' }, readDated: true }),
    }),
    ...(
      [
        [79, 47, { code: 'noLookupId' }],
        [80, 48, { code: 'unknownSeries' }],
        [81, 49, { code: 'seriesGone' }],
        [82, 50, { code: 'unreadable', text: 'the answer cannot be read' }],
        [83, 51, { code: 'otherSeries', matchedSeries: 'The Other Harbour' }],
        [84, 52, { code: 'other', text: 'an error an older version stored' }],
      ] as const
    ).map(([i, n, airTimesError]) =>
      base(i, SERIES[n].title, 'series', 'following', '20 episodes: 9 in the library; nothing of it is grabbed on its own until air times are read', {
        titleId: SERIES[n].titleId, approval: 'approved', autoGrab: true, exactAirTimes: true,
        progress: series(9, 20, { running: false, airTimesRead: false, airTimesError, missing: 3, unaired: 0, ...noNext }),
      }),
    ),
  ]
  // one movie request for each sample of why a target is as it is (causes.ts)
  const causeSamples = causeRequests(causes, (i, s, cause) =>
    base(i, `Cause sample ${s.name}`, 'movie', s.state === 'failed' ? 'failed' : s.state === 'wanted' ? 'pending' : s.state === 'grabbed' ? 'downloading' : 'waiting', s.detail, {
      titleId: `movie-${i}`, approval: 'approved', autoGrab: true, progress: movie(s.state, { detail: s.detail, ...(cause ? { cause } : {}) }),
    }),
    admin,
  )
  const untitled = untitledRequests(causes, (i, title, detail, cause) => base(i, title, 'movie', 'failed', detail, cause ? { cause } : {}), admin)
  out.splice(7, 0, ...sample, ...causeSamples, ...untitled)
  return out
}

function downloads(): Download[] {
  const job = (i: number, title: string, state: string, pct: number, more: Partial<Download> = {}): Download => ({
    adapter: i % 3 === 2 ? 'client-2' : 'client-1', clientJobId: `job-${i}`, wantedId: `grab-${i}`, title, state,
    nativeState: state === 'downloading' ? 'Downloading' : state === 'queued' ? 'Queued' : '', progressPct: pct,
    bytesDone: Math.round((pct / 100) * 4.2e9), bytesTotal: 4.2e9, speedBps: state === 'downloading' ? 6.5e6 + i * 1.1e6 : 0,
    etaSec: state === 'downloading' ? 240 + i * 95 : null, seeders: i % 3 === 2 ? 14 : null, leechers: null,
    health: i % 3 === 2 ? null : 1000, error: '', startedAt: iso(NOW - (i + 1) * HOUR), updatedAt: iso(NOW),
    finishedAt: state === 'completed' || state === 'failed' ? iso(NOW - i * HOUR) : null, ...more,
  })
  const name = (title: string, at: string) => `${title.replace(/ /g, '.')}.${at}.1080p.WEB`
  return [
    job(3, name(MOVIES[0], '2019'), 'downloading', 62),
    job(1, name(SERIES[0].title, 'S03E05'), 'downloading', 31, { wantedId: 'tg_1', titleId: 'series:1022' }),
    job(2, name(SERIES[8].title, 'S01E02'), 'downloading', 88, { wantedId: 'tg_2', titleId: SERIES[8].titleId }),
    job(4, name(SERIES[8].title, 'S01E03'), 'queued', 0),
    job(5, name(SERIES[10].title, 'S02E11'), 'queued', 0),
    // downloading, and the client reports no speed: stalled
    job(10, name(SERIES[5].title, 'S02E02'), 'downloading', 14, { speedBps: 0, etaSec: null }),
    job(6, name(SERIES[10].title, 'S02E10'), 'completed', 100),
    job(7, name(MOVIES[4], '2021'), 'completed', 100),
    job(8, name(SERIES[13].title, 'S04E01'), 'failed', 47, { error: 'par repair failed: 412 blocks missing' }),
    job(9, name(SERIES[14].title, 'S01E08'), 'completed', 100),
    job(11, name(SERIES[3].title, 'S01E01'), 'imported', 100),
    // held by its owner at 38 %: no speed, no time left
    job(12, name(SERIES[6].title, 'S01E04'), 'paused', 38, { nativeState: 'Paused' }),
  ]
}

const CLIENTS: ClientStatus[] = [
  { id: 'client-1', type: 'sabnzbd', name: 'client-1', reachable: true, down_bps: 2.1e7, up_bps: 0, paused: false, free_disk_bytes: 4.12e11, detail: { active_news_servers: '2' } },
  { id: 'client-2', type: 'qbittorrent', name: 'client-2', reachable: true, down_bps: 7.6e6, up_bps: 1.2e6, paused: false, free_disk_bytes: 4.12e11 },
]

function sources(): SourceList {
  const source = (id: number, name: string, protocol: Source['protocol'], more: Partial<Source> = {}): Source => ({
    id, kind: 'newznab', name, protocol, baseUrl: `https://${name}.example`, apiPath: '/api', apiKey: { set: true, updatedAt: iso(NOW - 40 * DAY) },
    categories: { movie: [2000], tv: [5000] }, priority: id * 10, enabled: true, queryLimitDay: id === 1 ? 500 : null, grabLimitDay: id === 1 ? 50 : null,
    usage: { queries: Math.max(0, 120 - id * 30), grabs: Math.max(0, 9 - id * 2) }, caps: null, capsAt: iso(NOW - 2 * DAY),
    health: { state: 'ok', failures: 0, backoffUntil: null, lastError: '' }, revision: 3, createdAt: iso(NOW - 90 * DAY), updatedAt: iso(NOW - 40 * DAY), ...more,
  })
  // A site searched by a site definition: its settings form, a secret said to be stored, never shown.
  const site = (id: number, name: string, more: Partial<Source> = {}, cannotRun?: string): Source =>
    source(id, name, 'torrent', {
      kind: 'definition', apiPath: '', apiKey: { set: false, updatedAt: null }, baseUrl: `https://${name}.example/`,
      caps: {
        server: { title: name }, limits: {}, search: { available: true, params: ['q'] },
        tvSearch: { available: true, params: ['q', 'season', 'ep'] }, movieSearch: { available: true, params: ['q', 'imdbid'] },
        categories: [{ id: 2000, name: 'Movies', subcats: [{ id: 2040, name: 'Movies/HD' }] }, { id: 5000, name: 'TV', subcats: [{ id: 5040, name: 'TV/HD' }] }],
      },
      definition: {
        id: name, name, description: 'an invented site', type: 'private', language: 'en-US',
        links: [`https://${name}.example/`, `https://${name}-mirror.example/`], link: `https://${name}.example/`, login: 'form',
        settings: [
          { name: 'username', label: 'Username', type: 'text', secret: false, value: 'someone', set: true },
          { name: 'password', label: 'Password', type: 'password', secret: true, set: true, updatedAt: iso(NOW - 10 * DAY) },
          { name: 'freeleech', label: 'Search freeleech only', type: 'checkbox', default: 'false', secret: false, value: 'false', set: false },
          { name: 'sort', label: 'Sort requested from site', type: 'select', default: 'added', secret: false, value: 'added', set: false,
            options: [{ value: 'added', label: 'newest first' }, { value: 'seeders', label: 'most seeded first' }] },
          { name: 'info_activity', label: 'Account inactivity', type: 'info', default: 'Log in to the site <b>once a month</b> to keep the account.', secret: false, set: false },
        ],
        ...(cannotRun ? { cannotRun, reasons: [cannotRun] } : {}),
      },
      ...more,
    })
  return {
    keyConfigured: true,
    sources: [
      source(1, 'source-a', 'usenet'),
      source(2, 'source-b', 'usenet'),
      source(3, 'source-c', 'torrent', {
        health: { state: 'backoff', failures: 3, backoffUntil: iso(NOW + 2 * HOUR), lastError: 'HTTP 429: too many requests' },
      }),
      site(4, 'site-d'),
      site(5, 'site-e', {
        enabled: false,
        health: { state: 'login', detail: 'logging in failed: the site says: wrong password — disabled until its settings are fixed', failures: 1, backoffUntil: null,
          lastError: 'logging in failed: the site says: wrong password — disabled until its settings are fixed' },
      }),
      site(6, 'site-f', {
        enabled: false,
        health: { state: 'cannot-run', detail: 'cannot run here: its login asks for a captcha, which acquire does not solve', failures: 0, backoffUntil: null, lastError: '' },
      }, 'its login asks for a captcha, which acquire does not solve'),
      site(7, 'site-g', {
        health: { state: 'backoff', failures: 1, backoffUntil: iso(NOW + HOUR),
          lastError: 'the site answered with a bot challenge, which acquire does not pass — backing off' },
      }),
    ],
  }
}

function downloadClients(): ClientList {
  const secret = { set: true, updatedAt: iso(NOW - 60 * DAY) }
  const at = { createdAt: iso(NOW - 90 * DAY), updatedAt: iso(NOW - 60 * DAY) }
  return {
    revision: 7,
    keyConfigured: true,
    sync: { configured: true, checked: true, reachable: true, configApi: true, revision: 7, gatewayRevision: 7, applied: ['client-1', 'client-2'], errors: null },
    clients: [
      { id: 'client-1', type: 'sabnzbd', baseUrl: 'http://client-1:8080', auth: 'token', username: '', secret, protocols: ['usenet'], category: 'acquire',
        remotePath: '/downloads', localPath: '', priority: 10, enabled: true, managed: true, revision: 6, ...at, status: CLIENTS[0] },
      { id: 'client-2', type: 'qbittorrent', baseUrl: 'http://client-2:8080', auth: 'basic', username: 'acquire', secret, protocols: ['torrent'], category: 'acquire',
        remotePath: '/data/torrents', localPath: '/downloads/torrents', priority: 20, enabled: true, managed: false, revision: 7, ...at, status: CLIENTS[1] },
    ],
  }
}

const CLIENT_TYPES: ClientType[] = [
  { type: 'sabnzbd', protocols: ['usenet'], auth: ['token'], acceptsPayload: true, supportsSavePath: false, canPause: true },
  { type: 'nzbget', protocols: ['usenet'], auth: ['basic'], acceptsPayload: true, supportsSavePath: false, canPause: true },
  { type: 'qbittorrent', protocols: ['torrent'], auth: ['basic'], acceptsPayload: true, supportsSavePath: true, canPause: true },
]

// one thing left to set up, so requests and search show what setup still needs
const SETUP: SetupStatus = {
  state: 'degraded',
  sections: [
    { key: 'sources', state: 'ready', summary: '3 search sources, 2 answering' },
    { key: 'clients', state: 'ready', summary: '2 download clients, both reachable' },
    { key: 'grab-policy', state: 'degraded', summary: 'only new episodes and requests are grabbed on their own' },
  ],
}

// nothing set up yet, and everything set up
const SETUP_NEEDS: SetupStatus = {
  state: 'needs-setup',
  sections: [
    { key: 'sources', state: 'needs-setup', summary: 'no search source is enabled' },
    { key: 'clients', state: 'needs-setup', summary: 'no download client is set up' },
    { key: 'grab-policy', state: 'ready', summary: 'new episodes and requests are grabbed on their own' },
  ],
}
// one part not set up and one that works in part
const SETUP_MIXED: SetupStatus = {
  state: 'needs-setup',
  sections: [
    { key: 'sources', state: 'needs-setup', summary: 'no search source is enabled' },
    { key: 'clients', state: 'degraded', summary: '2 download clients, one reachable' },
    { key: 'grab-policy', state: 'ready', summary: 'new episodes and requests are grabbed on their own' },
  ],
}
const SETUP_READY: SetupStatus = { state: 'ready', sections: SETUP_NEEDS.sections.map((s) => ({ ...s, state: 'ready' as const })) }

const discover = (q: string) => discoverHits(SERIES.slice(20, 32), q)

/**
 * The releases of a search or of a request's releases. With `wide`, two more rows of the widest values the lists can show:
 * a torrent whose source has twenty letters, with the largest size the formatter gives in MB, five digits of seeders, the
 * widest score, a name long enough to wrap and what it holds (a season pack); and a refused release (the rejected badge).
 */
function search(q: string, wide = false): { candidates: Candidate[]; incomplete: string[]; incompleteBy: { name: string; code: string }[] } {
  const name = q.trim().replace(/\s+/g, '.') || 'Example'
  const widest: Candidate[] = wide
    ? [
        {
          title: `${name}.The.Whole.Run.Of.The.Show.Complete.Series.S01-S09.2160p.UHD.BluRay.REMUX.HDR10Plus.DV.TrueHD.Atmos.7.1.HEVC-SPECIMEN`,
          indexer: 'abcdefghijklmnopqrst', protocol: 'torrent', size: 1023.6 * 1024 ** 2, seeders: 99999, adapter: 'client-2', source: '', reason: 'lower resolution than the profile wants',
          best: false, score: 9999, rejected: false, resolution: '2160p', codec: 'hevc', sourceType: 'remux', release: 'wide-torrent', covers: 'S01E01-S09E24', pack: true,
        },
        {
          title: `${name}.The.Whole.Run.Of.The.Show.Complete.Series.S01-S09.2160p.UHD.BluRay.REMUX.HDR10Plus.DV.TrueHD.Atmos.7.1.HEVC-SPECIMEN2`,
          indexer: 'abcdefghijklmnopqrst', protocol: 'usenet', size: 1023.6 * 1024 ** 2, seeders: 0, adapter: 'client-1', source: '', reason: 'larger than the profile allows',
          best: false, score: 0, rejected: true, resolution: '2160p', codec: 'hevc', sourceType: 'remux', release: 'wide-usenet',
        },
      ]
    : []
  const c = (quality: string, protocol: string, size: number, score: number, more: Partial<Candidate> = {}): Candidate => ({
    title: `${name}.S01E01.${quality}.WEB`, indexer: protocol === 'usenet' ? 'source-a' : 'source-c', protocol, size, seeders: protocol === 'usenet' ? 0 : 31,
    adapter: protocol === 'usenet' ? 'client-1' : 'client-2', source: '', reason: 'ranked by the quality profile', best: false, score, rejected: false,
    resolution: quality, codec: 'h264', sourceType: 'web', release: `${quality}-${protocol}-${score}`, ...more,
  })
  return {
    candidates: [
      c('1080p', 'usenet', 2.1e9, 410, { best: true, reason: 'best by score' }),
      c('1080p', 'torrent', 2.3e9, 380),
      c('720p', 'usenet', 1.1e9, 220, { reason: 'lower resolution' }),
      c('2160p', 'usenet', 1.4e10, 0, { rejected: true, reason: 'larger than the profile allows' }),
      ...widest,
    ],
    incomplete: ['Source-B', 'NewsHub-D', 'source-e', 'SourceF'],
    incompleteBy: [
      { name: 'Source-B', code: 'backingOff' },
      { name: 'NewsHub-D', code: 'timedOut' },
      { name: 'source-e', code: 'signInRefused' },
      { name: 'SourceF', code: 'queryLimit' },
    ],
  }
}

/**
 * The widest versions the subtitle picker's list can show, after the search's own: a long release name with all four badges
 * (a machine translation, hearing impaired, Traditional, one that cannot be taken) and the longest of the lines that say
 * why, in the longest language name the list has, from a source of twenty letters, with a fit of each word, six digits of
 * downloads and the highest rating.
 */
function widestSubtitles(answer: SubtitleSearch): SubtitleCandidate[] {
  const base = answer.candidates[0]
  const wide = (n: number, more: Partial<SubtitleCandidate>): SubtitleCandidate => ({
    ...base, subtitleId: `wide-${n}`, fileId: 9_000_000 + n, source: 'abcdefghijklmnopqrst', downloads: 999_999, votes: 99, rating: 10, best: false,
    release: `Invented.Show.The.Whole.Run.Of.The.Show.Complete.Series.S01E01.2160p.UHD.BluRay.REMUX.HDR10Plus.DV.TrueHD.Atmos.7.1.HEVC-SPECIMEN${n}`,
    ...more,
  })
  return [
    wide(1, { match: 'unknown', language: 'zh-tw', tag: 'zh-Hant', traditional: true, aiTranslated: true, machineTranslated: true, hearingImpaired: true, foreignPartsOnly: true, excluded: 'foreign parts only' }),
    wide(2, { match: 'file', language: 'zh-tw', tag: 'zh-Hant' }),
    wide(3, { match: 'release', language: 'zh-tw', tag: 'zh-Hant' }),
  ]
}

export type StubOptions = {
  /** How /api/config answers: at once, after two seconds, or not at all (HTTP 503). The role is known only once it has. */
  config?: 'slow' | 'fail'
  /** The subtitles view's library (mock.ts): off and unset send the person to settings. */
  subtitles?: SubtitleScenario
  /** Whether the signed-in person is an admin, whose request is approved at once. */
  admin?: boolean
  /** The library view's titles (mock.ts): 2,500 of every status, six of each status (statuses), none, or an error (HTTP 502). */
  library?: LibraryScenario
  /** off: GET titles/{id} finds no title, so a discover page shows as it did before the tracked page (the picture to compare). */
  tracked?: 'off'
  /** What a tracked title's page says of discover's part of it (series:local-7 has none): off, unknown or unreachable. */
  pageState?: 'off' | 'unknown' | 'unreachable'
  /** off: the rows of why a target is as it is (causes.ts) come without their `cause`, as the server sent them before (the picture to compare). */
  causes?: 'off'
  /** The missing view's list without its failed rows (the failed tab empty). */
  noFailed?: boolean
  /** true: the grab and the search answer without their reasons (`skippedBy`, `incompleteBy`), as an older server does. */
  older?: boolean
  /** empty: a target's typed search finds no release, and still names the two sources that did not answer. */
  targetSearch?: 'empty'
  /** wide: the search view's and the release dialog's lists have two rows more, of the widest values their columns can show (a picture and a measure; no test reads it). */
  releases?: 'wide'
  /** wide: the subtitle picker's list has three rows more, of the widest values its columns can show (a picture and a measure; no test reads it). */
  candidates?: 'wide'
  /** anew: a pick from that list is refused, the title matched to another film since it was searched. */
  pick?: 'anew'
  /** The n-th call of a grab (POST targets/grab) fails with a 502, as a server that stops answering does. */
  grabFail?: number
  /** The setup checklist: needs (search sources and clients missing), mixed (sources missing, clients degraded), ready (nothing open); default one part degraded. */
  setup?: 'needs' | 'mixed' | 'ready'
  /** Every write waits this many ms before it is answered. */
  delay?: number
  /** Every write waits until this settles before it is answered: a test that looks at what a send shows while it runs settles it when it has looked, and so does not race a timer. */
  gate?: Promise<unknown>
  /** With `gate`: the n-th write is the first that waits (default 1), as the second request of a two-step save is. */
  gateFrom?: number
  /** fail: every write answers 500; confirm: saving the search settings answers 409 with a token until it is sent back. */
  writes?: 'fail' | 'confirm' | 'confirmfail' | 'confirm422' | 'enabled422'
  /** A removed request, client or source, and a cancelled download, stay gone in the reads that follow (the default: the lists do not change). */
  removes?: boolean
  /** The missing view's reads leave out every row of a title whose page was opened (`#/library/<id>`) since the harness loaded: the opened row has left the list when it is read again. */
  leaves?: boolean
  /** The reads (by path, "wanted", "downloads", "download-clients", "indexers", "discover", "search", "settings/search", …) that answer HTTP 502. */
  fail?: string[]
  /** The n-th call of a read in `fail` is the first that fails: 2 is a refresh that fails after a good read (default 1). */
  failFrom?: number
  /** The reads (by path) that never answer: the view stays in its loading state. */
  hold?: string[]
  /** The lists (by path: "wanted", "downloads", "download-clients", "indexers", "discover", "search") that answer with nothing in them. */
  empty?: string[]
}

/**
 * Answer the console's requests under `base` from made-up data; everything
 * else goes to the real fetch. Call once, before the console renders.
 */
export function stubFetch(base: string, options: StubOptions = {}) {
  const api = mockSubtitlesApi(options.subtitles ?? 'library')
  const library = options.library === 'statuses' ? makeLibraryStatuses() : makeLibrary()
  const real = window.fetch.bind(window)
  const pause = (ms: number) => new Promise((r) => setTimeout(r, ms))
  let writeNumber = 0
  // what a write removed (with `removes`), by its kind and id; the reads leave it out
  const removed = new Set<string>()
  // the titles whose page was opened (with `leaves`): the missing reads leave their rows out
  const opened = new Set<string>()
  if (options.leaves) {
    const note = () => {
      const id = /^#\/library\/([^/?]+)/.exec(window.location.hash)?.[1]
      if (id) opened.add(decodeURIComponent(id))
    }
    note()
    window.addEventListener('hashchange', note)
  }
  const reads: Record<string, (q: URLSearchParams) => unknown> = {
    config: () => pause(options.config === 'slow' ? 2000 : 0).then(() => ({ adminRole: ADMIN_ROLE, autoGrab: true })),
    wanted: () => wanted(options.causes !== 'off', options.admin !== false).filter((w) => !removed.has(`wanted/${w.id}`)),
    downloads: () => downloads().filter((d) => !removed.has(`downloads/${d.clientJobId}`)),
    clients: () => CLIENTS,
    setup: () => (options.setup === 'needs' ? SETUP_NEEDS : options.setup === 'mixed' ? SETUP_MIXED : options.setup === 'ready' ? SETUP_READY : SETUP),
    indexers: () => ({ ...sources(), sources: sources().sources.filter((s) => !removed.has(`indexers/${s.id}`)) }),
    'download-clients': () => ({ ...downloadClients(), clients: downloadClients().clients.filter((c) => !removed.has(`download-clients/${c.id}`)) }),
    'download-clients/types': () => CLIENT_TYPES,
    'settings/search': () => api.searchSettings(),
    'settings/requests': () => api.requestSettings(),
    'settings/subtitles': () => api.subtitleSettings(),
    profiles: () => api.profiles(),
    missing: async (q) => {
      const answer = await api.missing(Number(q.get('limit')) || 500)
      const rows = answer.missing.filter((r) => !(options.noFailed && r.state === 'failed') && !opened.has(r.titleId))
      return { ...answer, missing: [...causeRows(options.causes !== 'off', options.admin !== false), ...rows] }
    },
    counts: () => api.counts(),
    series: () => api.series().then((series) => ({ series })),
    titles: () => ({ titles: options.library === 'empty' ? [] : library }),
    'subtitles/overview': (q) => api.subtitleOverview(q.get('language') ?? ''),
    subtitles: (q) => api.subtitles((q.get('tab') ?? '') as SubtitleStatus | '', q.get('language') ?? '').then((items) => ({ items })),
    discover: (q) => discover(q.get('q') ?? ''),
    search: (q) => {
      const { incompleteBy, ...older } = search(q.get('q') ?? '', options.releases === 'wide')
      return options.older ? older : { ...older, incompleteBy }
    },
  }
  // the requests made from discover, by kind and TMDB id
  const requests = new Map<string, PageRequest>()
  // the targets of tracked titles a grab queued, and how many grab calls were made
  const taken = new Set<string>()
  let grabCalls = 0
  // how many times each read was asked, for `failFrom`
  const readCalls: Record<string, number> = {}
  // the writes whose answer the console reads
  const saved = async (current: Promise<{ revision: number }>, sent: object) => ({ ...(await current), ...sent, revision: (await current).revision + 1 })
  const writes: Record<string, (sent: never) => unknown> = {
    // the backlog's rows queue by the mock; the targets of a tracked title (series:…, movie:…) are queued as they are asked
    'POST targets/grab': async (sent: { targetIds: string[] }) => {
      const mine = sent.targetIds.filter((id) => /^(series|movie):/.test(id))
      mine.forEach((id) => taken.add(id))
      const rows = await api.grabTargets(sent.targetIds.filter((id) => !mine.includes(id)))
      return { queued: [...mine, ...rows.queued], skipped: rows.skipped, ...(options.older ? {} : { skippedBy: rows.skippedBy }) }
    },
    // a request from a discovery card or a title's page: approved at once for an admin, else awaiting approval
    'POST wanted': (sent: { tmdbId: number; mediaType: string; title: string; year: number; posterUrl: string }) => {
      const series = sent.mediaType !== 'movie'
      const at = new Date().toISOString()
      const approval = options.admin === false ? 'awaiting' : 'approved'
      const status = approval === 'awaiting' ? 'awaiting' : series ? 'following' : 'pending'
      const detail =
        approval === 'awaiting'
          ? 'waiting for an admin’s approval: until then nothing of it is searched or grabbed · reading what TMDB says of it'
          : series
            ? 'reading its episodes from TMDB'
            : 'reading its release dates from TMDB'
      const id = `request-${sent.tmdbId}`
      requests.set(`${series ? 'tv' : 'movie'}-${sent.tmdbId}`, { id, status, detail, approval, requestedAt: at, mine: true, requestedByName: ASKERS[0] })
      return {
        ...sent, id, mediaType: series ? 'series' : 'movie', requestedBy: 'someone', requestedByName: ASKERS[0], requestedAt: at, status, detail,
        itemId: '', updatedAt: at, approval,
      }
    },
    'POST subtitles/find': (sent: { keys: SubtitleKey[] }) => api.findSubtitles(sent.keys),
    'PUT settings/search': (sent: object) => saved(api.searchSettings(), sent),
    'PUT settings/requests': (sent: object) => saved(api.requestSettings(), sent),
    'PUT settings/subtitles': (sent: object) => saved(api.subtitleSettings(), sent),
    // a site definition added: the invented site's source, to fill in
    'POST indexers/definitions': () => ({ ...sources().sources[3], id: 40, name: 'site-new', enabled: false }),
    'POST indexers/test': () => ({
      ok: true, items: 3, login: 'logged in', message: 'logged in; a search without keywords found 3 releases',
      titles: ['Invented Show S01E01 1080p', 'Invented Show S01E02 1080p', 'Invented Film 2026 2160p'],
    }),
  }
  const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })

  window.fetch = async (input, init) => {
    const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, window.location.href)
    if (!url.pathname.startsWith(base + 'api/')) return real(input, init)
    const path = url.pathname.slice((base + 'api/').length)
    if (path === 'events') {
      // the live stream: open, and silent until the console leaves
      return new Response(
        new ReadableStream({
          start(c) {
            init?.signal?.addEventListener('abort', () => c.error(new DOMException('aborted', 'AbortError')))
          },
        }),
        { status: 200, headers: { 'Content-Type': 'text/event-stream' } },
      )
    }
    const method = init?.method ?? 'GET'
    if (method !== 'GET') {
      // every write the page made, for the harness's scripts to compare
      ;((window as unknown as { __calls?: unknown[] }).__calls ??= []).push({ method, path: path + url.search, body: String(init?.body ?? '') })
      if (options.delay) await pause(options.delay)
      if (options.gate && ++writeNumber >= (options.gateFrom ?? 1)) await options.gate
      if (options.writes === 'fail') return new Response('the invented server refused it\n', { status: 500 })
      if (options.writes === 'enabled422' && method === 'PUT' && /^indexers\//.test(path)) {
        return new Response(JSON.stringify({ fieldErrors: [{ field: 'enabled', message: 'the definition cannot run here' }] }), { status: 422, headers: { 'Content-Type': 'application/json' } })
      }
      if ((options.writes === 'confirm' || options.writes === 'confirmfail' || options.writes === 'confirm422') && method === 'PUT' && path === 'settings/search' && !url.searchParams.get('confirm')) {
        return new Response(JSON.stringify({ message: 'series that run have no air times yet', confirm: 'token-1' }), {
          status: 409,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      if (options.pick === 'anew' && method === 'POST' && /^subtitles\/[^/]+\/[^/]+\/pick$/.test(path)) {
        return new Response(JSON.stringify({ code: 'matched-anew', message: 'this title is matched anew: search again' }), {
          status: 409,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      if (options.writes === 'confirmfail') return new Response('the invented server refused it\n', { status: 500 })
      if (options.writes === 'confirm422' && method === 'PUT' && path === 'settings/search') {
        return new Response(
          JSON.stringify({ fieldErrors: [{ field: 'storageFloorGb', message: 'must be at least 1' }, { field: 'newWithinDays', message: 'must be between 1 and 90' }] }),
          { status: 422, headers: { 'Content-Type': 'application/json' } },
        )
      }
      if (options.removes) {
        const gone = /^(?:(wanted|download-clients|indexers)\/([^/?]+)|downloads\/[^/]+\/([^/]+)\/cancel)/.exec(path)
        if (gone && (method === 'DELETE' || method === 'POST')) removed.add(gone[3] ? `downloads/${gone[3]}` : `${gone[1]}/${decodeURIComponent(gone[2])}`)
      }
      if (`${method} ${path}` === 'POST targets/grab') {
        // the calls the page made, for the harness's scripts to count
        ;((window as unknown as { __grabCalls?: string[][] }).__grabCalls ??= []).push((JSON.parse(String(init?.body ?? '{}')) as { targetIds: string[] }).targetIds)
        if (options.grabFail === ++grabCalls) return new Response('upstream connect error or disconnect/reset before headers', { status: 502 })
      }
      const write = writes[`${method} ${path}`]
      return write ? json(await write(JSON.parse(String(init?.body ?? '{}')) as never)) : new Response(null, { status: 204 })
    }
    if (path === 'config' && options.config === 'fail') return new Response('upstream connect error', { status: 503 })
    if (path === 'titles' && options.library === 'error') return new Response('upstream connect error or disconnect/reset before headers', { status: 502 })
    // a title's page; ids 404 and 502 answer as a title TMDB does not know, and TMDB not answering
    // a target's typed search: the same made-up releases as the search view
    // a request's releases: the same made-up releases, one source of them not answering
    // the subtitle picker's search: the made-up versions of mock.ts, and with `candidates: 'wide'` three more of the widest values
    const subtitlesOf = /^subtitles\/(.+)\/([^/]+)\/search$/.exec(path)
    if (subtitlesOf) {
      const answer = await api.subtitleSearch(decodeURIComponent(subtitlesOf[1]), decodeURIComponent(subtitlesOf[2]))
      return json(options.candidates === 'wide' ? { ...answer, candidates: [...answer.candidates, ...widestSubtitles(answer)] } : answer)
    }
    const releasesOf = /^wanted\/(.+)\/releases$/.exec(path)
    if (releasesOf) return json(search(decodeURIComponent(releasesOf[1]), options.releases === 'wide'))
    const found = /^targets\/(.+)\/search$/.exec(path)
    if (found) {
      // two sources did not answer; an older server (older: true) does not say so
      const candidates = options.targetSearch === 'empty' ? [] : search(decodeURIComponent(found[1]), options.releases === 'wide').candidates
      if (options.older) return json({ candidates })
      return json({
        candidates,
        incomplete: ['Source-B', 'NewsHub-D'],
        incompleteBy: [
          { name: 'Source-B', code: 'backingOff' },
          { name: 'NewsHub-D', code: 'timedOut' },
        ],
      })
    }
    const tracked = /^titles\/(.+)$/.exec(path)
    if (tracked) {
      if (options.tracked === 'off') return new Response('no such title\n', { status: 404 })
      await pause(120)
      const page = trackedFor(decodeURIComponent(tracked[1]), library, discover(''), requests, taken)
      if (page && decodeURIComponent(tracked[1]) === CAUSE_TITLE) page.targets = causeTargets(page.targets, options.causes !== 'off', options.admin !== false)
      if (page && options.pageState) page.pageState = options.pageState
      return page ? json(page) : new Response('no such title\n', { status: 404 })
    }
    const title = /^discover\/(movie|tv)\/(\d+)$/.exec(path)
    if (title) {
      const [, kind, id] = title
      const what = `${kind === 'movie' ? 'movie' : 'series'} ${id}`
      if (id === '404') return new Response(`TMDB does not know ${what}\n`, { status: 404 })
      if (id === '503') return new Response(`TMDB is not set up\n`, { status: 503 })
      if (id === '502') return new Response(`TMDB did not answer for ${what}; try again in a while\n`, { status: 502 })
      // 9998 never answers: the page stays in its loading state
      if (id === '9998') return new Promise<Response>(() => undefined)
      await pause(350)
      return json(titlePage(kind as 'movie' | 'tv', Number(id), discover(''), requests))
    }
    const read = reads[path]
    if (path in reads && options.hold?.includes(path)) return new Promise<Response>(() => undefined)
    if (path in reads && options.fail?.includes(path) && (readCalls[path] = (readCalls[path] ?? 0) + 1) >= (options.failFrom ?? 1)) {
      return new Response('upstream connect error or disconnect/reset before headers', { status: 502 })
    }
    if (path in reads && options.empty?.includes(path)) {
      const none: Record<string, unknown> = { wanted: [], downloads: [], clients: [], discover: [], 'download-clients': { ...downloadClients(), clients: [] }, indexers: { ...sources(), sources: [] }, search: { candidates: [], incomplete: [] } }
      if (path in none) return json(none[path])
    }
    return read ? json(await read(url.searchParams)) : new Response('not found', { status: 404 })
  }
}
