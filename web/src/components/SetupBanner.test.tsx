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

const status = (state: SetupStatus['state'], sections: Record<string, SetupStatus['state']>): SetupStatus => ({
  state,
  sections: Object.entries(sections).map(([key, s]) => ({ key, state: s, summary: `the platform says: ${key} ${s}` })),
})
const NEEDS = status('needs-setup', { sources: 'needs-setup', clients: 'needs-setup', 'grab-policy': 'ready' })
const DEGRADED = status('degraded', { sources: 'ready', clients: 'ready', 'grab-policy': 'degraded' })
const READY = status('ready', { sources: 'ready', clients: 'ready', 'grab-policy': 'ready' })

describe('the setup banner', () => {
  test('is not there while the checklist is not read, or when everything is ready', async () => {
    await mount(<SetupBanner setup={null} onNavigate={() => undefined} />)
    expect(host?.textContent).toBe('')
    act(() => root?.render(<SetupBanner setup={READY} onNavigate={() => undefined} />))
    expect(host?.textContent).toBe('')
  })

  test('for a missing part is a warning with the status, what is missing as one fact, and configure', async () => {
    const go = vi.fn()
    await mount(<SetupBanner setup={NEEDS} onNavigate={go} />)
    const banner = host!.querySelector('[role="status"]')!
    expect(banner).not.toBeNull()
    expect(text(banner)).toContain(W.needs)
    expect(text(banner)).toContain(`${W.names.missing} search sources, clients`)
    expect(text(banner)).not.toContain(W.names.degraded)
    expect(text(banner)).not.toMatch(/[.?]/)
    const configure = [...host!.querySelectorAll('button')].find((b) => text(b) === W.configure)!
    await act(async () => void configure.dispatchEvent(new MouseEvent('click', { bubbles: true })))
    expect(go).toHaveBeenCalledWith('indexers')
  })

  test('for a part that works in part says so in its own words, with configure leading to that part', async () => {
    const go = vi.fn()
    await mount(<SetupBanner setup={DEGRADED} onNavigate={go} />)
    expect(text(host)).toContain(W.degraded)
    expect(text(host)).toContain(`${W.names.degraded} search and grab`)
    expect(text(host)).not.toContain(W.names.missing)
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

  test('the facts name the open parts of each state, and a state with none is left out', () => {
    expect(setupFacts(openSections(NEEDS))).toEqual([{ id: 'missing', name: W.names.missing, value: 'search sources, clients' }])
    expect(setupFacts(openSections(DEGRADED))).toEqual([{ id: 'degraded', name: W.names.degraded, value: 'search and grab' }])
    expect(setupFacts(openSections(READY))).toEqual([])
  })
})

describe('the setup views the navigation marks', () => {
  test('are those whose section is not ready, and none when it is ready or unread', () => {
    expect([...viewsNeedingSetup(NEEDS)].sort()).toEqual(['clients', 'indexers'])
    expect([...viewsNeedingSetup(DEGRADED)]).toEqual(['settings'])
    expect([...viewsNeedingSetup(READY)]).toEqual([])
    expect([...viewsNeedingSetup(null)]).toEqual([])
  })

  async function nav(o: StubOptions, admin = true) {
    stubFetch('/stub/', { admin, ...o })
    window.location.hash = '#/requests'
    await mount(<Console apiBase="/stub/" token={stubToken(admin)} onUnauthorized={() => undefined} />)
    await wait(400)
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
})
