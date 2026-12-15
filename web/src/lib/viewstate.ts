// A list view's place, kept in its history entry while a title's page is open: its own state (the tab, the search,
// the sort of the missing view), how many rows were shown, how far the content was scrolled, and which title was
// opened. The browser's back button, and the page's own "back to …" link, which goes back in the history too, find the
// list as it was left; a link opens it fresh, and a reload keeps what the history entry kept. The library keeps its filter in its address as well
// (lib/library.ts); the rest of its place is kept here.
import { useEffect, useLayoutEffect, useRef, type RefObject } from 'react'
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
  /** How far the opened title's row was below the top of the scrolled box: the place is kept by this row, not by `top` alone. */
  offset?: number
  /** Which of the rows that link to that title was opened (a title can have many rows: its episodes), counted from the first. */
  which?: number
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
    // the link pressed last: its handler runs after this one, and asks which row it was
    const pressed = (e: Event) => {
      pressedLink = e.target instanceof Element ? e.target.closest('a') : null
    }
    document.addEventListener('click', pressed, true)
    return () => {
      document.removeEventListener('click', pressed, true)
      if (keeper === me) keeper = null
    }
  }, [view, root])
}
let pressedLink: Element | null = null

/** Keep the place of the view on show in the current history entry: called as a title's page is opened from it. */
export function keepView(opened: string) {
  const k = keeper
  const root = k?.root()
  if (!k || !root) return
  const box = scrollBoxOf(root)
  const which = Math.max(0, linksTo(root, opened).findIndex((a) => a === pressedLink))
  pressedLink = null
  const link = openedLink(root, opened, which)
  const offset = box && link ? Math.round(link.getBoundingClientRect().top - box.getBoundingClientRect().top) : undefined
  const kept: Kept = { view: k.view, state: k.state(), shown: rowsShown(root), top: box?.scrollTop ?? 0, opened, offset, which }
  remember(KEY, kept)
}

/** The links of the rows that open the title's page. */
const linksTo = (root: HTMLElement, opened: string) =>
  opened ? [...root.querySelectorAll('a')].filter((a) => a.getAttribute('href')?.endsWith(opened)) : []

/** The link of the opened title's row. */
const openedLink = (root: HTMLElement, opened: string, which = 0) => {
  const all = linksTo(root, opened)
  return all[which] ?? all[0]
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
    offset: typeof o.offset === 'number' && Number.isFinite(o.offset) ? Math.round(o.offset) : undefined,
    which: num(o.which),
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
  const link = openedLink(root, kept.opened, kept.which)
  if (!link) return
  if (kept.offset !== undefined) {
    anchorOn(root, kept)
    return
  }
  const at = link.getBoundingClientRect()
  const within = box.getBoundingClientRect()
  if (at.top < within.top || at.bottom > within.bottom) link.scrollIntoView({ block: 'center' })
}

/**
 * Scroll so that the opened title's row is as far below the top of the box as when the list was left. The row, not the
 * scroll top, is what is kept: a table lays its rows out again once it knows its width (on a narrow box its columns
 * fold under the row), and the same scroll top is then another row.
 */
export function anchorOn(root: HTMLElement, kept: Kept) {
  const box = scrollBoxOf(root)
  const link = openedLink(root, kept.opened, kept.which)
  if (!box || !link || kept.offset === undefined) return
  const now = link.getBoundingClientRect().top - box.getBoundingClientRect().top
  if (Math.abs(now - kept.offset) >= 1) box.scrollTop += now - kept.offset
}

/** How long the place is held on its row after coming back, at most, and the frames the table gets to lay itself out. */
const HOLD_MS = 1500

/**
 * Hold the restored place while the table settles its layout, with the view hidden (its place in the page kept) until
 * then, so the first thing painted is the final layout at the place: no wide layout flashing before the narrow one. The
 * row stays anchored on every later change of the view's size until the admin's first input after the view is shown, or
 * `HOLD_MS` pass. An input while the view is still hidden does not count: there was nothing to see or to scroll. A touch
 * that began before the reveal is ended by its first `touchmove` after it (not by `scroll`: the anchor's own scrolling
 * fires that).
 */
export function holdPlace(root: HTMLElement, kept: Kept) {
  const box = scrollBoxOf(root)
  if (!box || typeof ResizeObserver === 'undefined') return
  root.style.visibility = 'hidden'
  let stopped = false
  let shown = false
  const reveal = () => {
    if (shown) return
    shown = true
    root.style.visibility = ''
  }
  const watcher = new ResizeObserver(() => {
    if (!stopped) anchorOn(root, kept)
  })
  const stop = () => {
    stopped = true
    watcher.disconnect()
    for (const e of INPUT) box.removeEventListener(e, onInput)
    clearTimeout(timer)
    reveal()
  }
  const onInput = () => {
    if (shown) stop()
  }
  const timer = setTimeout(stop, HOLD_MS)
  for (const e of INPUT) box.addEventListener(e, onInput, { passive: true })
  watcher.observe(root)
  // the table's first layout, its width, and its second layout with the folded columns: three frames at most
  requestAnimationFrame(() =>
    requestAnimationFrame(() =>
      requestAnimationFrame(() => {
        try {
          if (!stopped) anchorOn(root, kept)
        } finally {
          reveal()
        }
      }),
    ),
  )
}
const INPUT = ['wheel', 'touchstart', 'touchmove', 'pointerdown', 'keydown']

/**
 * Restore the place once, before the browser paints the view's rows (`ready`). Returns what the table is given: its
 * `growing`, the page size, which stays as it is, and its `growingStart`, the rows the list was left with (a page for a
 * first visit), which the table draws first. "Show more" then adds a page.
 */
export function useRestorePlace(
  root: RefObject<HTMLElement | null>,
  kept: Kept | null,
  ready: boolean,
  page: number,
): { growing: number; growingStart: number } {
  const done = useRef(false)
  useLayoutEffect(() => {
    if (done.current || !kept || !ready || !root.current) return
    done.current = true
    restorePlace(root.current, kept)
    if (kept.offset !== undefined) holdPlace(root.current, kept)
  }, [root, kept, ready])
  return { growing: page, growingStart: initialRows(kept, page) }
}
