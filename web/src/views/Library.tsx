// Library: every title acquire tracks, movies and series, as a worklist built
// like the missing view: tabs with the totals, a search by title, year or
// TMDB id, three facets, a sort, and a table that grows a hundred rows at a
// time. One fact per column; a title's status is one value from a short list,
// which the server decides (GET /api/titles), so every client shows the same.
//
// The tab, the search, the facets and the sort are kept in the address
// (lib/library.ts), so a filtered list can be linked and survives a reload.
// About 2,500 rows on a real installation: they are read in one call and
// filtered and sorted in memory.
import { useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import {
  Banner,
  Button,
  DataTable,
  EmptyState,
  FilterBar,
  IdentifierCell,
  StatusCell,
  Worklist,
  defineStates,
  formatCount,
  type DataTableColumn,
  type DataTableSort,
  type FilterTab,
} from '@nalet/design-system'
import type { Api, LibraryStatus, TitleRow } from '../lib/api'
import {
  DEFAULT_QUERY,
  SORTS,
  STATUS_IDS,
  cleared,
  filterTitles,
  knownTabCounts,
  libraryAddress,
  resultCount,
  seasonsText,
  sortTitles,
  sortedByHeader,
  sortedBySelect,
  titleHref,
  type LibraryQuery,
  type LibraryTab,
} from '../lib/library'
import { DateOrEmpty, Empty, TitleLink, TitleLinks } from '../components/Bits'
import { titleStatusWords, words } from '../lib/words'
import { keptOf, useKeepView, useRestorePlace } from '../lib/viewstate'

const PAGE = 100

/**
 * The table width at and below which its low columns move under the title (its medium ones follow at the default 480).
 * Measured, with a title keeping 7rem: a box of 871 shows all eleven columns with nothing wider than the box, so 870
 * (swept box by box in the harness). The widest box the console gives the table is 886, so it shows every column there.
 */
export const POPIN = { low: 870 } as const
const W = words.library

/** A title's status as the design system's Status shows it: its state and its words. */
export const TITLE_STATES = defineStates<LibraryStatus>({
  notMonitored: { state: 'neutral', text: titleStatusWords.notMonitored },
  notRead: { state: 'neutral', text: titleStatusWords.notRead },
  unknown: { state: 'warning', text: titleStatusWords.unknown },
  failed: { state: 'error', text: titleStatusWords.failed },
  missing: { state: 'warning', text: titleStatusWords.missing },
  onTheWay: { state: 'information', text: titleStatusWords.onTheWay },
  upcoming: { state: 'neutral', text: titleStatusWords.upcoming },
  complete: { state: 'success', text: titleStatusWords.complete },
})

/** A count, as a number; a zero shows as 0. The empty mark is for no value only. */
function Count({ n }: { n: number }) {
  return <>{formatCount(n)}</>
}

/** The title, a link to its page. */
function TitleName({ row }: { row: TitleRow }) {
  return <IdentifierCell title={<TitleLink id={row.titleId}>{row.title}</TitleLink>} />
}

/**
 * A header of more than one word on two lines, so eleven columns fit beside
 * the list of views: the table's headers do not wrap, and it pops columns in
 * under the title only at 720 pixels of its own width and below. A popped-in
 * value takes the header's words on one line (popinLabel).
 */
function stacked(text: string): { header: ReactNode; popinLabel: string } {
  const words = text.split(' ')
  if (words.length < 2) return { header: text, popinLabel: text }
  const half = Math.ceil(words.length / 2)
  return {
    header: (
      <>
        {words.slice(0, half).join(' ')}
        <br />
        {words.slice(half).join(' ')}
      </>
    ),
    popinLabel: text,
  }
}

const count = (id: string, header: string, value: (r: TitleRow) => number, importance: 'high' | 'medium' | 'low'): DataTableColumn<TitleRow> => ({
  id,
  ...stacked(header),
  align: 'right',
  importance,
  sortable: false,
  cell: (r) => <Count n={value(r)} />,
})

/**
 * The library's columns, in their order. The table moves them under the
 * title by its own width: at 720 pixels and below the year, the kind, the
 * episodes, the held, the seasons missing and the next air date; at 480 and
 * below missing, on the way and upcoming too. Status stays beside the title.
 */
export const LIBRARY_COLUMNS: DataTableColumn<TitleRow>[] = [
  { id: 'title', header: W.columns.title, cell: (r) => <TitleName row={r} />, importance: 'high' },
  {
    id: 'year',
    header: W.columns.year,
    align: 'right',
    importance: 'low',
    cell: (r) => (r.year > 0 ? String(r.year) : <Empty read={W.noYear} />),
  },
  { id: 'kind', header: W.columns.kind, importance: 'low', sortable: false, cell: (r) => W.kind[r.kind] },
  count('episodes', W.columns.episodes, (r) => r.episodes, 'low'),
  count('held', W.columns.held, (r) => r.held, 'low'),
  { ...count('missing', W.columns.missing, (r) => r.missing, 'medium'), sortable: true, firstSortDirection: 'descending' },
  count('onTheWay', W.columns.onTheWay, (r) => r.onTheWay, 'medium'),
  count('upcoming', W.columns.upcoming, (r) => r.upcoming, 'medium'),
  {
    id: 'seasonsMissing',
    ...stacked(W.columns.seasonsMissing),
    importance: 'low',
    sortable: false,
    cell: (r) => seasonsText(r) || <Empty read={W.noSeasons} />,
  },
  {
    id: 'nextAir',
    ...stacked(W.columns.nextAirDate),
    importance: 'low',
    cell: (r) => <DateOrEmpty value={r.nextAirAt} read={W.noDate} />,
  },
  { id: 'status', header: W.columns.status, importance: 'high', sortable: false, cell: (r) => <StatusCell {...TITLE_STATES[r.status]} /> },
]

/**
 * The table the rows fill. The browser sorts the rows (sortTitles) before they get here, so the table sorts nothing
 * itself (manualSort); a column without sortable: false is then a sort button.
 */
export function LibraryTable({
  rows,
  sort,
  onSortChange,
  onRowPress,
  growing = PAGE,
  growingResetKey,
}: {
  rows: TitleRow[]
  sort: DataTableSort
  onSortChange: (next: DataTableSort) => void
  /** A row leads where its title's link does. */
  onRowPress?: (row: TitleRow) => void
  /** The rows drawn at first, and the rows "show more" adds. */
  growing?: number
  growingResetKey?: unknown
}) {
  return (
    <DataTable<TitleRow>
      aria-label={W.tableLabel}
      columns={LIBRARY_COLUMNS}
      rows={rows}
      rowKey={(r) => r.titleId}
      onRowPress={onRowPress}
      sort={sort}
      onSortChange={onSortChange}
      manualSort
      popinBelow={POPIN}
      dense
      growing={growing}
      growingResetKey={growingResetKey}
    />
  )
}

export function Library({
  api,
  tick,
  start = DEFAULT_QUERY,
  onAddress,
}: {
  api: Api
  tick: number
  /** The state the address names when the view opens. */
  start?: LibraryQuery
  /** The state changed: its address, to put in place of the current one. */
  onAddress?: (address: string) => void
}) {
  const [rows, setRows] = useState<TitleRow[]>([])
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [s, setS] = useState<LibraryQuery>(start)
  // how many rows were shown and where the content was scrolled, for the way back from a title's page: the filter is in
  // the address, this is in the history entry (lib/viewstate.ts)
  const root = useRef<HTMLDivElement>(null)
  const kept = useRef(keptOf(window.history.state, 'library')).current
  useKeepView('library', root, () => ({}))

  const load = useCallback(async () => {
    try {
      setRows(await api.titles())
      setLoadError('')
    } catch (e) {
      setLoadError(String((e as Error).message || e))
    } finally {
      setLoading(false)
    }
  }, [api])

  useEffect(() => {
    void load()
    const t = setInterval(() => void load(), 60000)
    return () => clearInterval(t)
  }, [load, tick])

  const set = (next: Partial<LibraryQuery>) => setS((prev) => ({ ...prev, ...next }))
  const address = libraryAddress(s)
  useEffect(() => {
    onAddress?.(address)
  }, [address, onAddress])

  const shown = useMemo(() => sortTitles(filterTitles(rows, s), s.sort, s.dir), [rows, s])
  const growing = useRestorePlace(root, kept, shown.length > 0, PAGE)
  const count = resultCount(rows, shown.length, s.tab)
  const filtersActive = !!(s.q.trim() || s.status || s.runs || s.request)
  const clearFilters = () => setS(cleared)

  const totals = knownTabCounts(rows, loading, loadError)
  const tabs: FilterTab[] = (['all', 'series', 'movies'] as const).map((id) => ({
    id,
    label: W.tabs[id],
    count: totals?.[id],
  }))

  const sort: DataTableSort = { columnId: s.sort, direction: s.dir }
  const onSortChange = (next: DataTableSort) => setS((prev) => sortedByHeader(prev, next))
  // a row leads where its title's link does, the way the console opens a title's page
  const openTitle = useContext(TitleLinks)
  const openRow = (r: TitleRow) => {
    const href = titleHref(r)
    if (openTitle) openTitle(href)
    else window.location.hash = href
  }

  let body: ReactNode
  if (loading && !rows.length && !loadError) {
    body = (
      <DataTable<TitleRow>
        aria-label={W.tableLabel}
        columns={LIBRARY_COLUMNS}
        rows={[]}
        rowKey={(r) => r.titleId}
        loading
        popinBelow={POPIN}
        dense
        // the table drawn here is the one the rows fill: it starts with the page it grows by
        growing={PAGE}
        empty={<p className="acq__note">{W.loading}</p>}
      />
    )
  } else if (!rows.length && loadError) {
    body = (
      <EmptyState
        illustration="error"
        title={W.loadFailed}
        description={W.loadFailedLine}
        headingLevel={3}
        actions={<Button onClick={() => void load()}>{W.tryAgain}</Button>}
        details={loadError}
      />
    )
  } else if (!rows.length) {
    body = <EmptyState illustration="empty" title={W.empty} description={W.emptyLine} headingLevel={3} />
  } else if (!shown.length) {
    body = (
      <EmptyState
        illustration="search"
        title={W.noMatch}
        description={W.noMatchLine}
        headingLevel={3}
        actions={<Button onClick={clearFilters}>{W.clearFilters}</Button>}
      />
    )
  } else {
    body = <LibraryTable rows={shown} sort={sort} onSortChange={onSortChange} onRowPress={openRow} growing={growing} growingResetKey={address} />
  }

  const any = { value: '', label: W.facets.any }
  return (
    <div className="acq__view" ref={root}>
      <Worklist
        title={W.title}
        headingLevel={2}
        tabs={tabs}
        activeTab={s.tab}
        onTabChange={(id) => set({ tab: id as LibraryTab })}
        tabsLabel={W.tabsLabel}
        messages={
          loadError && rows.length ? (
            <Banner
              state="warning"
              details={loadError}
              actions={
                <Button size="sm" variant="ghost" onClick={() => void load()}>
                  {W.tryAgain}
                </Button>
              }
            >
              {W.refreshFailed}
            </Banner>
          ) : undefined
        }
        filterBar={
          rows.length > 0 ? (
            <FilterBar
              search={{ value: s.q, onChange: (q) => set({ q }), placeholder: W.search.placeholder, label: W.search.label }}
              filters={[
                {
                  type: 'select',
                  id: 'status',
                  label: W.facets.status,
                  value: s.status,
                  onChange: (v) => set({ status: v as LibraryQuery['status'] }),
                  options: [any, ...STATUS_IDS.map((id) => ({ value: id, label: titleStatusWords[id] }))],
                },
                {
                  type: 'select',
                  id: 'runs',
                  label: W.facets.runs,
                  value: s.runs,
                  onChange: (v) => set({ runs: v as LibraryQuery['runs'] }),
                  options: [any, { value: 'running', label: W.runs.running }, { value: 'ended', label: W.runs.ended }],
                },
                {
                  type: 'select',
                  id: 'request',
                  label: W.facets.request,
                  value: s.request,
                  onChange: (v) => set({ request: v as LibraryQuery['request'] }),
                  options: [any, { value: 'followed', label: W.request.followed }, { value: 'none', label: W.request.none }],
                },
                {
                  // the sort, also where its column is not shown (a narrow screen)
                  type: 'select',
                  id: 'sort',
                  label: W.sort.label,
                  value: s.sort,
                  emptyValue: DEFAULT_QUERY.sort,
                  onChange: (v) => setS((prev) => sortedBySelect(prev, v)),
                  options: SORTS.map((id) => ({ value: id, label: W.sort[id] })),
                },
              ]}
              resultCount={
                filtersActive
                  ? W.resultCount.replace('{shown}', formatCount(count.shown)).replace('{total}', formatCount(count.total))
                  : undefined
              }
              onClearAll={clearFilters}
            />
          ) : undefined
        }
      >
        {body}
      </Worklist>
    </div>
  )
}
