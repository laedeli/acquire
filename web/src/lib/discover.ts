// What discover remembers while the console is open: the last search and what
// it found, so that going back from a title's page finds the list as it was
// without asking TMDB again; the titles requested since, from a card or a
// title's page, so a card says so; and, in each title's page's entry of the
// browser's history, where the page was opened from.
import type { DiscoverHit } from './api'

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
 * Where a title's page was opened from in the console: discover's list, or
 * another title's page, by its name. A page opened from a link, a new tab or
 * a fresh load has none: its way back is to the list.
 */
export type Origin = { from: 'list' } | { from: 'title'; name: string }

// The key of the origin in a history entry's state, beside whatever the
// host's router keeps there.
const ORIGIN = 'acquireFrom'

/**
 * The origin a history entry's state records; null for none. It is kept with
 * the entry, so the browser's back and forward bring it along, and a reload
 * keeps it.
 */
export function originOf(state: unknown): Origin | null {
  const o = state && typeof state === 'object' ? (state as Record<string, unknown>)[ORIGIN] : null
  if (!o || typeof o !== 'object') return null
  const { from, name } = o as { from?: unknown; name?: unknown }
  if (from === 'list') return { from: 'list' }
  if (from === 'title') return { from: 'title', name: typeof name === 'string' ? name : '' }
  return null
}

/** Record the origin in the current history entry, keeping what else its state holds. */
export function recordOrigin(o: Origin) {
  const state = window.history.state
  window.history.replaceState({ ...(state && typeof state === 'object' ? state : {}), [ORIGIN]: o }, '')
}
