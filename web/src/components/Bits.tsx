// Small shared pieces: the progress bar's name and state, a missing
// picture's stand-in and the per-client health chips.
import { createContext, useContext, type ReactNode } from 'react'
import { DataTable, DateCell, Facts, ProgressBar, StatusCell, TextLink, defineStates, type DataTableColumn } from '@nalet/design-system'
import { Film, Tv, User } from 'lucide-react'
import type { ClientStatus } from '../lib/api'
import { bytes, speed } from '../lib/format'
import { words } from '../lib/words'
import { trackedAddress } from '../lib/tracked'
import { percent, type Bar } from '../lib/progress'

/**
 * What progresses, as the design system's quiet bar: named by it (a screen reader hears the name, then the per cent),
 * valued in per cent, its colour following the state (running, paused where the work waits, failed). Every place that
 * draws one has its status beside it (a state column or the page's status), so the bar writes no status word of its
 * own. Its size, speed and time left are facts of their own, not in the bar.
 */
export function Progress({ name, value, bar = { state: 'running' } }: { name: string; value: number; bar?: Bar }) {
  return <ProgressBar quiet aria-label={name} value={percent(value)} state={bar.state} />
}

/**
 * "Nothing here", said one way across the views: the table's empty mark, an
 * em dash, read as what it means in this column.
 */
export function Empty({ read }: { read: string }) {
  return (
    <>
      <span aria-hidden="true">—</span>
      <span className="acq__sr">{read}</span>
    </>
  )
}

/**
 * A date, or no date: DateCell draws a date, and where there is none this is
 * the one mark, Empty's — DateCell's own mark for none is a different dash.
 *
 * `day` marks a value that is a day, not a moment (a release day, an air date). The server sends a day as `YYYY-MM-DD`
 * or as that day's midnight in UTC; the date cell reads a string of exactly `YYYY-MM-DD` as that day in every zone.
 * A `day` value with another time of day is a moment and is drawn as one. `day` and `time` are not used together.
 */
export function DateOrEmpty({ value, read, relative = false, time = false, day = false }: { value: string | null | undefined; read: string; relative?: boolean; time?: boolean; day?: boolean }) {
  return value ? <DateCell value={day ? asDay(value) : value} relative={relative} format={time ? DATE_WITH_TIME : undefined} /> : <Empty read={read} />
}

/**
 * A row's details as facts: each one's name and value, and a fact with a `date` (a moment the server sent) drawn as that
 * moment with its time of day, or, marked `day`, as the day alone. The console computes and compares nothing of it.
 */
export function DatedFacts({ items, read }: { items: { name: string; value: string; date?: string; day?: boolean }[]; read: string }) {
  return (
    <Facts items={items.map((f) => ({ ...f, value: f.date ? <DateOrEmpty value={f.date} read={read} time={!f.day} day={f.day} /> : f.value }))} />
  )
}

/** A day as the date cell reads it: `YYYY-MM-DD` as it is, midnight UTC (fraction zeros allowed) as its first ten characters; any other value as it is. */
export function asDay(value: string): string {
  return /^\d{4}-\d{2}-\d{2}(T00:00:00(\.0+)?Z)?$/.test(value) ? value.slice(0, 10) : value
}

/**
 * A card's facts on one line: the values side by side, each name kept for a screen reader only. A description list
 * with its names hidden, not a joined text and no mark between the values.
 */
export function CardFacts({ items, label }: { items: { id: string; name: string; value: ReactNode }[]; label: string }) {
  return (
    <dl className="acq__card-facts" aria-label={label}>
      {items.map((f) => (
        <div key={f.id}>
          <dt className="acq__sr">{f.name}</dt>
          <dd>{f.value}</dd>
        </div>
      ))}
    </dl>
  )
}

/** The console's one form for a date with its time of day: "15 dec 2026, 14:05". */
export const DATE_WITH_TIME: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false }

/**
 * In a picture's place when TMDB has none: the box keeps the picture's size
 * and shows what kind of picture is missing, so a title without a poster does
 * not look like one that failed to load. The words are left out where the box
 * is too small for them (a season's).
 */
export function NoPicture({ of, className, words: showWords = true }: { of: 'movie' | 'series' | 'person'; className: string; words?: boolean }) {
  const Icon = of === 'person' ? User : of === 'series' ? Tv : Film
  const W = words.noPicture
  return (
    <div className={`${className} acq__no-picture`} aria-hidden="true">
      <Icon size={showWords ? 28 : 18} strokeWidth={1.5} />
      {showWords && <span>{of === 'person' ? W.noPhoto : W.noPoster}</span>}
    </div>
  )
}

/** Where discover's titles come from, as TMDB's terms ask wherever its data is shown. */
export function TmdbNotice() {
  return (
    <p className="acq__note">{words.tmdbNoticeLine}</p>
  )
}

const CLIENT_STATES = defineStates<'reachable' | 'unreachable' | 'paused'>({
  reachable: { state: 'success', text: words.downloads.clients.reachable },
  unreachable: { state: 'error', text: words.downloads.clients.unreachable },
  paused: { state: 'warning', text: words.downloads.clients.paused },
})

/** A client's one status: not reachable, or paused, or reachable. */
export const clientStatusOf = (c: ClientStatus): 'reachable' | 'unreachable' | 'paused' => (!c.reachable ? 'unreachable' : c.paused ? 'paused' : 'reachable')

/** The names a client's own numbers have (a gateway's own keys), as columns: "active_news_servers" reads "active news servers". */
export const clientDetailKeys = (clients: ClientStatus[]): string[] => [...new Set(clients.flatMap((c) => Object.keys(c.detail || {})))].sort()

/** One of a client's own numbers, or nothing where it has none (a value of "" is none). */
export const clientDetailValue = (c: ClientStatus, key: string): string | undefined => c.detail?.[key] || undefined

/** What a client's row says beyond its columns: the error it reports, free text in the details alone. */
export const clientErrorFacts = (c: ClientStatus): { id: string; name: string; value: string }[] =>
  c.error ? [{ id: 'reason', name: words.downloads.clients.reason, value: c.error }] : []

/** The table widths (px) at and below which the clients' own numbers, and then their disk and speed, move under the row: 547 px show all, 358 all but the numbers (each the need less 1; a name keeps 7rem, 4.5rem on a narrow table). */
export const CLIENT_POPIN = { low: 546, medium: 357 } as const

/**
 * The download clients' own numbers over the list, a row each and one fact per column: its status, the speed it
 * downloads at, the disk it has free, and what else it says of itself, each under its own name.
 */
export function ClientTable({ clients }: { clients: ClientStatus[] }) {
  if (!clients.length) return null
  const C = words.downloads.clients
  const columns: DataTableColumn<ClientStatus>[] = [
    { id: 'client', header: C.client, importance: 'high', sortable: false, cell: (c) => <span className="acq__mono">{c.id || c.name}</span> },
    { id: 'status', header: C.status, importance: 'high', sortable: false, cell: (c) => <StatusCell {...CLIENT_STATES[clientStatusOf(c)]} /> },
    { id: 'down', header: C.down, align: 'right', importance: 'medium', sortable: false, cell: (c) => (c.down_bps > 0 ? speed(c.down_bps) : <Empty read={words.downloads.noSpeed} />) },
    { id: 'freeDisk', header: C.freeDisk, align: 'right', importance: 'medium', sortable: false, cell: (c) => (c.free_disk_bytes ? bytes(c.free_disk_bytes) : <Empty read={words.downloads.noValue} />) },
    ...clientDetailKeys(clients).map((k) => ({
      id: k,
      header: k.replace(/_/g, ' '),
      align: 'right' as const,
      importance: 'low' as const,
      sortable: false,
      cell: (c: ClientStatus) => clientDetailValue(c, k) ?? <Empty read={words.downloads.noValue} />,
    })),
  ]
  return (
    <DataTable<ClientStatus>
      aria-label={C.client}
      columns={columns}
      rows={clients}
      rowKey={(c) => c.id || c.name}
      manualSort
      popinBelow={CLIENT_POPIN}
      rowDetails={(c) => <Facts items={clientErrorFacts(c)} />}
      hasRowDetails={(c) => clientErrorFacts(c).length > 0}
      className="acq-list acq-list--tight"
      dense
      stickyHeader={false}
    />
  )
}

/**
 * How the console opens a tracked title's page from a link: it keeps the place of the list the link is in and says where
 * the page was opened from, so "back" brings the list as it was left. Without it (a view on its own) a link is a plain link.
 */
export const TitleLinks = createContext<((href: string) => void) | null>(null)

/** The address a link to a tracked title's page has, which holds whatever the page's own address is. */
export const titleLinkHref = (id: string) =>
  (typeof window === 'undefined' ? '' : window.location.pathname + window.location.search) + trackedAddress(id)

/** A name that opens the tracked title's page: the one way in from a view that names a title. */
export function TitleLink({ id, children }: { id: string; children: ReactNode }) {
  const open = useContext(TitleLinks)
  return (
    <TextLink
      href={titleLinkHref(id)}
      onClick={(e) => {
        // a click that asks for a new tab or window goes by the link
        if (!open || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
        e.preventDefault()
        open(trackedAddress(id))
      }}
    >
      {children}
    </TextLink>
  )
}
