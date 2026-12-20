// Requests: what was asked for, what it is doing now, and what an admin can do about it, one fact per column: the
// title and its year, when it was asked for and by whom (an admin's), its status, who grabs it and from where, and how
// far it is. A downloading request shows its progress here, so the downloads view need not be crossed with it. A row's
// free text is its failure's reason, in its details, with the facts the columns have no room for.
//
// A request for a series follows it: its episodes are grabbed one by one, on their own or from the missing view, never
// the series as a whole. A request for a movie waits for the movie to come out. A request from someone who is not an
// admin may await an admin's approval: its title is followed meanwhile, nothing of it searched or grabbed, and an admin
// approves or declines it here. The value logic is in lib/requests.ts.
import { useMemo, useRef, useState, type ReactNode } from 'react'
import {
  ActionMenu,
  DataTable,
  Facts,
  Field,
  FilterBar,
  Input,
  StatusCell,
  Worklist,
  defineStates,
  formatCount,
  type DataTableColumn,
  type DataTableSort,
  type FilterTab,
  type StateSpec,
} from '@nalet/design-system'
import { fill } from '../lib/fill'
import { byStatus, momentOf, sortFilter } from '../lib/sorting'
import { keptOf, useKeepView, useRestorePlace } from '../lib/viewstate'
import type { Api, Download, Wanted } from '../lib/api'
import { ActionDialog } from '../components/ActionDialog'
import { DateOrEmpty, Empty, Progress, TitleLink } from '../components/Bits'
import { isUnderWay } from '../lib/downloads'
import { downloadsPercent, howFarOf, requestBar } from '../lib/progress'
import { magnetProblem } from '../lib/dialog'
import { FailureBanner, HoldingList, LoadFailed, NothingYet, tableState } from '../components/States'
import { failureOf, type Failure, type Load } from '../lib/states'
import { NONE, listStateOf, useOpeningTab } from '../lib/opening'
import { ReleasePicker } from '../components/ReleasePicker'
import {
  REQUEST_FACETS,
  REQUEST_TABS,
  attentionOf,
  filterRequests,
  followsSeries,
  fromOf,
  grabbedOf,
  hasRequestDetails,
  openingTab,
  progressOf,
  requestFacts,
  requestStatusOf,
  requestsViewFrom,
  tabCounts,
  type RequestTab,
} from '../lib/requests'
import { downloadStateWords, grabbedFromWords, grabbedWords, requestStatusWords, words } from '../lib/words'

const W = words.requests

/** How many rows the table draws first, and adds at each press of "show more". */
const PAGE = 100

/** The table widths (px) at and below which the low columns, and then the medium ones, move under the row. Measured in the harness with the longest values it holds: 882 px to show every column, 739 to show all but the low ones. The component compares the width inside the table's border, 2 pixels under its box, so a box that shows a column is the need plus 2: each is the need less 1; swept box by box in the harness, with nothing wider than its box. A name keeps 7rem (6rem on a narrow table) and breaks where its cell ends past that. At a 1280 px screen the box is 1006, so every column shows there. Measured again in a production build with the header buttons and the order set on each sortable column in turn: the table's smallest width with the widest values is 867 px, the same without an order, and at the box 882 and at 739 it is no wider than its box. */
export const REQUESTS_POPIN = { low: 881, medium: 738 } as const

/** A request's status as the design system's Status shows it. */
export const REQUEST_STATES = defineStates<keyof typeof requestStatusWords>({
  following: { state: 'information', text: requestStatusWords.following },
  waiting: { state: 'neutral', text: requestStatusWords.waiting },
  pending: { state: 'neutral', text: requestStatusWords.pending },
  downloading: { state: 'information', text: requestStatusWords.downloading },
  packaging: { state: 'information', text: requestStatusWords.packaging },
  fulfilled: { state: 'success', text: requestStatusWords.fulfilled },
  failed: { state: 'error', text: requestStatusWords.failed },
  awaiting: { state: 'warning', text: requestStatusWords.awaiting },
  declined: { state: 'neutral', text: requestStatusWords.declined },
  unknown: { state: 'warning', text: requestStatusWords.unknown },
})

/** What a downloading request says instead when all of its downloads wait, are paused, or none moves. */
const WAITING_STATES = defineStates<'queued' | 'paused' | 'stalled'>({
  queued: { state: 'neutral', text: downloadStateWords.queued },
  paused: { state: 'neutral', text: downloadStateWords.paused },
  stalled: { state: 'warning', text: words.downloads.progress.stalled },
})

type Actions = {
  admin: boolean
  autoGrab: boolean
  busy: string
  /** All the downloads under way for the request, the server's own set. */
  downloadsOf: (w: Wanted) => Download[]
  onApprove: (w: Wanted) => void
  onDecline: (w: Wanted) => void
  onFindGrab: (w: Wanted) => void
  onReleases: (w: Wanted) => void
  onMagnet: (w: Wanted) => void
  onRemove: (w: Wanted) => void
}

/** A request's status as its cell draws it: a downloading request says what its downloads say together (the server's rule), queued, paused or stalled, else downloading. */
export function requestStatusSpec(w: Wanted, downloadsOf: (w: Wanted) => Download[]): StateSpec {
  const how = w.status === 'downloading' ? howFarOf(downloadsOf(w)) : null
  if (how === 'queued' || how === 'paused' || how === 'stalled') return WAITING_STATES[how]
  return REQUEST_STATES[requestStatusOf(w.status)]
}

/** The columns of the requests table, in their order: title, year, requested, requested by (an admin's), status, grabbed, from, progress, actions (an admin's). */
export function requestColumns(a: Actions): DataTableColumn<Wanted>[] {
  const C = W.columns
  return [
    {
      id: 'title',
      header: C.title,
      importance: 'high',
      cell: (w) => <span className="acq__mono">{w.titleId ? <TitleLink id={w.titleId}>{w.title}</TitleLink> : w.title}</span>,
      sortValue: (w) => w.title,
    },
    { id: 'year', header: words.library.columns.year, importance: 'low', sortable: false, cell: (w) => (w.year ? String(w.year) : <Empty read={words.library.noYear} />) },
    {
      id: 'requested',
      header: C.requested,
      importance: 'low',
      cell: (w) => <DateOrEmpty value={w.requestedAt} read={W.noDate} />,
      // by the moment, the newest first
      sortValue: (w) => momentOf(w.requestedAt),
      firstSortDirection: 'descending',
    },
    ...(a.admin
      ? [{ id: 'requestedBy', header: C.requestedBy, importance: 'medium' as const, sortable: false, cell: (w: Wanted) => w.requestedByName || <Empty read={W.noName} /> }]
      : []),
    {
      id: 'status',
      header: C.status,
      importance: 'high',
      cell: (w) => <StatusCell {...requestStatusSpec(w, a.downloadsOf)} />,
      // by the term the cell draws, the most urgent first
      compare: (x, y) => byStatus(requestStatusSpec(x, a.downloadsOf), requestStatusSpec(y, a.downloadsOf)),
    },
    {
      id: 'grabbed',
      header: C.grab,
      importance: 'medium',
      sortable: false,
      cell: (w) => {
        const by = grabbedOf(w)
        return by ? grabbedWords[by] : <Empty read={W.noGrab} />
      },
    },
    {
      id: 'from',
      header: C.from,
      importance: 'medium',
      sortable: false,
      cell: (w) => {
        const from = fromOf(w)
        return from ? grabbedFromWords[from] : <Empty read={W.noFrom} />
      },
    },
    {
      id: 'progress',
      header: C.progress,
      importance: 'medium',
      sortable: false,
      cell: (w) => {
        const pct = progressOf(w, downloadsPercent(a.downloadsOf(w)))
        return pct == null ? <Empty read={W.noProgress} /> : <Progress name={w.title} value={pct} bar={requestBar(w.status, a.downloadsOf(w))} />
      },
    },
    ...(a.admin
      ? [
          {
            id: 'actions',
            header: <span className="acq__sr">{C.actions}</span>,
            align: 'right' as const,
            width: 44,
            sortable: false,
            cell: (w: Wanted) => (
              <ActionMenu label={`${C.actions} ${w.title}`} loading={a.busy.startsWith(w.id)} items={requestActions(w, a)} />
            ),
          },
        ]
      : []),
  ]
}

/** What an admin may do with a request, as the items of its menu: each is there, and off where it does not apply. */
export function requestActions(w: Wanted, a: Pick<Actions, 'autoGrab' | 'onApprove' | 'onDecline' | 'onFindGrab' | 'onReleases' | 'onMagnet' | 'onRemove'>) {
  const A = W.actions
  const grabbable = (w.status === 'pending' || w.status === 'failed') && !followsSeries(w)
  return [
    { id: 'approve', label: A.approve, disabled: !(w.approval === 'awaiting' || w.approval === 'declined'), onSelect: () => a.onApprove(w) },
    { id: 'decline', label: A.decline, disabled: w.approval !== 'awaiting', onSelect: () => a.onDecline(w) },
    { id: 'findGrab', label: A.findGrab, disabled: !(grabbable && a.autoGrab), onSelect: () => a.onFindGrab(w) },
    { id: 'releases', label: A.releases, disabled: !(grabbable && a.autoGrab), onSelect: () => a.onReleases(w) },
    { id: 'magnet', label: A.magnet, disabled: !grabbable, onSelect: () => a.onMagnet(w) },
    { id: 'remove', label: A.remove, danger: true, onSelect: () => a.onRemove(w) },
  ]
}

/**
 * Whether removing a request ends the following of its title, as far as the list proves it: the server ends it only
 * for an approved request, with a title, when no other approved request follows that title. A row of the list whose
 * approval is not known counts as one that follows.
 */
export function endsFollowing(w: Wanted, rows: Wanted[]): boolean {
  if (!w.titleId || w.approval !== 'approved') return false
  return !rows.some((o) => o.id !== w.id && o.titleId === w.titleId && o.approval !== 'awaiting' && o.approval !== 'declined')
}

/** A row's details: its facts, a date in the console's date form, with the time of day where the fact says so. */
export function RequestFacts({ w, admin, download }: { w: Wanted; admin: boolean; download?: Download }) {
  return (
    <Facts items={requestFacts(w, admin, download).map((f) => ({ id: f.id, name: f.name, value: f.date ? <DateOrEmpty value={f.date} read={W.noDate} time={f.time} day={f.day} /> : f.value }))} />
  )
}

/** The dialog before a request is removed: its title and its status, and the end of the following where the list proves it. */
export function RemoveRequestDialog({ w, rows, onClose, onConfirm }: { w: Wanted; rows: Wanted[]; onClose: () => void; onConfirm: () => Promise<unknown> }) {
  const D = words.dialog
  return (
    <ActionDialog
      title={D.removeRequest.title}
      facts={[
        { id: 'title', name: D.names.title, value: w.title },
        { id: 'status', name: D.names.status, value: requestStatusWords[requestStatusOf(w.status)] },
        // the last approved request of a title ends its following: said only where the list proves it
        ...(endsFollowing(w, rows) ? [{ id: 'following', name: D.names.following, value: D.removeRequest.ends }] : []),
      ]}
      verb={D.removeRequest.verb}
      danger
      removes={{ table: words.requests.tableLabel, opener: `${words.requests.columns.actions} ${w.title}` }}
      onClose={onClose}
      onConfirm={onConfirm}
    />
  )
}

/** The dialog that asks for a magnet link (or a .torrent address) to grab a request from: a field, checked on save. */
export function MagnetDialog({ w, onClose, onConfirm }: { w: Wanted; onClose: () => void; onConfirm: (source: string) => Promise<unknown> }) {
  const D = words.dialog
  const [source, setSource] = useState('')
  const [problem, setProblem] = useState<string | null>(null)
  return (
    <ActionDialog
      title={D.magnet.title}
      facts={[{ id: 'request', name: D.names.request, value: w.title }]}
      verb={D.magnet.verb}
      onClose={onClose}
      onConfirm={() => onConfirm(source)}
      check={() => {
        const p = magnetProblem(source)
        setProblem(p)
        return !p
      }}
      field={(busy) => (
        <Field label={D.magnet.label} error={problem ?? undefined}>
          <Input
            value={source}
            disabled={busy}
            onChange={(e) => {
              setSource(e.currentTarget.value)
              setProblem(null)
            }}
          />
        </Field>
      )}
    />
  )
}

export function Requests({
  api,
  rows,
  load,
  downloads,
  admin,
  roleKnown = true,
  autoGrab,
  refresh,
}: {
  api: Api
  rows: Wanted[]
  /** Where the list stands: unread, or the last read's failure. */
  load: Load
  downloads: Download[]
  admin: boolean
  /** Whether the role is known yet: the console learns it after its first paint, and the opening tab waits for it. */
  roleKnown?: boolean
  autoGrab: boolean
  refresh: () => void
}) {
  // the place a title's page was opened from: back from it brings this view as it was left (lib/viewstate.ts)
  const root = useRef<HTMLDivElement>(null)
  const kept = useRef(keptOf(window.history.state, 'requests')).current
  const start = useRef(requestsViewFrom(kept?.state)).current
  const [q, setQ] = useState(start.q)
  const [status, setStatus] = useState(start.status)
  // the order of the rows: none until the reader presses a header, and then the one pressed
  const [sort, setSort] = useState<DataTableSort | null>(start.sort)
  const [busy, setBusy] = useState('')
  const [picking, setPicking] = useState<Wanted | null>(null)
  const [error, setError] = useState<Failure | null>(null)
  // the dialog that is open: remove the request, or grab it by a magnet link
  const [asking, setAsking] = useState<{ kind: 'remove' | 'magnet'; w: Wanted } | null>(null)

  // A followed movie downloads as its target's grab: the download names the grab.
  const downloadsOf = (w: Wanted) =>
    downloads.filter(
      (d) =>
        (d.wantedId === w.id || (!!w.progress?.movie?.grabId && d.wantedId === w.progress.movie.grabId)) &&
        isUnderWay(d),
    )

  // run an action on a request; it throws where it failed
  async function run(id: string, fn: () => Promise<unknown>) {
    setBusy(id)
    setError(null)
    try {
      await fn()
      refresh()
    } finally {
      setBusy('')
    }
  }
  // an action without a dialog: its failure is the banner over the table
  async function act(id: string, fn: () => Promise<unknown>) {
    try {
      await run(id, fn)
    } catch (e) {
      setError(failureOf(e))
    }
  }

  // the numbers of one of them, for the row's details
  const downloadOf = (w: Wanted): Download | undefined => downloadsOf(w)[0]

  const columns = requestColumns({
    admin,
    autoGrab,
    busy,
    downloadsOf,
    onApprove: (w) => void act(w.id + ':approve', () => api.approve(w.id, w.approval)),
    onDecline: (w) => void act(w.id + ':decline', () => api.decline(w.id, w.approval)),
    onFindGrab: (w) => void act(w.id, () => api.autograb(w.id)),
    onReleases: setPicking,
    onMagnet: (w) => setAsking({ kind: 'magnet', w }),
    onRemove: (w) => setAsking({ kind: 'remove', w }),
  })

  const details = (w: Wanted): ReactNode => (
    <RequestFacts w={w} admin={admin} download={downloadOf(w)} />
  )

  // the tab is a picked or kept one, else the opening one (see openingTab) once the rows are read and the role is known:
  // until then no tab is chosen and the loading state is drawn
  const counts = tabCounts(rows)
  const { tab, pick } = useOpeningTab(start.tab, load.loaded && roleKnown, () => openingTab(rows, admin))
  useKeepView('requests', root, () => ({ tab, q, status, sort }))

  const filtered = useMemo(() => (tab === null ? [] : filterRequests(rows, tab, q, status, admin)), [rows, tab, q, status, admin])
  const filtersActive = !!(q.trim() || status)
  const clearFilters = () => {
    setQ('')
    setStatus('')
  }
  // "clear all" brings back the opening order too: the one the server gives
  const clearAll = () => {
    clearFilters()
    setSort(null)
  }
  // the rows the list was left with are drawn at once, not grown to by presses
  const { growing, growingStart } = useRestorePlace(root, kept, filtered.length > 0, PAGE, REQUESTS_POPIN)
  const tabs: FilterTab[] = REQUEST_TABS.map((id) => ({
    id,
    label: W.tabs[id],
    count: load.loaded && tab !== null ? counts[id] : undefined,
    state: attentionOf(id, counts, admin),
  }))

  const state = listStateOf(tab, load, filtered.length)

  return (
    <div className="acq__view" ref={root}>
      <HoldingList root={root}>
        <DataTable<Wanted> aria-label={W.tableLabel} columns={columns} rows={[]} rowKey={(w) => w.id} sort={sort} onSortChange={setSort} popinBelow={REQUESTS_POPIN} dense className="acq-list" loading />
      </HoldingList>
      <Worklist
        title={W.title}
        headingLevel={2}
        tabs={tabs}
        activeTab={tab ?? NONE}
        onTabChange={(id) => pick(id as RequestTab)}
        tabsLabel={W.tabsLabel}
        messages={
          error || (load.failure && state !== 'failed') ? (
            <>
              {error && <FailureBanner failure={error} onDismiss={() => setError(null)} />}
              {/* a refresh that failed over a list on screen: the list stays, the banner says why it may be old */}
              {load.failure && state !== 'failed' && <FailureBanner failure={load.failure} onRetry={refresh} />}
            </>
          ) : undefined
        }
        filterBar={
          rows.length > 0 ? (
            <FilterBar
              search={{ value: q, onChange: setQ, placeholder: admin ? W.search.placeholder : W.search.placeholderUser, label: W.search.label }}
              filters={[
                {
                  type: 'select',
                  id: 'status',
                  label: W.facets.status,
                  value: status,
                  onChange: setStatus,
                  options: [{ value: '', label: W.facets.any }, ...REQUEST_FACETS.map((id) => ({ value: id, label: requestStatusWords[id] }))],
                },
                // the order, also where its column stands under the row; the opening order is the one the server gives
                sortFilter({ columns, sort, onSort: setSort, opening: null }),
              ]}
              resultCount={filtersActive ? fill(words.library.resultCount, { shown: formatCount(filtered.length), total: formatCount(counts[tab ?? 'all']) }) : undefined}
              onClearAll={clearAll}
            />
          ) : undefined
        }
      >
        {state === 'failed' && load.failure ? (
          <LoadFailed failure={load.failure} onRetry={refresh} />
        ) : (
          <DataTable<Wanted>
            aria-label={W.tableLabel}
            columns={columns}
            rows={filtered}
            rowKey={(w) => w.id}
            sort={sort}
            onSortChange={setSort}
            popinBelow={REQUESTS_POPIN}
            rowDetails={details}
            hasRowDetails={(w) => hasRequestDetails(w, admin, downloadOf(w))}
            rowHighlight={(w) => (w.status === 'failed' ? 'error' : undefined)}
            dense
            className="acq-list"
            growing={growing}
            growingStart={growingStart}
            growingResetKey={`${tab}|${q}|${status}|${sort?.columnId ?? ''}|${sort?.direction ?? ''}`}
            {...tableState(state, <NothingYet title={filtersActive && rows.length > 0 ? W.noMatch : W.empty} />)}
          />
        )}
      </Worklist>
      {asking?.kind === 'remove' && (
        <RemoveRequestDialog
          w={asking.w}
          rows={rows}
          onClose={() => setAsking(null)}
          onConfirm={() => run(asking.w.id, () => api.remove(asking.w.id))}
        />
      )}
      {asking?.kind === 'magnet' && (
        <MagnetDialog
          w={asking.w}
          onClose={() => setAsking(null)}
          onConfirm={(source) => run(asking.w.id, () => api.grabMagnet(asking.w.id, source))}
        />
      )}
      {picking && (
        <ReleasePicker
          title={`${picking.title}${picking.year ? ` (${picking.year})` : ''}`}
          load={() => api.releases(picking.id)}
          pick={(c) => api.pick(picking.id, c)}
          onClose={() => setPicking(null)}
          onGrabbed={refresh}
        />
      )}
    </div>
  )
}
