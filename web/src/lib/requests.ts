// What a request row says, as values: its status, who grabs what it waits for and from where, why nothing is grabbed on
// its own, and the facts behind its details. The view draws these; nothing here is a sentence.
import type { Download, Wanted } from './api'
import { bytes, eta, health, speed } from './format'
import { formatCount, type DataTableSort } from '@nalet/design-system'
import { causeFacts } from './causes'
import { sortFrom } from './sorting'
import {
  airTimesErrorWords,
  airTimesWords,
  approvedByWords,
  grabbedWords,
  grabbedFromWords,
  heldBackWords,
  lastSearchWords,
  readErrorWords,
  releaseKindWords,
  requestStatusWords,
  titleDataWords,
  untilApprovedWords,
  waitReasonWords,
  words,
} from './words'

const W = words.requests

/** One fact of a row's details: its name, and its value as text; a date also names the moment, which the view draws in the console's date form. */
export type Fact = { id: string; name: string; value: string; date?: string; time?: boolean; day?: boolean }

/** A request's status as the list has it: a status the list does not know is "unknown". */
export function requestStatusOf(status: string): keyof typeof requestStatusWords {
  return status in requestStatusWords && status !== 'unknown' ? (status as keyof typeof requestStatusWords) : 'unknown'
}

/** The two statuses that wait for an admin: awaiting (approval) and failed. The one rule; the navigation's number and the tabs of the requests view read it. */
export const ADMIN_STATUSES = ['awaiting', 'failed'] as const

/** Whether a request waits for an admin: its status, as the list shows it, is awaiting (approval) or failed. */
export const waitsForAdmin = (w: Wanted): boolean => (ADMIN_STATUSES as readonly string[]).includes(requestStatusOf(w.status))

/** The tabs of the requests view, in their order. */
export const REQUEST_TABS = ['all', 'awaiting', 'failed', 'open', 'fulfilled'] as const
export type RequestTab = (typeof REQUEST_TABS)[number]

/** The statuses the status filter offers: the fixed list of request statuses. */
export const REQUEST_FACETS = Object.keys(requestStatusWords) as (keyof typeof requestStatusWords)[]

/** The one tab a request belongs to besides "all": awaiting, failed, fulfilled, declined (in no tab of its own), or open (every other status, one the list has no word for too). */
export function tabOf(w: Wanted): Exclude<RequestTab, 'all'> | 'declined' {
  const s = requestStatusOf(w.status)
  return s === 'awaiting' || s === 'failed' || s === 'fulfilled' || s === 'declined' ? s : 'open'
}

/** How many requests each tab holds; zero where none. */
export function tabCounts(rows: Wanted[]): Record<RequestTab, number> {
  const out: Record<RequestTab, number> = { awaiting: 0, failed: 0, open: 0, fulfilled: 0, all: rows.length }
  for (const w of rows) {
    const t = tabOf(w)
    if (t !== 'declined') out[t]++
  }
  return out
}

/** The tab the view opens on: for an admin the first of the statuses that wait for an admin that has requests, else "all". */
export function openingTab(rows: Wanted[], admin: boolean): RequestTab {
  if (!admin) return 'all'
  const counts = tabCounts(rows)
  return ADMIN_STATUSES.find((t) => counts[t] > 0) ?? 'all'
}

/** The tabs that carry the attention look: for an admin, awaiting and failed while they hold requests; for anyone else none. */
export const attentionOf = (tab: RequestTab, counts: Record<RequestTab, number>, admin: boolean): 'warning' | 'error' | undefined =>
  admin && counts[tab] > 0 ? (tab === 'awaiting' ? 'warning' : tab === 'failed' ? 'error' : undefined) : undefined

/** The columns the list sorts by: its title, its date and its status. */
export const REQUEST_SORT_COLUMNS = ['title', 'requested', 'status'] as const

/** What the view keeps of its place: the tab, the search, the status filter and the order (none: the list as it comes). */
export type RequestsView = { tab: RequestTab | null; q: string; status: string; sort: DataTableSort | null }

/** The place as a history entry kept it: what it does not hold or holds wrongly is the view's start (no tab yet: it opens on its rule; no order). */
export function requestsViewFrom(saved: Record<string, unknown> | undefined): RequestsView {
  const o = saved ?? {}
  return {
    tab: (REQUEST_TABS as readonly unknown[]).includes(o.tab) ? (o.tab as RequestTab) : null,
    q: typeof o.q === 'string' ? o.q : '',
    status: (REQUEST_FACETS as readonly unknown[]).includes(o.status) ? (o.status as string) : '',
    sort: sortFrom(o.sort, REQUEST_SORT_COLUMNS),
  }
}

/** The requests of a tab that the search (title, year, and for an admin who asked, the columns the table shows) and the status filter keep. */
export function filterRequests(rows: Wanted[], tab: RequestTab, q: string, status: string, admin: boolean): Wanted[] {
  const needle = q.trim().toLowerCase()
  return rows.filter(
    (w) =>
      (tab === 'all' || tabOf(w) === tab) &&
      (!status || requestStatusOf(w.status) === status) &&
      (!needle || [w.title, w.year ? String(w.year) : '', admin ? (w.requestedByName ?? '') : ''].some((v) => v.toLowerCase().includes(needle))),
  )
}

/** The number the navigation shows beside the requests: those that wait for an admin, and only for an admin; none for zero. */
export const requestsNeedingAdmin = (rows: Wanted[], admin: boolean): number | undefined => {
  const n = admin ? rows.filter(waitsForAdmin).length : 0
  return n > 0 ? n : undefined
}

/**
 * What of a request the facts of its details read: the list's row (Wanted) has all of it, and so has the request of a
 * title's page (PageRequest).
 */
export type RequestLike = Pick<
  Wanted,
  'status' | 'detail' | 'cause' | 'approval' | 'decidedBy' | 'ruleName' | 'wait' | 'progress' | 'exactAirTimes' | 'searchedFrom' | 'searchAhead' | 'autoGrab' | 'requestedVia'
>

/** A request that follows a series: grabbed episode by episode, never as a whole. */
export const followsSeries = (w: Wanted) => w.progress?.kind === 'series'

/**
 * Whether what the request waits for is still to be grabbed: it follows its title, is not fulfilled, and is neither
 * declined nor awaiting an admin's approval (nothing of that is searched or grabbed until it is decided).
 */
const open = (w: RequestLike) => !!w.progress && w.status !== 'fulfilled' && w.approval !== 'declined' && w.approval !== 'awaiting'

/** A movie TMDB dates in cinemas only is never grabbed on its own. */
const cinemaOnly = (w: RequestLike) => w.progress?.movie?.releaseKind === 'theatrical'

/** Whether the movie's grab is waiting for its date, searched, or failed: the states in which it is grabbed at all. */
const movieGrabbable = (w: RequestLike) => w.status === 'waiting' || w.status === 'pending' || w.status === 'failed'

/**
 * Who grabs what the request waits for: on its own as the server says (autoGrab), else an admin. Nothing for a request
 * that is fulfilled, declined or awaiting approval, and nothing for a movie that is on the way already.
 */
export function grabbedOf(w: RequestLike): keyof typeof grabbedWords | null {
  if (!open(w)) return null
  if (w.progress!.kind === 'series') return w.autoGrab ? 'own' : 'admin'
  if (!movieGrabbable(w)) return null
  return w.autoGrab && !cinemaOnly(w) ? 'own' : 'admin'
}

/** Of a series grabbed on its own: the new episodes alone, or every episode that aired already as well. */
export function fromOf(w: Wanted): keyof typeof grabbedFromWords | null {
  if (grabbedOf(w) !== 'own' || w.progress!.kind !== 'series') return null
  return w.autoGrabAired ? 'all' : 'new'
}

/** Why nothing of it is grabbed on its own, one term of the list; nothing where something is, or nothing is asked of it. */
export function heldBackOf(w: RequestLike): keyof typeof heldBackWords | null {
  if (!open(w) || grabbedOf(w) !== 'admin') return null
  if (w.progress!.kind === 'movie') return cinemaOnly(w) ? 'cinema' : w.autoGrab ? null : 'off'
  return w.progress!.handsOff ? 'unnumbered' : 'off'
}

/** The row's progress in per cent: that of its downloads under way (downloadsPercent), else a series' share held; nothing for a movie not downloading. */
export function progressOf(w: Wanted, downloadsPct: number | null): number | null {
  if (downloadsPct != null) return Math.max(0, Math.min(100, Math.round(downloadsPct)))
  const p = w.progress
  if (p?.kind === 'series' && p.episodes > 0) return Math.round((p.held / p.episodes) * 100)
  return null
}

/** What a download's numbers are, as facts: the size, the speed, what is left, the people it comes from. */
export function telemetryFacts(d: Download): Fact[] {
  const N = words.downloads.facts
  const items: Fact[] = []
  if (d.bytesTotal) items.push({ id: 'done', name: N.done, value: bytes(d.bytesDone) || '0 B' }, { id: 'size', name: N.size, value: bytes(d.bytesTotal) })
  if (speed(d.speedBps)) items.push({ id: 'speed', name: N.speed, value: speed(d.speedBps) })
  if (eta(d.etaSec)) items.push({ id: 'left', name: N.left, value: eta(d.etaSec) })
  if (d.seeders != null) items.push({ id: 'seeders', name: N.seeders, value: formatCount(d.seeders) })
  else if (health(d.health)) items.push({ id: 'health', name: N.health, value: health(d.health) })
  if (d.nativeState) items.push({ id: 'clientState', name: N.clientState, value: d.nativeState })
  return items
}

type Progress = NonNullable<Wanted['progress']>
type Target = NonNullable<Progress['movie']>

/** The prefix of `decidedBy` on a request a rule approved (store.RuleDecider). */
const RULE_DECIDER = 'rule:'

/**
 * A fact that is a date: its value is the moment, which the view draws in the console's date form (with the time of
 * day where it is 'time'). A 'day' is a day with no time of day (a release day), drawn as that day in every zone.
 */
const dateFact = (id: string, name: string, at: string, kind?: 'time' | 'day'): Fact => ({ id, name, value: at, date: at, ...(kind === 'time' ? { time: true } : kind === 'day' ? { day: true } : {}) })

/** The term of a code in a fixed list: the list's word, `other` for a code it has none for. */
const termOf = <T extends Record<string, string>>(list: T, code: string): string => (Object.hasOwn(list, code) ? list[code] : list.other)

/**
 * The facts of a title's data that is not read: being read, or the last read failed with its cause (a term of the
 * list; the other system's own text where the server sent it, which is an admin's alone) and the day of the next read,
 * where the cause names a dated one (notRead).
 */
function titleDataFacts(p: Progress, failed: boolean): Fact[] {
  const F = W.facts
  if (!failed) return [{ id: 'titleData', name: F.titleData, value: titleDataWords.reading }]
  const e = p.readError
  return [
    { id: 'titleData', name: F.titleData, value: titleDataWords.failed },
    ...(e ? [{ id: 'readError', name: F.readError, value: termOf(readErrorWords, e.code) }] : []),
    ...(e?.text ? [{ id: 'readErrorText', name: F.readErrorText, value: e.text }] : []),
    ...(p.inventoryRetryAt ? [dateFact('readAgain', F.readAgain, p.inventoryRetryAt)] : []),
  ]
}

/**
 * Why a request waits for an admin: the term of its code, then the values the code shows, each only where the server
 * sent it. A series' own number of seasons is the fact `seasons`, which the row says itself where it knows it
 * (requestFacts adds it where it does not).
 */
function waitFacts(wait: NonNullable<RequestLike['wait']>): Fact[] {
  const F = W.facts
  const out: Fact[] = [{ id: 'waitReason', name: F.waitingWhy, value: termOf(waitReasonWords, wait.code) }]
  if (wait.code === 'seasonsOverRule' && wait.seasonsAllowed) out.push({ id: 'seasonsAllowed', name: F.seasonsAllowed, value: formatCount(wait.seasonsAllowed) })
  if (wait.code === 'weeklyLimit' && wait.weeklyLimit) out.push({ id: 'weeklyLimit', name: F.weeklyLimit, value: formatCount(wait.weeklyLimit) })
  if (wait.code === 'releasesOverRule') {
    // the rule's number of MB, as the settings take it: the count, then the unit
    if (wait.sizeAllowedMb) out.push({ id: 'sizeAllowed', name: F.sizeAllowed, value: `${formatCount(wait.sizeAllowedMb)} ${W.units.megabytes}` })
    if (wait.qualityAllowed) out.push({ id: 'qualityAllowed', name: F.qualityAllowed, value: wait.qualityAllowed })
  }
  if (wait.code === 'heldHidden' && wait.library) out.push({ id: 'library', name: F.library, value: wait.library })
  if ((wait.code === 'other' || !Object.hasOwn(waitReasonWords, wait.code)) && wait.text) out.push({ id: 'waitReasonText', name: F.waitReasonText, value: wait.text })
  return out
}

/** Why the last read of a series' air times failed: the term of its code, the other series' name where the cause is that, and the other system's own text where the server sent it (an admin's alone). */
function airTimesErrorFacts(e: NonNullable<Progress['airTimesError']>): Fact[] {
  const F = W.facts
  return [
    { id: 'airTimesError', name: F.airTimesError, value: termOf(airTimesErrorWords, e.code) },
    ...(e.matchedSeries ? [{ id: 'matchedSeries', name: F.matchedSeries, value: e.matchedSeries }] : []),
    ...(e.text ? [{ id: 'airTimesErrorText', name: F.airTimesErrorText, value: e.text }] : []),
  ]
}

/**
 * When and how a requested movie comes out (releaseWords): in cinemas only (`cinema release` with the day, `home release`
 * with no date), or to watch at home (`home release` with the day, and `release kind` where it is known); with no dated
 * release `home release` has no date. The one function of a request's details and of a title's page.
 */
export function releaseFacts(t: Pick<Target, 'airDate' | 'releaseKind'>): Fact[] {
  const F = W.facts
  const home = words.titlePage.box.homeRelease
  if (!t.airDate) return [{ id: 'homeRelease', name: home, value: words.titlePage.noDate }]
  if (t.releaseKind === 'theatrical') {
    return [dateFact('cinemaRelease', F.cinemaRelease, t.airDate, 'day'), { id: 'homeRelease', name: home, value: words.titlePage.noDate }]
  }
  const kind = t.releaseKind && Object.hasOwn(releaseKindWords, t.releaseKind) ? releaseKindWords[t.releaseKind as keyof typeof releaseKindWords] : ''
  return [dateFact('homeRelease', home, t.airDate, 'day'), ...(kind ? [{ id: 'releaseKind', name: F.releaseKind, value: kind }] : [])]
}

/** What the last search of a movie came to, one term of the list (movieState: found, none, error, seen; else not searched yet). */
const lastSearchOf = (t: Target): keyof typeof lastSearchWords =>
  t.searchOutcome === 'found' || t.searchOutcome === 'none' || t.searchOutcome === 'error' || t.searchOutcome === 'seen' ? t.searchOutcome : 'notSearched'

/**
 * What a movie's target, or a request that follows no title, says of why it is as it is, as facts: the term of its code
 * (not said again where the row's status says it) with each value as a fact of its own; the server's sentence where there
 * is no code, or one this list has no term for. `id` and `name` are the place's own for the reason.
 */
function reasonFacts(t: Pick<Target, 'cause' | 'detail'>, w: RequestLike, id: string, name: string): Fact[] {
  const facts = causeFacts(t.cause, { id, name }, [requestStatusWords[requestStatusOf(w.status)]])
  if (facts) return facts
  return t.detail ? [{ id, name, value: t.detail }] : []
}

/**
 * What a request row says beyond its columns, each as a fact. A request that follows a title says what the server
 * knows of it as typed fields, in the order: why or by whom (the reason of a failure, the note of a movie on the way,
 * the rule that approved it), why it waits, what is known of the title's data, where an admin's request came from and
 * why it is not grabbed on its own, a series' counts and air times, a movie's dates and search, what the catalog has
 * not said, and the numbers of its download. The server's own sentence (`detail`) is not shown for it: the conditions
 * are those that build it (internal/app/follow.go). A request that follows no title shows its `cause` as a movie's target
 * does, and `detail` as it is where it has none.
 */
export function requestFacts(w: RequestLike, admin: boolean, d?: Download): Fact[] {
  const F = W.facts
  const p = w.progress
  const items: Fact[] = []
  if (!p) {
    // a request that follows no title: why it is as it is, in the details alone
    items.push(...(w.status === 'failed' ? reasonFacts(w, w, 'reason', F.reason) : reasonFacts(w, w, 'note', F.note)))
    if (admin && w.requestedVia) items.push({ id: 'via', name: F.via, value: w.requestedVia })
    if (d) items.push(...telemetryFacts(d))
    return items
  }
  const t = p.movie
  const lead: Fact[] = [] // (1)
  const approval: Fact[] = [] // (2) and (3)
  const data: Fact[] = [] // (4)
  const series: Fact[] = [] // (6), after the counts
  const movieFacts: Fact[] = [] // (7)
  const holdings: Fact[] = [] // (8)
  let runs: Fact | undefined
  const unknownHoldings: Fact = { id: 'holdingsAsked', name: words.titlePage.facts.holdingsChecked, value: words.titlePage.unknown }

  // approvalState: a declined request says nothing more; one a rule approved says which rule, unless it is fulfilled;
  // one awaiting approval says why it waits and what happens until then, unless it is fulfilled
  const declined = w.approval === 'declined'
  const byRule = w.approval === 'approved' && !!w.decidedBy?.startsWith(RULE_DECIDER)
  const waiting = w.approval === 'awaiting' && w.status !== 'fulfilled'
  // whether requestState / movieState speak: not for a declined request, nor for one awaiting approval of a title the request created (it says what is known of it instead)
  const stateSpeaks = !declined && !(waiting && p.fromRequest)
  if (byRule && !declined && w.status !== 'fulfilled') {
    approval.push({ id: 'approvedBy', name: F.approvedBy, value: w.ruleName || approvedByWords.rule })
  }
  if (waiting) {
    if (w.wait) approval.push(...waitFacts(w.wait))
    approval.push({ id: 'untilApproved', name: F.untilApproved, value: p.fromRequest ? untilApprovedWords.notSearched : untilApprovedWords.trackedBefore })
    if (p.fromRequest) {
      // approvalState, what is known of the title: its data not read, being read, a series' seasons, a movie's release
      if (p.readError && (!p.inventoryAt || p.readDated)) data.push(...titleDataFacts(p, true))
      else if (!p.inventoryAt) data.push(...titleDataFacts(p, false))
      else if (p.kind === 'series') approval.push({ id: 'seasons', name: words.titlePage.page.seasons, value: formatCount(p.seasons ?? 0) })
      else if (t?.airDate) movieFacts.push(...releaseFacts(t))
    }
    // too many seasons: `seasons` stands directly before `seasons allowed`, once. The row's own fact moves there; where the
    // row says none, the wait's number is it
    if (w.wait?.code === 'seasonsOverRule') {
      const at = approval.findIndex((f) => f.id === 'seasonsAllowed')
      const own = approval.findIndex((f) => f.id === 'seasons')
      if (at >= 0 && own >= 0) {
        const [moved] = approval.splice(own, 1)
        approval.splice(approval.findIndex((f) => f.id === 'seasonsAllowed'), 0, moved)
      } else if (at >= 0 && w.wait.seasons != null) {
        approval.splice(at, 0, { id: 'seasons', name: words.titlePage.page.seasons, value: formatCount(w.wait.seasons) })
      } else if (at < 0 && w.wait.seasons != null && own < 0) {
        approval.splice(1, 0, { id: 'seasons', name: words.titlePage.page.seasons, value: formatCount(w.wait.seasons) })
      }
    }
  }

  if (stateSpeaks && p.kind === 'series') {
    // requestState, a series
    if (p.readError && (p.episodes === 0 || p.readDated)) data.push(...titleDataFacts(p, true))
    else if (!p.inventoryAt || (p.episodes === 0 && (p.seasons ?? 0) > 0 && !p.episodesRead)) data.push(...titleDataFacts(p, false))
    else {
      runs = { id: 'runs', name: words.titlePage.facts.runs, value: p.running ? words.titlePage.runs.running : words.titlePage.runs.ended }
      const fulfilled = !p.running && p.held === p.episodes && p.episodes > 0
      if (p.episodes > 0 && !fulfilled) {
        if (!p.holdingsKnown) holdings.push(unknownHoldings)
        if (!p.handsOff && w.exactAirTimes && !p.airTimesRead && p.missing + p.unaired > 0) {
          series.push({ id: 'airTimes', name: F.airTimes, value: airTimesWords.notRead })
          if (p.airTimesError) series.push(...airTimesErrorFacts(p.airTimesError))
        } else if (!p.handsOff && w.exactAirTimes && (p.airTimeHolds ?? 0) > 0) {
          series.push({ id: 'heldForAirTime', name: F.heldForAirTime, value: formatCount(p.airTimeHolds ?? 0) })
        }
      }
    }
  }

  if (stateSpeaks && p.kind === 'movie') {
    // movieState
    if (!t) data.push(...titleDataFacts(p, !!p.readError))
    else if (t.state === 'held') {
      // in the library: the status says it
    } else if (t.state === 'grabbed' || t.state === 'downloaded' || t.state === 'waiting') {
      lead.push(...reasonFacts(t, w, 'note', F.note))
    } else if (t.state === 'failed') {
      // the target's own text is the row's reason only where the row failed; on any other row it is a note
      lead.push(...reasonFacts(t, w, w.status === 'failed' ? 'reason' : 'note', w.status === 'failed' ? F.reason : F.note))
    } else if (t.releasePending) {
      movieFacts.push(...releaseFacts({ ...t, airDate: undefined }))
    } else {
      const from = w.searchedFrom
      movieFacts.push(...releaseFacts(t))
      // whether the search start is still ahead is the server's word at the read (searchAhead), not the browser's clock
      if (from && w.searchAhead) {
        movieFacts.push(dateFact('searchedFrom', F.searchedFrom, from, 'time'))
      } else {
        if (from && t.releaseKind === 'theatrical') movieFacts.push(dateFact('searchedFrom', F.searchedFrom, from, 'time'))
        movieFacts.push({ id: 'lastSearch', name: words.titlePage.episodes.columns.lastSearch, value: lastSearchWords[lastSearchOf(t)] })
        if (!p.holdingsKnown) holdings.push(unknownHoldings)
      }
    }
  }

  items.push(...lead, ...approval, ...data)
  if (admin && w.requestedVia) items.push({ id: 'via', name: F.via, value: w.requestedVia })
  const held = heldBackOf(w)
  if (held) items.push({ id: 'heldBack', name: F.heldBack, value: heldBackWords[held] })
  if (p.kind === 'series') {
    if (runs) items.push(runs)
    // the counts are known only where the series has episodes (as the title's page has it): none is "0" of an unread title
    if (p.episodes > 0) {
      items.push({ id: 'episodes', name: F.episodes, value: formatCount(p.episodes) })
      items.push({ id: 'held', name: F.held, value: formatCount(p.held) })
      items.push({ id: 'onTheWay', name: F.onTheWay, value: formatCount(p.onTheWay) })
      items.push({ id: 'missing', name: F.missing, value: formatCount(p.missing) })
      items.push({ id: 'upcoming', name: F.upcoming, value: formatCount(p.unaired) })
      items.push({ id: 'failedGrabs', name: F.failedGrabs, value: formatCount(p.failed) })
    }
    if (p.next) {
      items.push({ id: 'nextEpisode', name: F.nextEpisode, value: `S${String(p.next.season).padStart(2, '0')}E${String(p.next.episode).padStart(2, '0')}` })
      items.push(dateFact('nextAir', F.nextAir, p.next.airDate, 'day'))
      if (p.next.searchedFrom) items.push(dateFact('searchedFrom', F.searchedFrom, p.next.searchedFrom, 'time'))
    }
  }
  items.push(...series, ...movieFacts, ...holdings)
  if (d) items.push(...telemetryFacts(d))
  return items
}

/** Whether a row has anything to open. */
export const hasRequestDetails = (w: RequestLike, admin: boolean, d?: Download) => requestFacts(w, admin, d).length > 0
