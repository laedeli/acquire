// Downloads: every client job, live, one fact per column: its title, the client, its state, how far it is, its speed
// and the time left, and when it finished. The tabs count the downloads by state (failed, active, completed,
// imported), and the opening tab is the failed ones for an admin, so a failure stays visible instead of vanishing.
// A row's details hold what the columns have no room for: the failure's reason, the
// size and what is done of it, the people it comes from and the client's own state. The client's numbers stand over the list, one row each.
// The value logic is in lib/downloads.ts.
import { useMemo, useRef, useState, type ReactNode } from 'react'
import {
  ActionMenu,
  DataTable,
  Facts,
  FilterBar,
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
import type { Api, ClientStatus, Download } from '../lib/api'
import { ActionDialog } from '../components/ActionDialog'
import { ClientTable, DateOrEmpty, Empty, Progress, TitleLink } from '../components/Bits'
import { downloadBar, isStalled } from '../lib/progress'
import { FailureBanner, HoldingList, LoadFailed, NothingYet, tableState } from '../components/States'
import { failureOf, type Failure, type Load } from '../lib/states'
import { NONE, listStateOf, useOpeningTab } from '../lib/opening'
import { eta, speed } from '../lib/format'
import { telemetryFacts, type Fact } from '../lib/requests'
import {
  DOWNLOAD_FACETS,
  DOWNLOAD_TABS,
  attentionOf,
  downloadStateOf,
  downloadsViewFrom,
  filterDownloads,
  isPaused,
  isUnderWay,
  nameOf,
  openingTab,
  tabCounts,
  type DownloadTab,
} from '../lib/downloads'
import { downloadStateWords, words } from '../lib/words'

export { downloadStateOf }

const W = words.downloads
const D = words.dialog

/** How many rows the table draws first, and adds at each press of "show more". */
const PAGE = 100

/** The table widths (px) at and below which the low columns, and then the medium ones, move under the row. Measured in a production build of the harness, for an admin, on the widest value each column can show: the longest state word, a full per cent, the longest speed and time left the formatters give, and a finished date with its time. 772 px to show every column (the table's smallest width with those values is 771.7), 471 to show all but the low ones; each fold width is the widest box that still folds. A table is never wider than its box above them. The title keeps 6rem and breaks anywhere past that. Measured again with the header buttons and the order set on each sortable column in turn: 771.7 px with or without an order, so both fold widths hold. */
export const DOWNLOADS_POPIN = { low: 771, medium: 470 } as const

/** A download's state as the design system's Status shows it. */
export const DOWNLOAD_STATES = defineStates<keyof typeof downloadStateWords>({
  queued: { state: 'neutral', text: downloadStateWords.queued },
  downloading: { state: 'information', text: downloadStateWords.downloading },
  paused: { state: 'neutral', text: downloadStateWords.paused },
  completed: { state: 'success', text: downloadStateWords.completed },
  imported: { state: 'success', text: downloadStateWords.imported },
  failed: { state: 'error', text: downloadStateWords.failed },
  unknown: { state: 'warning', text: downloadStateWords.unknown },
})

/** The state of a download that downloads at no speed. */
const STALLED = { state: 'warning', text: words.downloads.progress.stalled } as const

/**
 * Whether removing a download makes its targets wanted again and blocks its release, as far as the row proves it: the
 * server does both only for a target grab's download (its id starts with "tg_", and the list names the grab's title)
 * while the grab is pending, grabbed or downloaded. The row has no grab state; a download still queued or running is
 * one whose grab is in flight. A download with no grab, or a request's own, gets neither.
 */
export function removeFreesTargets(d: Download): boolean {
  return d.wantedId.startsWith('tg_') && !!d.titleId && isUnderWay(d)
}

const keyOf =(d: Download) => d.adapter + ':' + d.clientJobId

/** What a download's row says beyond its columns: the reason of a failure, then the facts of its numbers. */
export function downloadFacts(d: Download): Fact[] {
  const numbers = telemetryFacts(d).filter((f) => f.id !== 'speed' && f.id !== 'left')
  return [...(d.error ? [{ id: 'reason', name: W.facts.reason, value: d.error }] : []), ...numbers]
}

/** A download's status as its cell draws it: one term, where a download that downloads at no speed is stalled, as the server says it, not "downloading". */
export const downloadStatusSpec = (d: Download): StateSpec => (isStalled(d) ? STALLED : DOWNLOAD_STATES[downloadStateOf(d.state)])

type Actions = { admin: boolean; busy: string; onControl: (d: Download, action: 'pause' | 'resume' | 'cancel' | 'import') => void }

/** The columns of the downloads table, in their order: title, client, state, progress, speed, left, finished, actions (an admin's). */
export function downloadColumns(a: Actions): DataTableColumn<Download>[] {
  const C = W.columns
  return [
    {
      id: 'title',
      header: C.title,
      importance: 'high',
      cell: (d) => (
        <span className="acq__mono acq__release">{d.titleId ? <TitleLink id={d.titleId}>{nameOf(d)}</TitleLink> : nameOf(d)}</span>
      ),
      // by the name the cell draws: the title, else the id of the job
      sortValue: nameOf,
    },
    { id: 'client', header: C.client, importance: 'medium', sortable: false, cell: (d) => d.adapter },
    {
      id: 'state',
      header: C.state,
      importance: 'high',
      cell: (d) => <StatusCell {...downloadStatusSpec(d)} />,
      // by the term the cell draws, the most urgent first
      compare: (x, y) => byStatus(downloadStatusSpec(x), downloadStatusSpec(y)),
    },
    {
      id: 'progress',
      header: C.progress,
      importance: 'medium',
      sortable: false,
      cell: (d) => <Progress name={d.title || d.clientJobId} value={d.progressPct} bar={downloadBar(d)} />,
    },
    { id: 'speed', header: C.speed, align: 'right', importance: 'low', sortable: false, cell: (d) => speed(d.speedBps) || <Empty read={W.noSpeed} /> },
    { id: 'left', header: C.left, align: 'right', importance: 'low', sortable: false, cell: (d) => eta(d.etaSec) || <Empty read={W.noLeft} /> },
    {
      id: 'finished',
      header: C.finished,
      importance: 'low',
      cell: (d) => <DateOrEmpty value={d.finishedAt} read={W.noFinish} time />,
      // by the moment, the newest first
      sortValue: (d) => momentOf(d.finishedAt),
      firstSortDirection: 'descending',
    },
    ...(a.admin
      ? [
          {
            id: 'actions',
            header: <span className="acq__sr">{C.actions}</span>,
            align: 'right' as const,
            width: 44,
            sortable: false,
            cell: (d: Download) => <ActionMenu label={`${C.actions} ${d.title || d.clientJobId}`} loading={a.busy === d.adapter + d.clientJobId} items={downloadActions(d, a)} />,
          },
        ]
      : []),
  ]
}

/** What an admin may do with a download, as the items of its menu: each is there, and off where it does not apply. */
export function downloadActions(d: Download, a: Pick<Actions, 'onControl'>) {
  const A = W.actions
  const live = isUnderWay(d)
  return [
    { id: 'pause', label: A.pause, disabled: !live || isPaused(d), onSelect: () => a.onControl(d, 'pause') },
    { id: 'resume', label: A.resume, disabled: !live, onSelect: () => a.onControl(d, 'resume') },
    { id: 'start', label: A.start, disabled: !d.importStopped, onSelect: () => a.onControl(d, 'import') },
    { id: 'cancel', label: A.cancel, danger: true, onSelect: () => a.onControl(d, 'cancel') },
  ]
}

export function Downloads({
  api,
  rows,
  load,
  clients,
  admin,
  roleKnown = true,
  refresh,
}: {
  api: Api
  rows: Download[]
  /** Where the list stands: unread, or the last read's failure. */
  load: Load
  clients: ClientStatus[]
  admin: boolean
  /** Whether the role is known yet: the console learns it after its first paint, and the opening tab waits for it. */
  roleKnown?: boolean
  refresh: () => void
}) {
  // the place a title's page was opened from: back from it brings this view as it was left (lib/viewstate.ts)
  const root = useRef<HTMLDivElement>(null)
  const kept = useRef(keptOf(window.history.state, 'downloads')).current
  const start = useRef(downloadsViewFrom(kept?.state)).current
  const [q, setQ] = useState(start.q)
  const [stateFilter, setStateFilter] = useState(start.state)
  // the order of the rows: none until the reader presses a header, and then the one pressed
  const [sort, setSort] = useState<DataTableSort | null>(start.sort)
  const [busy, setBusy] = useState('')
  const [error, setError] = useState<Failure | null>(null)

  // the download whose cancelling is asked for
  const [cancelling, setCancelling] = useState<Download | null>(null)

  // send an action on a download; it throws where it failed
  async function send(d: Download, action: 'pause' | 'resume' | 'cancel' | 'import') {
    setBusy(d.adapter + d.clientJobId)
    setError(null)
    try {
      await api.control(d.adapter, d.clientJobId, action)
      refresh()
    } finally {
      setBusy('')
    }
  }

  async function control(d: Download, action: 'pause' | 'resume' | 'cancel' | 'import') {
    if (action === 'cancel') return setCancelling(d)
    try {
      await send(d, action)
    } catch (e) {
      setError(failureOf(e))
    }
  }

  const details = (d: Download): ReactNode => <Facts items={downloadFacts(d)} />

  // the tab is a picked or kept one, else the opening one (see openingTab) once the rows are read and the role is known:
  // until then no tab is chosen and the loading state is drawn
  const counts = tabCounts(rows)
  const { tab, pick } = useOpeningTab(start.tab, load.loaded && roleKnown, () => openingTab(rows, admin))
  useKeepView('downloads', root, () => ({ tab, q, state: stateFilter, sort }))

  const filtered = useMemo(() => (tab === null ? [] : filterDownloads(rows, tab, q, stateFilter)), [rows, tab, q, stateFilter])
  const filtersActive = !!(q.trim() || stateFilter)
  const clearFilters = () => {
    setQ('')
    setStateFilter('')
  }
  // "clear all" brings back the opening order too: the one the server gives
  const clearAll = () => {
    clearFilters()
    setSort(null)
  }
  // the rows the list was left with are drawn at once, not grown to by presses
  const { growing, growingStart } = useRestorePlace(root, kept, filtered.length > 0, PAGE, DOWNLOADS_POPIN)
  const tabs: FilterTab[] = DOWNLOAD_TABS.map((id) => ({
    id,
    label: W.tabs[id],
    count: load.loaded && tab !== null ? counts[id] : undefined,
    state: attentionOf(id, counts, admin),
  }))

  const state = listStateOf(tab, load, filtered.length)

  const columns = downloadColumns({ admin, busy, onControl: (d, action) => void control(d, action) })

  return (
    <div className="acq__view" ref={root}>
      <HoldingList root={root}>
        <DataTable<Download>
          aria-label={W.title}
          columns={columns}
          rows={[]}
          rowKey={keyOf}
          sort={sort}
          onSortChange={setSort}
          popinBelow={DOWNLOADS_POPIN}
          dense
          className="acq-list"
          loading
        />
      </HoldingList>
      <Worklist
        title={W.title}
        headingLevel={2}
        tabs={tabs}
        activeTab={tab ?? NONE}
        onTabChange={(id) => pick(id as DownloadTab)}
        tabsLabel={W.tabsLabel}
        // the clients are facts about the whole list: under the heading, over the tabs, outside the tab panel
        headerInfo={
          clients.length > 0 ? (
            <div className="acq__clients">
              <ClientTable clients={clients} />
            </div>
          ) : undefined
        }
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
              search={{ value: q, onChange: setQ, placeholder: W.search.placeholder, label: W.search.label }}
              filters={[
                {
                  type: 'select',
                  id: 'state',
                  label: W.facets.state,
                  value: stateFilter,
                  onChange: setStateFilter,
                  options: [{ value: '', label: W.facets.any }, ...DOWNLOAD_FACETS.map((id) => ({ value: id, label: downloadStateWords[id] }))],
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
          <DataTable<Download>
            aria-label={W.title}
            columns={columns}
            rows={filtered}
            rowKey={keyOf}
            sort={sort}
            onSortChange={setSort}
            popinBelow={DOWNLOADS_POPIN}
            rowDetails={details}
            hasRowDetails={(d) => downloadFacts(d).length > 0}
            rowHighlight={(d) => (d.state === 'failed' ? 'error' : undefined)}
            dense
            className="acq-list"
            growing={growing}
            growingStart={growingStart}
            growingResetKey={`${tab}|${q}|${stateFilter}|${sort?.columnId ?? ''}|${sort?.direction ?? ''}`}
            {...tableState(state, <NothingYet title={filtersActive && rows.length > 0 ? W.noMatch : W.empty} />)}
          />
        )}
      </Worklist>
      {cancelling && (
        <ActionDialog
          title={D.cancelDownload.title}
          facts={[
            { id: 'download', name: D.names.download, value: cancelling.title || cancelling.clientJobId },
            // what the server does besides, said only where the row proves it: the request is wanted again, and the release is not taken for it again
            ...(removeFreesTargets(cancelling)
              ? [
                  { id: 'request', name: D.names.request, value: D.cancelDownload.request },
                  { id: 'release', name: D.names.release, value: D.cancelDownload.release },
                ]
              : []),
          ]}
          verb={D.cancelDownload.verb}
          danger
          removes={{ table: W.title, opener: `${W.columns.actions} ${cancelling.title || cancelling.clientJobId}` }}
          onClose={() => setCancelling(null)}
          onConfirm={() => send(cancelling, 'cancel')}
        />
      )}
    </div>
  )
}
