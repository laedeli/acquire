// What a progress bar says of the work behind it, as values: the design system's own state and, where the work does not
// run, the one word for it. The bar's name is what progresses; its value the per cent. Nothing here is a sentence.
import type { ProgressState } from '@nalet/design-system'
import type { Download } from './api'
import { words } from './words'

export interface Bar {
  /** The design system's bar state: running, paused (waiting or stalled) or failed. */
  state: Extract<ProgressState, 'running' | 'paused' | 'failed'>
  /** The word for a bar that does not run and is not just paused; undefined to take the bar's own. */
  valueText?: string
}

const W = words.downloads.progress

/**
 * A download's bar from its row: a failed one is failed, a queued one is waiting, one that is downloading without
 * speed is stalled, any other runs (a finished one too: its bar is full).
 */
export function downloadBar(d: Pick<Download, 'state' | 'speedBps'>): Bar {
  if (d.state === 'failed') return { state: 'failed' }
  if (d.state === 'queued') return { state: 'paused', valueText: W.queued }
  if (d.state === 'downloading' && !(d.speedBps > 0)) return { state: 'paused', valueText: W.stalled }
  return { state: 'running' }
}

/** A request's bar: its download's where one is under way, else failed where the request failed, else running. */
export function requestBar(status: string, d: Pick<Download, 'state' | 'speedBps'> | undefined): Bar {
  if (d) return downloadBar(d)
  return status === 'failed' ? { state: 'failed' } : { state: 'running' }
}

/** A value of the bar, whole per cent from 0 to 100. */
export const percent = (n: number): number => Math.max(0, Math.min(100, Math.round(n || 0)))
