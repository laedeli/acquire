// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'
import { DataTable, FilterBar } from '@nalet/design-system'
import { firstLayoutIsFinal } from './viewstate'

// `firstLayoutIsFinal` reads the design system's class names and three widths it has copied. The tests of viewstate.test.tsx
// feed it hand-written HTML; these draw the REAL components, so that a later version of the design system that renames a
// class or moves a width fails here, and not silently in the console.

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

/** The width the components are told by their resize observer, and whether the observer says anything at all (not before the first layout). */
let reported = 0
let deliver = true
beforeEachStubs()

function beforeEachStubs() {
  beforeEach(() => {
    reported = 0
    deliver = true
    class RO {
      constructor(private cb: ResizeObserverCallback) {}
      observe(el: Element) {
        if (deliver) this.cb([{ target: el, contentRect: { width: reported } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver)
      }
      unobserve() {}
      disconnect() {}
    }
    ;(globalThis as unknown as Record<string, unknown>).ResizeObserver = RO
    // jsdom lays nothing out: `firstLayoutIsFinal` reads the same width the components were told
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(function (this: HTMLElement) {
      return this.classList.contains('nc-dt') || this.classList.contains('nc-filterbar') ? reported : 0
    })
  })
  afterEach(() => vi.restoreAllMocks())
}

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
})

type Row = { id: string; name: string; kind: string; size: string }
const ROWS: Row[] = [
  { id: 'a', name: 'Row a', kind: 'movie', size: '1' },
  { id: 'b', name: 'Row b', kind: 'series', size: '2' },
]

async function draw(node: React.ReactNode) {
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  await act(async () => root!.render(node))
  return host
}

/** A table the way a view draws one: a high, a medium and a low column, and its own `popinBelow` where it has one. */
const table = (popinBelow?: { low?: number; medium?: number }) => (
  <DataTable<Row>
    aria-label="rows"
    columns={[
      { id: 'name', header: 'name', importance: 'high', sortable: false, cell: (r) => r.name },
      { id: 'kind', header: 'kind', importance: 'medium', sortable: false, cell: (r) => r.kind },
      { id: 'size', header: 'size', importance: 'low', sortable: false, cell: (r) => r.size },
    ]}
    rows={ROWS}
    rowKey={(r) => r.id}
    popinBelow={popinBelow}
  />
)

const bar = () => (
  <FilterBar
    search={{ value: '', onChange: () => {}, placeholder: 'search', label: 'search' }}
    filters={[{ type: 'select', id: 'kind', label: 'kind', value: '', onChange: () => {}, options: [{ value: '', label: 'all' }] }]}
  />
)

const folded = (el: HTMLElement) => el.querySelectorAll('.nc-dt__popin').length > 0
/** The columns the table shows in its header (not the ones moved under the row). */
const cols = (el: HTMLElement) => el.querySelectorAll('thead th').length
const narrow = (el: HTMLElement) => el.querySelector('.nc-dt')!.classList.contains('nc-dt--narrow')

describe('the class names firstLayoutIsFinal reads, on the real components', () => {
  test('the table’s root has .nc-dt, and a data row is tr[data-kind="row"] inside it', async () => {
    reported = 1000
    const el = await draw(table())
    const root = el.querySelector('.nc-dt')
    expect(root).not.toBeNull()
    const rows = el.querySelectorAll('.nc-dt tr[data-kind="row"]')
    expect(rows.length).toBe(ROWS.length)
    expect(rows[0].closest('.nc-dt')).toBe(root)
  })

  test('the filter bar’s root has .nc-filterbar', async () => {
    reported = 1000
    const el = await draw(bar())
    expect(el.querySelectorAll('.nc-filterbar').length).toBe(1)
    expect(el.querySelector('.nc-filterbar')!.getAttribute('role')).toBe('search')
  })
})

describe('the widths firstLayoutIsFinal copies, on the real components', () => {
  test('a filter bar collapses below 640 (.nc-filterbar--narrow) and not at 640', async () => {
    reported = 639
    expect((await draw(bar())).querySelector('.nc-filterbar')!.classList.contains('nc-filterbar--narrow')).toBe(true)
    act(() => root?.unmount())
    host?.remove()
    reported = 640
    expect((await draw(bar())).querySelector('.nc-filterbar')!.classList.contains('nc-filterbar--narrow')).toBe(false)
  })

  // no popinBelow: the low column folds at and below 720, the medium column and the narrow look at and below 480
  test.each([
    [720, true],
    [721, false],
  ])('no popinBelow: at %i the low column is under the row: %s', async (w, under) => {
    reported = w
    const el = await draw(table())
    expect(folded(el)).toBe(under)
    // the medium column has not folded at either width
    expect(cols(el)).toBe(under ? 2 : 3)
  })

  test.each([
    [480, true],
    [481, false],
  ])('no popinBelow: at %i the table has its narrow look: %s', async (w, isNarrow) => {
    reported = w
    const el = await draw(table())
    expect(narrow(el)).toBe(isNarrow)
    // the medium column is under the row at and below 480: with the low column, both
    expect(cols(el)).toBe(isNarrow ? 1 : 2)
  })

  test('a popinBelow of the view moves the widths: low 804 and medium 610, as the missing view gives them', async () => {
    reported = 804
    expect(cols(await draw(table({ low: 804, medium: 610 })))).toBe(2)
    act(() => root?.unmount())
    host?.remove()
    reported = 805
    expect(cols(await draw(table({ low: 804, medium: 610 })))).toBe(3)
    act(() => root?.unmount())
    host?.remove()
    reported = 610
    expect(cols(await draw(table({ low: 804, medium: 610 })))).toBe(1)
  })
})

describe('firstLayoutIsFinal on the real components', () => {
  const POPIN = { low: 804, medium: 610 }
  const final = (el: HTMLElement, popin: { low?: number; medium?: number } | undefined = POPIN) => firstLayoutIsFinal(el, popin)

  test('a table that has read its width and folded is final at every width, the one that has not is final only where it is wide', async () => {
    for (const w of [1400, 805, 804, 700, 610, 480, 400]) {
      reported = w
      deliver = true
      const el = await draw(table(POPIN))
      expect(final(el), `read, ${w}`).toBe(true)
      act(() => root?.unmount())
      host?.remove()
      // before the observer's first delivery: the table's first layout
      deliver = false
      const first = await draw(table(POPIN))
      expect(final(first), `first layout, ${w}`).toBe(w > 804)
      act(() => root?.unmount())
      host?.remove()
    }
  })

  test('a filter bar that has collapsed is not counted; one that is narrower and has not collapsed yet makes the first layout not final', async () => {
    const view = (w: number) => {
      reported = w
      return draw(
        <div>
          {bar()}
          {table(POPIN)}
        </div>,
      )
    }
    // both read their width: whatever it is, the layout is final
    for (const w of [639, 640, 1000]) {
      deliver = true
      expect(final(await view(w)), `read, ${w}`).toBe(true)
      act(() => root?.unmount())
      host?.remove()
    }
    // neither has read its width yet: a wide table with a bar below 640 is not final (the table is never below 640 with a wider bar)
    deliver = false
    expect(final(await view(639)), 'first layout, 639').toBe(false)
    act(() => root?.unmount())
    host?.remove()
    expect(final(await view(1000)), 'first layout, 1000').toBe(true)
  })
})
