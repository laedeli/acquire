// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import { DataTable } from '@nalet/design-system'
import { initialRows, keepView, keptOf, restorePlace, rowsShown, scrollBoxOf, useKeepView, useRestorePlace } from './viewstate'
import { useRef } from 'react'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

beforeAll(() => {
  class RO {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  const g = globalThis as unknown as Record<string, unknown>
  g.ResizeObserver = g.ResizeObserver ?? RO
  const w = window as unknown as Record<string, unknown>
  w.matchMedia = w.matchMedia ?? ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }))
})

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
  window.history.replaceState(null, '')
})

const ROWS = Array.from({ length: 250 }, (_, i) => ({ id: `r${i}`, name: `Row ${i}` }))

/** A list as the console draws one: a view's root inside .acq__main, inside the box that scrolls. */
function List({ kept, state = {} }: { kept: ReturnType<typeof keptOf>; state?: Record<string, unknown> }) {
  const ref = useRef<HTMLDivElement>(null)
  useKeepView('demo', ref, () => state)
  const growing = useRestorePlace(ref, kept, true, 100)
  return (
    <div className="acq__view" ref={ref}>
      <DataTable<{ id: string; name: string }>
        aria-label="rows"
        columns={[{ id: 'name', header: 'name', sortable: false, cell: (r) => <a href={`/app#/library/${r.id}`}>{r.name}</a> }]}
        rows={ROWS}
        rowKey={(r) => r.id}
        growing={growing}
      />
    </div>
  )
}

async function draw(kept: ReturnType<typeof keptOf>, state?: Record<string, unknown>) {
  host = document.createElement('div')
  host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
  document.body.append(host)
  const inner = host.querySelector('.acq__main')!
  root = createRoot(inner)
  await act(async () => root!.render(<List kept={kept} state={state} />))
  return host.querySelector<HTMLElement>('.acq__view')!
}

describe('the place of a list, kept in its history entry', () => {
  test('a list left for a title’s page keeps its state, how many rows it showed, and the title opened', async () => {
    const view = await draw(null, { tab: 'way', q: 'harbour' })
    expect(rowsShown(view)).toBe(100)
    // "show 100 more" twice
    for (let i = 0; i < 2; i++) await act(async () => void view.querySelector<HTMLButtonElement>('.nc-dt__growing button')!.click())
    expect(rowsShown(view)).toBe(250)
    scrollBoxOf(view)!.scrollTop = 4200
    keepView('#/library/r149')
    const kept = keptOf(window.history.state, 'demo')
    expect(kept).toEqual({ view: 'demo', state: { tab: 'way', q: 'harbour' }, shown: 250, top: 4200, opened: '#/library/r149' })
  })

  test('is read back by its view alone, and nothing else is believed', () => {
    window.history.replaceState({ acquireView: { view: 'demo', state: { a: 1 }, shown: 300, top: 12, opened: '#/library/x' } }, '')
    expect(keptOf(window.history.state, 'demo')).toMatchObject({ shown: 300, top: 12 })
    expect(keptOf(window.history.state, 'other')).toBeNull()
    expect(keptOf(null, 'demo')).toBeNull()
    expect(keptOf('x', 'demo')).toBeNull()
    expect(keptOf({ acquireView: 'no' }, 'demo')).toBeNull()
    expect(keptOf({ acquireView: { view: 'demo', state: [1], shown: -5, top: 'far', opened: 3 } }, 'demo')).toEqual({ view: 'demo', state: {}, shown: 0, top: 0, opened: '' })
  })

  test('a list that opens again shows the rows it showed at once, with no press, and is scrolled where it was', async () => {
    const counts = new Set<number>()
    host = document.createElement('div')
    host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
    document.body.append(host)
    const watcher = new MutationObserver(() => counts.add(rowsShown(host!)))
    watcher.observe(host, { childList: true, subtree: true })
    root = createRoot(host.querySelector('.acq__main')!)
    const presses = vi.spyOn(HTMLButtonElement.prototype, 'click')
    await act(async () => root!.render(<List kept={{ view: 'demo', state: {}, shown: 230, top: 1800, opened: '' }} />))
    const view = host.querySelector<HTMLElement>('.acq__view')!
    watcher.disconnect()
    expect(rowsShown(view)).toBe(230)
    expect([...counts].filter((n) => n > 0)).toEqual([230])
    expect(presses).not.toHaveBeenCalled()
    expect(scrollBoxOf(view)!.scrollTop).toBe(1800)
    // and it grows by a page again from there
    await act(async () => void view.querySelector<HTMLButtonElement>('.nc-dt__growing button')!.click())
    expect(rowsShown(view)).toBe(250)
    presses.mockRestore()
  })

  test('the first draw is the rows the list was left with, never fewer than a page', () => {
    expect(initialRows(null, 100)).toBe(100)
    expect(initialRows({ view: 'x', state: {}, shown: 30, top: 0, opened: '' }, 100)).toBe(100)
    expect(initialRows({ view: 'x', state: {}, shown: 1000, top: 0, opened: '' }, 100)).toBe(1000)
  })

  test('a list left with the first page shown opens with the first page', async () => {
    const view = await draw({ view: 'demo', state: {}, shown: 100, top: 0, opened: '' })
    await new Promise((r) => setTimeout(r, 30))
    expect(rowsShown(view)).toBe(100)
  })

  test('the opened title’s row is brought into view where the place does not show it', async () => {
    const view = await draw(null)
    const link = view.querySelectorAll('a')[3] as HTMLAnchorElement
    let scrolledTo = 0
    link.scrollIntoView = () => void scrolledTo++
    link.getBoundingClientRect = () => ({ top: 9000, bottom: 9020 }) as DOMRect
    scrollBoxOf(view)!.getBoundingClientRect = () => ({ top: 0, bottom: 800 }) as DOMRect
    restorePlace(view, { view: 'demo', state: {}, shown: 100, top: 0, opened: '#/library/r3' })
    expect(scrolledTo).toBe(1)
  })
})
