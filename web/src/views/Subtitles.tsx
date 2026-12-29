// Subtitles: every title with subtitles in the instance's languages — a
// worklist that opens on what needs a person.
//
// Automatic downloads do the routine work: new arrivals first, then what was
// asked for, then the rest of the library, within the day's download limit.
// So the view leads with the exceptions: what failed, what no source
// has, what waits for a later day. One status per title and language, in
// words — has subtitles, on the way, waiting, not found, failed —
// and a row's details say why or what happens next, each fact apart. The source, how a
// subtitle fits the file and the file's name are details too: shown on a
// row that failed, in the row's menu on the others.
//
// The anatomy is the missing view's: tabs with counts, a language facet and a
// search, rows grouped by series and season (movies in a group of their
// own), one action menu per row (pick a version, preview, details, remove)
// and one emphasized action for a selection ("find German for 12 selected").
// Setup — the languages, the account, whether it downloads on its own — is in
// settings; with nothing set up and nothing done, the view says so once, in
// its empty state.
import { fill } from '../lib/fill'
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
  KeepCase,
  Modal,
  SelectionToolbar,
  StatusCell,
  Text,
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
import { Search } from 'lucide-react'
import type { Api, SubtitleItem, SubtitleKey, SubtitleOverview, SubtitleStatus } from '../lib/api'
import { DateOrEmpty, Empty, TitleLink } from '../components/Bits'
import { sortFilter } from '../lib/sorting'
import { keptOf, useKeepView, useRestorePlace } from '../lib/viewstate'
import { SubtitlePicker } from '../components/SubtitlePicker'
import { fitWord } from '../lib/format'
import { languageScope } from '../lib/settings'
import { HoldingList, Loading } from '../components/States'
import { requestStatusWords, titleStatusWords, words } from '../lib/words'

const W = words.subtitles

const LIMIT = 5000
const PAGE = 100

/**
 * The table widths at and below which its low columns, and its medium ones, move under the row header. They are set from
 * what the table measures it needs, with the longest values the harness holds and a title keeping 7rem: 795 to show
 * every column (the version column is one of the low ones), 499 to show all but the low ones (swept box by box in the
 * harness, nothing wider than the box). The component compares the width inside the table's
 * border, 2 pixels under its box, so a box that shows a column is the need plus 2: each is the need less 1.
 */
export const POPIN = { low: 794, medium: 498 } as const

// The status vocabulary, written once.
const STATES = defineStates({
  has: { state: 'success', text: W.hasSubtitles },
  way: { state: 'information', text: titleStatusWords.onTheWay },
  waiting: { state: 'neutral', text: requestStatusWords.waiting },
  notfound: { state: 'neutral', text: W.heading.notfound },
  attention: { state: 'error', text: words.missing.needsAttention },
})

const TAB_ORDER: SubtitleStatus[] = ['attention', 'notfound', 'waiting', 'way', 'has']

const TAB_LABEL: Record<SubtitleStatus, string> = {
  attention: words.missing.needsAttention,
  notfound: W.heading.notfound,
  waiting: W.heading.waiting,
  way: W.heading.way,
  has: W.heading.has,
}

const statusOf = (r: SubtitleItem): StateSpec => STATES[r.status] ?? STATES.waiting

const key = (r: SubtitleItem) => `${r.itemId}|${r.language}`

function coords(r: SubtitleItem) {
  if (r.kind === 'movie') return r.title || W.aMovie
  return `S${String(r.season).padStart(2, '0')}E${String(r.episode).padStart(2, '0')}`
}

/** How a row is named on its own: "The Quiet Harbour S04E07 German". */
export const rowName = (r: SubtitleItem) =>
  (r.kind === 'movie' ? [r.title, r.languageName] : [r.title, coords(r), r.languageName]).join(' ')

const groupOf = (r: SubtitleItem) => (r.kind === 'movie' ? 'movies' : `${r.titleId}:${r.season}`)

/**
 * What "find" does something for: a row not searched yet, not found, or one
 * that needs attention — not one that has subtitles, is asked for already, or
 * has a match that only waits for a later day's downloads.
 */
const findable = (r: SubtitleItem) =>
  !r.asked && (r.status === 'attention' || r.status === 'notfound' || (r.status === 'waiting' && !r.found))

/** What kind of subtitle a title has in a language, one term, where it is not the plain one: AI-translated, or the traditional script. */
export function versionOf(r: SubtitleItem): string {
  if (r.status !== 'has') return ''
  if (r.hasKind === 'ai') return W.version.ai
  if (r.hasKind === 'traditional') return W.version.traditional
  return ''
}

/** The source's name when nothing names it yet. */
const SOURCE = words.settings.subtitles.facts.noName

/** One fact of a row's details: its name and its value. */
export type FactItem = { name: string; value: string; date?: string; day?: boolean }

/** A fact's value as the view draws it: a date in the console's one date form (a day alone where marked), any other value as it is. */
const drawn = <T extends { value: string; date?: string; day?: boolean }>(f: T) => ({
  ...f,
  value: f.date ? <DateOrEmpty value={f.date} read={W.noAired} time={!f.day} day={f.day} /> : f.value,
})

/**
 * What a row's details say of the version behind it, each fact apart: the source (its name as the data gives it), the
 * release, how it fits, the downloads and rating, the flags where they are set, the file, the source's or the
 * catalog's words, the original, when it was added.
 */
export function subtitleFacts(r: SubtitleItem, source: string): FactItem[] {
  const F = W.facts
  const items: FactItem[] = []
  const f = r.found
  if (f) {
    items.push({ name: F.source, value: f.source || source })
    items.push({ name: F.release, value: f.release || f.fileName })
    items.push({ name: F.fit, value: fitWord(f.match) })
    if (f.hashMatch) items.push({ name: F.fingerprint, value: W.values.matches })
    items.push({ name: F.downloads, value: formatCount(f.downloads) })
    if (f.votes > 0) items.push({ name: F.rating, value: f.rating.toFixed(1) })
    if (f.hearingImpaired) items.push({ name: F.hearingImpaired, value: W.values.yes })
    if (f.traditional) items.push({ name: F.script, value: W.values.traditional })
    if (f.fileName && f.fileName !== f.release) items.push({ name: F.file, value: f.fileName })
  } else if (r.release) {
    items.push({ name: F.source, value: source })
    items.push({ name: F.release, value: r.release })
    items.push({ name: F.fit, value: fitWord(r.match) })
  }
  if (r.why) items.push({ name: F.reported, value: r.why })
  if (r.original) items.push({ name: F.original, value: r.original })
  if (r.attachedAt) items.push({ name: F.added, value: r.attachedAt, date: r.attachedAt })
  return items
}

/**
 * What the row itself says, each fact apart, from the fixed lists the server sends: the trouble, the kind of the next
 * try, the failures (on a row that failed, 0 included), where the subtitle came from, the other script, what a found
 * match waits for and, for the daily limit, how many days. A fact with no value is not drawn; a value the lists do not
 * hold is not drawn either.
 */
export function rowFacts(r: SubtitleItem): FactItem[] {
  const F = W.facts
  const items: FactItem[] = []
  if (r.trouble) items.push({ name: F.trouble, value: r.trouble })
  if (r.retry && W.retry[r.retry]) items.push({ name: F.retry, value: W.retry[r.retry] })
  if (r.status === 'attention') items.push({ name: F.failures, value: formatCount(r.failures) })
  if (r.source && W.origin[r.source]) items.push({ name: F.origin, value: W.origin[r.source] })
  if (r.matchedAnew) items.push({ name: F.matchedAnew, value: r.matchedAnew, date: r.matchedAnew, day: true })
  if (r.subtitleSourceUnknown) items.push({ name: F.subtitleSource, value: W.values.unknown })
  if (r.otherScript && W.script[r.otherScript]) items.push({ name: F.otherScript, value: W.script[r.otherScript] })
  if (r.search && W.search[r.search]) items.push({ name: F.search, value: W.search[r.search] })
  if (r.queue && W.queue[r.queue]) items.push({ name: F.queue, value: W.queue[r.queue] })
  if (r.queue === 'daily limit' && r.queueWaitDays != null) {
    items.push({ name: F.wait, value: fill(r.queueWaitDays === 1 ? W.waitDays.one : W.waitDays.other, { n: formatCount(r.queueWaitDays) }) })
  }
  return items
}

/**
 * Everything a row says beyond its columns: its own facts, then the facts of the version behind it. The row's
 * details carry the version's facts only for a row that needs attention; the details window carries them for every row.
 */
export function detailItems(r: SubtitleItem, source: string, withFacts: boolean): FactItem[] {
  return [...rowFacts(r), ...(withFacts ? subtitleFacts(r, source) : [])]
}

/** Whether a row has anything to open: a fact of its own, or for a row that needs attention the version's facts. */
export const hasDetails = (r: SubtitleItem, source: string) =>
  rowFacts(r).length > 0 || (r.status === 'attention' && subtitleFacts(r, source).length > 0)

/** A group's name alone, the table writes its count beside it: "The Quiet Harbour S04", or the movies. */
export function groupName(rows: SubtitleItem[], key: string): string {
  const first = rows[0]
  return key === 'movies' ? W.groupMovies : `${first.title} S${String(first.season).padStart(2, '0')}`
}

/** The facts over the list; a name and a value each, in the order they are read. */
export type HeaderFact = { id: string; name: string; value: string; date?: string }

/**
 * What the header says: how many titles have each language (a language is the name, its share the value), the downloads
 * the account has left today, what the automatic downloads used of the day, when the account's allowance renews, where
 * the languages are set, and how much of the list is drawn where it holds a part.
 */
export function headerFacts(o: SubtitleOverview | null, shown: number, total: number): HeaderFact[] {
  const H = W.header
  const out: HeaderFact[] = []
  if (o && o.languages.some((l) => l.total > 0)) {
    for (const l of o.languages) out.push({ id: `language:${l.tag}`, name: l.name, value: `${l.total ? Math.floor((100 * l.has) / l.total) : 0}%` })
  }
  if (o && o.configured && o.enabled) {
    const b = o.budget
    if (b.accountLeft != null) out.push({ id: 'left', name: H.left, value: formatCount(Math.max(0, b.accountLeft)) })
    out.push({ id: 'daily', name: words.settings.subtitles.facts.daily, value: formatCount(b.daily) })
    out.push({ id: 'used', name: words.settings.subtitles.facts.used, value: formatCount(b.used) })
    if (b.account?.known && b.accountLeft != null) {
      if (b.account.resetAt && new Date(b.account.resetAt).getTime() > Date.now()) {
        out.push({ id: 'renews', name: H.renews, value: b.account.resetAt, date: b.account.resetAt })
      }
    }
  }
  if (o?.from?.setting) out.push({ id: 'from', name: words.settings.subtitles.facts.languagesFrom, value: languageScope(o) })
  if (total > shown) out.push({ id: 'listed', name: H.listed, value: fill(words.library.resultCount, { shown: formatCount(shown), total: formatCount(total) }) })
  return out
}

/** The one language rows share, "" when they have several. */
function oneLanguage(rows: SubtitleItem[]): string {
  const langs = new Set(rows.map((r) => r.languageName))
  return langs.size === 1 ? [...langs][0] : ''
}

/**
 * "find German for 12 selected", the language in its case; "find subtitles for
 * 12 selected".
 */
function findLabel(rows: SubtitleItem[], n: number): ReactNode {
  const lang = oneLanguage(rows)
  if (!lang) return fill(W.find.subtitles, { n: formatCount(n) })
  const [head, tail] = W.find.language.split('{language}')
  return (
    <>
      {head}
      <KeepCase>{lang}</KeepCase>
      {fill(tail, { n: formatCount(n) })}
    </>
  )
}

/** Where the view opens: a tab, a language, a search, and the picker on the first row (for review). */
export type SubtitlesStart = { tab?: SubtitleStatus; language?: string; q?: string; pick?: boolean }

/** What the view keeps for the way back from a title's page: its tab, language, search and sort. */
export type SubtitlesView = { tab: SubtitleStatus; language: string; q: string; sort: DataTableSort | null }

/** The column ids the table has. */
const SORT_COLUMNS = ['item', 'language', 'version', 'state', 'nextTry', 'aired']

/** The view's state from what a history entry kept of it; what is not known is the default. */
export function viewFrom(saved: Record<string, unknown> | undefined): SubtitlesView {
  const o = saved ?? {}
  const sort = o.sort as { columnId?: unknown; direction?: unknown } | null | undefined
  return {
    sort:
      sort &&
      typeof sort.columnId === 'string' &&
      SORT_COLUMNS.includes(sort.columnId) &&
      (sort.direction === 'ascending' || sort.direction === 'descending')
        ? { columnId: sort.columnId, direction: sort.direction }
        : null,
    tab: TAB_ORDER.includes(o.tab as SubtitleStatus) ? (o.tab as SubtitleStatus) : 'attention',
    language: typeof o.language === 'string' ? o.language : '',
    q: typeof o.q === 'string' ? o.q : '',
  }
}

export function Subtitles({
  api,
  admin,
  tick,
  onNavigate,
  start,
}: {
  api: Api
  admin: boolean
  tick: number
  onNavigate?: (view: string) => void
  start?: SubtitlesStart
}) {
  const [overview, setOverview] = useState<SubtitleOverview | null>(null)
  const [rows, setRows] = useState<SubtitleItem[]>([])
  const root = useRef<HTMLDivElement>(null)
  // the place a history entry kept (the way back from a title's page) wins over where another view asked it to open
  const kept = useRef(keptOf(window.history.state, 'subtitles')).current
  const opening = useRef<SubtitlesView>(
    kept ? viewFrom(kept.state) : { tab: start?.tab ?? 'attention', language: start?.language ?? '', q: start?.q ?? '', sort: null },
  ).current
  const [tab, setTab] = useState<SubtitleStatus>(opening.tab)
  const [language, setLanguage] = useState(opening.language)
  const [q, setQ] = useState(opening.q)
  const [sort, setSort] = useState<DataTableSort | null>(opening.sort)
  useKeepView('subtitles', root, () => ({ tab, language, q, sort }))
  const [pickFirst, setPickFirst] = useState(!kept && !!start?.pick)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [busy, setBusy] = useState('')
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [actionError, setActionError] = useState<{ what: string; detail: string } | null>(null)
  const [picking, setPicking] = useState<SubtitleItem | null>(null)
  const [previewing, setPreviewing] = useState<{ row: SubtitleItem; text: string | null } | null>(null)
  const [detailing, setDetailing] = useState<SubtitleItem | null>(null)
  // the source's name as the data gives it
  const source = overview?.source || SOURCE

  const load = useCallback(async () => {
    try {
      const [o, list] = await Promise.all([api.subtitleOverview(language), api.subtitles(tab, language, '', LIMIT)])
      setOverview(o)
      setRows(list)
      setLoadError('')
      setSelected((prev) => {
        const can = new Set(list.filter(findable).map(key))
        return new Set([...prev].filter((k) => can.has(k)))
      })
    } catch (e) {
      setLoadError(String((e as Error).message || e))
    } finally {
      setLoading(false)
    }
  }, [api, tab, language])

  useEffect(() => {
    setLoading(true)
    void load()
    const t = setInterval(() => void load(), 30000)
    return () => clearInterval(t)
  }, [load, tick])

  useEffect(() => {
    if (pickFirst && rows.length) {
      setPicking(rows[0])
      setPickFirst(false)
    }
  }, [pickFirst, rows])

  async function act(k: string, what: string, fn: () => Promise<void>) {
    setBusy(k)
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

  const find = (keys: SubtitleKey[], k: string) =>
    act(k, W.errors.queue, async () => {
      const r = await api.findSubtitles(keys)
      setSelected(new Set())
      toast(`${formatCount(r.queued.length)} ${W.toast.queued}`, { state: r.queued.length ? 'success' : 'neutral' })
      if (r.skipped) toast(`${formatCount(r.skipped)} ${W.toast.skipped}`, { state: 'neutral' })
    })

  const remove = (r: SubtitleItem) =>
    act(key(r), fill(W.errors.remove, { language: r.languageName }), async () => {
      await api.removeSubtitle(r.itemId, r.language)
      toast(`${W.toast.removed} ${rowName(r)}`, { state: 'information' })
    })

  const preview = (r: SubtitleItem) => {
    setPreviewing({ row: r, text: null })
    api
      .subtitlePreview(r.itemId, r.language)
      .then((text) => setPreviewing({ row: r, text }))
      .catch((e) => setPreviewing({ row: r, text: fill(W.errors.preview, { reason: String((e as Error).message || e) }) }))
  }

  // ---- what the search keeps --------------------------------------------
  const filtered = useMemo(() => {
    const needle = q.trim().toLowerCase().replace(/\s+/g, '')
    if (!needle) return rows
    return rows.filter((r) => r.title.toLowerCase().replace(/\s+/g, '').includes(needle) || coords(r).toLowerCase() === needle)
  }, [rows, q])
  const inView = useMemo(() => new Set(filtered.map(key)), [filtered])
  const selectedInView = useMemo(() => new Set([...selected].filter((k) => inView.has(k))), [selected, inView])
  const findableInView = useMemo(() => filtered.filter(findable), [filtered])
  const selectedRows = useMemo(() => filtered.filter((r) => selectedInView.has(key(r))), [filtered, selectedInView])
  const filtersActive = !!(q.trim() || language)
  const clearFilters = () => {
    setQ('')
    setLanguage('')
  }
  // "clear all" brings back the opening order too: the one the server gives
  const clearAll = () => {
    clearFilters()
    setSort(null)
  }

  const columns = useMemo<DataTableColumn<SubtitleItem>[]>(
    () => [
      {
        id: 'item',
        header: words.missing.columns.episode,
        // a movie's name opens its page where the row names the title; a series' is the group's heading above its episodes
        cell: (r) => (
          <IdentifierCell
            title={r.kind === 'movie' && r.titleId ? <TitleLink id={r.titleId}>{coords(r)}</TitleLink> : coords(r)}
            text={r.kind === 'movie' && r.year > 0 ? String(r.year) : undefined}
          />
        ),
        sortValue: (r) => `${r.title} ${coords(r)}`,
      },
      {
        id: 'language',
        header: W.columns.language,
        cell: (r) => r.languageName,
        sortValue: (r) => r.languageName,
        importance: 'medium',
      },
      {
        id: 'version',
        header: W.columns.version,
        cell: (r) => versionOf(r) || <Empty read={W.noVersion} />,
        sortValue: (r) => versionOf(r),
        importance: 'low',
      },
      {
        id: 'state',
        header: words.missing.columns.status,
        cell: (r) => <StatusCell {...statusOf(r)} />,
        sortValue: (r) => TAB_ORDER.indexOf(r.status),
        importance: 'medium',
      },
      {
        id: 'nextTry',
        header: W.columns.nextTry,
        cell: (r) => <DateOrEmpty value={r.nextAt} read={W.noNextTry} />,
        sortValue: (r) => r.nextAt,
        importance: 'low',
      },
      {
        id: 'aired',
        header: words.titlePage.episodes.columns.aired,
        cell: (r) => <DateOrEmpty value={r.airedAt} read={W.noAired} day />,
        sortValue: (r) => r.airedAt,
        firstSortDirection: 'descending',
        importance: 'low',
      },
      {
        id: 'actions',
        header: <span className="acq__sr">{words.missing.columns.actions}</span>,
        align: 'right' as const,
        width: 44,
        cell: (r: SubtitleItem) => (
          <ActionMenu
            label={fill(words.missing.actionsFor, { name: rowName(r) })}
            loading={busy === key(r)}
            items={[
              ...(admin ? [{ id: 'pick', label: W.pickVersion, onSelect: () => setPicking(r) }] : []),
              { id: 'preview', label: W.dialog.preview, disabled: !r.preview, onSelect: () => preview(r) },
              ...(r.status === 'attention'
                ? []
                : [{ id: 'details', label: W.dialog.details, disabled: detailItems(r, source, true).length === 0, onSelect: () => setDetailing(r) }]),
              ...(admin
                ? [{ id: 'remove', label: words.requests.actions.remove, danger: true, disabled: !r.removable, onSelect: () => void remove(r) }]
                : []),
            ]}
          />
        ),
      },
    ],
    [admin, busy, source],
  )

  // what a row has to say beyond its columns: its own facts, and for a row that needs attention the version's
  const detailsOf = (r: SubtitleItem) => <Facts columns={2} items={detailItems(r, source, r.status === 'attention').map(drawn)} />
  const groupHeader = (g: DataTableGroup<SubtitleItem>) =>
    g.key === 'movies' || !g.rows[0].titleId ? groupName(g.rows, g.key) : <TitleLink id={g.rows[0].titleId}>{groupName(g.rows, g.key)}</TitleLink>

  const groupAction = (g: DataTableGroup<SubtitleItem>) => {
    if (!admin || tab === 'has' || tab === 'way') return null
    const can = g.rows.filter(findable)
    if (!can.length) return null
    return (
      <Button
        size="sm"
        variant="ghost"
        loading={busy === `group:${g.key}`}
        leading={<Search size={14} aria-hidden />}
        onClick={() => void find(can.map((r) => ({ itemId: r.itemId, language: r.language })), `group:${g.key}`)}
      >
        {fill(W.find.all, { n: formatCount(can.length) })}
      </Button>
    )
  }

  // ---- the parts of the worklist -----------------------------------------
  const counts = overview?.counts ?? {}
  const known = !!overview
  // Nothing set up and nothing done yet: the empty state alone says so — no
  // banner over it, no tabs of zeros.
  const unset = !!overview && (!overview.enabled || !overview.configured)
  const setupOnly = unset && TAB_ORDER.every((id) => !(counts[id] ?? 0))
  const tabs: FilterTab[] = TAB_ORDER.map((id) => ({
    id,
    label: TAB_LABEL[id],
    count: known ? (counts[id] ?? 0) : undefined,
    state: id === 'attention' && (counts.attention ?? 0) > 0 ? 'error' : id === 'way' && (counts.way ?? 0) > 0 ? 'information' : undefined,
  }))
  const settingsButton = onNavigate ? (
    <Button size="sm" variant="ghost" onClick={() => onNavigate('settings')}>
      {W.settings}
    </Button>
  ) : undefined

  const banners: ReactNode[] = []
  if (overview && !setupOnly) {
    if (!overview.enabled) {
      banners.push(
        <Banner key="off" state="information" details={W.banners.offDetails} actions={settingsButton}>
          {W.banners.off}
        </Banner>,
      )
    } else if (!overview.configured) {
      banners.push(
        <Banner
          key="setup"
          state="warning"
          details={fill(W.banners.missingDetails, { keys: (overview.missing ?? []).join(', ') })}
          actions={settingsButton}
        >
          {fill(W.banners.notSetUp, { source: source.charAt(0).toUpperCase() + source.slice(1) })}
        </Banner>,
      )
    } else if (overview.problem) {
      banners.push(
        <Banner key="problem" state="error" details={overview.problem}>
          {W.banners.problem}
        </Banner>,
      )
    } else if (!overview.settings.auto) {
      banners.push(
        <Banner key="manual" state="information" actions={settingsButton}>
          {W.banners.manual}
        </Banner>,
      )
    }
  }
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
        {W.errors.refresh}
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

  const EMPTY: Record<SubtitleStatus, { title: string; description: string }> = {
    attention: {
      title: W.empty.attentionTitle,
      description: overview && !overview.settings.auto ? W.empty.attentionManualLine : W.empty.attentionAutoLine,
    },
    notfound: { title: W.empty.notfoundTitle, description: W.empty.notfoundLine },
    waiting: { title: W.empty.waitingTitle, description: W.empty.waitingLine },
    way: { title: W.empty.wayTitle, description: W.empty.wayLine },
    has: { title: W.empty.hasTitle, description: W.empty.hasLine },
  }

  // the rows the list was left with are drawn at once, not grown to by presses
  const { growing, growingStart } = useRestorePlace(root, kept, rows.length > 0 && filtered.length > 0, PAGE, POPIN)

  let body: ReactNode
  if (loading && !rows.length && !loadError) {
    body = (
      <DataTable<SubtitleItem>
        popinBelow={POPIN}
        aria-label={W.tableLabel}
        columns={columns}
        rows={[]}
        rowKey={key}
        loading
        growing={growing}
        growingStart={growingStart}
        growingResetKey={`${tab}|${language}|${q}`}
      />
    )
  } else if (!rows.length && loadError) {
    body = (
      <EmptyState
        illustration="error"
        title={W.errors.loadFailedTitle}
        description={W.errors.loadFailedLine}
        headingLevel={3}
        actions={
          <>
            <Button onClick={() => void load()}>{words.states.tryAgain}</Button>
            <details className="acq__details">
              <summary>{W.dialog.details}</summary>
              <span className="acq__sub">{loadError}</span>
            </details>
          </>
        }
      />
    )
  } else if (setupOnly && overview) {
    body = (
      <EmptyState
        illustration="unknown"
        title={overview.enabled ? W.empty.notSetUpTitle : W.empty.disabledTitle}
        description={overview.enabled ? W.empty.notSetUpLine : W.empty.disabledLine}
        headingLevel={3}
        actions={onNavigate ? <Button onClick={() => onNavigate('settings')}>{W.openSettings}</Button> : undefined}
      />
    )
  } else if (!filtered.length) {
    body = filtersActive && rows.length ? (
      <EmptyState
        illustration="search"
        title={words.missing.states.noMatches}
        description={W.empty.noMatchesLine}
        headingLevel={3}
        actions={<Button onClick={clearFilters}>{words.library.clearFilters}</Button>}
      />
    ) : (
      <EmptyState illustration="done" title={EMPTY[tab].title} description={EMPTY[tab].description} headingLevel={3} />
    )
  } else {
    body = (
      <DataTable<SubtitleItem>
        popinBelow={POPIN}
        aria-label={W.tableLabel}
        columns={columns}
        rows={filtered}
        rowKey={key}
        rowLabel={rowName}
        sort={sort}
        onSortChange={setSort}
        selectable={admin && tab !== 'has'}
        isRowSelectable={findable}
        selected={selectedInView}
        onSelectionChange={setSelected}
        groupBy={groupOf}
        groupHeader={groupHeader}
        rowDetails={detailsOf}
        hasRowDetails={(r) => hasDetails(r, source)}
        groupAction={admin ? groupAction : undefined}
        rowHighlight={(r) => (r.status === 'attention' ? 'error' : undefined)}
        growing={growing}
        growingStart={growingStart}
        growingResetKey={`${tab}|${language}|${q}`}
      />
    )
  }

  const listShown = rows.length > 0
  const canSelectAll = admin && selectedInView.size > 0 && selectedInView.size < findableInView.length
  const languageOptions = [{ value: '', label: W.allLanguages }, ...(overview?.languages ?? []).map((l) => ({ value: l.tag, label: l.name }))]
  const header = headerFacts(overview, rows.length, rows.length >= LIMIT ? (counts[tab] ?? 0) : 0)

  return (
    <div className="acq__view" ref={root}>
      <HoldingList root={root}>
        <DataTable<SubtitleItem> popinBelow={POPIN} aria-label={W.tableLabel} columns={columns} rows={[]} rowKey={key} loading />
      </HoldingList>
      <Worklist
        title={words.settings.subtitles.title}
        headingLevel={2}
        headerInfo={header.length > 0 ? <Facts aria-label={W.header.label} columns={3} items={header.map(drawn)} /> : undefined}
        tabs={setupOnly ? undefined : tabs}
        activeTab={tab}
        onTabChange={(id) => {
          setTab(id as SubtitleStatus)
          setSelected(new Set())
        }}
        tabsLabel={W.tabsLabel}
        messages={banners.length ? banners : undefined}
        filterBar={
          listShown || filtersActive ? (
            <FilterBar
              search={{ value: q, onChange: setQ, placeholder: words.missing.filters.placeholder, label: words.library.search.label }}
              filters={[
                { type: 'select', id: 'language', label: W.columns.language, value: language, onChange: setLanguage, options: languageOptions },
                // the order, also where its column stands under the row; the opening order is the one the server gives
                sortFilter({ columns, sort, onSort: setSort, opening: null }),
              ]}
              resultCount={
                filtersActive
                  ? fill(words.library.resultCount, { shown: formatCount(filtered.length), total: formatCount(rows.length) })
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
              heading={`${formatCount(filtered.length)} ${W.heading[tab]}`}
              selectedCount={selectedInView.size}
              onClearSelection={() => setSelected(new Set())}
              selectAll={
                canSelectAll
                  ? {
                      label: fill(words.titlePage.actions.selectAll, { n: formatCount(findableInView.length) }),
                      onSelect: () => setSelected(new Set(findableInView.map(key))),
                    }
                  : null
              }
              primaryAction={(n) =>
                admin && n > 0
                  ? {
                      // the design system types the label as a string and renders it as the
                      // button's children: the node keeps the language's case
                      label: findLabel(selectedRows, n) as string,
                      icon: <Search size={14} aria-hidden />,
                      loading: busy === 'bulk',
                      onSelect: () =>
                        void find(
                          selectedRows.map((r) => ({ itemId: r.itemId, language: r.language })),
                          'bulk',
                        ),
                    }
                  : null
              }
            />
          ) : undefined
        }
      >
        {body}
      </Worklist>
      {picking && (
        <SubtitlePicker
          api={api}
          row={picking}
          name={rowName(picking)}
          source={source}
          onClose={() => setPicking(null)}
          onPicked={() => {
            toast(fill(W.added, { name: rowName(picking) }),{ state: 'success' })
            void load()
          }}
          onAnew={() => void load()}
        />
      )}
      {previewing && (
        <Modal
          open
          onClose={() => setPreviewing(null)}
          width={720}
          title={
            <span>
              {W.dialog.preview} <KeepCase>{rowName(previewing.row)}</KeepCase>
            </span>
          }
        >
          {previewing.text == null ? (
            <Loading />
          ) : previewing.text ? (
            <pre className="acq__preview">{previewing.text}</pre>
          ) : (
            <Text variant="muted">{W.nothingToPreview}</Text>
          )}
          {previewing.row.release && (
            <Facts
              columns={3}
              items={[
                { id: 'source', name: words.subtitles.facts.source, value: <KeepCase>{source}</KeepCase> },
                { id: 'release', name: words.subtitles.facts.release, value: previewing.row.release },
                { id: 'fit', name: words.subtitles.facts.fit, value: fitWord(previewing.row.match) },
              ]}
            />
          )}
        </Modal>
      )}
      {detailing && (
        <Modal
          open
          onClose={() => setDetailing(null)}
          width={640}
          title={
            <span>
              {W.dialog.details} <KeepCase>{rowName(detailing)}</KeepCase>
            </span>
          }
        >
          <StatusCell {...statusOf(detailing)} />
          <Facts columns={2} items={detailItems(detailing, source, true).map(drawn)} />
        </Modal>
      )}
    </div>
  )
}
