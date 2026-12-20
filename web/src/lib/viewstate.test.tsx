// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, beforeEach, describe, expect, test, vi } from 'vitest'
import { DataTable } from '@nalet/design-system'
import { HoldingList } from '../components/States'
import { anchorOf, anchorOn, firstLayoutIsFinal, holdPlace, initialRows, keepView, keptOf, restorePlace, rowsShown, scrollBoxOf, useKeepView, useRestorePlace, type Popin } from './viewstate'
import { useRef } from 'react'
import { until } from '../../harness/until'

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
function List({ kept, state = {}, page = 100, popin }: { kept: ReturnType<typeof keptOf>; state?: Record<string, unknown>; page?: number; popin?: Popin }) {
  const ref = useRef<HTMLDivElement>(null)
  useKeepView('demo', ref, () => state)
  const { growing, growingStart } = useRestorePlace(ref, kept, true, page, popin)
  return (
    <div className="acq__view" ref={ref}>
      <HoldingList root={ref}>
        <DataTable<{ id: string; name: string }>
          aria-label="rows"
          columns={[{ id: 'name', header: 'name', sortable: false, cell: (r) => r.name }]}
          rows={[]}
          rowKey={(r) => r.id}
          popinBelow={popin}
          loading
        />
      </HoldingList>
      <DataTable<{ id: string; name: string }>
        aria-label="rows"
        columns={[{ id: 'name', header: 'name', sortable: false, cell: (r) => <a href={`/app#/library/${r.id}`}>{r.name}</a> }]}
        rows={ROWS}
        rowKey={(r) => r.id}
        growing={growing}
        growingStart={growingStart}
      />
    </div>
  )
}

async function draw(kept: ReturnType<typeof keptOf>, state?: Record<string, unknown>, page?: number, popin?: Popin) {
  host = document.createElement('div')
  host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
  document.body.append(host)
  const inner = host.querySelector('.acq__main')!
  root = createRoot(inner)
  await act(async () => root!.render(<List kept={kept} state={state} page={page} popin={popin} />))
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
    expect(kept).toEqual({
      view: 'demo',
      state: { tab: 'way', q: 'harbour' },
      shown: 250,
      top: 4200,
      opened: '#/library/r149',
      offset: 0,
      which: 0,
      near: [
        { opened: '#/library/r150', which: 0, offset: 0 },
        { opened: '#/library/r148', which: 0, offset: 0 },
      ],
    })
  })

  test('is read back by its view alone, and nothing else is believed', () => {
    window.history.replaceState({ acquireView: { view: 'demo', state: { a: 1 }, shown: 300, top: 12, opened: '#/library/x' } }, '')
    expect(keptOf(window.history.state, 'demo')).toMatchObject({ shown: 300, top: 12 })
    expect(keptOf(window.history.state, 'other')).toBeNull()
    expect(keptOf(null, 'demo')).toBeNull()
    expect(keptOf('x', 'demo')).toBeNull()
    expect(keptOf({ acquireView: 'no' }, 'demo')).toBeNull()
    expect(keptOf({ acquireView: { view: 'demo', state: [1], shown: -5, top: 'far', opened: 3 } }, 'demo')).toEqual({ view: 'demo', state: {}, shown: 0, top: 0, opened: '', which: 0 })
    expect(keptOf({ acquireView: { view: 'demo', offset: -40.4, which: 2 } }, 'demo')).toMatchObject({ offset: -40, which: 2 })
    expect(keptOf({ acquireView: { view: 'demo', offset: 'x' } }, 'demo')?.offset).toBeUndefined()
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
    // and it grows from there, by a page
    await act(async () => void view.querySelector<HTMLButtonElement>('.nc-dt__growing button')!.click())
    expect(rowsShown(view)).toBe(250)
    presses.mockRestore()
  })

  test('a list that opens again with 60 rows shows 60, and "show more" adds one page, not 60', async () => {
    const view = await draw({ view: 'demo', state: {}, shown: 60, top: 0, opened: '' }, {}, 20)
    expect(rowsShown(view)).toBe(60)
    await act(async () => void view.querySelector<HTMLButtonElement>('.nc-dt__growing button')!.click())
    expect(rowsShown(view)).toBe(80)
    await act(async () => void view.querySelector<HTMLButtonElement>('.nc-dt__growing button')!.click())
    expect(rowsShown(view)).toBe(100)
  })

  test('a first visit shows one page, and "show more" adds one page', async () => {
    const view = await draw(null, {}, 20)
    expect(rowsShown(view)).toBe(20)
    await act(async () => void view.querySelector<HTMLButtonElement>('.nc-dt__growing button')!.click())
    expect(rowsShown(view)).toBe(40)
  })

  test('what the hook gives the table: a page as the step and the restored count as the start', () => {
    const seen: { growing: number; growingStart: number }[] = []
    function Probe({ kept }: { kept: ReturnType<typeof keptOf> }) {
      const ref = useRef<HTMLDivElement>(null)
      seen.push(useRestorePlace(ref, kept, false, 20))
      return <div ref={ref} />
    }
    host = document.createElement('div')
    document.body.append(host)
    root = createRoot(host)
    act(() => root!.render(<Probe kept={{ view: 'demo', state: {}, shown: 60, top: 0, opened: '' }} />))
    act(() => root!.render(<Probe kept={null} />))
    expect(seen[0]).toEqual({ growing: 20, growingStart: 60 })
    expect(seen[seen.length - 1]).toEqual({ growing: 20, growingStart: 20 })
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

  test('the row that was pressed is kept with its distance from the top, also among rows of one title', async () => {
    const view = await draw(null)
    const again = document.createElement('a')
    again.href = '/app#/library/r3'
    again.textContent = 'again'
    view.append(again)
    const box = scrollBoxOf(view)!
    box.getBoundingClientRect = () => ({ top: 100, bottom: 900 }) as DOMRect
    again.getBoundingClientRect = () => ({ top: 460, bottom: 480 }) as DOMRect
    again.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
    keepView('#/library/r3')
    expect(keptOf(window.history.state, 'demo')).toMatchObject({ opened: '#/library/r3', which: 1, offset: 360 })
  })

  test('coming back, the pressed row is put at its distance whatever the rows above it measure now', async () => {
    const view = await draw(null)
    const box = scrollBoxOf(view)!
    const link = view.querySelectorAll('a')[3] as HTMLAnchorElement
    box.getBoundingClientRect = () => ({ top: 100, bottom: 900 }) as DOMRect
    // the rows above are taller than when the list was left: the row sits 700 px lower than the kept distance says
    link.getBoundingClientRect = () => ({ top: 100 + 300 + 700, bottom: 100 + 300 + 720 }) as DOMRect
    box.scrollTop = 5000
    anchorOn(view, { view: 'demo', state: {}, shown: 100, top: 5000, opened: '#/library/r3', offset: 300, which: 0 })
    expect(box.scrollTop).toBe(5700)
    // nothing to do where it is already there, and nothing kept, nothing done
    link.getBoundingClientRect = () => ({ top: 400, bottom: 420 }) as DOMRect
    anchorOn(view, { view: 'demo', state: {}, shown: 100, top: 5000, opened: '#/library/r3', offset: 300, which: 0 })
    expect(box.scrollTop).toBe(5700)
    anchorOn(view, { view: 'demo', state: {}, shown: 100, top: 5000, opened: '#/library/r3' })
    expect(box.scrollTop).toBe(5700)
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

describe('holdPlace', () => {
  const KEPT = { view: 'demo', state: {}, shown: 100, top: 5000, opened: '#/library/r3', offset: 300, which: 0 }
  let frames: FrameRequestCallback[] = []
  let observers: { cb: () => void; disconnected: boolean }[] = []
  let els: HTMLElement[] = []
  let rowTop = 300

  beforeEach(() => {
    frames = []
    observers = []
    els = []
    rowTop = 300
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => void frames.push(cb))
    vi.stubGlobal(
      'ResizeObserver',
      class {
        o = { cb: () => {}, disconnected: false }
        constructor(cb: () => void) {
          this.o.cb = cb
          observers.push(this.o)
        }
        observe() {}
        unobserve() {}
        disconnect() {
          this.o.disconnected = true
        }
      },
    )
  })
  afterEach(() => {
    for (const e of els) e.remove()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  /** One frame: what was asked for in the last one runs now. */
  const frame = () => {
    const now = frames
    frames = []
    for (const cb of now) cb(0)
  }

  /** A view in its box, with the opened row 300 px below the top of the box (`rowTop` moves it). */
  function setup() {
    const box = document.createElement('div')
    box.innerHTML = '<div class="acq__main"><div class="acq__view"><a href="#/library/r3">r3</a></div></div>'
    document.body.append(box)
    els.push(box)
    const view = box.querySelector('.acq__view') as HTMLElement
    const link = view.querySelector('a') as HTMLAnchorElement
    box.getBoundingClientRect = () => ({ top: 0, bottom: 800 }) as DOMRect
    link.getBoundingClientRect = () => ({ top: rowTop, bottom: rowTop + 20 }) as DOMRect
    box.scrollTop = 5000
    return { box, view, link }
  }

  test('the view is hidden at once and shown after three frames', () => {
    const { view } = setup()
    holdPlace(view, KEPT)
    expect(view.style.visibility).toBe('hidden')
    frame()
    frame()
    expect(view.style.visibility).toBe('hidden')
    frame()
    expect(view.style.visibility).toBe('')
  })

  test('an input while the view is hidden does not stop the hold: the row is anchored at the reveal', () => {
    const { box, view } = setup()
    holdPlace(view, KEPT)
    frame()
    for (const type of ['wheel', 'touchstart', 'touchmove', 'pointerdown', 'keydown']) box.dispatchEvent(new Event(type))
    rowTop = 1000
    frame()
    expect(view.style.visibility).toBe('hidden')
    frame()
    expect(box.scrollTop).toBe(5700)
    expect(view.style.visibility).toBe('')
    expect(observers[0].disconnected).toBe(false)
    // and the hold goes on after the reveal: a later change of size is still anchored
    rowTop = 400
    observers[0].cb()
    expect(box.scrollTop).toBe(5800)
  })

  test.each(['wheel', 'touchstart', 'pointerdown', 'keydown'])('the first %s after the reveal ends the hold, and nothing pulls the list back', (type) => {
    const { box, view } = setup()
    holdPlace(view, KEPT)
    frame()
    frame()
    frame()
    box.dispatchEvent(new Event(type))
    expect(observers[0].disconnected).toBe(true)
    rowTop = 900
    observers[0].cb()
    expect(box.scrollTop).toBe(5000)
    expect(view.style.visibility).toBe('')
  })

  test('a touch that began before the reveal ends the hold at its first move after it', () => {
    const { box, view } = setup()
    holdPlace(view, KEPT)
    box.dispatchEvent(new Event('touchstart'))
    frame()
    frame()
    frame()
    expect(observers[0].disconnected).toBe(false)
    box.dispatchEvent(new Event('touchmove'))
    expect(observers[0].disconnected).toBe(true)
    rowTop = 900
    observers[0].cb()
    expect(box.scrollTop).toBe(5000)
  })

  test('the timer shows the view when no frame comes, and ends the hold', () => {
    const { box, view } = setup()
    holdPlace(view, KEPT)
    vi.advanceTimersByTime(1499)
    expect(view.style.visibility).toBe('hidden')
    vi.advanceTimersByTime(1)
    expect(view.style.visibility).toBe('')
    expect(observers[0].disconnected).toBe(true)
    // a frame that comes late does not anchor
    rowTop = 900
    frame()
    frame()
    frame()
    expect(box.scrollTop).toBe(5000)
  })

  test('an anchor that throws still shows the view', () => {
    const { view, link } = setup()
    holdPlace(view, KEPT)
    frame()
    frame()
    link.getBoundingClientRect = () => {
      throw new Error('gone')
    }
    expect(() => frame()).toThrow('gone')
    expect(view.style.visibility).toBe('')
  })
})

describe('keepView and the pressed link', () => {
  test('a link pressed before is forgotten once keepView has used it', async () => {
    const view = await draw(null)
    const again = document.createElement('a')
    again.href = '/app#/library/r3'
    view.append(again)
    again.addEventListener('click', (e) => e.preventDefault())
    again.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
    keepView('#/library/r3')
    expect(keptOf(window.history.state, 'demo')?.which).toBe(1)
    // a later open that is not a press (a middle click gives no click) finds no stale link
    keepView('#/library/r3')
    expect(keptOf(window.history.state, 'demo')?.which).toBe(0)
  })
})

/** A plain list: one row per title name (the same name twice is two rows of one title), each row 40 px tall; `shift` moves them all. */
function Plain({ titles, kept }: { titles: string[]; kept: ReturnType<typeof keptOf> }) {
  const ref = useRef<HTMLDivElement>(null)
  useKeepView('plain', ref, () => ({}))
  useRestorePlace(ref, kept, true, 100)
  return (
    <div className="acq__view" ref={ref}>
      <table>
        <tbody>
          {titles.map((t, i) => (
            <tr key={i} data-kind="row" data-i={i}>
              <td>
                <a href={`/app#/library/${t}`} onClick={(e) => e.preventDefault()}>
                  {t}
                </a>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

describe('the neighbours of the opened row', () => {
  // where the first row starts below the top of the box (the rows move with the box's scrolling, as they do on a page)
  let lift = 0
  beforeEach(() => {
    lift = 0
    vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
      const tr = this.closest('tr')
      const scrolled = this.closest<HTMLElement>('.box')?.scrollTop ?? 0
      const top = tr ? lift + Number(tr.getAttribute('data-i')) * 40 - scrolled : 0
      return { top, bottom: top + 20 } as DOMRect
    })
  })
  afterEach(() => {
    vi.restoreAllMocks()
  })

  async function drawPlain(titles: string[], kept: ReturnType<typeof keptOf> = null) {
    act(() => root?.unmount())
    host?.remove()
    host = document.createElement('div')
    host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
    document.body.append(host)
    root = createRoot(host.querySelector('.acq__main')!)
    await act(async () => root!.render(<Plain titles={titles} kept={kept} />))
    return host.querySelector<HTMLElement>('.acq__view')!
  }

  const press = (view: HTMLElement, row: number) =>
    view.querySelectorAll('a')[row].dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
  const keptNow = () => keptOf(window.history.state, 'plain')
  const at = (opened: string, which: number, offset: number) => ({ opened: `#/library/${opened}`, which, offset })

  test('the nearest row after and before are kept, each with its own distance below the top of the box', async () => {
    await drawPlain(['a', 'b', 'c', 'd', 'e'])
    keepView('#/library/c')
    expect(keptNow()?.near).toEqual([at('d', 0, 120), at('b', 0, 40)])
  })

  test('a title with several rows: the rows of it beside the pressed one, and the nearest of another title on each side', async () => {
    const view = await drawPlain(['a', 'b', 'b', 'b', 'c'])
    press(view, 2)
    keepView('#/library/b')
    expect(keptNow()).toMatchObject({ which: 1, offset: 80 })
    // after, before, another title after, another title before
    expect(keptNow()?.near).toEqual([at('b', 2, 120), at('b', 0, 40), at('c', 0, 160), at('a', 0, 0)])
  })

  test('the first row of a list has no row before it, and the last none after it', async () => {
    await drawPlain(['a', 'b', 'c'])
    keepView('#/library/a')
    expect(keptNow()?.near).toEqual([at('b', 0, 40)])
    keepView('#/library/c')
    expect(keptNow()?.near).toEqual([at('b', 0, 40)])
  })

  test('a list of one title keeps its other rows, and a list of one row keeps none', async () => {
    await drawPlain(['b', 'b', 'b'])
    keepView('#/library/b')
    expect(keptNow()?.near).toEqual([at('b', 1, 40)])
    await drawPlain(['b'])
    keepView('#/library/b')
    expect(keptNow()?.near).toBeUndefined()
  })

  test('four at the most, and where the nearest rows are of another title they are the only ones', async () => {
    const view = await drawPlain(['a', 'c', 'c', 'c', 'd'])
    press(view, 2)
    keepView('#/library/c')
    expect(keptNow()?.near).toEqual([at('c', 2, 120), at('c', 0, 40), at('d', 0, 160), at('a', 0, 0)])
    await drawPlain(['a', 'b', 'c', 'd', 'e', 'f'])
    keepView('#/library/c')
    expect(keptNow()?.near).toEqual([at('d', 0, 120), at('b', 0, 40)])
  })

  test('an entry kept before neighbours existed is read as it was, and a malformed list of them is read as far as it is whole', () => {
    const old = { view: 'plain', state: {}, shown: 100, top: 40, opened: '#/library/b', offset: 80, which: 0 }
    expect(keptOf({ acquireView: old }, 'plain')).toEqual(old)
    const read = (near: unknown) => keptOf({ acquireView: { ...old, near } }, 'plain')?.near
    expect(read('x')).toBeUndefined()
    expect(read({ opened: '#/library/c', offset: 1 })).toBeUndefined()
    expect(read([null, 5, 'x', [], {}, { opened: 3, offset: 1 }, { opened: '', offset: 1 }, { opened: '#/library/c' }, { opened: '#/library/c', offset: 'far' }, { opened: '#/library/c', offset: NaN }])).toBeUndefined()
    expect(read([{ opened: '#/library/c', which: -2, offset: 10.6 }, { opened: '#/library/d', which: 'x', offset: Infinity }, { opened: '#/library/e', which: 3, offset: -40 }])).toEqual([
      at('c', 0, 11),
      at('e', 3, -40),
    ])
    // a bounded list: nothing past the fourth is read
    const ok = (n: string) => ({ opened: `#/library/${n}`, which: 0, offset: 1 })
    expect(read(['a', 'b', 'c', 'd', 'e', 'f'].map(ok))?.map((n) => n.opened)).toEqual(['#/library/a', '#/library/b', '#/library/c', '#/library/d'])
  })

  /** Come back to a list with `titles`, left at scroll top 500; what the box is scrolled to once the place is held. */
  async function comeBack(titles: string[], rest: Partial<NonNullable<ReturnType<typeof keptOf>>>) {
    lift = 200
    const view = await drawPlain(titles, { view: 'plain', state: {}, shown: 100, top: 500, opened: '#/library/b', offset: 80, which: 0, ...rest })
    await until(() => view.style.visibility === '', 'the place held and the list shown')
    return scrollBoxOf(view)!.scrollTop
  }
  const NEAR = [at('c', 0, 120), at('a', 0, 40), at('e', 0, 200), at('z', 0, 0)]

  test('the opened row, where it is in the list, is the anchor', async () => {
    // the box ends scrolled so that the row's top (200 + 40 × its place in the list) is its kept distance below the box's top
    expect(await comeBack(['b', 'c'], { near: NEAR })).toBe(200 + 0 - 80)
  })

  test('the opened row has left: the row after it is the anchor, brought to its own distance', async () => {
    expect(await comeBack(['a', 'c'], { near: NEAR })).toBe(200 + 40 - 120)
  })

  test('without the row after it, the row before', async () => {
    expect(await comeBack(['a', 'd'], { near: NEAR })).toBe(200 + 0 - 40)
  })

  test('without either, the nearest row of another title after, then the one before', async () => {
    expect(await comeBack(['z', 'e'], { near: NEAR })).toBe(200 + 40 - 200)
    expect(await comeBack(['q', 'z'], { near: NEAR })).toBe(200 + 40 - 0)
  })

  test('with none of them in the list, the old scroll top stands', async () => {
    expect(await comeBack(['q', 'r'], { near: NEAR })).toBe(500)
  })

  test('an entry with no neighbours comes back as it did: the opened row, or the old scroll top, or a row of the title that is left', async () => {
    expect(await comeBack(['a', 'c'], {})).toBe(500)
    expect(await comeBack(['b', 'c'], {})).toBe(200 + 0 - 80)
    // the second row of the title was opened and one row of it is left: without neighbours it is the stand-in, as before
    expect(await comeBack(['q', 'b'], { which: 1 })).toBe(200 + 40 - 80)
  })

  test('with neighbours kept, a row of the opened title that is not the opened one is no stand-in', async () => {
    expect(await comeBack(['q', 'b', 'c'], { which: 1, near: NEAR })).toBe(200 + 80 - 120)
  })

  test('anchorOf names one choice for restorePlace, anchorOn and holdPlace', async () => {
    const view = await drawPlain(['a', 'c'])
    const kept = { view: 'plain', state: {}, shown: 100, top: 0, opened: '#/library/b', offset: 80, which: 0, near: NEAR }
    expect(anchorOf(view, kept)).toMatchObject({ offset: 120 })
    expect(anchorOf(view, kept)?.link.textContent).toBe('c')
    expect(anchorOf(view, { ...kept, near: undefined })).toBeNull()
  })
})

describe('holdPlace on a neighbour', () => {
  test('the row that is held is the neighbour, as long as the opened row is not in the list', async () => {
    let frames: FrameRequestCallback[] = []
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => void frames.push(cb))
    let watch = () => {}
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(cb: () => void) {
          watch = cb
        }
        observe() {}
        unobserve() {}
        disconnect() {}
      },
    )
    const box = document.createElement('div')
    box.innerHTML = '<div class="acq__main"><div class="acq__view"><a href="#/library/r9">r9</a></div></div>'
    document.body.append(box)
    const view = box.querySelector('.acq__view') as HTMLElement
    let rowTop = 300
    box.getBoundingClientRect = () => ({ top: 0, bottom: 800 }) as DOMRect
    view.querySelector('a')!.getBoundingClientRect = () => ({ top: rowTop, bottom: rowTop + 20 }) as DOMRect
    box.scrollTop = 5000
    const kept = { view: 'demo', state: {}, shown: 100, top: 5000, opened: '#/library/r3', offset: 999, which: 0, near: [{ opened: '#/library/r9', which: 0, offset: 200 }] }
    holdPlace(view, kept)
    const frame = () => {
      const now = frames
      frames = []
      for (const cb of now) cb(0)
    }
    frame()
    frame()
    frame()
    expect(box.scrollTop).toBe(5100)
    expect(view.style.visibility).toBe('')
    // a later change of size is held on the neighbour too, not on the opened row's distance
    rowTop = 450
    watch()
    expect(box.scrollTop).toBe(5350)
    box.remove()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })
})

describe('the view is hidden only where its first layout is not the final one', () => {
  const POPIN = { low: 804, medium: 610 }
  const KEPT_ROW = { view: 'demo', state: {}, shown: 100, top: 0, opened: '#/library/r3', offset: 100, which: 0 }
  let width = 0
  let barWidth = 0
  beforeEach(() => {
    width = 0
    barWidth = 0
    // jsdom lays nothing out: the table's and the filter bar's width are what the test says
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(function (this: HTMLElement) {
      return this.classList.contains('nc-dt') ? width : this.classList.contains('nc-filterbar') ? barWidth : 0
    })
  })
  afterEach(() => {
    vi.restoreAllMocks()
  })

  /** A view with a table of one data row, as far as `firstLayoutIsFinal` reads it. */
  function viewWith(extra = '', table = 'nc-dt') {
    const el = document.createElement('div')
    el.innerHTML = `<div class="${table}">${extra}<table><tr data-kind="row"><td>a</td></tr></table></div>`
    document.body.append(el)
    els.push(el)
    return el
  }
  const els: HTMLElement[] = []
  afterEach(() => {
    for (const e of els.splice(0)) e.remove()
  })

  test('a table wider than every width it folds at is final at once', () => {
    width = 805
    expect(firstLayoutIsFinal(viewWith(), POPIN)).toBe(true)
  })

  test('a table at or below the widest width it folds at is not, unless it has folded already', () => {
    width = 804
    expect(firstLayoutIsFinal(viewWith(), POPIN)).toBe(false)
    width = 300
    expect(firstLayoutIsFinal(viewWith(), POPIN)).toBe(false)
    // it read its width while it was a loading table: its columns are under the row already
    expect(firstLayoutIsFinal(viewWith('<div class="nc-dt__popin"></div>'), POPIN)).toBe(true)
    expect(firstLayoutIsFinal(viewWith('', 'nc-dt nc-dt--narrow'), POPIN)).toBe(true)
  })

  test('the widths it folds at are the ones the table is given, and the design system\'s where it is given none', () => {
    width = 700
    expect(firstLayoutIsFinal(viewWith(), { low: 600 })).toBe(true) // 600 low, 480 medium and narrow
    expect(firstLayoutIsFinal(viewWith(), { medium: 100 })).toBe(false) // low is 720 where none is given
    width = 721
    expect(firstLayoutIsFinal(viewWith(), { medium: 100 })).toBe(true)
  })

  test('a filter bar narrower than it collapses at is not final, whatever the table is; one that has collapsed is not counted', () => {
    width = 1000
    const bar = (cls: string) => viewWith(`<div class="${cls}"></div>`)
    barWidth = 639
    expect(firstLayoutIsFinal(bar('nc-filterbar'), POPIN)).toBe(false)
    expect(firstLayoutIsFinal(bar('nc-filterbar nc-filterbar--narrow'), POPIN)).toBe(true)
    barWidth = 640
    expect(firstLayoutIsFinal(bar('nc-filterbar'), POPIN)).toBe(true)
  })

  test('no popinBelow given, or no table: not known to be final', () => {
    width = 2000
    expect(firstLayoutIsFinal(viewWith(), undefined)).toBe(false)
    const none = document.createElement('div')
    expect(firstLayoutIsFinal(none, POPIN)).toBe(false)
  })

  test('where the first layout is final the view is not hidden, and no loading list stands in it', async () => {
    width = 1000
    const view = await draw(KEPT_ROW, {}, 100, POPIN)
    expect(view.style.visibility).toBe('')
    expect(view.querySelector('.acq__holding')).toBeNull()
    expect(view.querySelector('.nc-dt--loading')).toBeNull()
    expect(rowsShown(view)).toBe(100)
  })

  test('where it is not, the view is hidden with a loading list in its place, and after the reveal the list is there and the loading list is gone', async () => {
    width = 400
    const view = await draw(KEPT_ROW, {}, 100, POPIN)
    expect(view.style.visibility).toBe('hidden')
    const holding = view.querySelector('.acq__holding')!
    expect(holding.querySelector('.nc-dt--loading')).not.toBeNull()
    // the list's rows are in the document under it, and the loading list is the only table that shows
    expect(rowsShown(view)).toBe(100)
    await until(() => view.style.visibility === '', 'the view shown')
    expect(view.querySelector('.acq__holding')).toBeNull()
    expect(view.querySelector('.nc-dt--loading')).toBeNull()
    expect(rowsShown(view)).toBe(100)
  })

  test('a view that gives no popinBelow is hidden as before, with its loading list', async () => {
    width = 1000
    const view = await draw(KEPT_ROW)
    expect(view.style.visibility).toBe('hidden')
    expect(view.querySelector('.acq__holding .nc-dt--loading')).not.toBeNull()
    await until(() => view.style.visibility === '', 'the view shown')
    expect(view.querySelector('.acq__holding')).toBeNull()
  })

  test('a place without a row to hold neither hides the view nor draws a loading list', async () => {
    width = 400
    const view = await draw({ view: 'demo', state: {}, shown: 100, top: 0, opened: '' }, {}, 100, POPIN)
    expect(view.style.visibility).toBe('')
    expect(view.querySelector('.acq__holding')).toBeNull()
  })

  describe('holdPlace', () => {
    let frames: FrameRequestCallback[] = []
    beforeEach(() => {
      frames = []
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
      vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => void frames.push(cb))
    })
    afterEach(() => {
      vi.useRealTimers()
      vi.unstubAllGlobals()
    })
    const frame = () => {
      const now = frames
      frames = []
      for (const cb of now) cb(0)
    }
    function setup() {
      const box = document.createElement('div')
      box.innerHTML = '<div class="acq__main"><div class="acq__view"><a href="#/library/r3">r3</a></div></div>'
      document.body.append(box)
      els.push(box)
      box.getBoundingClientRect = () => ({ top: 0, bottom: 800 }) as DOMRect
      box.querySelector('a')!.getBoundingClientRect = () => ({ top: 300, bottom: 320 }) as DOMRect
      return box.querySelector('.acq__view') as HTMLElement
    }

    test('without hiding the view is left as it is, and the hold goes on', () => {
      const view = setup()
      const shown = vi.fn()
      expect(holdPlace(view, { ...KEPT_ROW, top: 5000, offset: 300 }, { hide: false, onReveal: shown })).toBe(false)
      expect(view.style.visibility).toBe('')
      frame()
      frame()
      frame()
      expect(view.style.visibility).toBe('')
      expect(shown).toHaveBeenCalledTimes(1)
    })

    test('what stood in the view\'s place goes before the view is shown, once', () => {
      const view = setup()
      const seen: string[] = []
      expect(holdPlace(view, { ...KEPT_ROW, top: 5000, offset: 300 }, { onReveal: () => seen.push(view.style.visibility) })).toBe(true)
      frame()
      frame()
      frame()
      vi.advanceTimersByTime(2000)
      expect(seen).toEqual(['hidden'])
      expect(view.style.visibility).toBe('')
    })
  })
})
