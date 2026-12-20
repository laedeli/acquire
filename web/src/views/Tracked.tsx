// What acquire tracks of a title, on the title's page (views/Title.tsx): the
// head's facts as names and values, a series' seasons in a table — the newest
// first, each opening to its episodes — and the targets in a table of their
// own, an episode or a movie each, one fact per column. A row's free text — the
// server's reason, the best release, the newest grabs — is in its details. An
// admin grabs from here what the missing view grabs: on a row (pick a release,
// grab now, replace the file of a held one), on a season and on the title (grab
// all missing) and on the rows ticked (grab N selected); a grab of more than one
// target is confirmed with its count.
//
// The statuses are the server's (GET /api/titles/{id}); the value logic is in
// lib/tracked.ts.
import { fill } from '../lib/fill'
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import {
  ActionMenu,
  Banner,
  Button,
  DataTable,
  EmptyState,
  Facts,
  IdentifierCell,
  Modal,
  NumberCell,
  SelectionToolbar,
  StatusCell,
  defineStates,
  formatCount,
  toast,
  type DataTableColumn,
  type DataTableSelectionChange,
} from '@nalet/design-system'
import { Download } from 'lucide-react'
import type { Api, TargetStatus, TrackedGrab, TrackedSeason, TrackedTarget, TrackedTitle } from '../lib/api'
import { DatedFacts, DateOrEmpty, Empty } from '../components/Bits'
import { ReleasePicker } from '../components/ReleasePicker'
import {
  detailItems,
  grabChanged,
  grabStateOf,
  grabViaText,
  grabNotice,
  factRows,
  grabbable,
  hasDetails,
  hasEpisodes,
  missingIds,
  needsConfirm,
  numberText,
  openSeasonKeys,
  progressText,
  replaceable,
  resultText,
  seasonKey,
  seasonName,
  selectionAfterGrab,
  sendGrab,
  targetName,
  targetsOfSeason,
  type FactRow,
  type GrabNotice,
} from '../lib/tracked'
import { grabStateWords, targetStatusWords, words } from '../lib/words'
import { TITLE_STATES } from './Library'

const W = words.titlePage

/**
 * The table widths (px) at and below which a table's low columns, and then its medium ones, move under the row header.
 * Measured in the harness with every column drawn (web/harness, the widest content of its cases: a status of two words,
 * "nothing found", a title that wraps): the seasons table needs 722 px for all nine columns and 475 for the five of high
 * and medium. The episodes table, inside a season's row, has fixed column widths (EPISODE_WIDTHS) so a column stands at
 * the same place in every season: swept in the harness, the five high and medium columns show from a box of 573 px
 * and all eight from 803 px, with nothing wider than the box. A column pops in at the width its predecessors need and
 * no earlier. The newest grabs keep all four columns at the narrowest box
 * measured (326 px): the release name breaks anywhere.
 */
export const SEASONS_POPIN = { low: 730, medium: 480 } as const
export const EPISODES_POPIN = { low: 800, medium: 570 } as const

/**
 * The widths (px) of an episodes table's columns but its title, which takes what is left. Each season's table sizes its
 * columns by these and not by what is in them, so a column stands at the same place in every season of a title.
 */
export const EPISODE_WIDTHS = { number: 52, aired: 96, status: 124, progress: 68, lastSearch: 96, result: 104, releases: 68 } as const
export const GRABS_POPIN = { low: 1, medium: 1 } as const

/** A target's status as the design system's Status shows it. */
export const TARGET_STATES = defineStates<TargetStatus>({
  held: { state: 'success', text: targetStatusWords.held },
  missing: { state: 'warning', text: targetStatusWords.missing },
  onTheWay: { state: 'information', text: targetStatusWords.onTheWay },
  failed: { state: 'error', text: targetStatusWords.failed },
  upcoming: { state: 'neutral', text: targetStatusWords.upcoming },
  notMonitored: { state: 'neutral', text: targetStatusWords.notMonitored },
  unknown: { state: 'warning', text: targetStatusWords.unknown },
})

const Count = ({ n }: { n: number }) => <>{formatCount(n)}</>

/** One column of counts: the system's number cell, right-aligned, a zero shown as 0. */
function counts<Row>(id: string, header: string, value: (r: Row) => number, importance: 'high' | 'medium' | 'low'): DataTableColumn<Row> {
  return { id, header, ...(header.includes(' ') ? { wrapHeader: true } : {}), align: 'right', importance, sortable: false, cell: (r) => <NumberCell value={value(r)} /> }
}

// ── the head's facts ─────────────────────────────────────────────────────────

function factValue(v: FactRow['value']): ReactNode {
  switch (v.type) {
    case 'status':
      return <StatusCell {...TITLE_STATES[v.status]} />
    case 'text':
      return v.text
    case 'count':
      return <Count n={v.n} />
    case 'date':
      return <DateOrEmpty value={v.at} read={W.noDate} day={v.day} />
    case 'empty':
      return <Empty read={v.read} />
  }
}

/** The title's facts, as names and their values. */
export function TitleFacts({ title, admin }: { title: TrackedTitle; admin: boolean }) {
  const items = factRows(title, admin).map((f) => ({ id: f.id, name: f.name, value: factValue(f.value) }))
  return <Facts aria-label={W.facts.label} items={items} columns={3} />
}

// ── a target's row ───────────────────────────────────────────────────────────

/** A row's details: the server's reason and the best release as facts, the newest grabs in a table. */
function Details({ t }: { t: TrackedTarget }) {
  const items = detailItems(t)
  return (
    <div className="acq-tracked__details">
      {items.length > 0 && <DatedFacts items={items} read={W.noDate} />}
      {t.grabs && t.grabs.length > 0 && <GrabsTable grabs={t.grabs} />}
    </div>
  )
}

/** A grab's state as the design system's Status shows it. */
export const GRAB_STATES = defineStates<keyof typeof grabStateWords>({
  pending: { state: 'neutral', text: grabStateWords.pending },
  grabbed: { state: 'information', text: grabStateWords.grabbed },
  downloaded: { state: 'information', text: grabStateWords.downloaded },
  imported: { state: 'success', text: grabStateWords.imported },
  failed: { state: 'error', text: grabStateWords.failed },
  unknown: { state: 'warning', text: grabStateWords.unknown },
})

export const GRAB_COLUMNS: DataTableColumn<TrackedGrab>[] = [
  { id: 'when', header: W.grabs.columns.when, cell: (g) => <DateOrEmpty value={g.createdAt} read={W.noDate} relative={false} />, importance: 'high', sortable: false },
  { id: 'release', header: W.grabs.columns.release, cell: (g) => <span className="acq__mono acq-tracked__release">{g.releaseTitle}</span>, importance: 'high', sortable: false },
  { id: 'via', header: W.grabs.columns.via, cell: (g) => grabViaText(g.via), importance: 'low', sortable: false },
  { id: 'state', header: W.grabs.columns.state, cell: (g) => <StatusCell {...GRAB_STATES[grabStateOf(g.state)]} />, importance: 'medium', sortable: false },
]

function GrabsTable({ grabs }: { grabs: TrackedGrab[] }) {
  return (
    <DataTable<TrackedGrab>
      aria-label={W.grabs.label}
      columns={GRAB_COLUMNS}
      rows={grabs}
      rowKey={(g) => g.id}
      popinBelow={GRABS_POPIN}
      stickyHeader={false}
      dense
    />
  )
}

type RowActions = {
  /** A movie's one target: it has no number and no title of its own, so those columns are not drawn. */
  movie?: boolean
  admin: boolean
  busy: string
  onPick: (t: TrackedTarget) => void
  onGrab: (t: TrackedTarget) => void
  onReplace: (t: TrackedTarget) => void
}

/**
 * The columns of a target's table, in their order: no., title, aired, status, progress, last search, result, releases;
 * a movie's without no. and title.
 */
export function targetColumns(a: RowActions): DataTableColumn<TrackedTarget>[] {
  const E = W.episodes
  const own: DataTableColumn<TrackedTarget>[] = [
    {
      id: 'number',
      header: E.columns.number,
      width: EPISODE_WIDTHS.number,
      align: 'right',
      importance: 'high',
      sortable: false,
      cell: (t) => <IdentifierCell title={numberText(t) ?? <Empty read={E.noNumber} />} />,
    },
    { id: 'title', header: E.columns.title, importance: 'medium', sortable: false, cell: (t) => (t.title ? <span className="acq-tracked__wrap">{t.title}</span> : <Empty read={E.noTitle} />) },
  ]
  return [
    ...(a.movie ? [] : own),
    { id: 'aired', header: E.columns.aired, width: EPISODE_WIDTHS.aired, importance: 'low', sortable: false, cell: (t) => <DateOrEmpty value={t.airDate} read={E.noAired} day /> },
    { id: 'status', header: E.columns.status, width: EPISODE_WIDTHS.status, importance: 'high', sortable: false, cell: (t) => <StatusCell {...TARGET_STATES[t.status]} /> },
    {
      id: 'progress',
      header: E.columns.progress,
      width: EPISODE_WIDTHS.progress,
      align: 'right',
      importance: 'medium',
      sortable: false,
      cell: (t) => progressText(t) ?? <Empty read={E.noProgress} />,
    },
    { id: 'lastSearch', header: E.columns.lastSearch, width: EPISODE_WIDTHS.lastSearch, importance: 'low', sortable: false, cell: (t) => <DateOrEmpty value={t.lastSearchAt} read={E.noSearch} /> },
    { id: 'result', header: E.columns.result, width: EPISODE_WIDTHS.result, importance: 'medium', sortable: false, cell: (t) => resultText(t) ?? <Empty read={E.noResult} /> },
    {
      id: 'releases',
      header: E.columns.releases,
      width: EPISODE_WIDTHS.releases,
      align: 'right',
      importance: 'low',
      sortable: false,
      cell: (t) => <NumberCell value={t.releases} />,
    },
    ...(a.admin
      ? [
          {
            id: 'actions',
            header: <span className="acq__sr">{E.actions}</span>,
            align: 'right' as const,
            width: 44,
            sortable: false,
            cell: (t: TrackedTarget) => (
              <ActionMenu
                label={`${E.actions} ${targetName(t)}`}
                loading={a.busy === t.id}
                items={[
                  { id: 'pick', label: W.actions.pick, disabled: !grabbable(t), onSelect: () => a.onPick(t) },
                  { id: 'grab', label: W.actions.grab, disabled: !grabbable(t), onSelect: () => a.onGrab(t) },
                  { id: 'replace', label: W.actions.replace, disabled: !replaceable(t), onSelect: () => a.onReplace(t) },
                ]}
              />
            ),
          },
        ]
      : []),
  ]
}

type TargetsTableProps = RowActions & {
  label: string
  rows: TrackedTarget[]
  selected: ReadonlySet<string>
  onSelect: (change: DataTableSelectionChange) => void
}

/** A table of targets: a season's episodes, or a movie's one target. */
export function TargetsTable({ label, rows, selected, onSelect, ...actions }: TargetsTableProps) {
  const columns = targetColumns(actions)
  const here = useMemo(() => new Set(rows.filter((t) => selected.has(t.id)).map((t) => t.id)), [rows, selected])
  return (
    <DataTable<TrackedTarget>
      aria-label={label}
      columns={columns}
      rows={rows}
      rowKey={(t) => t.id}
      rowLabel={targetName}
      manualSort
      popinBelow={EPISODES_POPIN}
      selectable={actions.admin}
      isRowSelectable={grabbable}
      selected={here}
      onSelectionChange={(_, change) => onSelect(change)}
      rowDetails={(t) => <Details t={t} />}
      hasRowDetails={hasDetails}
      rowHighlight={(t) => (t.status === 'failed' ? 'error' : undefined)}
      stickyHeader={false}
      growing={100}
      dense
      className={actions.movie ? undefined : 'acq-tracked__episodes'}
      empty={<EmptyState size="sm" illustration="empty" title={W.episodes.empty} headingLevel={4} />}
    />
  )
}

// ── the seasons ──────────────────────────────────────────────────────────────

/** The seasons' columns: season, name, aired, episodes, held, missing, on the way, upcoming, status. */
export function seasonColumns(admin: boolean, busy: string, onGrabSeason: (s: TrackedSeason) => void, missing: (s: TrackedSeason) => number): DataTableColumn<TrackedSeason>[] {
  const S = W.seasons
  return [
    { id: 'season', header: S.columns.season, align: 'right', importance: 'high', sortable: false, cell: (s) => <IdentifierCell title={String(s.season)} /> },
    { id: 'name', header: S.columns.name, importance: 'medium', sortable: false, cell: (s) => (seasonName(s) ? <span className="acq-tracked__wrap">{seasonName(s)}</span> : <Empty read={S.noName} />) },
    { id: 'aired', header: S.columns.aired, importance: 'low', sortable: false, cell: (s) => <DateOrEmpty value={s.airDate} read={S.noAired} day /> },
    counts<TrackedSeason>('episodes', S.columns.episodes, (s) => s.episodes, 'low'),
    counts<TrackedSeason>('held', S.columns.held, (s) => s.held, 'low'),
    counts<TrackedSeason>('missing', S.columns.missing, (s) => s.missing, 'medium'),
    counts<TrackedSeason>('onTheWay', S.columns.onTheWay, (s) => s.onTheWay, 'medium'),
    counts<TrackedSeason>('upcoming', S.columns.upcoming, (s) => s.upcoming, 'low'),
    { id: 'status', header: S.columns.status, importance: 'high', sortable: false, cell: (s) => <StatusCell {...TITLE_STATES[s.status]} /> },
    ...(admin
      ? [
          {
            id: 'actions',
            header: <span className="acq__sr">{S.actions}</span>,
            align: 'right' as const,
            width: 44,
            sortable: false,
            cell: (s: TrackedSeason) => (
              <ActionMenu
                label={fill(S.actionsFor, { season: String(s.season) })}
                loading={busy === `season:${s.season}`}
                items={[{ id: 'grabAll', label: W.actions.grabAll, disabled: missing(s) === 0, onSelect: () => onGrabSeason(s) }]}
              />
            ),
          },
        ]
      : []),
  ]
}

// ── what acquire tracks of the title ─────────────────────────────────────────

/**
 * The facts, then a series' seasons or a movie's target. `onChanged` asks the page to read the title again after a grab;
 * `tick` is not needed here: the page reads it again when the console says something changed.
 */
export function Tracked({ api, title, admin, onChanged }: { api: Api; title: TrackedTitle; admin: boolean; onChanged: () => void }) {
  const series = title.title.kind === 'series'
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [busy, setBusy] = useState('')
  const [notice, setNotice] = useState<Extract<GrabNotice, { kind: 'banner' }> | null>(null)
  // a grab under way: a second one waits for it (state alone would not show it to two clicks in one tick)
  const grabbing = useRef(false)
  const [confirm, setConfirm] = useState<{ ids: string[]; key: string } | null>(null)
  const [picking, setPicking] = useState<{ t: TrackedTarget; replace: boolean } | null>(null)

  // the seasons that open of themselves do so once, as the page first shows them; one the person closed stays closed
  const seen = useRef(new Set<string>())
  const [open, setOpen] = useState<Set<string>>(new Set())
  useEffect(() => {
    const fresh = title.seasons.filter((s) => !seen.current.has(seasonKey(s)))
    if (!fresh.length) return
    fresh.forEach((s) => seen.current.add(seasonKey(s)))
    const add = openSeasonKeys(fresh)
    if (add.length) setOpen((prev) => new Set([...prev, ...add]))
  }, [title.seasons])

  // a target that can no longer be grabbed leaves the selection
  useEffect(() => {
    const can = new Set(title.targets.filter(grabbable).map((t) => t.id))
    setSelected((prev) => (prev.size && [...prev].some((id) => !can.has(id)) ? new Set([...prev].filter((id) => can.has(id))) : prev))
  }, [title.targets])

  const byId = useMemo(() => new Map(title.targets.map((t) => [t.id, t])), [title.targets])
  const everyMissing = useMemo(() => missingIds(title.targets), [title.targets])
  const missingOf = useCallback((s: TrackedSeason) => missingIds(title.targets, s.season).length, [title.targets])

  const onSelect = useCallback((change: DataTableSelectionChange) => {
    setSelected((prev) => {
      const next = new Set(prev)
      for (const k of change.keys) {
        if (change.selected) next.add(k)
        else next.delete(k)
      }
      return next
    })
  }, [])

  async function grab(ids: string[], key: string) {
    if (grabbing.current) return
    grabbing.current = true
    setBusy(key)
    setNotice(null)
    try {
      // in the calls the server takes; one that fails ends it, and what went before it stands
      const outcome = await sendGrab((part) => api.grabTargets(part), ids)
      const said = grabNotice(outcome)
      if (said.kind === 'toast') toast(said.text, { state: 'success' })
      else setNotice(said)
      // only what was not sent stays selected, so that a repeat sends only that
      setSelected(selectionAfterGrab(outcome))
      if (grabChanged(outcome, ids.length)) onChanged()
    } finally {
      grabbing.current = false
      setBusy('')
    }
  }

  /** A grab of more than one target waits for a yes that says how many. */
  const ask = (ids: string[], key: string) => (needsConfirm(ids.length) ? setConfirm({ ids, key }) : void grab(ids, key))
  const askRef = useRef(ask)
  askRef.current = ask

  const actions: RowActions = {
    admin,
    busy,
    onPick: (t) => setPicking({ t, replace: false }),
    onGrab: (t) => void grab([t.id], t.id),
    onReplace: (t) => setPicking({ t, replace: true }),
  }

  const seasonCols = useMemo(
    () => seasonColumns(admin, busy, (s) => askRef.current(missingIds(title.targets, s.season), `season:${s.season}`), missingOf),
    [admin, busy, title.targets, missingOf],
  )

  const selectedIds = [...selected].filter((id) => byId.has(id))
  const toolbar =
    admin && series && title.targets.length > 0 ? (
      <SelectionToolbar
        label={W.actions.toolbar}
        heading={fill(W.actions.toolbarHeading, { n: formatCount(everyMissing.length) })}
        selectedCount={selectedIds.length}
        onClearSelection={() => setSelected(new Set())}
        selectAll={
          selectedIds.length > 0 && selectedIds.length < everyMissing.length
            ? { label: fill(W.actions.selectAll, { n: formatCount(everyMissing.length) }), onSelect: () => setSelected(new Set(everyMissing)) }
            : null
        }
        primaryAction={(n) =>
          n > 0
            ? {
                label: fill(W.actions.grabSelected, { n: formatCount(n) }),
                icon: <Download size={14} aria-hidden />,
                loading: busy === 'bulk',
                onSelect: () => ask(selectedIds, 'bulk'),
              }
            : null
        }
        actions={[
          {
            id: 'grabAll',
            label: W.actions.grabAll,
            icon: <Download size={14} aria-hidden />,
            disabled: everyMissing.length === 0,
            loading: busy === 'title',
            onSelect: () => ask(everyMissing, 'title'),
          },
        ]}
      />
    ) : undefined

  const pickedName = picking ? targetName(picking.t) : ''
  const label = (t: TrackedTarget) => (t.season == null ? title.title.title : `${title.title.title} ${targetName(t)}`)

  return (
    <>
      <section className="acq-title__section" aria-labelledby="acq-tracked-facts">
        <h3 className="acq-title__h" id="acq-tracked-facts">
          {W.sections.facts}
        </h3>
        <TitleFacts title={title} admin={admin} />
      </section>

      {notice && (
        <Banner state={notice.state} details={notice.details || undefined} onDismiss={() => setNotice(null)}>
          <span>{notice.title}</span>
          <Facts aria-label={W.grabOutcome.label} items={notice.facts.map((f) => ({ id: f.id, name: f.name, value: <Count n={f.value} /> }))} columns={3} />
        </Banner>
      )}

      {series ? (
        <section className="acq-title__section acq-tracked" aria-labelledby="acq-tracked-seasons">
          <h3 className="acq-title__h" id="acq-tracked-seasons">
            {W.sections.seasons}
          </h3>
          {toolbar}
          <DataTable<TrackedSeason>
            aria-label={W.seasons.tableLabel}
            columns={seasonCols}
            rows={title.seasons}
            rowKey={seasonKey}
            rowLabel={(s) => `${W.seasons.columns.season} ${s.season}`}
            manualSort
            popinBelow={SEASONS_POPIN}
            rowDetails={(s) => (
              <TargetsTable
                {...actions}
                label={fill(W.seasons.episodesOf, { season: String(s.season) })}
                rows={targetsOfSeason(title.targets, s.season)}
                selected={selected}
                onSelect={onSelect}
              />
            )}
            hasRowDetails={hasEpisodes}
            openRows={open}
            onOpenRowsChange={setOpen}
            stickyHeader={false}
            dense
            empty={<EmptyState size="sm" illustration="empty" title={W.seasons.empty} headingLevel={4} />}
          />
        </section>
      ) : (
        <section className="acq-title__section acq-tracked" aria-labelledby="acq-tracked-target">
          <h3 className="acq-title__h" id="acq-tracked-target">
            {W.sections.target}
          </h3>
          <TargetsTable {...actions} movie label={W.episodes.movieLabel} rows={title.targets} selected={selected} onSelect={onSelect} />
        </section>
      )}

      <Modal
        open={!!confirm}
        onClose={() => setConfirm(null)}
        title={fill(W.confirm.title, { n: formatCount(confirm?.ids.length ?? 0) })}
        footer={
          <>
            <Button onClick={() => setConfirm(null)}>{W.confirm.no}</Button>
            <Button
              variant="primary"
              onClick={() => {
                const c = confirm
                setConfirm(null)
                if (c) void grab(c.ids, c.key)
              }}
            >
              {fill(W.confirm.yes, { n: formatCount(confirm?.ids.length ?? 0) })}
            </Button>
          </>
        }
      >
        <p>{W.confirm.body}</p>
      </Modal>

      {picking && (
        <ReleasePicker
          title={label(picking.t)}
          load={() => api.targetReleases(picking.t.id)}
          pick={(c) => api.pickTarget(picking.t.id, c, picking.replace)}
          onClose={() => setPicking(null)}
          onGrabbed={() => {
            toast(fill((picking.replace ? W.replaced : W.picked), { name: pickedName }), { state: 'success' })
            onChanged()
          }}
        />
      )}
    </>
  )
}

