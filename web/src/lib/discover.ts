// What discover remembers while the console is open: the last search and what
// it found, so that going back from a title's page finds the list as it was
// without asking TMDB again; and the titles requested since, from a card or a
// title's page, so a card says so.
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
