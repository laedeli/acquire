// What a progress bar says of the work behind it, as values: the design system's own state. The bar's name is what
// progresses; its value the per cent. The status of a row is the state column's, never the bar's: the bar writes no
// status text of its own. Nothing here is a sentence.
import type { ProgressState } from '@nalet/design-system'
import type { Download } from './api'

export interface Bar {
  /** The design system's bar state: running, or failed. (Its paused state always writes the word "paused", a second status in the row.) */
  state: Extract<ProgressState, 'running' | 'failed'>
  /** What a failed bar says: nothing ("" takes the bar's own "stopped at 47%" away; the state column says failed). */
  message?: string
}

type Job = Pick<Download, 'state' | 'speedBps'>

/** A download that is under way for the server: queued or downloading. */
const underWay = (d: Pick<Download, 'state'>) => d.state === 'queued' || d.state === 'downloading'

/**
 * How far a request is by all of its downloads, as the server says it (internal/app/howfar.go): none under way, none;
 * queued where none of them is downloading; stalled where those downloading move at no speed in all; else running.
 * A failed or finished download is not under way and counts for nothing.
 */
export function howFarOf(downloads: Job[]): 'running' | 'queued' | 'stalled' | null {
  const going = downloads.filter(underWay)
  if (going.length === 0) return null
  const moving = going.filter((d) => d.state === 'downloading')
  if (moving.length === 0) return 'queued'
  return moving.reduce((sum, d) => sum + Math.max(d.speedBps || 0, 0), 0) <= 0 ? 'stalled' : 'running'
}

/** The one status a downloading download is stalled by, for its row: downloading at no speed. */
export const isStalled = (d: Job) => d.state === 'downloading' && !(d.speedBps > 0)

/** A download's bar from its row: a failed one is failed (the state column says so), any other runs, a finished one full. */
export function downloadBar(d: Pick<Download, 'state'>): Bar {
  return d.state === 'failed' ? { state: 'failed', message: '' } : { state: 'running' }
}

/** A request's bar: failed where the request failed, else running; the status is the column's. */
export function requestBar(status: string): Bar {
  return status === 'failed' ? { state: 'failed', message: '' } : { state: 'running' }
}

/**
 * The per cent of a request's downloads under way: of the bytes of all of them where every one reports its size (the
 * server's share); else the first one's own per cent; null where none is under way.
 */
export function downloadsPercent(downloads: Pick<Download, 'state' | 'bytesDone' | 'bytesTotal' | 'progressPct'>[]): number | null {
  const going = downloads.filter(underWay)
  if (going.length === 0) return null
  if (going.every((d) => d.bytesTotal > 0)) {
    const total = going.reduce((s, d) => s + d.bytesTotal, 0)
    const done = going.reduce((s, d) => s + Math.max(d.bytesDone || 0, 0), 0)
    return Math.floor((Math.min(done, total) * 100) / total)
  }
  return going[0].progressPct || 0
}

/** A value of the bar, whole per cent from 0 to 100. */
export const percent = (n: number): number => Math.max(0, Math.min(100, Math.round(n || 0)))
