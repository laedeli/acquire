// What a progress bar says of the work behind it, as values: the design system's own state. The bar's name is what
// progresses; its value the per cent. The status of a row is the state column's, never the bar's: the bar is drawn
// quiet (its only text is the per cent) and its colour follows the state. Nothing here is a sentence.
import type { ProgressState } from '@nalet/design-system'
import type { Download } from './api'
import { isPaused, isUnderWay } from './downloads'

export interface Bar {
  /** The design system's bar state: running; paused (the work waits: queued or stalled); or failed. */
  state: Extract<ProgressState, 'running' | 'paused' | 'failed'>
}

type Job = Pick<Download, 'state' | 'speedBps'>

/** A download that is not over for the server: queued, downloading or paused. */
const underWay = isUnderWay

/**
 * How far a request is by all of its downloads (the server's rule, internal/app/howfar.go): none under way, none;
 * paused where all of them are paused; queued where none of them is downloading; stalled where those downloading
 * move at no speed in all; else running. A failed or finished download is not under way and counts for nothing.
 */
export function howFarOf(downloads: Job[]): 'running' | 'queued' | 'paused' | 'stalled' | null {
  const going = downloads.filter(underWay)
  if (going.length === 0) return null
  const moving = going.filter((d) => d.state === 'downloading')
  if (moving.length === 0) return going.every(isPaused) ? 'paused' : 'queued'
  return moving.reduce((sum, d) => sum + Math.max(d.speedBps || 0, 0), 0) <= 0 ? 'stalled' : 'running'
}

/** The one status a downloading download is stalled by, for its row: downloading at no speed. */
export const isStalled = (d: Job) => d.state === 'downloading' && !(d.speedBps > 0)

/** A download's bar from its row: failed where it failed; paused (waiting) where it is queued, paused or stalled; else running (a finished one full). */
export function downloadBar(d: Job): Bar {
  if (d.state === 'failed') return { state: 'failed' }
  return d.state === 'queued' || isPaused(d) || isStalled(d) ? { state: 'paused' } : { state: 'running' }
}

/** A request's bar: failed where the request failed; paused where it is downloading and all of its downloads are queued, paused or stalled (the status column's rule); else running. */
export function requestBar(status: string, downloads: Job[] = []): Bar {
  if (status === 'failed') return { state: 'failed' }
  const how = status === 'downloading' ? howFarOf(downloads) : null
  return how === 'queued' || how === 'paused' || how === 'stalled' ? { state: 'paused' } : { state: 'running' }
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
