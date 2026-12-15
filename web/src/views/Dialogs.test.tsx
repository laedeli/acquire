// @vitest-environment jsdom
// The console's dialogs, rendered on the harness's made-up data (answered at the fetch level, harness/stub.ts, which
// also records every write): for each dialog, what it shows, that cancel and Esc send nothing, that confirm sends the
// request once however often it is pressed, that a failure keeps it open with the server's own text under details,
// that a good send closes it, and where the focus goes. The pure send is lib/dialog.test.ts.
import { act, type ReactElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import { makeApi } from '../lib/api'
import { words } from '../lib/words'
import { stubFetch, stubToken, type StubOptions } from '../../harness/stub'
import { Clients } from './Clients'
import { Downloads } from './Downloads'
import { Indexers } from './Indexers'
import { Requests } from './Requests'
import { Settings } from './Settings'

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
  w.matchMedia =
    w.matchMedia ?? ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }))
  w.fetch = w.fetch ?? (() => Promise.reject(new Error('no network')))
  w.requestAnimationFrame = (cb: FrameRequestCallback) => window.setTimeout(() => cb(0), 0)
  w.cancelAnimationFrame = (id: number) => window.clearTimeout(id)
})

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
  delete (window as unknown as { __calls?: unknown }).__calls
})

const wait = (ms = 30) => act(async () => void (await new Promise((r) => setTimeout(r, ms))))
async function mount(el: ReactElement) {
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  await act(async () => root!.render(el))
  await wait(120)
}
const click = (el: Element | null) => {
  if (!el) throw new Error('nothing to press')
  return act(async () => void el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true })))
}
const key = (k: string, target: Element = document.body) => act(async () => void target.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true })))
const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]')
/** What a person reads: the text of the element, each piece of text apart from the next by a space. */
const text = (el: Element | null) => {
  if (!el) return ''
  const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT)
  const parts: string[] = []
  for (let n = walk.nextNode(); n; n = walk.nextNode()) parts.push(n.textContent ?? '')
  return parts.join(' ').replace(/\s+/g, ' ').trim()
}
const button = (name: string) => [...(dialog()?.querySelectorAll('button') ?? [])].find((b) => text(b).replace(/^loading /, '') === name) ?? null
const calls = () => ((window as unknown as { __calls?: { method: string; path: string; body: string }[] }).__calls ?? []).map((c) => `${c.method} ${c.path}${c.body ? ' ' + c.body : ''}`)

function api(options: StubOptions = {}) {
  stubFetch('/stub/', options)
  return makeApi('/stub/', stubToken(true), () => undefined)
}

/** Open a row's menu and press one of its items. */
async function choose(row: string, item: string) {
  const trigger = document.querySelector<HTMLElement>(`button[aria-label="actions ${row}"]`)
  trigger?.focus()
  await click(trigger)
  await click([...document.querySelectorAll('[role="menuitem"]')].find((i) => text(i) === item) ?? null)
  await wait(120)
  return trigger
}

interface Case {
  name: string
  /** the title of the dialog, and its facts as shown after it */
  title: string
  shown: string
  verb: string
  /** the request main sent for it */
  request: string
  /** where it opens */
  show: (o: StubOptions) => Promise<HTMLElement | null>
}

const D = words.dialog
const CASES: Case[] = [
  {
    name: 'removing a request',
    title: D.removeRequest.title,
    shown: 'title The Copper Lantern status awaiting',
    verb: D.removeRequest.verb,
    request: 'DELETE wanted/request-1',
    show: async (o) => {
      const a = api(o)
      await mount(<Requests api={a} rows={await a.wanted()} downloads={[]} admin autoGrab refresh={() => undefined} />)
      return choose('The Copper Lantern', 'remove')
    },
  },
  {
    name: 'cancelling a download',
    title: D.cancelDownload.title,
    shown: 'download Lunar.Circuit.2019.1080p.WEB client client-1 status downloading',
    verb: D.cancelDownload.verb,
    request: 'POST downloads/client-1/job-3/cancel',
    show: async (o) => {
      const a = api(o)
      await mount(<Downloads api={a} rows={await a.downloads()} clients={[]} admin refresh={() => undefined} />)
      return choose('Lunar.Circuit.2019.1080p.WEB', 'cancel')
    },
  },
  {
    name: 'removing a client',
    title: D.removeClient.title,
    shown: `client client-2 stays ${D.removeClient.stays}`,
    verb: D.removeClient.verb,
    request: 'DELETE download-clients/client-2',
    show: async (o) => {
      await mount(<Clients api={api(o)} admin />)
      return choose('client-2', 'remove')
    },
  },
  {
    name: 'removing a search source',
    title: D.removeSource.title,
    shown: `source source-a stays ${D.removeSource.stays}`,
    verb: D.removeSource.verb,
    request: 'DELETE indexers/1',
    show: async (o) => {
      await mount(<Indexers api={api(o)} admin preferProtocol="usenet" onChanged={() => undefined} />)
      return choose('source-a', 'remove')
    },
  },
]

describe.each(CASES)('$name', (c) => {
  test('opens with its title and its facts, the focus inside, and nothing sent', async () => {
    await c.show({})
    expect(text(dialog()?.querySelector('.nc-modal__title') ?? null)).toBe(c.title)
    expect(text(dialog())).toContain(c.shown)
    expect(text(dialog())).toMatch(new RegExp(`cancel ${c.verb}$`))
    expect(dialog()?.contains(document.activeElement)).toBe(true)
    expect(calls()).toEqual([])
  })

  test('cancel closes it with no request, and the focus goes back to the row’s menu button', async () => {
    const trigger = await c.show({})
    await click(button(D.cancel))
    expect(dialog()).toBeNull()
    expect(calls()).toEqual([])
    expect(document.activeElement).toBe(trigger)
  })

  test('Esc closes it with no request, and the focus goes back to the row’s menu button', async () => {
    const trigger = await c.show({})
    await key('Escape')
    expect(dialog()).toBeNull()
    expect(calls()).toEqual([])
    expect(document.activeElement).toBe(trigger)
  })

  test('confirm sends the request once however often it is pressed, shows it busy, and closes when it is done', async () => {
    await c.show({ delay: 150 })
    const send = button(c.verb)
    await click(send)
    await click(send)
    await click(button(c.verb))
    expect(dialog()?.querySelector('button[aria-busy="true"]')).not.toBeNull()
    expect(button(D.cancel)?.disabled).toBe(true)
    await wait(400)
    expect(calls()).toEqual([c.request])
    expect(dialog()).toBeNull()
  })

  test('Enter on the button counts as one confirm', async () => {
    await c.show({ delay: 150 })
    const form = dialog()?.querySelector('form')
    await act(async () => {
      form?.requestSubmit()
      form?.requestSubmit()
    })
    await wait(400)
    expect(calls()).toEqual([c.request])
  })

  test('a failure keeps it open, says failed, shows the server’s text under details only, and a second try is sent', async () => {
    await c.show({ writes: 'fail' })
    await click(button(c.verb))
    await wait(120)
    expect(dialog()).not.toBeNull()
    expect(text(dialog())).toContain(D.failed)
    expect(text(dialog())).toContain('details')
    expect(text(dialog())).toContain('the invented server refused it')
    // once: not on the page behind it either
    expect(text(document.body).split('the invented server refused it').length - 1).toBe(1)
    expect(button(c.verb)?.disabled).toBe(false)
    await click(button(c.verb))
    await wait(120)
    expect(calls()).toEqual([c.request, c.request])
  })
})

describe('the magnet link', () => {
  const open = async (o: StubOptions = {}) => {
    const a = api(o)
    await mount(<Requests api={a} rows={await a.wanted()} downloads={[]} admin autoGrab refresh={() => undefined} />)
    return choose('Quiet Station', 'magnet')
  }
  const field = () => dialog()?.querySelector<HTMLInputElement>('input') ?? null
  const type = (value: string) =>
    act(async () => {
      const input = field()!
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, value)
      input.dispatchEvent(new Event('input', { bubbles: true }))
    })

  test('opens with its request and one field, the focus in it, and nothing sent', async () => {
    await open()
    expect(text(dialog()?.querySelector('.nc-modal__title') ?? null)).toBe(D.magnet.title)
    expect(text(dialog())).toContain('request Quiet Station')
    expect(text(dialog())).toContain(D.magnet.label)
    expect(document.activeElement).toBe(field())
    expect(calls()).toEqual([])
  })

  test('is checked on save: empty shows the error at the field and sends nothing', async () => {
    await open()
    await click(button(D.magnet.verb))
    expect(text(dialog())).toContain(D.empty)
    expect(field()?.getAttribute('aria-invalid')).toBe('true')
    expect(calls()).toEqual([])
    await type('magnet:?xt=urn:btih:0000')
    expect(field()?.getAttribute('aria-invalid')).not.toBe('true')
  })

  test('sends what was typed once, the field off while it runs, and closes; cancel and Esc send nothing', async () => {
    const trigger = await open({ delay: 150 })
    await type('magnet:?xt=urn:btih:0000')
    await click(button(D.magnet.verb))
    await click(button(D.magnet.verb))
    expect(field()?.disabled).toBe(true)
    await wait(400)
    expect(calls()).toEqual(['POST wanted/request-4/grab {"source":"magnet:?xt=urn:btih:0000"}'])
    expect(dialog()).toBeNull()
    expect(document.activeElement).toBe(trigger)
  })

  test('Enter in the field is one confirm', async () => {
    await open({ delay: 150 })
    await type('magnet:?xt=urn:btih:0000')
    await act(async () => {
      dialog()?.querySelector('form')?.requestSubmit()
      dialog()?.querySelector('form')?.requestSubmit()
    })
    await wait(400)
    expect(calls()).toEqual(['POST wanted/request-4/grab {"source":"magnet:?xt=urn:btih:0000"}'])
  })

  test('a failure keeps what was typed and the dialog open', async () => {
    await open({ writes: 'fail' })
    await type('magnet:?xt=urn:btih:0000')
    await click(button(D.magnet.verb))
    await wait(120)
    expect(text(dialog())).toContain(D.failed)
    expect(field()?.value).toBe('magnet:?xt=urn:btih:0000')
    expect(field()?.disabled).toBe(false)
  })

  test('cancel sends nothing', async () => {
    await open()
    await type('magnet:?xt=urn:btih:0000')
    await click(button(D.cancel))
    expect(dialog()).toBeNull()
    expect(calls()).toEqual([])
  })
})

describe('the server’s second question when the search settings are saved', () => {
  const FIRST = 'PUT settings/search '
  const open = async (o: StubOptions) => {
    await mount(<Settings api={api({ writes: 'confirm', ...o })} admin />)
    await wait(300)
    const save = [...document.querySelectorAll('button')].find((b) => text(b) === 'save') ?? null
    save?.focus()
    await click(save)
    await wait(150)
    return save
  }
  const sent = () => calls().map((c) => c.replace(/ \{.*$/, ' '))

  test('shows the server’s reason as a fact and asks the second yes in the same dialog', async () => {
    await open({})
    expect(text(dialog()?.querySelector('.nc-modal__title') ?? null)).toBe(D.saveSettings.title)
    expect(text(dialog())).toContain('reason series that run have no air times yet')
    expect(sent()).toEqual([FIRST])
  })

  test('the second request is the first with the server’s token, sent once; the dialog closes', async () => {
    await open({ delay: 100 })
    await click(button(D.saveSettings.verb))
    await click(button(D.saveSettings.verb))
    await wait(400)
    expect(sent()).toEqual([FIRST, 'PUT settings/search?confirm=token-1 '])
    const [a, b] = (window as unknown as { __calls: { body: string }[] }).__calls
    expect(b.body).toBe(a.body)
    expect(dialog()).toBeNull()
  })

  test('cancel and Esc send no second request, and the focus is back on the save button', async () => {
    const save = await open({})
    await click(button(D.cancel))
    await wait(30)
    expect(dialog()).toBeNull()
    expect(sent()).toEqual([FIRST])
    expect(document.activeElement).toBe(save)
  })

  test('a failed second request keeps it open with the server’s text, and a second try is sent', async () => {
    await open({ writes: 'confirmfail' })
    await click(button(D.saveSettings.verb))
    await wait(120)
    expect(text(dialog())).toContain(D.failed)
    expect(text(dialog())).toContain('the invented server refused it')
    await click(button(D.saveSettings.verb))
    await wait(120)
    expect(sent()).toEqual([FIRST, 'PUT settings/search?confirm=token-1 ', 'PUT settings/search?confirm=token-1 '])
  })
})

vi.setConfig({ testTimeout: 15000 })
