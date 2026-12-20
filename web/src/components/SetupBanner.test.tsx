// @vitest-environment jsdom
// The setup notice over requests and search: shown for an admin while a part is not set up, with a status, its facts
// and `configure`; not shown when everything is ready or for anyone else; and the setup views it names, which the side
// navigation marks.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import type { SetupStatus } from '../lib/api'
import { words } from '../lib/words'
import { Console } from '../Console'
import { stubFetch, stubToken, type StubOptions } from '../../harness/stub'
import { until } from '../../harness/until'
import { SetupBanner, openSections, setupFacts, viewsNeedingSetup } from './SetupBanner'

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
})

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
  window.location.hash = ''
})

const W = words.setup
const wait = (ms = 30) => act(async () => void (await new Promise((r) => setTimeout(r, ms))))
async function mount(el: React.ReactElement) {
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  await act(async () => root!.render(el))
  await wait(60)
}
const text = (el: Element | null | undefined) => {
  if (!el) return ''
  const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT)
  const parts: string[] = []
  for (let n = walk.nextNode(); n; n = walk.nextNode()) parts.push(n.textContent ?? '')
  return parts.join(' ').replace(/\s+/g, ' ').trim()
}

/** Counts the reads of the setup checklist that were answered, from this call on (the fetch must be stubbed before). */
function answered() {
  let n = 0
  const inner = window.fetch
  window.fetch = async (input, init) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    const response = await inner(input, init)
    if (url.endsWith('/api/setup')) n++
    return response
  }
  return () => n
}

const status = (state: SetupStatus['state'], sections: Record<string, SetupStatus['state']>): SetupStatus => ({
  state,
  sections: Object.entries(sections).map(([key, s]) => ({ key, state: s, summary: `the platform says: ${key} ${s}` })),
})
const NEEDS = status('needs-setup', { sources: 'needs-setup', clients: 'needs-setup', 'grab-policy': 'ready' })
const DEGRADED = status('degraded', { sources: 'ready', clients: 'ready', 'grab-policy': 'degraded' })
const MIXED = status('needs-setup', { sources: 'needs-setup', clients: 'degraded', 'grab-policy': 'ready' })
const READY = status('ready', { sources: 'ready', clients: 'ready', 'grab-policy': 'ready' })

describe('the setup banner', () => {
  test('is not there while the checklist is not read, or when everything is ready', async () => {
    await mount(<SetupBanner setup={null} onNavigate={() => undefined} />)
    expect(host?.textContent).toBe('')
    act(() => root?.render(<SetupBanner setup={READY} onNavigate={() => undefined} />))
    expect(host?.textContent).toBe('')
  })

  test('for a missing part is a warning with the status, a name and a state per open part, and configure', async () => {
    const go = vi.fn()
    await mount(<SetupBanner setup={NEEDS} onNavigate={go} />)
    const banner = host!.querySelector('[role="status"]')!
    expect(banner).not.toBeNull()
    expect(text(banner)).toContain(W.needs)
    expect(text(banner)).toContain(`search sources ${W.partState['needs-setup']} clients ${W.partState['needs-setup']}`)
    expect(text(banner)).not.toContain('search sources, clients')
    expect(text(banner)).not.toContain(W.partState.degraded)
    expect(text(banner)).not.toMatch(/[.?]/)
    const configure = [...host!.querySelectorAll('button')].find((b) => text(b) === W.configure)!
    await act(async () => void configure.dispatchEvent(new MouseEvent('click', { bubbles: true })))
    expect(go).toHaveBeenCalledWith('indexers')
  })

  test('for a part that works in part says so in its own words, with configure leading to that part', async () => {
    const go = vi.fn()
    await mount(<SetupBanner setup={DEGRADED} onNavigate={go} />)
    expect(text(host)).toContain(W.degraded)
    expect(text(host!.querySelector('[role="status"]'))).toContain(`${W.degraded} search and grab ${W.partState.degraded}`)
    expect(text(host)).not.toContain(W.partState['needs-setup'])
    await act(async () => void [...host!.querySelectorAll('button')].find((b) => text(b) === W.configure)!.dispatchEvent(new MouseEvent('click', { bubbles: true })))
    expect(go).toHaveBeenCalledWith('settings')
  })

  test('keeps what the platform says of each part under details', async () => {
    await mount(<SetupBanner setup={NEEDS} onNavigate={() => undefined} />)
    expect(text(host)).toContain('the platform says: sources needs-setup')
    // the disclosure that holds them is named details, and the status line itself has none of their text
    expect(text(host)).toContain('details')
    expect(text(host!.querySelector('[role="status"]'))).not.toContain('the platform says')
  })

  test('a part that is not set up is a fact of its name and `missing`', () => {
    expect(W.partState['needs-setup']).toBe('missing')
    expect(setupFacts(openSections(status('needs-setup', { sources: 'needs-setup' })))).toEqual([{ id: 'sources', name: 'search sources', value: 'missing' }])
  })

  test('a part that works in part is a fact of its name and `degraded`', () => {
    expect(W.partState.degraded).toBe('degraded')
    expect(setupFacts(openSections(status('needs-setup', { clients: 'degraded' })))).toEqual([{ id: 'clients', name: 'clients', value: 'degraded' }])
  })

  test('there is one fact per open part, never a joined value', () => {
    expect(setupFacts(openSections(NEEDS))).toEqual([
      { id: 'sources', name: 'search sources', value: 'missing' },
      { id: 'clients', name: 'clients', value: 'missing' },
    ])
    expect(setupFacts(openSections(READY))).toEqual([])
    // a missing part and a part that works in part, each with its own state
    expect(setupFacts(openSections(MIXED))).toEqual([
      { id: 'sources', name: 'search sources', value: 'missing' },
      { id: 'clients', name: 'clients', value: 'degraded' },
    ])
    for (const f of setupFacts(openSections(NEEDS))) expect(f.value).not.toContain(',')
  })

  test('where the whole status is degraded and every open part is degraded, each part is a fact with `degraded`', () => {
    const all = status('degraded', { sources: 'degraded', clients: 'ready', 'grab-policy': 'degraded' })
    expect(setupFacts(openSections(all))).toEqual([
      { id: 'sources', name: 'search sources', value: 'degraded' },
      { id: 'grab-policy', name: 'search and grab', value: 'degraded' },
    ])
    expect(setupFacts(openSections(DEGRADED))).toEqual([{ id: 'grab-policy', name: 'search and grab', value: 'degraded' }])
  })

  test('a part shows its own state, not the state of the whole status', () => {
    // the whole status takes its state from the required parts only: a part that is not set up can stand under a degraded status
    const whole = status('degraded', { sources: 'degraded', clients: 'ready', subtitles: 'needs-setup' })
    expect(setupFacts(openSections(whole))).toEqual([
      { id: 'sources', name: 'search sources', value: 'degraded' },
      { id: 'subtitles', name: 'subtitles', value: 'missing' },
    ])
  })

  test('the facts keep the order the server lists the parts in', () => {
    const reversed = status('needs-setup', { 'grab-policy': 'degraded', clients: 'needs-setup', sources: 'needs-setup' })
    expect(setupFacts(openSections(reversed)).map((f) => f.id)).toEqual(['grab-policy', 'clients', 'sources'])
  })

  test('a part the console has no name for is named by its key', () => {
    const odd = status('needs-setup', { 'new-part': 'needs-setup' })
    expect(setupFacts(openSections(odd))).toEqual([{ id: 'new-part', name: 'new-part', value: 'missing' }])
  })

  test('the notice shows a name and a state for each part of a mixed status', async () => {
    await mount(<SetupBanner setup={MIXED} onNavigate={() => undefined} />)
    await until(() => host!.querySelector('[role="status"]'), 'the notice')
    expect(text(host!.querySelector('[role="status"]'))).toContain('search sources missing clients degraded')
  })

  test('its two groups of facts do not share one name', async () => {
    await mount(<SetupBanner setup={MIXED} onNavigate={() => undefined} />)
    const groups = [...host!.querySelectorAll('[aria-label]')].map((g) => g.getAttribute('aria-label'))
    expect(groups).toContain(W.needs)
    expect(groups).toContain(W.summary)
    expect(groups.filter((l) => l === W.needs).length).toBe(1)
  })
})

describe('the setup views the navigation marks', () => {
  test('are those whose section is not ready, and none when it is ready or unread', () => {
    expect([...viewsNeedingSetup(NEEDS)].sort()).toEqual([['clients', 'needs-setup'], ['indexers', 'needs-setup']])
    expect([...viewsNeedingSetup(DEGRADED)]).toEqual([['settings', 'degraded']])
    expect([...viewsNeedingSetup(READY)]).toEqual([])
    expect([...viewsNeedingSetup(null)]).toEqual([])
  })

  async function nav(o: StubOptions, admin = true) {
    stubFetch('/stub/', { admin, ...o })
    const read = answered()
    window.location.hash = '#/requests'
    await mount(<Console apiBase="/stub/" token={stubToken(admin)} onUnauthorized={() => undefined} />)
    // the navigation is drawn from the setup checklist: wait for its answer, not for a time
    await until(() => read() > 0, 'the setup checklist read')
    await wait(60)
    return [...document.querySelectorAll('nav a')].map((a) => ({ label: a.getAttribute('aria-label') ?? text(a), text: text(a) }))
  }

  test('carry the design system’s attention mark, read as needing setup, in the console’s own navigation', async () => {
    const links = await nav({ setup: 'needs' })
    const named = (n: string) => links.find((l) => l.label.startsWith(n))
    expect(named('search sources')?.label).toBe(`search sources, ${W.needsSetup}`)
    expect(named('clients')?.label).toBe(`clients, ${W.needsSetup}`)
    expect(links.find((l) => l.label.startsWith('settings'))?.label).toBe('settings')
    expect(links.find((l) => l.label.startsWith('requests'))?.label).not.toContain(W.needsSetup)
  })

  test('are not marked when the setup is ready', async () => {
    const links = await nav({ setup: 'ready' })
    expect(links.filter((l) => l.label.includes(W.needsSetup))).toEqual([])
  })

  test('say the state’s own word: a part that works in part is degraded, not needing setup', async () => {
    const links = await nav({})
    expect(links.find((l) => l.label.startsWith('settings'))?.label).toBe(`settings, ${W.partState.degraded}`)
    expect(links.filter((l) => l.label.includes(W.needsSetup))).toEqual([])
  })
})

describe('who reads the setup status, and when', () => {
  /** The reads of the setup checklist, counted at the fetch. */
  const seen: string[] = []
  function watch(o: StubOptions, admin: boolean) {
    stubFetch('/stub/', { admin, ...o })
    seen.length = 0
    const inner = window.fetch
    window.fetch = (input, init) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
      if (url.endsWith('/api/setup')) seen.push(url)
      return inner(input, init)
    }
    return () => seen.length
  }
  const go = (view: string) => act(async () => void document.querySelector<HTMLElement>(`nav a[href="#/${view}"]`)?.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true })))

  test('a person who is not an admin sees no banner and no mark, and nothing is read', async () => {
    const reads = watch({}, false)
    window.location.hash = '#/requests'
    await mount(<Console apiBase="/stub/" token={stubToken(false)} onUnauthorized={() => undefined} />)
    await until(() => document.querySelector('nav a'), 'the navigation')
    // nothing is read: the time given is the time a read would have had
    await wait(300)
    // the progress bars' own end line is a status region too, empty until a bar ends
    expect(host!.querySelector('[role="status"]:not(.nc-progress__end)')).toBeNull()
    expect(text(host)).not.toContain(W.needs)
    expect(text(host)).not.toContain(W.degraded)
    expect([...document.querySelectorAll('nav a')].filter((a) => /needs setup|degraded/.test(a.getAttribute('aria-label') ?? '')).length).toBe(0)
    expect(reads()).toBe(0)
  })

  test('over six view changes it is read when requests or search is entered, not at every change', async () => {
    const reads = watch({}, true)
    window.location.hash = '#/requests'
    await mount(<Console apiBase="/stub/" token={stubToken(true)} onUnauthorized={() => undefined} />)
    await until(() => reads() > 0, 'the first read')
    await wait(100)
    expect(reads()).toBe(1)
    for (const view of ['downloads', 'missing', 'library', 'clients', 'settings']) {
      await go(view)
      await wait(150)
    }
    // five changes to views that show no banner, and no action in a setup view: still the one read
    expect(reads()).toBe(1)
    await go('search')
    await until(() => reads() > 1, 'the read on entering search')
    // the sixth change enters a view with the banner
    expect(reads()).toBe(2)
  }, 20000) // five waits of a read that must NOT happen (150 ms each) and six renders of the whole console: about 3 s alone

  test('it is read again after a save in a setup view succeeded', async () => {
    const reads = watch({}, true)
    window.location.hash = '#/settings'
    await mount(<Console apiBase="/stub/" token={stubToken(true)} onUnauthorized={() => undefined} />)
    const saveButton = () => [...document.querySelectorAll('button')].find((b) => text(b) === 'save changes')
    await until(() => document.querySelector('input[type="checkbox"]') && saveButton(), 'the settings form')
    // nothing is read by opening settings: the time given is the time a read would have had
    await wait(300)
    expect(reads()).toBe(0)
    // a form without changes sends nothing: change a value first
    await act(async () => void document.querySelector('input[type="checkbox"]')?.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true })))
    await act(async () => void saveButton()?.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true })))
    await until(() => reads() > 0, 'the read after the save')
    expect(reads()).toBe(1)
  })
})

// The tests that mount the whole console take 1 to 4 s alone and more on a busy machine. As in Dialogs.test.tsx.
vi.setConfig({ testTimeout: 15000 })
