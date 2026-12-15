// What acquire holds of a title or of one of its seasons, as one status of the fixed list (words.holdingStatusWords).
// The status of a tracked title, and of each season of a series, is the server's: the library's own rule (LibraryStatus),
// the one that fills the library's list, told in the title page's answer (`acquire.status`, a season's `status`), so a
// title reads the same in the list and on its page. The console works none of it out from the counts. What is left here
// is what the answer cannot say: a page's acquire records that could not be read, a title acquire does not track (the
// library may hold one of the name), and the specials, which acquire never tracks.
// Written without React so a test can run it. The tones and the drawing are in views/Title.tsx.
import type { PageSeason, TitlePage, TitleState } from './api'
import type { holdingStatusWords } from './words'

export type HoldingStatus = keyof typeof holdingStatusWords
/** A status the box and the table draw as a status cell: all but "can't be read", which is a banner. */
export type ShownStatus = Exclude<HoldingStatus, 'cantRead'>

/**
 * What acquire holds of a title: it cannot be read; it does not track it (the library may hold one of the name); or it
 * tracks it, and the server's status is the answer. null where an answer of a tracked title has none (a server that does
 * not say it): the page shows the empty mark, not a guess.
 */
export function holdingOf(p: TitlePage): HoldingStatus | null {
  const a = p.acquire
  if (a.error) return 'cantRead'
  if (!a.tracked) return p.inLibrary ? 'inLibrary' : 'notTracked'
  return a.status ?? null
}

/**
 * The status of a season of a series on a title's page: the specials are not tracked; else the server's. null for a
 * title acquire does not track (it has no status to give), and for a season the answer gives none.
 */
export function seasonHolding(s: PageSeason, a: TitleState | null): ShownStatus | null {
  if (!a) return null
  if (s.special) return 'notTracked'
  return s.status ?? null
}
