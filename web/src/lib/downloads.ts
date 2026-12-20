// What the downloads view says of its list, as values: a download's state as the list has it, the tab each download
// belongs to, the counts, the opening tab, the place the view keeps, and what the search and the state filter keep.
import type { DataTableSort } from '@nalet/design-system'
import type { Download } from './api'
import { sortFrom } from './sorting'
import { downloadStateWords } from './words'

/** A download's state as the list has it: a state the list does not know is "unknown". */
export const downloadStateOf = (state: string): keyof typeof downloadStateWords =>
  state in downloadStateWords && state !== 'unknown' ? (state as keyof typeof downloadStateWords) : 'unknown'

/** Whether the download is not over: its state is downloading, queued or paused. The navigation's number and the row's pause and resume read it. */
export const isUnderWay = (d: Pick<Download, 'state'>): boolean => d.state === 'downloading' || d.state === 'queued' || d.state === 'paused'

/** The number beside downloads in the navigation: the downloads under way, whichever tab is open. */
export const underWayCount = (rows: Pick<Download, 'state'>[]): number => rows.filter(isUnderWay).length

/** Whether the download is held by its owner: its state is paused. */
export const isPaused = (d: Pick<Download, 'state'>): boolean => d.state === 'paused'

/** The tabs of the downloads view, in their order. */
export const DOWNLOAD_TABS = ['all', 'failed', 'active', 'completed', 'imported'] as const
export type DownloadTab = (typeof DOWNLOAD_TABS)[number]

/** The states the state filter offers: the fixed list of download states. */
export const DOWNLOAD_FACETS = Object.keys(downloadStateWords) as (keyof typeof downloadStateWords)[]

/** The one tab a download belongs to besides "all": failed, completed, imported, or active (every other state, one the list has no word for too). */
export function tabOf(d: Download): Exclude<DownloadTab, 'all'> {
  const s = downloadStateOf(d.state)
  return s === 'failed' || s === 'completed' || s === 'imported' ? s : 'active'
}

/** How many downloads each tab holds; zero where none. */
export function tabCounts(rows: Download[]): Record<DownloadTab, number> {
  const out: Record<DownloadTab, number> = { all: rows.length, failed: 0, active: 0, completed: 0, imported: 0 }
  for (const d of rows) out[tabOf(d)]++
  return out
}

/** The tab the view opens on: for an admin "failed" where some download failed, else "all". */
export const openingTab = (rows: Download[], admin: boolean): DownloadTab => (admin && rows.some((d) => tabOf(d) === 'failed') ? 'failed' : 'all')

/** The tab that carries the error look: for an admin, "failed" while it holds downloads; for anyone else none. */
export const attentionOf = (tab: DownloadTab, counts: Record<DownloadTab, number>, admin: boolean): 'error' | undefined =>
  admin && tab === 'failed' && counts.failed > 0 ? 'error' : undefined

/** The columns the list sorts by: its title, its date and its state. */
export const DOWNLOAD_SORT_COLUMNS = ['title', 'finished', 'state'] as const

/** What the view keeps of its place: the tab, the search, the state filter and the order (none: the list as it comes). */
export type DownloadsView = { tab: DownloadTab | null; q: string; state: string; sort: DataTableSort | null }

/** The place as a history entry kept it: what it does not hold or holds wrongly is the view's start (no tab yet: it opens on its rule; no order). */
export function downloadsViewFrom(saved: Record<string, unknown> | undefined): DownloadsView {
  const o = saved ?? {}
  return {
    tab: (DOWNLOAD_TABS as readonly unknown[]).includes(o.tab) ? (o.tab as DownloadTab) : null,
    q: typeof o.q === 'string' ? o.q : '',
    state: (DOWNLOAD_FACETS as readonly unknown[]).includes(o.state) ? (o.state as string) : '',
    sort: sortFrom(o.sort, DOWNLOAD_SORT_COLUMNS),
  }
}

/** The name the title column shows for a download: its title, else the client's id of the job. */
export const nameOf = (d: Download): string => d.title || d.clientJobId

/** The downloads of a tab that the search (the name the title column shows) and the state filter keep. */
export function filterDownloads(rows: Download[], tab: DownloadTab, q: string, state: string): Download[] {
  const needle = q.trim().toLowerCase()
  return rows.filter(
    (d) => (tab === 'all' || tabOf(d) === tab) && (!state || downloadStateOf(d.state) === state) && (!needle || nameOf(d).toLowerCase().includes(needle)),
  )
}
