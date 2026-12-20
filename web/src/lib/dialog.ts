// What every dialog of the console does when its button is pressed, written
// once and without React so a test can run it: a send goes out once, however
// often the button is pressed; while it runs the dialog is busy; a send that
// threw leaves the dialog open with the server's own text, and a second try is
// possible. The component that shows it is components/ActionDialog.tsx.
import { words } from './words'

export type Sent = 'refused' | 'done' | 'failed'

export interface DialogState {
  /** A send is under way: the button shows it, the fields are off, nothing else may be sent. */
  busy: boolean
  /** The server's or the network's own words of the send that failed last, for under details; null before a send and after a good one. */
  failure: string | null
}

/** What a thrown value says: the error's message, else the value as text. */
export const failureText = (e: unknown): string => String((e as Error)?.message || e)

/** Why a magnet link cannot be sent, as one word of the list; null where it can. The only rule is that something is typed. */
export const magnetProblem = (value: string): string | null => (value.trim() ? null : words.dialog.empty)

/** A row a dialog removes: the name of its table, and the name of the row's own menu button (the opener). */
export interface RemovedRow {
  table: string
  opener: string
}

/** The design system's table rows: the ones its arrow keys move between, one of them the table's single tab stop. */
const ROWS = 'tr[data-nc-item][data-kind="row"]'
const FIRST_CONTROL = 'button:not([disabled]), a[href], input:not([disabled]), select:not([disabled]), textarea:not([disabled])'

const gridOf = (name: string, doc: Document): HTMLElement | null =>
  [...doc.querySelectorAll<HTMLElement>('[role="grid"], [role="treegrid"]')].find((g) => g.getAttribute('aria-label') === name) ?? null

const carries = (r: Element, opener: string): boolean => [...r.querySelectorAll('button')].some((b) => b.getAttribute('aria-label') === opener)

/**
 * Where the row is now: its place among the table's rows, and how many drawn
 * rows carry its name (two rows may); null if the table or the row is not there.
 * The count of all drawn rows says nothing of a removal in a list longer than the
 * table draws: the next row fills the place and the count stays.
 */
export function placeOfRow(row: RemovedRow, doc: Document = document): { index: number; same: number } | null {
  const grid = gridOf(row.table, doc)
  if (!grid) return null
  const rows = [...grid.querySelectorAll<HTMLElement>(ROWS)]
  const index = rows.findIndex((r) => carries(r, row.opener))
  return index < 0 ? null : { index, same: rows.filter((r) => carries(r, row.opener)).length }
}

const namedIn = (row: RemovedRow, doc: Document): number =>
  [...(gridOf(row.table, doc)?.querySelectorAll<HTMLElement>(ROWS) ?? [])].filter((r) => carries(r, row.opener)).length

/**
 * Where the focus goes once a row is removed and the list is read again: the
 * row that took its place, as the design system's table keeps row focus; the
 * one before it if it was the last; with no row left, the view's first control
 * (its add button), else its heading, made focusable the design system's way
 * (tabindex -1). Never the page.
 */
export function focusAfterRemoval(row: RemovedRow, was: { index: number }, doc: Document = document): HTMLElement | null {
  const grid = gridOf(row.table, doc)
  if (!grid) return null
  const rows = [...grid.querySelectorAll<HTMLElement>(ROWS)]
  let target: HTMLElement | null = rows.length ? rows[Math.min(was.index, rows.length - 1)] : null
  if (!target) {
    const view = grid.closest<HTMLElement>('.acq__main') ?? grid.closest('.nc-dt')?.parentElement ?? grid.parentElement
    const outside = (el: Element) => !el.closest('.nc-dt') && !el.closest('.acq__setup')
    target = [...(view?.querySelectorAll<HTMLElement>(FIRST_CONTROL) ?? [])].find(outside) ?? null
    if (!target) {
      target = [...(view?.querySelectorAll<HTMLElement>('h1, h2, [role="heading"]') ?? [])].find(outside) ?? null
      target?.setAttribute('tabindex', '-1')
    }
    target ??= grid.closest<HTMLElement>('.nc-dt')
    if (target && !target.matches(FIRST_CONTROL) && !target.hasAttribute('tabindex')) target.setAttribute('tabindex', '-1')
  }
  target?.focus()
  return target
}

/**
 * Called when a removing dialog's send is done: waits until the dialog is gone
 * and the list has been read again without the row (or a short while), then
 * puts the focus where `focusAfterRemoval` says. It stands apart from the
 * dialog, which is unmounted by then.
 */
export function landAfterRemoval(row: RemovedRow, was: { index: number; same: number }, doc: Document = document, waitMs = 3000): void {
  let finished = false
  // the removed row itself is gone: fewer rows carry its name than before (the count of all rows would not fall in a long list)
  const ready = () => !doc.querySelector('[role="dialog"]') && namedIn(row, doc) < was.same
  const land = () => {
    if (finished) return
    finished = true
    observer.disconnect()
    clearTimeout(timer)
    // the design system gives the focus back to the opener in the frames after the dialog closes: this comes after it
    requestAnimationFrame(() => requestAnimationFrame(() => void focusAfterRemoval(row, was, doc)))
  }
  const observer = new MutationObserver(() => {
    if (!gridOf(row.table, doc)) {
      finished = true
      observer.disconnect()
      clearTimeout(timer)
    } else if (ready()) land()
  })
  const timer = setTimeout(land, waitMs)
  observer.observe(doc.body, { childList: true, subtree: true })
  if (ready()) land()
}

export class DialogRun {
  private state: DialogState = { busy: false, failure: null }
  private readonly listeners = new Set<() => void>()

  /** The state as it is now; the same object until it changes (for useSyncExternalStore). */
  snapshot = (): DialogState => this.state

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }

  private set(state: DialogState): void {
    this.state = state
    this.listeners.forEach((l) => l())
  }

  /**
   * Run a send: refused, and run never called, while one is under way. A send
   * that resolves is done; one that throws is failed, and its text is kept for
   * the dialog to show.
   */
  async confirm(run: () => Promise<unknown>): Promise<Sent> {
    if (this.state.busy) return 'refused'
    this.set({ busy: true, failure: null })
    try {
      await run()
      this.set({ busy: false, failure: null })
      return 'done'
    } catch (e) {
      this.set({ busy: false, failure: failureText(e) })
      return 'failed'
    }
  }
}
