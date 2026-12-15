// What discover remembers while the console is open: the last search and what
// it found, so that going back from a title's page finds the list as it was
// without asking TMDB again; the titles requested since, from a card or a
// title's page, so a card says so; and, in each title's page's entry of the
// browser's history, where the page was opened from and where it was left.
import type { DiscoverHit } from './api'
import { words } from './words'

/** What a result says of itself under its name, a name and a value each: its year, where it has one, and its kind. */
export function discoverFacts(h: Pick<DiscoverHit, 'year' | 'mediaType'>): { id: string; name: string; value: string }[] {
  const F = words.discover.facts
  return [...(h.year ? [{ id: 'year', name: F.year, value: String(h.year) }] : []), { id: 'kind', name: F.kind, value: h.mediaType }]
}

/** A title's page: a movie, or a series (tv, as TMDB and the address say it). */
export type TitleRef = { kind: 'movie' | 'tv'; id: number }

/** The page a discovery hit opens. */
export const refOf = (h: Pick<DiscoverHit, 'mediaType' | 'tmdbId'>): TitleRef => ({
  kind: h.mediaType === 'movie' ? 'movie' : 'tv',
  id: h.tmdbId,
})

/** A title's page's address, carrying the search it came from. */
export function titleAddress(ref: TitleRef, q: string): string {
  return `#/discover/${ref.kind}/${ref.id}` + (q.trim() ? '?q=' + encodeURIComponent(q.trim()) : '')
}

/** The results of a search's address. */
export function listAddress(q: string): string {
  return '#/discover' + (q.trim() ? '?q=' + encodeURIComponent(q.trim()) : '')
}

/** The last search and its results. */
export const lastSearch: { q: string; hits: DiscoverHit[] | null } = { q: '', hits: null }

const requested = new Set<string>()
const keyOf = (r: TitleRef) => `${r.kind}-${r.id}`

export function markRequested(r: TitleRef) {
  requested.add(keyOf(r))
}

export function wasRequested(r: TitleRef): boolean {
  return requested.has(keyOf(r))
}

/**
 * Where a title's page was opened from in the console: discover's list,
 * another title's page, by its name, or a view of the console that names the
 * title (the library, missing, requests, downloads), by its id. A page opened from a link, a new tab or
 * a fresh load has none: its way back is to the list.
 */
export type Origin = { from: 'list' } | { from: 'title'; name: string } | { from: 'view'; view: string }

// The keys of the origin and of the place a page was left at in a history
// entry's state, beside whatever the host's router keeps there.
const ORIGIN = 'acquireFrom'
const TOP = 'acquireTop'

/** Set a key of the current history entry's state, keeping what else it holds. */
export function remember(key: string, value: unknown) {
  const state = window.history.state
  window.history.replaceState({ ...(state && typeof state === 'object' ? state : {}), [key]: value }, '')
}

/**
 * The origin a history entry's state records; null for none. It is kept with
 * the entry, so the browser's back and forward bring it along, and a reload
 * keeps it.
 */
export function originOf(state: unknown): Origin | null {
  const o = state && typeof state === 'object' ? (state as Record<string, unknown>)[ORIGIN] : null
  if (!o || typeof o !== 'object') return null
  const { from, name, view } = o as { from?: unknown; name?: unknown; view?: unknown }
  if (from === 'list') return { from: 'list' }
  if (from === 'view' && typeof view === 'string' && view) return { from: 'view', view }
  if (from === 'title') return { from: 'title', name: typeof name === 'string' ? name : '' }
  return null
}

/** Record the origin in the current history entry. */
export function recordOrigin(o: Origin) {
  remember(ORIGIN, o)
}

/**
 * Where a title's page was left — how far its content was scrolled —, as its
 * history entry records it; null for a page not left yet, which opens at its
 * top.
 */
export function topOf(state: unknown): number | null {
  const top = state && typeof state === 'object' ? (state as Record<string, unknown>)[TOP] : null
  return typeof top === 'number' && Number.isFinite(top) && top >= 0 ? top : null
}

/** Record in the current history entry where its title's page is left. */
export function recordTop(top: number) {
  remember(TOP, Math.round(top))
}
