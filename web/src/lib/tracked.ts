// A tracked title's page, apart from its drawing: its address, the head's facts
// as names and values, which seasons are open, which targets can be grabbed or
// replaced and what a grab of them is confirmed with, and the words of each
// cell. Pure functions, so each is tested on its own. The statuses are the
// server's (GET /api/titles/{id}): nothing here decides one.
import { fill } from '../lib/fill'
import { causeFacts } from './causes'
import { formatCount } from '@nalet/design-system'
import type { GrabAnswer, LibraryStatus, TargetStatus, TitlePage, TrackedSeason, TrackedTarget, TrackedTitle } from './api'
import type { TitleRef } from './discover'
import { grabStateWords, grabViaWords, targetStatusWords, titleStatusWords, words } from './words'

const W = words.titlePage

/** The address of a tracked title's page: #/library/<title id>. */
export const trackedAddress = (id: string) => `#/library/${encodeURIComponent(id)}`

/**
 * The title id an address names, #/library/<title id>[?…]; null for any other address, and for the library's own.
 * A title's id may carry a colon (series:1396) and any other character a source gave it.
 */
export function parseTrackedAddress(hash: string): string | null {
  const [path] = hash.replace(/^#\/?/, '').split('?')
  const [view, id, ...rest] = path.split('/')
  if (view !== 'library' || !id || rest.length) return null
  try {
    return decodeURIComponent(id) || null
  } catch {
    return null
  }
}

/** The id acquire gives a title discover names by its TMDB id: series:<id>, movie:<id>. */
export const trackedIdOf = (ref: TitleRef) => `${ref.kind === 'movie' ? 'movie' : 'series'}:${ref.id}`

/** Where a title's page was opened from, in words: "back to missing". */
export const backLabel = (view: string) => (view === 'library' ? W.backToLibrary : fill(W.backTo, { place: view }))

// ── the head's facts ─────────────────────────────────────────────────────────

/** A fact's value, as data: the view draws each kind its own way. */
export type FactValue =
  | { type: 'status'; status: LibraryStatus }
  | { type: 'text'; text: string }
  | { type: 'count'; n: number }
  | { type: 'date'; at: string | null; day?: boolean }
  | { type: 'empty'; read: string }

export type FactRow = { id: string; name: string; value: FactValue }

const text = (t: string): FactValue => ({ type: 'text', text: t })
const count = (n: number): FactValue => ({ type: 'count', n })

/**
 * The head's facts, in the order they are read. A series': status, kind, year, runs, monitored, requested by (an admin's
 * alone), holdings asked (a date, or "unknown"), episodes, held, missing, on the way, upcoming, failed, next air date.
 * A movie's: status, kind, year, monitored, requested by (an admin's alone), holdings asked; the rest count episodes
 * and seasons, which a movie has none of. One fact each, and a count of zero is a count.
 */
export function factRows(t: TrackedTitle, admin: boolean): FactRow[] {
  const r = t.title
  const F = W.facts
  const requester = t.request?.requestedByName
  const all: FactRow[] = [
    { id: 'status', name: F.status, value: { type: 'status', status: r.status } },
    { id: 'kind', name: F.kind, value: text(W.kind[r.kind]) },
    { id: 'year', name: F.year, value: r.year > 0 ? text(String(r.year)) : { type: 'empty', read: W.noYear } },
    { id: 'runs', name: F.runs, value: r.runs ? text(W.runs[r.runs]) : { type: 'empty', read: W.noRuns } },
    { id: 'monitored', name: F.monitored, value: text(r.monitored ? W.yes : W.no) },
    ...(admin
      ? [{ id: 'requestedBy', name: F.requestedBy, value: requester ? text(requester) : ({ type: 'empty', read: W.noRequester } as FactValue) }]
      : []),
    { id: 'holdingsChecked', name: F.holdingsChecked, value: r.holdingsAt ? { type: 'date', at: r.holdingsAt } : text(W.unknown) },
    { id: 'episodes', name: F.episodes, value: count(r.episodes) },
    { id: 'held', name: F.held, value: count(r.held) },
    { id: 'missing', name: F.missing, value: count(r.missing) },
    { id: 'onTheWay', name: F.onTheWay, value: count(r.onTheWay) },
    { id: 'upcoming', name: F.upcoming, value: count(r.upcoming) },
    { id: 'failed', name: F.failed, value: count(r.failed) },
    { id: 'nextAirDate', name: F.nextAirDate, value: { type: 'date', at: r.nextAirAt, day: true } },
  ]
  return r.kind === 'movie' ? all.filter((f) => MOVIE_FACTS.includes(f.id)) : all
}

/** The facts that apply to a movie. */
const MOVIE_FACTS: readonly string[] = ['status', 'kind', 'year', 'monitored', 'requestedBy', 'holdingsChecked']

/**
 * Whether the tracked page offers "request": where a request is possible. Not where there is one (its status is in the
 * requests view, and who asked in the head's facts), not where the library holds the title, not for an account that may
 * not ask, and not for a title that holds all it tracks.
 */
export const offersRequest = (t: Pick<TrackedTitle, 'title' | 'request'>, p: Pick<TitlePage, 'request' | 'inLibrary' | 'canRequest'>): boolean =>
  !t.request && !p.request && !p.inLibrary && p.canRequest && t.title.status !== 'complete'

// ── seasons ──────────────────────────────────────────────────────────────────

export const seasonKey = (s: TrackedSeason) => String(s.season)

/** TMDB names most seasons "Season 3": a name that is just the number is none. */
export function seasonName(s: TrackedSeason): string {
  const name = s.name.trim()
  return /^season \d+$/i.test(name) ? '' : name
}

/** Whether a season has episodes to open to: one acquire has read, with some. */
export const hasEpisodes = (s: TrackedSeason) => s.read && s.episodes > 0

/**
 * The seasons that open of themselves: those with something to look at. Complete seasons, seasons not monitored, the
 * specials and seasons not read stay closed.
 */
export const opensOfItself = (s: TrackedSeason) => hasEpisodes(s) && !s.special && s.status !== 'complete' && s.status !== 'notMonitored'

/** The keys of the seasons open when the page is first drawn. */
export const openSeasonKeys = (seasons: readonly TrackedSeason[]): string[] => seasons.filter(opensOfItself).map(seasonKey)

/** A season's targets, in the order of their episodes. */
export const targetsOfSeason = (targets: readonly TrackedTarget[], season: number): TrackedTarget[] =>
  targets.filter((t) => t.season === season).sort((a, b) => (a.episode ?? 0) - (b.episode ?? 0))

// ── actions ──────────────────────────────────────────────────────────────────

/** A target a grab can take: the rows the missing view lists, wanted or failed. */
export const grabbable = (t: Pick<TrackedTarget, 'status'>) => t.status === 'missing' || t.status === 'failed'

/** A target whose file a pick can replace. */
export const replaceable = (t: Pick<TrackedTarget, 'status'>) => t.status === 'held'

/** The ids of what a grab of all that is missing takes: of the title, or of one season. */
export const missingIds = (targets: readonly TrackedTarget[], season?: number): string[] =>
  targets.filter((t) => grabbable(t) && (season === undefined || t.season === season)).map((t) => t.id)

/** More than one target is confirmed with their count. */
export const needsConfirm = (n: number) => n > 1

/** The server takes this many targets in one call. */
export const GRAB_LIMIT = 200

/** The ids in the calls the server takes, in order. */
export function chunks<T>(items: readonly T[], size = GRAB_LIMIT): T[][] {
  const out: T[][] = []
  for (let i = 0; i < items.length; i += size) out.push(items.slice(i, i + size))
  return out
}

/** The reasons a target is left out of a grab, in the order the notice names them; a reason not known is "other". */
export const SKIP_REASONS = ['inLibrary', 'onTheWay', 'awaiting', 'notFound', 'other'] as const
export type SkipReason = (typeof SKIP_REASONS)[number]
export type SkipCounts = Record<SkipReason, number>

/** What a grab came to: the targets queued, those skipped (held already, under way and so on), and those not sent. */
export type GrabOutcome = {
  queued: string[]
  skipped: number
  /** How many were skipped for each reason, summed over the calls; absent when no call said why (an older server). */
  skippedBy?: SkipCounts
  /** The ids of the calls that were not made or failed, in order. */
  notSent: string[]
  /** What the call that failed said; "" when none did. */
  error: string
}

/** One call of the server's grab: the ids it queued, how many it skipped and why. */
export type GrabCall = (ids: string[]) => Promise<GrabAnswer>

/** The reasons of one call added to what the calls before it said; a key the console does not know is "other". */
export function addSkipped(sum: SkipCounts | undefined, by: Record<string, number>): SkipCounts {
  const out: SkipCounts = sum ?? { inLibrary: 0, onTheWay: 0, awaiting: 0, notFound: 0, other: 0 }
  for (const [code, n] of Object.entries(by)) {
    if (typeof n !== 'number' || !Number.isFinite(n)) continue
    const known = (SKIP_REASONS as readonly string[]).includes(code) && code !== 'other'
    out[known ? (code as SkipReason) : 'other'] += n
  }
  return out
}

/**
 * Sends a grab in the calls the server takes. A call that fails ends it: what the calls before it queued stands, and
 * the targets of that call and of the calls after it are not sent.
 */
export async function sendGrab(call: GrabCall, ids: readonly string[], size = GRAB_LIMIT): Promise<GrabOutcome> {
  const parts = chunks(ids, size)
  const out: GrabOutcome = { queued: [], skipped: 0, notSent: [], error: '' }
  for (let i = 0; i < parts.length; i++) {
    try {
      const r = await call(parts[i])
      out.queued.push(...r.queued)
      out.skipped += r.skipped
      if (r.skippedBy) out.skippedBy = addSkipped(out.skippedBy, r.skippedBy)
    } catch (e) {
      out.notSent = parts.slice(i).flat()
      out.error = String((e as Error).message || e)
      break
    }
  }
  // where some answers said why and others did not, the rest is "other": the reasons sum to what was skipped
  if (out.skippedBy) {
    const said = SKIP_REASONS.reduce((n, r) => n + out.skippedBy![r], 0)
    if (said < out.skipped) out.skippedBy.other += out.skipped - said
  }
  return out
}

/** Whether a grab sent at least one call: what the page shows has changed. */
export const grabChanged = (o: GrabOutcome, asked: number) => o.notSent.length < asked

/** What the page says of a grab: one fact in a toast, or a banner titled by a short term with its counts. */
export type GrabNotice =
  | { kind: 'toast'; text: string }
  | { kind: 'banner'; state: 'warning' | 'error'; title: string; facts: { id: string; name: string; value: number }[]; details: string }

/**
 * All sent and none skipped: the toast "8 queued". Otherwise a banner — "grab partly queued", or "grab not queued"
 * where nothing was — with the counts queued, skipped and not sent (a zero shown as 0), then one fact for each reason
 * a target was left out whose count is above zero (in library, on the way, awaiting, not found, other), and, in its
 * details, what the failed call said.
 */
export function grabNotice(o: GrabOutcome): GrabNotice {
  const G = W.grabOutcome
  if (!o.notSent.length && !o.skipped) return { kind: 'toast', text: fill(W.toast.queued, { n: formatCount(o.queued.length) }) }
  const reasons = SKIP_REASONS.filter((r) => (o.skippedBy?.[r] ?? 0) > 0).map((r) => ({ id: r, name: G.reasons[r], value: o.skippedBy![r] }))
  return {
    kind: 'banner',
    state: o.queued.length ? 'warning' : 'error',
    title: o.queued.length ? G.partly : G.none,
    facts: [
      { id: 'queued', name: G.queued, value: o.queued.length },
      { id: 'skipped', name: G.skipped, value: o.skipped },
      { id: 'notSent', name: G.notSent, value: o.notSent.length },
      ...reasons,
    ],
    details: o.error,
  }
}

/**
 * The selection after a grab: what it was before, less the targets that were sent (those asked for that are not in
 * `notSent`). A grab takes targets out of the selection and puts none in: a repeat sends only what was not sent.
 */
export function selectionAfterGrab(before: ReadonlySet<string>, asked: readonly string[], o: GrabOutcome): Set<string> {
  const notSent = new Set(o.notSent)
  const sent = new Set(asked.filter((id) => !notSent.has(id)))
  return new Set([...before].filter((id) => !sent.has(id)))
}

/** A grab's state as the list has it: a state the list does not know is "unknown". */
export const grabStateOf = (state: string): keyof typeof grabStateWords => (state in grabStateWords && state !== 'unknown' ? (state as keyof typeof grabStateWords) : 'unknown')

/** What started a grab, in the words of the list: a value it does not know is "other". */
export const grabViaText = (via: string): string => grabViaWords[(via in grabViaWords && via !== 'other' ? via : 'other') as keyof typeof grabViaWords]

/** What a target is called in an action's name: "S04E07", or the movie. */
export function targetName(t: Pick<TrackedTarget, 'season' | 'episode'>): string {
  if (t.season == null || t.episode == null) return W.episodes.rowName.movie
  return `S${String(t.season).padStart(2, '0')}E${String(t.episode).padStart(2, '0')}`
}

// ── the cells of a target ────────────────────────────────────────────────────

/** A target's status in the words of the list. */
export const targetStatusText = (s: TargetStatus) => targetStatusWords[s]

/** A season's or a title's status in the words of the list. */
export const seasonStatusText = (s: LibraryStatus) => titleStatusWords[s]

/** A download's progress as the cell says it: "62%"; null for none. */
export const progressText = (t: Pick<TrackedTarget, 'progress'>): string | null => (t.progress == null ? null : `${t.progress}%`)

/** What the last search came to, one term of the list; null for a target never searched. */
export const resultText = (t: Pick<TrackedTarget, 'result'>): string | null => (t.result ? W.result[t.result] : null)

/** The episode's number alone: the season stands in the row above. */
export const numberText = (t: Pick<TrackedTarget, 'episode'>): string | null => (t.episode == null ? null : String(t.episode))

/** Whether a row has more to say than its columns: the server's reason, the best release, the newest grabs. */
export const hasDetails = (t: TrackedTarget) => detailItems(t).length > 0 || (t.grabs?.length ?? 0) > 0

/**
 * What a row says beyond its columns, each as a fact of its own. `searched from` is the moment the server sent, where it
 * did (an episode that counts as aired and is inside its delay): first, beside the air date column. A fact with a
 * `date` is drawn as a moment. The server's reason is the term of its code with each value as a fact of its own — the
 * term not said again where the row's status says it, nor the number of releases found where the column has it —; a
 * reason with no code (or one this list has no term for) is its sentence.
 */
export function detailItems(t: TrackedTarget): { name: string; value: string; date?: string; day?: boolean }[] {
  const cause = causeFacts(t.cause, { id: 'reason', name: W.details.reason }, [targetStatusText(t.status)], t.releases != null ? ['releasesFound'] : [])
  return [
    ...(t.searchedFrom ? [{ name: words.requests.facts.searchedFrom, value: t.searchedFrom, date: t.searchedFrom }] : []),
    ...(cause ? cause.map((f) => ({ name: f.name, value: f.value })) : t.detail ? [{ name: W.details.reason, value: t.detail }] : []),
    ...(t.bestRelease ? [{ name: W.details.bestRelease, value: t.bestRelease }] : []),
    ...(t.matchedAnew ? [{ name: words.subtitles.facts.matchedAnew, value: t.matchedAnew, date: t.matchedAnew, day: true }] : []),
    ...(t.subtitleSourceUnknown ? [{ name: words.subtitles.facts.subtitleSource, value: words.subtitles.values.unknown }] : []),
  ]
}
