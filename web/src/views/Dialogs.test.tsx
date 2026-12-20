// @vitest-environment jsdom
// The console's dialogs, rendered on the harness's made-up data (answered at the fetch level, harness/stub.ts, which
// also records every write): for each dialog, what it shows, that cancel and Esc send nothing, that confirm sends the
// request once however often it is pressed, that a failure keeps it open with the server's own text under details,
// that a good send closes it, and where the focus goes. The pure send is lib/dialog.test.ts.
import { act, useEffect, useState, type ReactElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import { makeApi, type Download, type Wanted } from '../lib/api'
import { words } from '../lib/words'
import { READ } from '../lib/states'
import { stubFetch, stubToken, type StubOptions } from '../../harness/stub'
import { until } from '../../harness/until'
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

/** A send that stays under way until the test lets it end, so what the dialog shows while it runs is looked at without a timer to race. */
function held() {
  let release = () => {}
  const gate = new Promise<void>((r) => (release = r))
  return { gate, release: () => act(async () => release()) }
}

function api(options: StubOptions = {}) {
  stubFetch('/stub/', options)
  return makeApi('/stub/', stubToken(true), () => undefined)
}

/** Open a row's menu and press one of its items. */
async function choose(row: string, item: string) {
  const menuButton = () => document.querySelector<HTMLElement>(`button[aria-label="actions ${row}"]`)
  const entry = () => [...document.querySelectorAll('[role="menuitem"]')].find((i) => text(i) === item) ?? null
  await until(menuButton, `the menu button of ${row}`)
  const trigger = menuButton()
  trigger?.focus()
  await click(trigger)
  await until(entry, `the menu item ${item}`)
  await click(entry())
  await until(dialog, `the dialog of ${item}`)
  await wait(30)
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
    // an awaiting request follows nothing yet, so no end of a following is said
    shown: 'title The Copper Lantern status awaiting cancel',
    verb: D.removeRequest.verb,
    request: 'DELETE wanted/request-1',
    show: async (o) => {
      const a = api(o)
      await mount(<Requests api={a} rows={await a.wanted()} load={READ} downloads={[]} admin autoGrab refresh={() => undefined} />)
      return choose('The Copper Lantern', 'remove')
    },
  },
  {
    name: 'cancelling a download',
    title: D.cancelDownload.title,
    // a request's own download is no target grab's: the dialog shows the download alone
    shown: 'download Lunar.Circuit.2019.1080p.WEB cancel',
    verb: D.cancelDownload.verb,
    request: 'POST downloads/client-1/job-3/cancel',
    show: async (o) => {
      const a = api(o)
      await mount(<Downloads api={a} rows={await a.downloads()} load={READ} clients={[]} admin refresh={() => undefined} />)
      // the view opens on the failed downloads: the one cancelled is on "all"
      await click([...document.querySelectorAll('[role="tab"]')].find((t) => /^all\b/.test(text(t))) ?? null)
      return choose('Lunar.Circuit.2019.1080p.WEB', words.downloads.actions.cancel)
    },
  },
  {
    name: 'removing a client',
    title: D.removeClient.title,
    shown: `client client-2 goes ${D.removeClient.goes} stays ${D.removeClient.stays}`,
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
    shown: `source source-a key ${D.removeSource.removed} usage counters ${D.removeSource.removed} stays ${D.removeSource.stays}`,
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
    const send = held()
    await c.show({ gate: send.gate })
    const verb = button(c.verb)
    await click(verb)
    await click(verb)
    await click(button(c.verb))
    expect(dialog()?.querySelector('button[aria-busy="true"]')).not.toBeNull()
    expect(button(D.cancel)?.disabled).toBe(true)
    await send.release()
    await until(() => dialog() === null, 'the dialog closed')
    expect(calls()).toEqual([c.request])
    expect(dialog()).toBeNull()
  })

  test('Enter on the button counts as one confirm', async () => {
    const send = held()
    await c.show({ gate: send.gate })
    const form = dialog()?.querySelector('form')
    await act(async () => {
      form?.requestSubmit()
      form?.requestSubmit()
    })
    await send.release()
    await until(() => dialog() === null, 'the dialog closed')
    expect(calls()).toEqual([c.request])
  })

  test('a failure keeps it open, says failed, shows the server’s text under details only, and a second try is sent', async () => {
    await c.show({ writes: 'fail' })
    await click(button(c.verb))
    await until(() => text(dialog()).includes(D.failed), 'the failure shown')
    expect(dialog()).not.toBeNull()
    expect(text(dialog())).toContain(D.failed)
    expect(text(dialog())).toContain('details')
    expect(text(dialog())).toContain('the invented server refused it')
    // once: not on the page behind it either
    expect(text(document.body).split('the invented server refused it').length - 1).toBe(1)
    expect(button(c.verb)?.disabled).toBe(false)
    await click(button(c.verb))
    await until(() => calls().length === 2, 'the second try sent')
    expect(calls()).toEqual([c.request, c.request])
  })
})

describe('the magnet link', () => {
  const open = async (o: StubOptions = {}) => {
    const a = api(o)
    await mount(<Requests api={a} rows={await a.wanted()} load={READ} downloads={[]} admin autoGrab refresh={() => undefined} />)
    // the view opens on the tab of what waits for an admin: Quiet Station is on "all"
    await click([...document.querySelectorAll('[role="tab"]')].find((t) => /^all\b/.test(text(t))) ?? null)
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
    const send = held()
    const trigger = await open({ gate: send.gate })
    await type('magnet:?xt=urn:btih:0000')
    await click(button(D.magnet.verb))
    await click(button(D.magnet.verb))
    expect(field()?.disabled).toBe(true)
    await send.release()
    await until(() => dialog() === null, 'the dialog closed')
    expect(calls()).toEqual(['POST wanted/request-4/grab {"source":"magnet:?xt=urn:btih:0000"}'])
    expect(dialog()).toBeNull()
    expect(document.activeElement).toBe(trigger)
  })

  test('Enter in the field is one confirm', async () => {
    const send = held()
    await open({ gate: send.gate })
    await type('magnet:?xt=urn:btih:0000')
    await act(async () => {
      dialog()?.querySelector('form')?.requestSubmit()
      dialog()?.querySelector('form')?.requestSubmit()
    })
    await send.release()
    await until(() => dialog() === null, 'the dialog closed')
    expect(calls()).toEqual(['POST wanted/request-4/grab {"source":"magnet:?xt=urn:btih:0000"}'])
  })

  test('a failure keeps what was typed and the dialog open', async () => {
    await open({ writes: 'fail' })
    await type('magnet:?xt=urn:btih:0000')
    await click(button(D.magnet.verb))
    await until(() => text(dialog()).includes(D.failed), 'the failure shown')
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
    const saveButton = () => [...document.querySelectorAll('button')].find((b) => text(b) === words.settings.saveChanges) ?? null
    await until(() => document.querySelector('input[type="checkbox"]') && saveButton(), 'the settings form')
    // a form without changes sends nothing: change a value first
    await click(document.querySelector('input[type="checkbox"]'))
    const save = saveButton()
    save?.focus()
    await click(save)
    await until(dialog, 'the server’s second question')
    await wait(30)
    return save
  }
  const sent = () => calls().map((c) => c.replace(/ \{.*$/, ' '))

  test('says the confirmation is needed as a status, the server’s reason only under details, and asks the second yes in the same dialog', async () => {
    await open({})
    expect(text(dialog()?.querySelector('.nc-modal__title') ?? null)).toBe(D.saveSettings.title)
    expect(text(dialog())).toContain(`${D.names.confirmation} ${D.saveSettings.needed}`)
    const details = dialog()?.querySelector('details')
    expect(details?.open).toBe(true)
    expect(text(details ?? null)).toBe(`${D.details} series that run have no air times yet`)
    expect(text(dialog()?.querySelector('dl') ?? null)).not.toContain('series that run')
    expect(sent()).toEqual([FIRST])
  })

  test('the second request is the first with the server’s token, sent once; the dialog closes', async () => {
    const send = held()
    await open({ writes: 'confirm', gate: send.gate, gateFrom: 2 })
    await click(button(D.saveSettings.verb))
    await click(button(D.saveSettings.verb))
    await send.release()
    await until(() => dialog() === null, 'the dialog closed')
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
    await until(() => text(dialog()).includes(D.failed), 'the failure shown')
    expect(text(dialog())).toContain(D.failed)
    expect(text(dialog())).toContain('the invented server refused it')
    await click(button(D.saveSettings.verb))
    await until(() => sent().length === 3, 'the second try sent')
    expect(sent()).toEqual([FIRST, 'PUT settings/search?confirm=token-1 ', 'PUT settings/search?confirm=token-1 '])
  })

  test('a failed second request with errors per field closes it, marks every field the answer names and shows that failure, not the first reason', async () => {
    const save = await open({ writes: 'confirm422' })
    await click(button(D.saveSettings.verb))
    await until(() => dialog() === null, 'the dialog closed')
    expect(dialog()).toBeNull()
    expect(sent()).toEqual([FIRST, 'PUT settings/search?confirm=token-1 '])
    const marked = [...document.querySelectorAll('[aria-invalid="true"]')].map((e) => e.closest('.nc-field')?.querySelector('label')?.textContent)
    expect(marked.sort()).toEqual([words.settings.searchAndGrab.floor.label, words.settings.searchAndGrab.newWithin.label].sort())
    expect(text(document.body)).toContain('must be at least 1')
    expect(text(document.body)).toContain('must be between 1 and 90')
    expect(text(document.body)).not.toContain('series that run have no air times yet')
    expect(document.activeElement).toBe(save)
  })

  test('another failure of the second request (a 500) keeps it open with failed, the form untouched', async () => {
    await open({ writes: 'confirmfail' })
    await click(button(D.saveSettings.verb))
    await until(() => text(dialog()).includes(D.failed), 'the failure shown')
    expect(dialog()).not.toBeNull()
    expect(text(dialog())).toContain(D.failed)
    expect(document.querySelectorAll('[aria-invalid="true"]').length).toBe(0)
  })
})

describe('a switch under a field with an error', () => {
  test('a site source’s form marks its switch as invalid, and the page logs no warning about the prop', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    await mount(<Indexers api={api({ writes: 'enabled422' })} admin preferProtocol="usenet" onChanged={() => undefined} />)
    await choose('site-g', 'edit')
    const sw = () => dialog()?.querySelector('[role="switch"]') ?? null
    expect(sw()?.getAttribute('aria-invalid')).not.toBe('true')
    await click(button('save'))
    await until(() => text(dialog()).includes('the definition cannot run here'), 'the refusal shown')
    expect(text(dialog())).toContain('the definition cannot run here')
    expect(sw()?.getAttribute('aria-invalid')).toBe('true')
    expect(text(sw()?.closest('.nc-field') ?? null)).toContain('the definition cannot run here')
    expect(logged.mock.calls.filter((c) => String(c[0]).includes('invalid'))).toEqual([])
    logged.mockRestore()
  })
})

describe('a text link outside a table', () => {
  test('the settings’ link to the documentation is the system’s text link, and has no look of its own', async () => {
    await mount(<Settings api={api()} admin docs={{ docsUrl: 'https://docs.example.org/acquire' }} />)
    await wait(300)
    const links = [...document.querySelectorAll<HTMLAnchorElement>('a[target="_blank"]')]
    expect(links.length).toBeGreaterThan(0)
    for (const a of links) {
      expect(a.classList.contains('nc-link')).toBe(true)
      expect(a.className).toBe('nc-link')
    }
  })
})

describe('a dialog while its send runs', () => {
  const start = async (send: ReturnType<typeof held>) => {
    await CASES[2].show({ gate: send.gate })
    await click(button(CASES[2].verb))
  }
  const blur = () => act(async () => void (document.activeElement as HTMLElement | null)?.blur())

  test('is not left by Esc, the backdrop or the close button, and the focus stays inside it', async () => {
    const send = held()
    await start(send)
    expect(dialog()?.querySelector('button[aria-busy="true"]')).not.toBeNull()
    // a click on the backdrop drops the focus to the page, as the browser does
    await act(async () => {
      const backdrop = document.querySelector('.nc-modal__backdrop')
      backdrop?.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, cancelable: true }))
      backdrop?.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
    })
    await blur()
    await wait(60)
    expect(dialog()).not.toBeNull()
    expect(dialog()?.contains(document.activeElement)).toBe(true)
    await key('Escape')
    await click(dialog()?.querySelector('.nc-modal__close') ?? null)
    await blur()
    await wait(60)
    expect(dialog()).not.toBeNull()
    expect(dialog()?.contains(document.activeElement)).toBe(true)
    expect(calls()).toEqual([CASES[2].request])
    await send.release()
    await until(() => dialog() === null, 'the dialog closed')
    expect(dialog()).toBeNull()
  })
})

describe('the focus after a confirm that removes the row', () => {
  const tableOf = (name: string) => [...document.querySelectorAll('[role="grid"]')].find((g) => g.getAttribute('aria-label') === name)
  const rowsOf = (name: string) => [...(tableOf(name)?.querySelectorAll('tr[data-nc-item][data-kind="row"]') ?? [])] as HTMLElement[]
  /** What the focus is on: the tag, the role, and the name a person reads. */
  const where = () => {
    const a = document.activeElement as HTMLElement | null
    return a ? { tag: a.tagName.toLowerCase(), text: text(a).slice(0, 40), isRow: a.matches('tr[data-nc-item][data-kind="row"]') } : null
  }
  const confirm = async (verb: string) => {
    await click(button(verb))
    await until(() => dialog() === null, 'the dialog closed')
    await wait(200)
  }

  async function sources() {
    await mount(<Indexers api={api({ removes: true })} admin preferProtocol="usenet" onChanged={() => undefined} />)
    return words.sources.tableLabel
  }

  test('a middle row: the row that took its place', async () => {
    const table = await sources()
    const before = rowsOf(table).map((r) => text(r))
    expect(before.length).toBe(7)
    await choose('source-c', 'remove')
    await confirm(D.removeSource.verb)
    const after = rowsOf(table)
    expect(after.length).toBe(6)
    expect(where()?.isRow).toBe(true)
    expect(document.activeElement).toBe(after[2])
    expect(text(after[2])).toContain('site-d')
  })

  test('the last row: the row before it', async () => {
    const table = await sources()
    await choose('site-g', 'remove')
    await confirm(D.removeSource.verb)
    const after = rowsOf(table)
    expect(after.length).toBe(6)
    expect(document.activeElement).toBe(after[5])
    expect(text(after[5])).toContain('site-f')
  })

  test('a client that is the last row: the row before it', async () => {
    await mount(<Clients api={api({ removes: true })} admin />)
    const table = words.clients.tableLabel
    await choose('client-2', 'remove')
    await confirm(D.removeClient.verb)
    expect(rowsOf(table).length).toBe(1)
    expect(document.activeElement).toBe(rowsOf(table)[0])
    expect(text(rowsOf(table)[0])).toContain('client-1')
  })

  test('the only row: the view’s first control (its add button), and never the page', async () => {
    const a = api({ removes: true })
    // six of the seven sources are gone before the view is read
    await Promise.all([1, 2, 3, 4, 5, 6].map((id) => a.deleteSource(id, 3)))
    await mount(<Indexers api={a} admin preferProtocol="usenet" onChanged={() => undefined} />)
    const table = words.sources.tableLabel
    expect(rowsOf(table).length).toBe(1)
    await choose('site-g', 'remove')
    await confirm(D.removeSource.verb)
    expect(rowsOf(table).length).toBe(0)
    expect(document.activeElement).not.toBe(document.body)
    expect(where()).toMatchObject({ tag: 'button', text: expect.stringContaining('add') })
  })

  test('a request and a download, in lists that really lose the row', async () => {
    const a = api({ removes: true })
    function Live() {
      const [wanted, setWanted] = useState<Awaited<ReturnType<typeof a.wanted>>>([])
      const [downloads, setDownloads] = useState<Awaited<ReturnType<typeof a.downloads>>>([])
      const read = () => {
        // not the stand-in's samples of why a target is as it is: they are many, and a list longer than the table draws
        // does not lose a row from view when one goes (the next one takes its place), which is not what this test is about
        void a.wanted().then((rows) => setWanted(rows.filter((r) => !r.title.startsWith('Cause sample '))))
        void a.downloads().then(setDownloads)
      }
      useEffect(read, [])
      return (
        <>
          <Requests api={a} rows={wanted} load={READ} downloads={[]} admin autoGrab refresh={read} />
          <Downloads api={a} rows={downloads} load={READ} clients={[]} admin refresh={read} />
        </>
      )
    }
    await mount(<Live />)
    // a row is the one its actions button names; a table that caps its rows makes a count of them depend on the stand-in
    const rowNames = (table: string) => rowsOf(table).flatMap((r) => [...r.querySelectorAll('button[aria-label^="actions "]')].map((b) => (b.getAttribute('aria-label') ?? '').replace(/^actions /, '')))
    const requests = words.requests.tableLabel
    const removed = 'The Copper Lantern'
    const kept = rowNames(requests).find((n) => n !== removed)
    expect(rowNames(requests)).toContain(removed)
    expect(kept).toBeDefined()
    const at = rowNames(requests).indexOf(removed)
    await choose(removed, 'remove')
    await confirm(D.removeRequest.verb)
    expect(rowNames(requests)).not.toContain(removed)
    expect(rowNames(requests)).toContain(kept)
    // the row that took its place, or the one before it where it was the last
    expect(document.activeElement).toBe(rowsOf(requests)[Math.min(at, rowsOf(requests).length - 1)])
    const downloads = words.downloads.title
    const cancelled = 'Lunar.Circuit.2019.1080p.WEB'
    const stays = rowNames(downloads).find((n) => n !== cancelled)
    expect(rowNames(downloads)).toContain(cancelled)
    expect(stays).toBeDefined()
    await choose(cancelled, words.downloads.actions.cancel)
    await confirm(D.cancelDownload.verb)
    expect(rowNames(downloads)).not.toContain(cancelled)
    expect(rowNames(downloads)).toContain(stays)
    expect(where()?.isRow).toBe(true)
    expect(tableOf(downloads)?.contains(document.activeElement)).toBe(true)
  })

  /** The requests as the stand-in answers them (a removed one stays out of the next read), and the `extra` ones after them. */
  function LiveRequests({ a, extra, short = false }: { a: ReturnType<typeof api>; extra: Wanted[]; short?: boolean }) {
    const [wanted, setWanted] = useState<Wanted[]>([])
    // `short` leaves out the stand-in's many samples of why a target is as it is, so the list stays under what the table draws
    const read = () => void a.wanted().then((rows) => setWanted([...rows.filter((r) => !short || !r.title.startsWith('Cause sample ')), ...extra]))
    useEffect(read, [])
    return <Requests api={a} rows={wanted} load={READ} downloads={[]} admin autoGrab refresh={read} />
  }
  /** `n` more requests like `from`, each for another title (own ids), named by `title` or the same as `from`. */
  const copies = (from: Wanted, n: number, title?: (i: number) => string): Wanted[] =>
    Array.from({ length: n }, (_, i) => ({ ...from, id: `${from.id}-copy-${i}`, tmdbId: from.tmdbId + 1000 + i, title: title ? title(i) : from.title }))

  test('a request removed from a list longer than the table draws: the focus lands as the list is read again, not at the time limit', async () => {
    const a = api({ removes: true })
    const base = await a.wanted()
    // more requests than the table draws at first: the next one fills the removed row's place, the number of drawn rows stays
    const extra = copies(base[0], 30, (i) => `Filler request ${i}`)
    await mount(<LiveRequests a={a} extra={extra} />)
    const requests = words.requests.tableLabel
    const names = () => rowsOf(requests).flatMap((r) => [...r.querySelectorAll('button[aria-label^="actions "]')].map((b) => (b.getAttribute('aria-label') ?? '').replace(/^actions /, '')))
    expect(base.length + extra.length).toBeGreaterThan(rowsOf(requests).length)
    const drawn = rowsOf(requests).length
    const removed = 'The Copper Lantern'
    const at = names().indexOf(removed)
    expect(at).toBeGreaterThanOrEqual(0)
    await choose(removed, 'remove')
    // confirm() waits 200 ms after the dialog is gone, the time limit is 3000 ms: a focus on the row by then did not wait for the limit
    await confirm(D.removeRequest.verb)
    expect(names()).not.toContain(removed)
    expect(rowsOf(requests).length).toBe(drawn)
    expect(document.activeElement).toBe(rowsOf(requests)[at])
  })

  test('two requests of one title, one removed: the focus lands on the row that took its place', async () => {
    const a = api({ removes: true })
    const removed = 'The Copper Lantern'
    // a second request of the same title, which the removal of the first does not touch
    const twin = copies((await a.wanted()).find((r) => r.title === removed)!, 1)
    await mount(<LiveRequests a={a} extra={twin} short />)
    const requests = words.requests.tableLabel
    const named = () => rowsOf(requests).filter((r) => r.querySelector(`button[aria-label="actions ${removed}"]`))
    expect(named()).toHaveLength(2)
    const at = rowsOf(requests).indexOf(named()[0])
    await choose(removed, 'remove')
    await confirm(D.removeRequest.verb)
    expect(named()).toHaveLength(1)
    // the one that stays is the row that took the removed row's place; the focus is on it well before the time limit
    expect(document.activeElement).toBe(rowsOf(requests)[at])
  })
})

describe('the facts of the remove-download dialog are the ones the row proves', () => {
  const shownFor = async (change: (rows: Download[]) => Download[], jobId: string) => {
    const a = api()
    const rows = change(await a.downloads())
    const row = rows.find((d) => d.clientJobId === jobId)!
    await mount(<Downloads api={a} rows={rows} load={READ} clients={[]} admin refresh={() => undefined} />)
    await click([...document.querySelectorAll('[role="tab"]')].find((t) => /^all\b/.test(text(t))) ?? null)
    await choose(row.title, words.downloads.actions.cancel)
    return { shown: text(dialog()), title: row.title }
  }
  const same = (d: Download[]) => d
  const edit = (jobId: string, more: Partial<Download>) => (rows: Download[]) => rows.map((d) => (d.clientJobId === jobId ? { ...d, ...more } : d))

  test('a target grab’s download that runs: the request is wanted again and the release blocked', async () => {
    const { shown, title } = await shownFor(same, 'job-1')
    expect(shown).toContain(`download ${title} request ${D.cancelDownload.request} release ${D.cancelDownload.release}`)
  })

  test('a download with no request names neither', async () => {
    const { shown, title } = await shownFor(edit('job-3', { wantedId: '' }), 'job-3')
    expect(shown).toContain(`download ${title} cancel`)
    expect(shown).not.toContain(D.names.request)
    expect(shown).not.toContain(D.names.release)
  })

  test('a manual magnet grab, bound to the request’s own id, names neither', async () => {
    const { shown, title } = await shownFor(edit('job-3', { wantedId: 'request-4' }), 'job-3')
    expect(shown).toContain(`download ${title} cancel`)
    expect(shown).not.toContain(D.names.request)
    expect(shown).not.toContain(D.names.release)
  })

  test('a target grab’s download that is no longer queued or running names neither', async () => {
    const { shown, title } = await shownFor(edit('job-1', { state: 'completed' }), 'job-1')
    expect(shown).toContain(`download ${title} cancel`)
    expect(shown).not.toContain(D.names.request)
  })

  test('an id with the prefix but no grab’s title in the row names neither', async () => {
    const { shown } = await shownFor(edit('job-1', { titleId: undefined }), 'job-1')
    expect(shown).not.toContain(D.names.request)
  })
})

describe('the following of the remove-request dialog is said only where the list proves it', () => {
  const shownFor = async (change: (rows: Wanted[]) => Wanted[]) => {
    const a = api()
    const rows = change(await a.wanted())
    await mount(<Requests api={a} rows={rows} load={READ} downloads={[]} admin autoGrab refresh={() => undefined} />)
    await choose('The Copper Lantern', 'remove')
    return text(dialog())
  }
  const lantern = (rows: Wanted[]) => rows.find((w) => w.title === 'The Copper Lantern')!

  test('an approved request that is the only approved one of its title: the following ends', async () => {
    const shown = await shownFor((rows) => rows.map((w) => (w === lantern(rows) ? { ...w, approval: 'approved' as const } : w)))
    expect(shown).toContain(`following ${D.removeRequest.ends}`)
  })

  test('another approved request of the same title: nothing is said', async () => {
    const shown = await shownFor((rows) => {
      const w = lantern(rows)
      return [...rows.map((r) => (r === w ? { ...r, approval: 'approved' as const } : r)), { ...w, id: 'request-other', approval: 'approved' as const }]
    })
    expect(shown).not.toContain(D.names.following)
  })

  test('another request of the title that is awaiting or declined does not hold it: the following ends', async () => {
    const shown = await shownFor((rows) => {
      const w = lantern(rows)
      return [...rows.map((r) => (r === w ? { ...r, approval: 'approved' as const } : r)), { ...w, id: 'request-other', approval: 'declined' as const }]
    })
    expect(shown).toContain(`following ${D.removeRequest.ends}`)
  })

  test('a request not approved follows nothing: nothing is said', async () => {
    const shown = await shownFor((rows) => rows)
    expect(shown).not.toContain(D.names.following)
  })

  test('a request with no title: nothing is said', async () => {
    const shown = await shownFor((rows) => rows.map((w) => (w === lantern(rows) ? { ...w, approval: 'approved' as const, titleId: undefined } : w)))
    expect(shown).not.toContain(D.names.following)
  })
})

describe('what is shown to a person who is not an admin', () => {
  test('the dialogs’ views send nothing and show no dialog', async () => {
    await mount(<Clients api={api()} admin={false} />)
    expect(dialog()).toBeNull()
    expect(calls()).toEqual([])
  })
})

vi.setConfig({ testTimeout: 15000 })
