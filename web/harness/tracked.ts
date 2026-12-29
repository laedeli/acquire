// A tracked title's page for the stand-in shell (GET titles/{id}): five series
// and a movie of made-up data, one for each shape the page has to draw, and any
// other title of the library on a plain page of its own. The counts of each
// season and of the head are summed from the targets, as the server's are.
import type { LibraryStatus, PageSeason, TargetStatus, TitleRow, TrackedGrab, TrackedSeason, TrackedTarget, TrackedTitle } from '../src/lib/api'
import { titlePage } from './titles'
import type { DiscoverHit, PageRequest } from '../src/lib/api'

const NOW = Math.floor(Date.now() / 3600_000) * 3600_000
const DAY = 86_400_000
const iso = (ms: number) => new Date(ms).toISOString()
const day = (ms: number) => iso(ms).slice(0, 10)
/** A day from a `date` column as the server sends it: midnight UTC (a season's is a string, `day`). */
const midnight = (ms: number) => day(ms) + 'T00:00:00Z'

const EPISODE_TITLES = ['The Last Ferry', 'Salt and Rope', 'A Light Under the Pier', 'Paper Weather', 'The Keeper’s Ledger', 'Low Tide', 'What the Clerk Knew', 'Night Crossing', 'The Long Platform', 'Harbour Lights', 'Returns', 'Thin Ice']

/** What a season of the page holds: the status of each of its episodes, in order. */
type SeasonSpec = { season: number; name?: string; read?: boolean; statuses: TargetStatus[]; start?: number; special?: boolean; listed?: number }

function target(titleId: string, season: number | null, n: number, status: TargetStatus, air: number, seed: number): TrackedTarget {
  const searched = status === 'missing' || status === 'failed' || status === 'onTheWay'
  const result = status === 'failed' ? 'error' : status === 'missing' ? (seed % 3 === 0 ? 'none' : 'found') : status === 'onTheWay' ? 'found' : ''
  const releases = result === 'found' ? 3 + (seed % 9) : result === 'none' ? 0 : null
  const grabs: TrackedGrab[] =
    status === 'failed' || status === 'onTheWay'
      ? [{ id: `grab-${seed}`, state: status === 'failed' ? 'failed' : 'grabbed', detail: status === 'failed' ? 'the release was removed by its source before it finished' : '', releaseTitle: `Invented.Show.S0${season ?? 0}E${String(n).padStart(2, '0')}.1080p.WEB`, via: 'client-1', replaces: false, createdAt: iso(NOW - 3 * 3600_000) }]
      : []
  return {
    id: season == null ? titleId : `${titleId}:s${String(season).padStart(2, '0')}e${String(n).padStart(3, '0')}`,
    season,
    episode: season == null ? null : n,
    title: season == null ? '' : seed % 7 === 0 ? '' : EPISODE_TITLES[(n + (season ?? 0)) % EPISODE_TITLES.length],
    airDate: midnight(status === 'upcoming' ? NOW + (n - 1) * 7 * DAY + 5 * DAY : air),
    status,
    monitored: status !== 'notMonitored',
    progress: status === 'onTheWay' ? 62 : null,
    lastSearchAt: searched ? iso(NOW - (1 + (seed % 20)) * 3600_000) : null,
    result: result as TrackedTarget['result'],
    releases,
    bestRelease: result === 'found' ? `Invented.Show.S0${season ?? 0}E${String(n).padStart(2, '0')}.2160p.WEB-DL.DDP5.1.HDR.H265-GROUP` : '',
    detail: status === 'failed' ? 'the release was removed by its source before it finished' : status === 'missing' && result === 'none' ? 'no release found yet' : '',
    heldPlayable: status === 'held',
    grabs,
  }
}

const count = (ts: TrackedTarget[], s: TargetStatus) => ts.filter((t) => t.status === s).length
const statusOf = (ts: TrackedTarget[], read: boolean): LibraryStatus => {
  if (!read) return 'notRead'
  if (count(ts, 'failed')) return 'failed'
  if (count(ts, 'missing')) return 'missing'
  if (count(ts, 'onTheWay')) return 'onTheWay'
  if (count(ts, 'upcoming')) return 'upcoming'
  return 'complete'
}

export type TrackedSpec = {
  id: string
  title: string
  year: number
  tmdbId: number
  kind: 'series' | 'movie'
  runs?: 'running' | 'ended' | ''
  seasons?: SeasonSpec[]
  movie?: TargetStatus
  /** discover's page of it, by its TMDB id; none for a title without one. */
  page?: boolean
}

/** The id a target of a title has: series:2006:s01e004 (the movie's is the title's). */
const idOf = (titleId: string, season: number | null, n: number) => (season == null ? titleId : `${titleId}:s${String(season).padStart(2, '0')}e${String(n).padStart(3, '0')}`)

/** `taken`: the targets a grab queued since the page was made; they read as on their way. */
export function makeTracked(spec: TrackedSpec, hits: DiscoverHit[], requests: Map<string, PageRequest>, taken: ReadonlySet<string> = new Set()): TrackedTitle {
  const targets: TrackedTarget[] = []
  const seasons: TrackedSeason[] = []
  let seed = 3
  for (const s of spec.seasons ?? []) {
    const read = s.read !== false
    const base = NOW - (s.statuses.length + 60) * 7 * DAY - (3 - s.season) * 120 * DAY
    const ts = read ? s.statuses.map((st, i) => target(spec.id, s.season, i + 1, taken.has(idOf(spec.id, s.season, i + 1)) ? 'onTheWay' : st, base + i * 7 * DAY, seed++)) : []
    targets.push(...ts)
    seasons.push({
      season: s.season, name: s.name ?? (s.season === 0 ? 'Specials' : `Season ${s.season}`), special: s.season === 0 || undefined, read,
      airDate: day(base), episodes: ts.length, held: count(ts, 'held'), missing: count(ts, 'missing') + count(ts, 'failed'),
      onTheWay: count(ts, 'onTheWay'), upcoming: count(ts, 'upcoming'), failed: count(ts, 'failed'), status: statusOf(ts, read),
    })
  }
  if (spec.id === 'series:2007') {
    // Three missing episodes, values as the server sends them (the air delay is 30 hours): the first aired yesterday
    // and is inside the delay (`searchedFrom`: the air day's midnight and 30 hours, still ahead), the second aired
    // three days ago (none: it is searched), the third aired yesterday of a title no automatic grab takes anything of
    // (none either).
    const midnightToday = Math.floor(NOW / DAY) * DAY
    const sample = (i: number, ago: number, from?: number): TrackedTarget => {
      const t = target(spec.id, 1, i + 1, 'missing', midnightToday - ago * DAY, seed++)
      return { ...t, result: '', releases: null, bestRelease: '', detail: '', lastSearchAt: null, grabs: [], ...(from ? { searchedFrom: iso(from) } : {}) }
    }
    const ts = [sample(0, 1, midnightToday - DAY + 30 * 3600_000), sample(1, 3), sample(2, 1)]
    targets.push(...ts)
    seasons.push({
      season: 1, name: 'Season 1', read: true, airDate: day(midnightToday - 3 * DAY), episodes: 3, held: 0, missing: 3, onTheWay: 0, upcoming: 0, failed: 0, status: 'missing',
    })
  }
  if (spec.kind === 'movie') targets.push(target(spec.id, null, 1, spec.movie ?? 'held', NOW - 200 * DAY, seed))
  // (d) was matched to another film in the catalog, its subtitle from before the ids were kept
  if (spec.id === 'movie:2003') Object.assign(targets[0], { matchedAnew: day(NOW - 3 * DAY), subtitleSourceUnknown: true })
  seasons.sort((a, b) => (a.season === 0 ? -1 : b.season === 0 ? 1 : 0) || b.season - a.season)
  seasons.sort((a, b) => (a.season === 0 ? 1 : b.season === 0 ? -1 : b.season - a.season))
  const read = seasons.filter((s) => s.read)
  const sum = (f: (s: TrackedSeason) => number) => read.reduce((t, s) => t + f(s), 0)
  const m = targets.filter((t) => t.season == null)
  const row: TitleRow = {
    titleId: spec.id, kind: spec.kind, tmdbId: spec.tmdbId, tvdbId: 0, title: spec.title, year: spec.year,
    runs: spec.kind === 'series' ? (spec.runs ?? 'ended') : '', monitored: true, followed: true,
    episodes: spec.kind === 'movie' ? 1 : sum((s) => s.episodes),
    held: spec.kind === 'movie' ? count(m, 'held') : sum((s) => s.held),
    missing: spec.kind === 'movie' ? count(m, 'missing') + count(m, 'failed') : sum((s) => s.missing),
    onTheWay: spec.kind === 'movie' ? count(m, 'onTheWay') : sum((s) => s.onTheWay),
    upcoming: spec.kind === 'movie' ? count(m, 'upcoming') : sum((s) => s.upcoming),
    failed: spec.kind === 'movie' ? count(m, 'failed') : sum((s) => s.failed),
    holdingsKnown: true, holdingsAt: iso(NOW - 3 * 3600_000),
    nextAirAt: targets.some((t) => t.status === 'upcoming') ? iso(NOW + 5 * DAY) : null, seasonsMissing: [], status: 'complete',
  }
  row.status = spec.kind === 'movie' ? (m[0].status === 'held' ? 'complete' : statusOf(m, true)) : statusOf(targets, true)
  row.seasonsMissing = seasons.filter((s) => s.missing > 0 && s.read).map((s) => s.season).sort((a, b) => a - b)
  let page = null
  if (spec.page !== false && spec.tmdbId > 0) {
    page = titlePage(spec.kind === 'movie' ? 'movie' : 'tv', spec.tmdbId, hits, requests, { title: spec.title, year: spec.year })
    // TMDB lists seasons acquire has not read: those of the spec, unread
    if (spec.kind === 'series') {
      const listed: PageSeason[] = (spec.seasons ?? []).map((s) => ({
        number: s.season, name: s.name ?? (s.season === 0 ? 'Specials' : `Season ${s.season}`), episodeCount: s.statuses.length || 6, airDate: day(NOW - 400 * DAY), special: s.season === 0 || undefined, acquire: null,
      }))
      page = { ...page, seasons: listed }
    }
  }
  return {
    title: row, seasons: spec.kind === 'movie' ? [] : seasons, targets,
    request: spec.id === 'series:1022' ? { id: 'request-1022', status: 'following', approval: 'approved', mine: false, requestedByName: 'Orla Stubbins', detail: '', requestedAt: iso(NOW - 12 * DAY) } : null,
    page, pageState: page ? '' : 'none',
  }
}

const rep = (n: number, s: TargetStatus): TargetStatus[] => Array.from({ length: n }, () => s)

const SPECS: TrackedSpec[] = [
  // (a) a missing season and one on its way
  { id: 'series:1022', title: 'The Harbour Meridian', year: 2021, tmdbId: 1022, kind: 'series', runs: 'running', seasons: [
    { season: 1, statuses: rep(10, 'held') },
    { season: 2, name: 'The Long Night', statuses: ['held', 'held', 'held', 'onTheWay', 'held', 'failed', 'missing', 'held'] },
    { season: 3, statuses: rep(8, 'missing') },
    { season: 4, statuses: ['held', 'held', 'upcoming', 'upcoming', 'upcoming', 'upcoming', 'upcoming', 'upcoming'] },
  ] },
  // (b) complete
  { id: 'series:2001', title: 'Quiet Orchard', year: 2016, tmdbId: 1031, kind: 'series', seasons: [{ season: 1, statuses: rep(8, 'held') }, { season: 2, statuses: rep(10, 'held') }] },
  // (c) specials and a season acquire has not read
  { id: 'series:2002', title: 'Amber Assembly', year: 2018, tmdbId: 1037, kind: 'series', runs: 'running', seasons: [
    { season: 0, name: 'Specials', statuses: ['missing', 'held'] },
    { season: 1, statuses: rep(6, 'held') },
    { season: 2, statuses: ['held', 'missing', 'missing', 'notMonitored', 'held', 'held'] },
    { season: 3, read: false, statuses: [] },
  ] },
  // aired episodes not searched yet: one inside the air delay says `searched from` (its seasons come from makeTracked)
  { id: 'series:2007', title: 'Fresh Signal', year: 2026, tmdbId: 1047, kind: 'series', runs: 'running', seasons: [] },
  // (d) a movie
  { id: 'movie:2003', title: 'The Paper Lantern', year: 2023, tmdbId: 1020, kind: 'movie', movie: 'held' },
  // one episode for each sample of why a target is as it is (causes.ts), its sentences and codes put on by the stub
  { id: 'series:cause', title: 'Cause Samples', year: 2020, tmdbId: 1099, kind: 'series', runs: 'running', seasons: [
    { season: 1, statuses: ['missing', 'missing', 'onTheWay', 'failed', 'missing', 'failed', 'failed', 'onTheWay', 'missing', 'onTheWay', 'failed', 'failed', ...rep(12, 'missing')] },
  ] },
  // (e) no TMDB id
  { id: 'series:local-7', title: 'Brass Bureau', year: 2009, tmdbId: 0, kind: 'series', page: false, seasons: [{ season: 1, statuses: ['held', 'held', 'missing', 'missing'] }] },
  // 450 targets to grab, in three seasons: a grab of all is three calls of 200, 200 and 50
  { id: 'series:2006', title: 'Restless Tide', year: 2014, tmdbId: 1043, kind: 'series', runs: 'running', seasons: [
    { season: 3, statuses: rep(150, 'missing') }, { season: 2, statuses: rep(150, 'missing') }, { season: 1, statuses: rep(150, 'missing') },
  ] },
  // a season of 100 episodes
  { id: 'series:2005', title: 'Restless Signal', year: 2012, tmdbId: 1041, kind: 'series', seasons: [
    { season: 1, statuses: Array.from({ length: 100 }, (_, i) => (i % 9 === 4 ? 'missing' : i % 23 === 7 ? 'failed' : i % 31 === 30 ? 'onTheWay' : 'held') as TargetStatus) },
  ] },
]

/** discover's address of a tracked title: tv/1022 → series:1022, and the others by their TMDB id. */
export function trackedFor(id: string, library: TitleRow[], hits: DiscoverHit[], requests: Map<string, PageRequest>, taken: ReadonlySet<string> = new Set()): TrackedTitle | null {
  const spec = SPECS.find((s) => s.id === id)
  if (spec) return makeTracked(spec, hits, requests, taken)
  if (id === 'series:404') return null
  const row: Pick<TitleRow, 'titleId' | 'title' | 'year' | 'kind' | 'episodes'> =
    library.find((t) => t.titleId === id) ?? { titleId: id, title: 'Copper Archive', year: 2015, kind: id.startsWith('movie') ? 'movie' : 'series', episodes: 8 }
  return makeTracked({ id: row.titleId, title: row.title, year: row.year, tmdbId: 0, kind: row.kind, page: false, movie: 'held', seasons: row.kind === 'series' ? [{ season: 1, statuses: rep(Math.min(row.episodes || 4, 12), 'held') }] : undefined }, hits, requests)
}
