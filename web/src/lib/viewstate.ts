// A list view's place, kept in its history entry while a title's page is open: its own state (the tab, the search,
// the sort of the missing view), how many rows were shown, how far the content was scrolled, and which title was
// opened. The browser's back button, and the page's own "back to …" link, which goes back in the history too, find the
// list as it was left; a link opens it fresh, and a reload keeps what the history entry kept. The library keeps its filter in its address as well
// (lib/library.ts); the rest of its place is kept here.
import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import { remember } from './discover'

const KEY = 'acquireView'

/** What a history entry keeps of the list left from it. */
export type Kept = {
  view: string
  /** The view's own state, as the view wrote it; the view checks what it reads. */
  state: Record<string, unknown>
  /** How many rows were shown (the table grows a hundred at a time; coming back it draws them at once). */
  shown: number
  /** How far the content was scrolled. */
  top: number
  /** The address of the title's page that was opened: its row is brought into view. */
  opened: string
}

type Keeper = { view: string; root: () => HTMLElement | null; state: () => Record<string, unknown> }
let keeper: Keeper | null = null

/** The data rows a table has drawn (not its header, groups or details). */
export const rowsShown = (root: HTMLElement) => root.querySelectorAll('tr[data-kind="row"]').length

/** The box the console scrolls a view's content in. */
export const scrollBoxOf = (root: HTMLElement): HTMLElement | null => root.closest('.acq__main')?.parentElement ?? null

/**
 * The view on show says how to read its place, for when a title's page is opened from it. `state` is read at that
 * moment.
 */
export function useKeepView(view: string, root: RefObject<HTMLElement | null>, state: () => Record<string, unknown>) {
  const latest = useRef(state)
  latest.current = state
  useEffect(() => {
    const me: Keeper = { view, root: () => root.current, state: () => latest.current() }
    keeper = me
    return () => {
      if (keeper === me) keeper = null
    }
  }, [view, root])
}

/** Keep the place of the view on show in the current history entry: called as a title's page is opened from it. */
export function keepView(opened: string) {
  const k = keeper
  const root = k?.root()
  if (!k || !root) return
  const kept: Kept = { view: k.view, state: k.state(), shown: rowsShown(root), top: scrollBoxOf(root)?.scrollTop ?? 0, opened }
  remember(KEY, kept)
}

const num = (v: unknown, or = 0) => (typeof v === 'number' && Number.isFinite(v) && v >= 0 ? Math.round(v) : or)

/** The place a history entry's state keeps of a view; null for none, and for another view's. */
export function keptOf(state: unknown, view: string): Kept | null {
  const k = state && typeof state === 'object' ? (state as Record<string, unknown>)[KEY] : null
  if (!k || typeof k !== 'object') return null
  const o = k as Record<string, unknown>
  if (o.view !== view) return null
  return {
    view,
    state: o.state && typeof o.state === 'object' && !Array.isArray(o.state) ? (o.state as Record<string, unknown>) : {},
    shown: num(o.shown),
    top: num(o.top),
    opened: typeof o.opened === 'string' ? o.opened : '',
  }
}

/** How many rows a list draws the first time, coming back: the rows it showed when it was left, and never fewer than a page. */
export const initialRows = (kept: Kept | null, page: number) => Math.max(page, kept?.shown ?? 0)

/**
 * Bring a list to where it was left: scroll to where it was and, where the opened title's row is not in view, to it. The
 * rows were drawn at the count they were left with (`initialRows`), so nothing grows here.
 */
export function restorePlace(root: HTMLElement, kept: Kept) {
  const box = scrollBoxOf(root)
  if (!box) return
  box.scrollTop = kept.top
  const link = kept.opened ? [...root.querySelectorAll('a')].find((a) => a.getAttribute('href')?.endsWith(kept.opened)) : undefined
  if (link) {
    const at = link.getBoundingClientRect()
    const within = box.getBoundingClientRect()
    if (at.top < within.top || at.bottom > within.bottom) link.scrollIntoView({ block: 'center' })
  }
}

/**
 * Restore the place once, before the browser paints the view's rows (`ready`). Returns the row count to give the table
 * as its `growing`: the rows the list was left with until the place is restored, then the page it grows by.
 */
export function useRestorePlace(root: RefObject<HTMLElement | null>, kept: Kept | null, ready: boolean, page: number): number {
  const done = useRef(false)
  const [settled, setSettled] = useState(false)
  useLayoutEffect(() => {
    if (done.current || !kept || !ready || !root.current) return
    done.current = true
    restorePlace(root.current, kept)
    setSettled(true)
  }, [root, kept, ready])
  return settled || !kept ? page : initialRows(kept, page)
}
