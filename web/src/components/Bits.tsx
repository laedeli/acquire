// Small shared pieces: the console's own progress bar, status tones, a missing
// picture's stand-in and the per-client health chips.
import { createContext, useContext, type ReactNode } from 'react'
import { Badge, DateCell } from '@nalet/design-system'
import { Film, Tv, User } from 'lucide-react'
import type { ClientStatus, Download } from '../lib/api'
import { bytes, eta, health, pct, speed } from '../lib/format'
import { trackedAddress } from '../lib/tracked'

/** Square accent-filled bar on a border-coloured track — the house convention. */
export function ProgressBar({ value }: { value: number }) {
  const v = Math.max(0, Math.min(100, value || 0))
  return (
    <div className="acq__bar" role="progressbar" aria-valuenow={Math.round(v)}>
      <div className="acq__bar-fill" style={{ width: `${v}%` }} />
    </div>
  )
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
 */
export function DateOrEmpty({ value, read, relative = false }: { value: string | null | undefined; read: string; relative?: boolean }) {
  return value ? <DateCell value={value} relative={relative} /> : <Empty read={read} />
}

type Tone = 'green' | 'amber' | 'blue' | 'neutral'

export function statusTone(s: string): Tone {
  switch (s) {
    case 'fulfilled':
    case 'completed':
      return 'green'
    case 'failed':
    case 'awaiting':
      return 'amber'
    case 'downloading':
    case 'packaging':
    case 'queued':
    case 'pending':
    case 'following':
      return 'blue'
    default:
      return 'neutral'
  }
}

export function StatusBadge({ status }: { status: string }) {
  return (
    <Badge tone={statusTone(status)} dot>
      {status}
    </Badge>
  )
}

/**
 * In a picture's place when TMDB has none: the box keeps the picture's size
 * and shows what kind of picture is missing, so a title without a poster does
 * not look like one that failed to load. The words are left out where the box
 * is too small for them (a season's).
 */
export function NoPicture({ of, className, words = true }: { of: 'movie' | 'series' | 'person'; className: string; words?: boolean }) {
  const Icon = of === 'person' ? User : of === 'series' ? Tv : Film
  return (
    <div className={`${className} acq__no-picture`} aria-hidden="true">
      <Icon size={words ? 28 : 18} strokeWidth={1.5} />
      {words && <span>{of === 'person' ? 'no photo' : 'no poster'}</span>}
    </div>
  )
}

/** Where discover's titles come from, as TMDB's terms ask wherever its data is shown. */
export function TmdbNotice() {
  return (
    <p className="acq__note">
      Titles, pictures and details from TMDB. This product uses the TMDB API but is not endorsed or certified by TMDB.
    </p>
  )
}

/** One line of live numbers under a progress bar. */
export function TelemetryLine({ d }: { d: Download }) {
  const parts = [
    pct(d.progressPct),
    d.bytesTotal ? `${bytes(d.bytesDone)} / ${bytes(d.bytesTotal)}` : bytes(d.bytesDone),
    speed(d.speedBps),
    eta(d.etaSec) && `${eta(d.etaSec)} left`,
    d.seeders != null ? `${d.seeders} seeds` : health(d.health) && `health ${health(d.health)}`,
    d.nativeState,
  ].filter(Boolean)
  return <div className="acq__sub">{parts.join(' · ')}</div>
}

export function ClientChips({ clients }: { clients: ClientStatus[] }) {
  if (!clients.length) return null
  return (
    <div className="acq__chips">
      {clients.map((c) => {
        const bits: string[] = []
        if (c.down_bps > 0) bits.push(`↓ ${speed(c.down_bps)}`)
        if (c.free_disk_bytes) bits.push(`${bytes(c.free_disk_bytes)} free`)
        for (const k of Object.keys(c.detail || {})) bits.push(`${k.replace(/_/g, ' ')} ${c.detail![k]}`)
        if (c.paused) bits.push('paused')
        if (!c.reachable && c.error) bits.push(c.error)
        return (
          <Badge key={c.id || c.name} tone={c.reachable ? 'green' : 'amber'} dot>
            {c.id || c.name}
            {bits.length ? ` · ${bits.join(' · ')}` : ''}
          </Badge>
        )
      })}
    </div>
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
    <a
      href={titleLinkHref(id)}
      onClick={(e) => {
        // a click that asks for a new tab or window goes by the link
        if (!open || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
        e.preventDefault()
        open(trackedAddress(id))
      }}
    >
      {children}
    </a>
  )
}
