// @vitest-environment jsdom
// The cards of discover on the harness's made-up data: what a card offers for a title that can be requested, one the
// library holds, and one just requested; the kind of the button, the status, and where focus goes after a request.
import { act, type ReactElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test } from 'vitest'
import { makeApi } from '../lib/api'
import { lastSearch } from '../lib/discover'
import { words } from '../lib/words'
import { stubFetch, stubToken } from '../../harness/stub'
import { CARD_STATES, Discover } from './Discover'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

beforeAll(() => {
  const w = window as unknown as Record<string, unknown>
  w.matchMedia =
    w.matchMedia ?? ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }))
  w.requestAnimationFrame = (cb: FrameRequestCallback) => window.setTimeout(() => cb(0), 0)
  w.cancelAnimationFrame = (id: number) => window.clearTimeout(id)
})

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
  lastSearch.q = ''
  lastSearch.hits = null
})

const wait = (ms = 30) => act(async () => void (await new Promise((r) => setTimeout(r, ms))))
async function mount(el: ReactElement) {
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  await act(async () => root!.render(el))
  await wait(250)
}
const NOTHING = () => undefined
const text = (el: Element | null) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim()
const cards = () => [...host!.querySelectorAll('.acq__card')]
const buttons = (card: Element) => [...card.querySelectorAll('button')]
const REQUEST = words.titlePage.request
const IN_LIBRARY = 'in library'

async function open() {
  stubFetch('/stub/', {})
  const api = makeApi('/stub/', stubToken(true), () => undefined)
  await mount(<Discover api={api} initialQuery="quiet" refresh={NOTHING} onOpen={NOTHING} onSearched={NOTHING} />)
}

describe('a discover card', () => {
  test('a title that can be requested: a standard button, not the emphasized one', async () => {
    await open()
    const card = cards().find((c) => buttons(c).some((b) => text(b) === REQUEST))!
    const b = buttons(card).find((x) => text(x) === REQUEST)!
    expect(b.disabled).toBe(false)
    expect(b.className).not.toMatch(/primary/)
    expect(card.querySelector('.nc-status')).toBeNull()
  })

  test('a title the library holds: a status, no button, the card keeps its place in the order of the keyboard', async () => {
    await open()
    const held = cards().filter((c) => text(c).includes(IN_LIBRARY))
    expect(held.length).toBeGreaterThan(0)
    for (const c of held) {
      expect(buttons(c)).toHaveLength(0)
      expect(text(c.querySelector('.acq__card-action'))).toBe(IN_LIBRARY)
      expect(c.querySelector('.acq__card-action .nc-status')).not.toBeNull()
    }
    expect(CARD_STATES.inLibrary.text).toBe(IN_LIBRARY)
    expect(CARD_STATES.inLibrary.state).toBe('success')
  })

  test('a title requested: the status requested stands where the button stood, and focus moves to the card’s title link', async () => {
    await open()
    const card = cards().find((c) => buttons(c).some((b) => text(b) === REQUEST))!
    const title = text(card.querySelector('.acq__card-title'))
    const button = buttons(card).find((x) => text(x) === REQUEST)!
    button.focus()
    expect(document.activeElement).toBe(button)
    await act(async () => void button.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true })))
    await wait(300)
    const same = cards().find((c) => text(c.querySelector('.acq__card-title')) === title)!
    expect(buttons(same)).toHaveLength(0)
    expect(text(same.querySelector('.acq__card-action'))).toBe(words.titlePage.asked.requested)
    expect(same.querySelector('.acq__card-action .nc-status')).not.toBeNull()
    expect(document.activeElement).toBe(same.querySelector('a.acq__card-title'))
    expect(document.activeElement).not.toBe(document.body)
  })
})
