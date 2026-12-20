// Missing: what we want and do not have, and what is being done about it — a
// worklist.
//
// Every row is an aired, monitored episode or movie that the library does not
// hold — of a title whose holdings acquire knows. A title whose holdings are
// unknown (never asked of the catalog, or a catalog that cannot answer) has no
// rows here: nothing says its episodes are not on disk. One banner says
// how many titles that leaves out, and why, in words; the catalog's own wording
// and the item id are behind its "details". The titles themselves are one tab
// away ("can't be checked").
//
// Three deliberate choices, all about not lying by omission:
//   * rows in search backoff, and rows whose grab failed, are SHOWN and say
//     why. A backlog that hides everything currently failing looks healthy
//     while being stuck — failures get their own tab, "needs attention".
//   * a row a grab is under way for stays until the library holds it, saying
//     where the grab is: queued, grabbed, downloaded, waiting for the catalog.
//   * a title with no id an indexer accepts says so on its row, so a row that
//     can only be searched as text does not look like an ordinary miss.
//
// The worklist groups rows by series and season (movies in a group of their
// own), filters them with the tabs, a search and two facets, and grows a
// hundred rows at a time. An admin grabs from here: per row (one action menu:
// pick a release, grab now), per group (grab all), and for a selection — the
// one emphasized action, "grab 8 selected". Grabs are queued and done one at a
// time; a toast says what was queued, the rows follow.
import { fill } from '../lib/fill'
import { causeFacts } from '../lib/causes'
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import {
  ActionMenu,
  Banner,
  Button,
  DataTable,
  EmptyState,
  Facts,
  FilterBar,
  IdentifierCell,
  Modal,
  STATE_SEVERITY,
  SelectionToolbar,
  StatusCell,
  Worklist,
  defineStates,
  formatCount,
  toast,
  type DataTableColumn,
  type DataTableGroup,
  type DataTableSort,
  type FilterTab,
  type StateSpec,
} from '@nalet/design-system'
import { Download, RefreshCw } from 'lucide-react'
import type { Api, Counts, HoldingsSummary, MissingAnswer, MissingRow, SeriesRow } from '../lib/api'
import { DatedFacts, DateOrEmpty, Empty, TitleLink } from '../components/Bits'
import { HoldingList } from '../components/States'
import { GrabBanner } from '../components/GrabBanner'
import { ReleasePicker } from '../components/ReleasePicker'
import { grabChanged, grabNotice, needsConfirm, selectionAfterGrab, sendGrab, type GrabNotice } from '../lib/tracked'
import { sortFilter } from '../lib/sorting'
import { keptOf, useKeepView, useRestorePlace } from '../lib/viewstate'
import { targetStatusWords, titleStatusWords, words } from '../lib/words'

const W = words.missing

// The worklist groups, counts and filters in the browser, so it asks for the
// whole backlog — the server's ceiling for one answer (intParam caps it at
// 5000). Past that the header says the list holds only the newest.
const LIMIT = 5000
const PAGE = 100
const DAY = 86_400_000

/**
 * The table widths at and below which its low columns, and its medium ones, move under the row header. They are set from
 * what the table measures it needs, with the longest values the harness holds and a title keeping 7rem: a box of 805
 * shows every column and a box of 611 all but the low ones, with nothing wider than the box (swept box by box in the
 * harness and at each page width: the page's own box of 614 at a 720 px window needs 627 as its rows are drawn).
 */
export const POPIN = { low: 804, medium: 610 } as const

type Tab = 'missing' | 'way' | 'attention' | 'unaired' | 'unknown'
const TABS: readonly Tab[] = ['missing', 'way', 'attention', 'unaired', 'unknown']
const KINDS = ['', 'series', 'movie'] as const
const AIRED = ['', 'week', 'month', 'older'] as const

/** What the view keeps for the way back from a title's page: its tab, search, facets and sort. */
export type MissingView = { tab: Tab; q: string; kind: string; aired: string; sort: DataTableSort | null }

export const DEFAULT_VIEW: MissingView = { tab: 'missing', q: '', kind: '', aired: '', sort: { columnId: 'aired', direction: 'descending' } }

/** The view's state from what a history entry kept of it; what is not known is the default. */
export function viewFrom(saved: Record<string, unknown> | undefined): MissingView {
  const o = saved ?? {}
  const sort = o.sort as { columnId?: unknown; direction?: unknown } | null | undefined
  return {
    tab: TABS.includes(o.tab as Tab) ? (o.tab as Tab) : DEFAULT_VIEW.tab,
    q: typeof o.q === 'string' ? o.q : DEFAULT_VIEW.q,
    kind: (KINDS as readonly unknown[]).includes(o.kind) ? (o.kind as string) : DEFAULT_VIEW.kind,
    aired: (AIRED as readonly unknown[]).includes(o.aired) ? (o.aired as string) : DEFAULT_VIEW.aired,
    sort:
      o.sort === null
        ? null
        : sort && typeof sort.columnId === 'string' && (sort.direction === 'ascending' || sort.direction === 'descending')
          ? { columnId: sort.columnId, direction: sort.direction }
          : DEFAULT_VIEW.sort,
  }
}

function coords(r: MissingRow) {
  if (r.season == null || r.episode == null) return words.library.kind.movie
  return `S${String(r.season).padStart(2, '0')}E${String(r.episode).padStart(2, '0')}`
}

/** How a row is named on its own: "The Quiet Harbour S04E07", or the movie's title. */
const rowName = (r: MissingRow) => (r.kind === 'movie' ? r.title : `${r.title} ${coords(r)}`)

const grabbable = (r: MissingRow) => (r.state === 'wanted' || r.state === 'failed') && !r.grabQueued

// The status vocabulary of a missing row, written once. A grab asked for in
// this view (grabQueued) reads as on the way, like one the worker has taken.
const STATES = defineStates({
  missing: { state: 'neutral', text: titleStatusWords.missing },
  way: { state: 'information', text: titleStatusWords.onTheWay },
  attention: { state: 'error', text: W.needsAttention },
  held: { state: 'success', text: targetStatusWords.held },
})

function statusOf(r: MissingRow): StateSpec {
  if (r.grabQueued) return STATES.way
  switch (r.state) {
    case 'grabbed':
    case 'downloaded':
    case 'waiting':
      return STATES.way
    case 'failed':
      return STATES.attention
    case 'held':
      return STATES.held
  }
  return STATES.missing
}

const onItsWay = (r: MissingRow) => statusOf(r) === STATES.way

/** Where a grab stands, one word: a row with no grab under way has none. */
export function grabOf(r: MissingRow): string | null {
  if (r.grabQueued) return W.grab.queued
  switch (r.state) {
    case 'grabbed':
    case 'downloaded':
    case 'waiting':
    case 'failed':
      return W.grab[r.state]
  }
  return null
}

/**
 * What the last search came to, one term of the list, for every row whatever its grab shows; nothing for a row not
 * searched (the table draws the empty mark, read "not searched").
 */
export function searchOf(r: MissingRow): string | null {
  switch (r.searchOutcome) {
    case 'found':
    case 'none':
    case 'error':
    case 'seen':
      return W.search[r.searchOutcome]
  }
  return null
}

/** When the sweep looks again: only after a search that found nothing or failed. */
export const searchAgainAt = (r: MissingRow) => (r.searchOutcome === 'none' || r.searchOutcome === 'error' ? r.backoffUntil : null)

/** Whether a row has more to say than its columns: the worker's reason, the source's own words, a title searched as text only. */
export const hasDetails = (r: MissingRow) => detailItems(r).length > 0

/**
 * What a row says beyond its columns, each as a fact of its own. `searched from` is the moment the server sent, where it
 * did (an aired episode inside its delay): first, beside the air date column. A fact with a `date` is drawn as a moment.
 * The server's reason is the term of its code with each value as a fact of its own — the term not said again where the
 * row's status or its grab says it already —; a reason with no code (or one this list has no term for) is its sentence.
 * The search note holds the count of releases the last search found: a row with a note shows the count once, as the note.
 */
export function detailItems(r: MissingRow): { name: string; value: string; date?: string }[] {
  const cause = causeFacts(r.cause, { id: 'reason', name: W.details.reason }, [statusOf(r).text, grabOf(r)], r.searchDetail ? ['releasesFound'] : [])
  return [
    ...(r.searchedFrom ? [{ name: words.requests.facts.searchedFrom, value: r.searchedFrom, date: r.searchedFrom }] : []),
    ...(cause ? cause.map((f) => ({ name: f.name, value: f.value, ...(f.date ? { date: f.date } : {}) })) : r.detail ? [{ name: W.details.reason, value: r.detail }] : []),
    ...(r.searchDetail ? [{ name: W.details.searchNote, value: r.searchDetail }] : []),
    ...(!r.searchable ? [{ name: W.details.searchBy, value: W.searchByText }] : []),
  ]
}

const detailsOf = (r: MissingRow): ReactNode => <DatedFacts items={detailItems(r)} read={W.noDate} />

/** A group's name alone, the table writes its count beside it: "The Quiet Harbour S04", or the movies. */
export function groupName(rows: MissingRow[], key: string): string {
  const first = rows[0]
  return key === 'movies' ? W.groupMovies : `${first.title} S${String(first.season ?? 0).padStart(2, '0')}`
}

function airedBucket(r: MissingRow): '' | 'week' | 'month' | 'older' {
  if (!r.airDate) return ''
  const days = (Date.now() - new Date(r.airDate).getTime()) / DAY
  return days <= 7 ? 'week' : days <= 30 ? 'month' : 'older'
}

/** A series and season, or the movies: the worklist's groups. */
export const groupOf = (r: MissingRow) => (r.kind === 'movie' ? 'movies' : `${r.titleId}:${r.season ?? 0}`)

/**
 * Why the catalog cannot say what the library holds, in words. The catalog's
 * own sentence (with the item id) goes into the banner's details.
 */
function holdingsReason(reason: string | undefined, one = false): string {
  const r = (reason ?? '').toLowerCase()
  const H = W.holdings
  const them = one ? H.it : H.them
  if (!r) return one ? H.notAskedOne : H.notAskedMany
  if (r.includes('without an identity')) return fill(H.withoutIdentity, { them: them })
  if (r.includes('does not answer holdings')) return H.noIdentityAnswer
  if (r.includes('refused')) return H.refused
  if (/http \d{3}|could not be read|unreachable|timeout|deadline/.test(r)) return H.noAnswer
  return fill(H.cannotSay, { them: them })
}

/** What is grabbed on its own, as the search and grab settings say: the header's facts. */
type Policy = Pick<MissingAnswer, 'autoGrab' | 'autoGrabNew' | 'newWithinDays' | 'airDelayHours' | 'airTimes' | 'airDelayAfterAirstampMinutes'>

const unit = (n: number, one: string, many: string) => `${formatCount(n)} ${n === 1 ? one : many}`

/** One fact over the list: a name and a value, which is text, a date or nothing. */
export type HeaderFact = { id: string; name: string; value: { text: string } | { date: string | null } }

/**
 * What is grabbed on its own, each a name and a value: what (everything, the new and the requested, nothing), where it
 * is the new, how recently an episode aired to be new, what the wait counts from (the broadcast's end, or the air date)
 * and how long it is. Where nothing is grabbed on its own, nothing else is said: none of the rest applies.
 */
export function policyFacts(p: Policy): HeaderFact[] {
  const P = W.policy
  const mode = p.autoGrab ? 'all' : p.autoGrabNew ? 'new' : 'none'
  const out: HeaderFact[] = [{ id: 'mode', name: P.names.mode, value: { text: P.mode[mode] } }]
  if (mode === 'none') return out
  if (mode === 'new') out.push({ id: 'newWithin', name: P.names.newWithin, value: { text: unit(p.newWithinDays || 14, P.day, P.days) } })
  const hours = p.airDelayHours ?? 0
  if (p.airTimes === 'off') {
    out.push({ id: 'after', name: P.names.after, value: { text: P.after.airDate } }, { id: 'delay', name: P.names.delay, value: { text: unit(hours, P.hour, P.hours) } })
  } else {
    out.push(
      { id: 'after', name: P.names.after, value: { text: P.after.broadcastEnd } },
      { id: 'delay', name: P.names.delay, value: { text: unit(p.airDelayAfterAirstampMinutes ?? 0, P.minute, P.minutes) } },
      { id: 'delayByDate', name: P.names.delayByDate, value: { text: unit(hours, P.hour, P.hours) } },
    )
  }
  return out
}

/**
 * The facts over the list, in the order they are read: what the library holds and what is tracked, when the catalog was
 * last asked, how much of the backlog the list holds where it holds a part, and what is grabbed on its own.
 */
export function headerFacts(counts: Counts | null, holdings: HoldingsSummary | null, shownRows: number, policy: Policy | null): HeaderFact[] {
  const H = W.header
  const out: HeaderFact[] = []
  if (counts) {
    out.push(
      { id: 'held', name: H.held, value: { text: formatCount(counts.held) } },
      { id: 'series', name: H.series, value: { text: formatCount(counts.series) } },
      { id: 'movies', name: H.movies, value: { text: formatCount(counts.movies) } },
    )
  }
  if (holdings?.lastAt) out.push({ id: 'holdingsAsked', name: H.holdingsAsked, value: { date: holdings.lastAt } })
  if (counts && shownRows < counts.missing) out.push({ id: 'listed', name: H.listed, value: { text: fill(words.library.resultCount, { shown: formatCount(shownRows), total: formatCount(counts.missing) }) } })
  if (policy) out.push(...policyFacts(policy))
  return out
}

/** "8 episodes queued", "2 movies queued", "8 episodes and 2 movies queued". */
function queuedLabel(rows: MissingRow[]): string {
  const movies = rows.filter((r) => r.kind === 'movie').length
  const episodes = rows.length - movies
  const part = (n: number, one: string, many: string) => `${formatCount(n)} ${n === 1 ? one : many}`
  const Q = W.queued
  const E = part(episodes, Q.episode, words.titlePage.sections.episodes)
  const M = part(movies, words.library.kind.movie, words.library.tabs.movies)
  if (movies && episodes) return fill(Q.both, { episodes: E, movies: M })
  if (movies) return fill(Q.one, { what: M })
  return fill(Q.one, { what: E })
}

export function Missing({ api, admin, tick }: { api: Api; admin: boolean; tick: number }) {
  const [rows, setRows] = useState<MissingRow[]>([])
  const [counts, setCounts] = useState<Counts | null>(null)
  const [holdings, setHoldings] = useState<HoldingsSummary | null>(null)
  const [policy, setPolicy] = useState<Policy | null>(null)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [busy, setBusy] = useState('')
  const [picking, setPicking] = useState<MissingRow | null>(null)
  const [loadError, setLoadError] = useState('')
  const [actionError, setActionError] = useState<{ what: string; detail: string } | null>(null)
  const [notice, setNotice] = useState<Extract<GrabNotice, { kind: 'banner' }> | null>(null)
  const [loading, setLoading] = useState(true)
  const [loadedAt, setLoadedAt] = useState<string | null>(null)

  // the place a title's page was opened from: back from it brings this view as it was left (lib/viewstate.ts)
  const root = useRef<HTMLDivElement>(null)
  const kept = useRef(keptOf(window.history.state, 'missing')).current
  const start = useRef(viewFrom(kept?.state)).current
  const [tab, setTab] = useState<Tab>(start.tab)
  const [q, setQ] = useState(start.q)
  const [kind, setKind] = useState(start.kind)
  const [aired, setAired] = useState(start.aired)
  const [sort, setSort] = useState<DataTableSort | null>(start.sort)
  useKeepView('missing', root, () => ({ tab, q, kind, aired, sort }))
  const [dismissedUnknown, setDismissedUnknown] = useState<number | null>(null)
  const [unknownTitles, setUnknownTitles] = useState<SeriesRow[] | null>(null)
  const [unknownError, setUnknownError] = useState('')

  const load = useCallback(async () => {
    try {
      const [m, c] = await Promise.all([api.missing(LIMIT), api.counts()])
      setRows(m.missing)
      setHoldings(m.holdings)
      setPolicy({ autoGrab: m.autoGrab, autoGrabNew: !!m.autoGrabNew, newWithinDays: m.newWithinDays, airDelayHours: m.airDelayHours,
        airTimes: m.airTimes, airDelayAfterAirstampMinutes: m.airDelayAfterAirstampMinutes })
      setCounts(c)
      setLoadError('')
      setLoadedAt(new Date().toISOString())
      // A row that can no longer be grabbed leaves the selection.
      setSelected((prev) => {
        const can = new Set(m.missing.filter(grabbable).map((r) => r.targetId))
        return new Set([...prev].filter((id) => can.has(id)))
      })
    } catch (e) {
      setLoadError(String((e as Error).message || e))
    } finally {
      setLoading(false)
    }
  }, [api])

  useEffect(() => {
    void load()
    const t = setInterval(() => void load(), 30000)
    return () => clearInterval(t)
  }, [load, tick])

  async function act(key: string, what: string, fn: () => Promise<void>) {
    setBusy(key)
    setActionError(null)
    try {
      await fn()
      await load()
    } catch (e) {
      setActionError({ what, detail: String((e as Error).message || e) })
    } finally {
      setBusy('')
    }
  }

  async function grab(ids: string[], key: string) {
    setBusy(key)
    setActionError(null)
    setNotice(null)
    try {
      // the same sender and the same notice as a title's page: in the calls the server takes; a call that fails is the
      // banner, with what it said under its details
      const outcome = await sendGrab((part) => api.grabTargets(part), ids)
      // what was sent leaves the selection; nothing is ticked by a grab
      setSelected((prev) => selectionAfterGrab(prev, ids, outcome))
      const said = grabNotice(outcome)
      if (said.kind === 'banner') setNotice(said)
      else {
        const queued = new Set(outcome.queued)
        toast(queuedLabel(rows.filter((x) => queued.has(x.targetId))), { state: outcome.queued.length ? 'success' : 'neutral' })
      }
      if (grabChanged(outcome, ids.length)) await load()
    } finally {
      setBusy('')
    }
  }

  // more than one target waits for the same yes as a title's page
  const [confirm, setConfirm] = useState<{ ids: string[]; key: string } | null>(null)
  const ask = (ids: string[], key: string) => (needsConfirm(ids.length) ? setConfirm({ ids, key }) : void grab(ids, key))

  const reconcile = () =>
    act('reconcile', W.errors.reconcile, async () => {
      await api.reconcileHoldings()
      toast(W.asking, { state: 'information' })
    })

  // ---- what the tabs, the search and the facets keep ----------------------
  const unknownCount = holdings?.unknown ?? 0
  useEffect(() => {
    // not before the holdings are read: a tab kept for the way back would be dropped for want of the count
    if (holdings && tab === 'unknown' && unknownCount === 0) setTab('missing')
  }, [holdings, tab, unknownCount])

  // The titles that can't be checked: GET /api/series lists them; read on demand.
  useEffect(() => {
    if (tab !== 'unknown') return
    let live = true
    setUnknownError('')
    api
      .series()
      .then((s) => live && setUnknownTitles(s.filter((x) => x.monitored && !x.holdingsKnown)))
      .catch((e) => live && setUnknownError(String((e as Error).message || e)))
    return () => {
      live = false
    }
  }, [api, tab])

  const inTab = useMemo(
    () => (tab === 'way' ? rows.filter(onItsWay) : tab === 'attention' ? rows.filter((r) => r.state === 'failed') : rows),
    [rows, tab],
  )
  const filtered = useMemo(() => {
    const needle = q.trim().toLowerCase()
    return inTab.filter(
      (r) =>
        (!kind || r.kind === kind) &&
        (!aired || airedBucket(r) === aired) &&
        (!needle || r.title.toLowerCase().includes(needle) || coords(r).toLowerCase().includes(needle)),
    )
  }, [inTab, q, kind, aired])
  const filtersActive = !!(q.trim() || kind || aired)
  const clearFilters = () => {
    setQ('')
    setKind('')
    setAired('')
  }
  // "clear all" brings back the opening order too
  const clearAll = () => {
    clearFilters()
    setSort(DEFAULT_VIEW.sort)
  }

  // Only what the person can see is selected: a filter that hides a row drops it from the grab.
  const inView = useMemo(() => new Set(filtered.map((r) => r.targetId)), [filtered])
  const selectedInView = useMemo(() => new Set([...selected].filter((id) => inView.has(id))), [selected, inView])
  const grabbableInView = useMemo(() => filtered.filter(grabbable), [filtered])

  const columns = useMemo<DataTableColumn<MissingRow>[]>(
    () => [
      {
        id: 'item',
        header: W.columns.episode,
        // a movie's name opens its page; a series' is the group's heading above its episodes
        cell: (r) => <IdentifierCell title={r.kind === 'movie' ? <TitleLink id={r.titleId}>{r.title}</TitleLink> : coords(r)} />,
        sortValue: (r) => rowName(r),
      },
      {
        id: 'aired',
        header: words.titlePage.episodes.columns.aired,
        cell: (r) => <DateOrEmpty value={r.airDate} read={W.noDate} day />,
        sortValue: (r) => r.airDate,
        firstSortDirection: 'descending',
        importance: 'low',
      },
      {
        id: 'state',
        header: W.columns.status,
        cell: (r) => <StatusCell {...statusOf(r)} />,
        importance: 'medium',
        // most urgent first
        compare: (a, b) => STATE_SEVERITY[statusOf(b).state] - STATE_SEVERITY[statusOf(a).state],
      },
      {
        id: 'grab',
        header: W.columns.grab,
        cell: (r) => grabOf(r) ?? <Empty read={W.noGrab} />,
        sortValue: (r) => grabOf(r),
        importance: 'medium',
      },
      {
        id: 'search',
        header: W.columns.search,
        cell: (r) => searchOf(r) ?? <Empty read={W.noSearch} />,
        sortValue: (r) => searchOf(r),
        importance: 'medium',
      },
      {
        id: 'searchAgain',
        header: W.columns.searchAgain,
        cell: (r) => <DateOrEmpty value={searchAgainAt(r)} read={W.noSearchAgain} />,
        sortValue: (r) => searchAgainAt(r),
        importance: 'low',
      },
      ...(admin
        ? [
            {
              id: 'actions',
              header: <span className="acq__sr">{W.columns.actions}</span>,
              align: 'right' as const,
              width: 44,
              cell: (r: MissingRow) => (
                <ActionMenu
                  label={fill(W.actionsFor, { name: rowName(r) })}
                  loading={busy === r.targetId}
                  items={[
                    { id: 'pick', label: words.titlePage.actions.pick, disabled: !grabbable(r), onSelect: () => setPicking(r) },
                    { id: 'grab', label: words.titlePage.actions.grab, disabled: !grabbable(r), onSelect: () => void grab([r.targetId], r.targetId) },
                  ]}
                />
              ),
            },
          ]
        : []),
    ],
    // grab closes over rows (for the toast's wording); the columns follow it and busy.
    [admin, busy, rows],
  )

  const noun = tab === 'way' || tab === 'attention' ? W.heading[tab] : W.heading.missing
  // a series' heading opens its page; the movies' heading names no title
  const groupHeader = (g: DataTableGroup<MissingRow>) =>
    g.key === 'movies' ? groupName(g.rows, g.key) : <TitleLink id={g.rows[0].titleId}>{groupName(g.rows, g.key)}</TitleLink>
  const groupAction = (g: DataTableGroup<MissingRow>) => {
    if (!admin) return null
    const can = g.rows.filter(grabbable)
    if (!can.length) return null
    return (
      <Button
        size="sm"
        variant="ghost"
        loading={busy === `group:${g.key}`}
        leading={<Download size={14} aria-hidden />}
        onClick={() => ask(can.map((r) => r.targetId), `group:${g.key}`)}
      >
        {fill(W.grabAll, { n: formatCount(can.length) })}
      </Button>
    )
  }

  // ---- the parts of the worklist -----------------------------------------
  // no counts until the backlog has loaded: "0 missing" after a failed load would be a lie.
  const known = rows.length > 0 || (!loading && !loadError)
  const wayCount = rows.filter(onItsWay).length
  const failedCount = rows.filter((r) => r.state === 'failed').length
  const tabs: FilterTab[] = [
    { id: 'missing', label: W.heading.missing, count: known ? rows.length : undefined },
    { id: 'way', label: W.heading.way, count: known ? wayCount : undefined, state: wayCount ? 'information' : undefined },
    {
      id: 'attention',
      label: W.needsAttention,
      count: known ? failedCount : undefined,
      state: failedCount ? 'error' : undefined,
    },
    { id: 'unaired', label: W.tabs.unaired, count: counts?.unaired },
    ...(unknownCount > 0 ? [{ id: 'unknown', label: W.tabs.unknown, count: unknownCount, state: 'warning' as const }] : []),
  ]

  const banners: ReactNode[] = []
  // a failed refresh over rows already shown is a warning banner; a failed first
  // load, with nothing to show, is the error message in the list's place.
  if (loadError && rows.length) {
    banners.push(
      <Banner
        key="load"
        state="warning"
        details={loadError}
        actions={
          <Button size="sm" variant="ghost" onClick={() => void load()}>
            {words.states.tryAgain}
          </Button>
        }
      >
        <>
          {W.staleRefresh}{' '}
          <DateOrEmpty value={loadedAt} read={W.noDate} time />.
        </>
      </Banner>,
    )
  }
  if (actionError) {
    banners.push(
      <Banner key="action" state="error" details={actionError.detail} onDismiss={() => setActionError(null)}>
        {actionError.what}
      </Banner>,
    )
  }
  if (notice) banners.push(<GrabBanner key="grab" notice={notice} onDismiss={() => setNotice(null)} />)
  if (holdings && unknownCount > 0 && tab !== 'unknown' && dismissedUnknown !== unknownCount) {
    const left = counts?.unknownTargets ?? 0
    banners.push(
      <Banner
        key="unknown"
        state="warning"
        onDismiss={() => setDismissedUnknown(unknownCount)}
        actions={
          <>
            <Button size="sm" variant="ghost" onClick={() => setTab('unknown')}>
              {W.showThem}
            </Button>
            {admin && (
              <Button
                size="sm"
                variant="ghost"
                loading={busy === 'reconcile'}
                leading={<RefreshCw size={14} aria-hidden />}
                onClick={() => void reconcile()}
              >
                {W.askAgain}
              </Button>
            )}
          </>
        }
        details={holdings.reason ? fill(W.unknown.reason, { reason: holdings.reason }) : W.unknown.notAsked}
      >
        {fill(W.unknown.line, { n: formatCount(unknownCount), what: unknownCount === 1 ? W.unknown.one : W.unknown.many, reason: holdingsReason(holdings.reason) })}
        {left > 0 ? ` ${fill(W.unknown.left, { n: formatCount(left) })}` : ''}
      </Banner>,
    )
  }

  const listShown = tab !== 'unaired' && tab !== 'unknown' && rows.length > 0
  // the rows the list was left with are drawn at once, not grown to by presses
  const { growing, growingStart } = useRestorePlace(root, kept, listShown && filtered.length > 0, PAGE, POPIN)
  // The loading table and the table of rows stand in the same place, so they are one table to the design system, which
  // reads the start at its first draw and starts over when `growing` or the key changes: both get the same three.
  const growSettings = { growing, growingStart, growingResetKey: `${tab}|${q}|${kind}|${aired}` }

  let body: ReactNode
  if (tab === 'unaired') {
    body = (
      <EmptyState
        illustration="empty"
        title={fill(W.states.unairedTitle, { n: formatCount(counts?.unaired ?? 0) })}
        description={W.states.unairedLine}
        headingLevel={3}
      />
    )
  } else if (tab === 'unknown') {
    const listed = unknownTitles?.length ?? 0
    body = unknownError ? (
      <Banner state="error" details={unknownError}>
        {W.unknown.loadFailed}
      </Banner>
    ) : (
      <>
        <DataTable<SeriesRow>
          aria-label={W.unknown.tableLabel}
          columns={[
            {
              id: 'title',
              header: words.library.columns.title,
              cell: (s) => <IdentifierCell title={s.title} text={s.year > 0 ? String(s.year) : undefined} />,
              sortValue: (s) => s.title,
            },
            {
              id: 'asked',
              header: W.columns.lastAsked,
              cell: (s) => <DateOrEmpty value={s.holdingsAt} read={W.noAsked} time />,
              sortValue: (s) => s.holdingsAt,
              importance: 'low',
            },
          ]}
          // the reason in words, and the catalog's own sentence (with the item id), in the row's details
          rowDetails={(s) => (
            <Facts
              items={[
                { name: W.details.reason, value: holdingsReason(s.holdingsError, true) },
                ...(s.holdingsError ? [{ name: W.details.catalogNote, value: s.holdingsError }] : []),
              ]}
            />
          )}
          rows={unknownTitles ?? []}
          rowKey={(s) => s.titleId}
          loading={unknownTitles == null}
          growing={PAGE}
          empty={<EmptyState size="sm" illustration="done" title={W.unknown.none} headingLevel={3} />}
        />
        {unknownTitles && unknownCount > listed ? (
          <p className="acq__note">
            {fill(W.unknown.movies, { n: formatCount(unknownCount - listed), what: unknownCount - listed === 1 ? W.unknown.movieOne : W.unknown.movieMany })}
          </p>
        ) : null}
      </>
    )
  } else if (loading && !rows.length && !loadError) {
    body = (
      <DataTable<MissingRow>
        popinBelow={POPIN}
        aria-label={W.tableLabel}
        columns={columns}
        rows={[]}
        rowKey={(r) => r.targetId}
        loading
        {...growSettings}
      />
    )
  } else if (!rows.length && loadError) {
    body = (
      <EmptyState
        illustration="error"
        title={W.states.loadFailedTitle}
        description={W.states.loadFailedLine}
        headingLevel={3}
        actions={
          <>
            <Button onClick={() => void load()}>{words.states.tryAgain}</Button>
            <details className="acq__details">
              <summary>{words.dialog.details}</summary>
              <span className="acq__sub">{loadError}</span>
            </details>
          </>
        }
      />
    )
  } else if (!rows.length) {
    body = holdings && holdings.known === 0 && unknownCount > 0 ? (
      <EmptyState
        illustration="unknown"
        title={W.states.uncheckableTitle}
        description={fill(W.states.uncheckableLine, { n: formatCount(unknownCount) })}
        headingLevel={3}
        actions={
          admin ? (
            <Button variant="primary" loading={busy === 'reconcile'} onClick={() => void reconcile()}>
              {W.askAgain}
            </Button>
          ) : undefined
        }
      />
    ) : (
      <EmptyState
        illustration="done"
        title={W.states.doneTitle}
        description={
          unknownCount > 0
            ? fill(W.states.doneSomeUnknownLine, { n: formatCount(unknownCount) })
            : W.states.doneLine
        }
        headingLevel={3}
      />
    )
  } else if (!filtered.length) {
    body = filtersActive ? (
      <EmptyState
        illustration="search"
        title={W.states.noMatches}
        description={words.library.noMatchLine}
        headingLevel={3}
        actions={<Button onClick={clearFilters}>{words.library.clearFilters}</Button>}
      />
    ) : (
      <EmptyState
        illustration="done"
        title={tab === 'attention' ? W.states.noAttentionTitle : W.states.noWayTitle}
        description={tab === 'attention' ? W.states.noAttentionLine : W.states.noWayLine}
        headingLevel={3}
      />
    )
  } else {
    body = (
      <DataTable<MissingRow>
        popinBelow={POPIN}
        aria-label={W.tableLabel}
        columns={columns}
        rows={filtered}
        rowKey={(r) => r.targetId}
        rowLabel={rowName}
        sort={sort}
        onSortChange={setSort}
        selectable={admin}
        isRowSelectable={grabbable}
        selected={selectedInView}
        onSelectionChange={setSelected}
        groupBy={groupOf}
        groupHeader={groupHeader}
        rowDetails={detailsOf}
        hasRowDetails={hasDetails}
        groupAction={admin ? groupAction : undefined}
        rowHighlight={(r) => (r.state === 'failed' ? 'error' : undefined)}
        {...growSettings}
      />
    )
  }

  // a partial selection can always be widened to everything grabbable the filters keep.
  const canSelectAll = admin && selectedInView.size > 0 && selectedInView.size < grabbableInView.length

  return (
    <div className="acq__view" ref={root}>
      <HoldingList root={root}>
        <DataTable<MissingRow> popinBelow={POPIN} aria-label={W.tableLabel} columns={columns} rows={[]} rowKey={(r) => r.targetId} loading />
      </HoldingList>
      <Worklist
        title={W.title}
        subtitle={W.subtitle}
        headingLevel={2}
        headerInfo={
          <Facts
            aria-label={W.header.label}
            columns={3}
            items={headerFacts(counts, holdings, rows.length, policy).map((f) => ({
              id: f.id,
              name: f.name,
              value: 'text' in f.value ? f.value.text : <DateOrEmpty value={f.value.date} read={W.noDate} time />,
            }))}
          />
        }
        tabs={tabs}
        activeTab={tab}
        onTabChange={(id) => setTab(id as Tab)}
        tabsLabel={W.tabsLabel}
        messages={banners.length ? banners : undefined}
        filterBar={
          listShown ? (
            <FilterBar
              search={{ value: q, onChange: setQ, placeholder: W.filters.placeholder, label: words.library.search.label }}
              filters={[
                {
                  type: 'select',
                  id: 'kind',
                  label: words.library.columns.kind,
                  value: kind,
                  onChange: setKind,
                  options: [
                    { value: '', label: words.library.tabs.all },
                    { value: 'series', label: words.library.kind.series },
                    { value: 'movie', label: words.library.tabs.movies },
                  ],
                },
                {
                  type: 'select',
                  id: 'aired',
                  label: W.filters.aired,
                  value: aired,
                  onChange: setAired,
                  options: [
                    { value: '', label: W.filters.anyTime },
                    { value: 'week', label: W.filters.week },
                    { value: 'month', label: W.filters.month },
                    { value: 'older', label: W.filters.older },
                  ],
                },
                // the order, also where its column stands under the row; the opening order is the aired column's
                sortFilter({ columns, sort, onSort: setSort, opening: DEFAULT_VIEW.sort }),
              ]}
              resultCount={
                filtersActive
                  ? fill(words.library.resultCount, { shown: formatCount(filtered.length), total: formatCount(inTab.length) })
                  : undefined
              }
              onClearAll={clearAll}
            />
          ) : undefined
        }
        toolbar={
          listShown && filtered.length > 0 ? (
            <SelectionToolbar
              label={W.tableLabel}
              heading={`${formatCount(filtered.length)} ${noun}`}
              selectedCount={selectedInView.size}
              onClearSelection={() => setSelected(new Set())}
              selectAll={
                canSelectAll
                  ? {
                      label: fill(words.titlePage.actions.selectAll, { n: formatCount(grabbableInView.length) }),
                      onSelect: () => setSelected(new Set(grabbableInView.map((r) => r.targetId))),
                    }
                  : null
              }
              primaryAction={(n) =>
                admin && n > 0
                  ? {
                      label: fill(words.titlePage.actions.grabSelected, { n: formatCount(n) }),
                      icon: <Download size={14} aria-hidden />,
                      loading: busy === 'bulk',
                      onSelect: () => ask([...selectedInView], 'bulk'),
                    }
                  : null
              }
              actions={
                admin
                  ? [
                      {
                        id: 'reconcile',
                        label: W.askAgain,
                        icon: <RefreshCw size={14} aria-hidden />,
                        overflow: true,
                        loading: busy === 'reconcile',
                        onSelect: () => void reconcile(),
                      },
                    ]
                  : []
              }
            />
          ) : undefined
        }
      >
        {body}
      </Worklist>
      <Modal
        open={!!confirm}
        onClose={() => setConfirm(null)}
        title={fill(words.titlePage.confirm.title, { n: formatCount(confirm?.ids.length ?? 0) })}
        footer={
          <>
            <Button onClick={() => setConfirm(null)}>{words.titlePage.confirm.no}</Button>
            <Button
              variant="primary"
              onClick={() => {
                const c = confirm
                setConfirm(null)
                if (c) void grab(c.ids, c.key)
              }}
            >
              {fill(words.titlePage.confirm.yes, { n: formatCount(confirm?.ids.length ?? 0) })}
            </Button>
          </>
        }
      >
        <p>{words.titlePage.confirm.body}</p>
      </Modal>
      {picking && (
        <ReleasePicker
          title={rowName(picking)}
          load={() => api.targetReleases(picking.targetId)}
          pick={(c) => api.pickTarget(picking.targetId, c)}
          onClose={() => setPicking(null)}
          onGrabbed={() => {
            toast(fill(words.titlePage.picked, { name: rowName(picking) }),{ state: 'success' })
            void load()
          }}
        />
      )}
    </div>
  )
}
