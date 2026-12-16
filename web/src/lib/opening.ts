// The tab a list view stands on. A tab the reader picked, or one the view was left with, is used as it is. Otherwise
// the view opens on the tab its rule gives (openingTab of the view's lib), which needs the rows and the role: until
// both are in, no tab is chosen and the view draws its loading state, so the tab is set once and never moves.
import { useEffect, useState } from 'react'
import { listState, type ListState, type Load } from './states'

/** The worklist's `activeTab` while no tab is chosen: the tabs are drawn (an undefined one draws none), none of them chosen. */
export const NONE = ''

export type OpeningTab<T extends string> = {
  /** The tab on show; null while the view waits for the rows and the role. */
  tab: T | null
  /** The reader picks a tab. */
  pick: (tab: T) => void
}

/**
 * `start` is the tab kept from before, or null. `ready` is whether the rows are read and the role is known; `opening`
 * is the view's rule for the tab it opens on.
 */
export function useOpeningTab<T extends string>(start: T | null, ready: boolean, opening: () => T): OpeningTab<T> {
  const [picked, setPicked] = useState<T | null>(start)
  const tab = picked ?? (ready ? opening() : null)
  useEffect(() => {
    if (picked === null && tab !== null) setPicked(tab)
  }, [picked, tab])
  return { tab, pick: setPicked }
}

/** What the list draws: while no tab is chosen the rows are not drawn, the loading state is (a failed first read still says so). */
export const listStateOf = (tab: string | null, load: Load, count: number): ListState =>
  tab === null && load.loaded ? 'loading' : listState(load, count)
