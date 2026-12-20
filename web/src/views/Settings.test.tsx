// @vitest-environment jsdom
// The settings view, section by section: each is a form with its footer at its end. The signal shows only while a value
// differs from the saved one, `cancel` puts the saved values back, `save changes` sends what it always sent and says so
// in a toast, a failed save keeps what was typed under an error banner, and the page asks before it is left while
// anything is unsaved.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { Toaster, toast } from '@nalet/design-system'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import { ApiError, type Api, type QualityProfile, type RequestSettings, type SearchSettings, type SubtitleSettings } from '../lib/api'
import { words } from '../lib/words'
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
})

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => {
    toast.clear()
    root?.unmount()
  })
  host?.remove()
  host = root = undefined
})

const W = words.settings

const search: SearchSettings = {
  preferProtocol: 'usenet', storageFloorGb: 50, maxConcurrentGrabs: 3, autoGrab: false, autoGrabNew: true, newWithinDays: 14,
  airDelayHours: 30, airTimes: 'off', airDelayAfterAirstampMinutes: 60, revision: 1,
}
const requests: RequestSettings = { autoApprove: false, revision: 1, rules: [] }
const subtitles: SubtitleSettings = { auto: true, allowMachineTranslated: false, revision: 1 }
const profile: QualityProfile = {
  id: 'standard', name: 'standard', isDefault: true,
  config: { preferProtocol: 'usenet', resolutions: ['1080p'], preferredCodecs: ['h264'], rejectTerms: [], minSizeMb: 0, maxSizeMb: 0, minSeeders: 1, preferHdr: false },
}

const refused = () => new ApiError(500, 'the invented server refused it')

function fakeApi(failing = false) {
  const save = <T,>(f: () => T) => vi.fn(async (...args: unknown[]) => {
    if (failing) throw refused()
    void args
    return f()
  })
  const f = {
    searchSettings: vi.fn(async () => search),
    requestSettings: vi.fn(async () => requests),
    requestPeople: vi.fn(async () => []),
    subtitleSettings: vi.fn(async () => subtitles),
    subtitleOverview: vi.fn(async () => {
      throw new Error('none')
    }),
    profiles: vi.fn(async () => [profile]),
    // a save answers with what it was sent, as the server does (its revision one higher)
    saveSearchSettings: vi.fn(async (s: SearchSettings) => {
      if (failing) throw refused()
      return { ...s, revision: s.revision + 1 }
    }),
    saveRequestSettings: vi.fn(async (s: RequestSettings) => {
      if (failing) throw refused()
      return { ...s, revision: s.revision + 1 }
    }),
    saveSubtitleSettings: vi.fn(async (s: SubtitleSettings) => {
      if (failing) throw refused()
      return { ...s, revision: s.revision + 1 }
    }),
    saveProfile: save(() => profile),
  }
  return f as unknown as typeof f & Api
}

async function show(api: Api, admin = true, docs?: { docsUrl?: string; commit?: string }) {
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  await act(async () => {
    root!.render(
      <>
        <Settings api={api} admin={admin} docs={docs} />
        <Toaster />
      </>,
    )
  })
  await act(async () => void (await new Promise((r) => setTimeout(r, 20))))
}

const forms = () => [...host!.querySelectorAll<HTMLFormElement>('form.acq__settings')]
const text = (el: Element | null | undefined) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim()
const signal = (form: HTMLElement) => text(form.querySelector('.acq__settings-signal'))
const button = (form: HTMLElement, name: string) => [...form.querySelectorAll('button')].find((b) => text(b) === name) as HTMLButtonElement | undefined
const numbers = (form: HTMLElement) => [...form.querySelectorAll<HTMLInputElement>('input[type="number"]')]
const boxes = (form: HTMLElement) => [...form.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')]
const click = (el: Element | undefined | null) => {
  if (!el) throw new Error('nothing to press')
  return act(async () => void (el as HTMLElement).click())
}
const typeInto = (input: HTMLInputElement, value: string) =>
  act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, value)
    input.dispatchEvent(new Event('input', { bubbles: true }))
  })
const toasts = () => text(document.querySelector('.nc-toaster'))
const failedBanner = (form: HTMLElement) => form.querySelector('.nc-strip')

/** One section: how to change it, how to change it back, and what a save sends. */
type Spec = {
  name: string
  at: number
  /** The control that is changed, and its saved and changed value. */
  change: (form: HTMLElement) => Promise<void>
  back: (form: HTMLElement) => Promise<void>
  value: (form: HTMLElement) => string
  saved: string
  changed: string
  call: (api: ReturnType<typeof fakeApi>) => ReturnType<typeof vi.fn>
  body: unknown[]
}
const sections: Spec[] = [
  {
    name: 'search and grab', at: 0,
    change: (f) => typeInto(numbers(f)[1], '4'),
    back: (f) => typeInto(numbers(f)[1], '3'),
    value: (f) => numbers(f)[1].value, saved: '3', changed: '4',
    call: (a) => a.saveSearchSettings,
    body: [{ ...search, maxConcurrentGrabs: 4 }, ''],
  },
  {
    name: 'requests', at: 1,
    change: (f) => click(boxes(f)[0]),
    back: (f) => click(boxes(f)[0]),
    value: (f) => String(boxes(f)[0].checked), saved: 'false', changed: 'true',
    call: (a) => a.saveRequestSettings,
    body: [{ ...requests, autoApprove: true }],
  },
  {
    name: 'subtitles', at: 2,
    change: (f) => click(boxes(f)[0]),
    back: (f) => click(boxes(f)[0]),
    value: (f) => String(boxes(f)[0].checked), saved: 'true', changed: 'false',
    call: (a) => a.saveSubtitleSettings,
    body: [{ ...subtitles, auto: false }],
  },
  {
    name: 'profile', at: 3,
    change: (f) => typeInto(numbers(f)[2], '2'),
    back: (f) => typeInto(numbers(f)[2], '1'),
    value: (f) => numbers(f)[2].value, saved: '1', changed: '2',
    call: (a) => a.saveProfile,
    body: [{ ...profile, config: { ...profile.config, minSeeders: 2 } }],
  },
]

describe('the docs links of the sections', () => {
  const heads = () => [...host!.querySelectorAll<HTMLAnchorElement>('.acq__settings-head a')].map((a) => a.getAttribute('href'))
  const commit = 'fedcba9876543210fedcba9876543210fedcba98'
  test('lead to the docs of the commit that runs, each to its own heading', async () => {
    await show(fakeApi(), true, { docsUrl: 'https://docs.example.org/acquire', commit })
    const base = `https://docs.example.org/acquire/blob/${commit}/docs/acquire.md#`
    expect(heads()).toEqual([
      base + 'what-is-grabbed-on-its-own',
      base + 'approval',
      base + 'the-daily-limit-and-what-waits',
      base + 'the-quality-profile',
    ])
  })
  test('lead to the default branch where the server does not know its commit', async () => {
    await show(fakeApi(), true, { docsUrl: 'https://docs.example.org/acquire' })
    expect(heads().every((h) => h?.startsWith('https://docs.example.org/acquire/blob/main/docs/acquire.md#'))).toBe(true)
    expect(heads()).toHaveLength(4)
  })
  test('are not drawn before the server has said where the docs are', async () => {
    await show(fakeApi())
    expect(heads()).toEqual([])
  })
})

describe.each(sections)('the $name section', (s) => {
  test('is clean at first: a footer with cancel and save changes, and no signal', async () => {
    await show(fakeApi())
    const f = forms()[s.at]
    expect(signal(f)).toBe('')
    expect(button(f, W.cancel)).toBeDefined()
    expect(button(f, W.saveChanges)).toBeDefined()
  })

  test('has its footer after its fields, and the emphasized button last', async () => {
    await show(fakeApi())
    const f = forms()[s.at]
    expect(f.lastElementChild?.classList.contains('acq__settings-foot')).toBe(true)
    const buttons = [...f.querySelectorAll('.acq__settings-foot button')].map(text)
    expect(buttons).toEqual([W.cancel, W.saveChanges])
    expect(button(f, W.saveChanges)!.type).toBe('submit')
    expect(button(f, W.cancel)!.type).toBe('button')
  })

  test('has no save button in its head, and no saved label', async () => {
    await show(fakeApi())
    const f = forms()[s.at]
    expect([...f.querySelectorAll('.acq__settings-head button')]).toEqual([])
    expect(button(f, W.save)).toBeUndefined()
    expect(button(f, W.saved)).toBeUndefined()
  })

  test('shows the signal for a change, and loses it when the value is typed back', async () => {
    await show(fakeApi())
    await s.change(forms()[s.at])
    expect(signal(forms()[s.at])).toBe(W.unsaved)
    await s.back(forms()[s.at])
    expect(signal(forms()[s.at])).toBe('')
  })

  test('marks its form unsaved (the footer is pinned) only while it holds a change', async () => {
    const unsavedForms = () => forms().map((f) => f.hasAttribute('data-unsaved'))
    await show(fakeApi())
    expect(unsavedForms()).toEqual(forms().map(() => false))
    await s.change(forms()[s.at])
    expect(unsavedForms()).toEqual(forms().map((_, i) => i === s.at))
    await click(button(forms()[s.at], W.cancel))
    expect(forms()[s.at].hasAttribute('data-unsaved')).toBe(false)
    await s.change(forms()[s.at])
    await click(button(forms()[s.at], W.saveChanges))
    expect(forms()[s.at].hasAttribute('data-unsaved')).toBe(false)
  })

  test('shows the signal in its own section only', async () => {
    await show(fakeApi())
    await s.change(forms()[s.at])
    expect(forms().map(signal).filter(Boolean)).toEqual([W.unsaved])
  })

  test('cancel puts the saved values back and loses the signal', async () => {
    await show(fakeApi())
    await s.change(forms()[s.at])
    expect(s.value(forms()[s.at])).toBe(s.changed)
    await click(button(forms()[s.at], W.cancel))
    expect(s.value(forms()[s.at])).toBe(s.saved)
    expect(signal(forms()[s.at])).toBe('')
  })

  test('save changes sends what the old save sent, shows the toast and loses the signal', async () => {
    const api = fakeApi()
    await show(api)
    await s.change(forms()[s.at])
    await click(button(forms()[s.at], W.saveChanges))
    expect(s.call(api)).toHaveBeenCalledTimes(1)
    expect(s.call(api).mock.calls[0]).toEqual(s.body)
    expect(toasts()).toContain(W.saved)
    expect(signal(forms()[s.at])).toBe('')
    expect(s.value(forms()[s.at])).toBe(s.changed)
    expect(failedBanner(forms()[s.at])).toBeNull()
  })

  test('a failed save shows the banner over the form, keeps what was typed and the signal', async () => {
    const api = fakeApi(true)
    await show(api)
    await s.change(forms()[s.at])
    await click(button(forms()[s.at], W.saveChanges))
    const f = forms()[s.at]
    expect(failedBanner(f)).not.toBeNull()
    expect(text(failedBanner(f))).toContain(words.states.cause.serverError)
    expect(text(failedBanner(f))).toContain('the invented server refused it')
    expect(f.querySelector('.nc-strip')!.compareDocumentPosition(f.querySelector('.acq__settings-foot')!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(s.value(f)).toBe(s.changed)
    expect(signal(f)).toBe(W.unsaved)
    expect(toasts()).not.toContain(W.saved)
  })

  test('a save of a clean form sends nothing and says so', async () => {
    const api = fakeApi()
    await show(api)
    await click(button(forms()[s.at], W.saveChanges))
    expect(s.call(api)).not.toHaveBeenCalled()
    expect(toasts()).toContain(W.noChanges)
  })
})

describe('the options that wait for the save', () => {
  test('are checkboxes, with the setting’s name as their label, and no switch stands in the view', async () => {
    await show(fakeApi())
    expect(host!.querySelector('[role="switch"]')).toBeNull()
    const labels = (i: number) => boxes(forms()[i]).map((b) => text(b.closest('label')))
    expect(labels(0)).toEqual([W.searchAndGrab.grabNew.label, W.searchAndGrab.everything.label])
    expect(labels(1)[0]).toBe(W.requests.approval.at)
    expect(labels(2)).toEqual([W.subtitles.downloading.label, W.subtitles.machine.label])
  })

  test('a rule’s active option is a checkbox named active', async () => {
    const api = fakeApi()
    api.requestSettings.mockResolvedValue({
      ...requests,
      rules: [{ id: 'r1', name: 'family', enabled: true, who: 'everybody', people: [], kinds: ['movie'], perWeek: 3, maxSeasons: 0, maxSizeGb: 0, maxResolution: '' }],
    })
    await show(api)
    expect(boxes(forms()[1]).map((b) => text(b.closest('label')))).toContain(W.requests.rule.active.label)
    expect(host!.querySelector('[role="switch"]')).toBeNull()
  })
})

describe('someone who may not save', () => {
  test('sees the profile without a footer, its fields read-only, and nothing else', async () => {
    await show(fakeApi(), false)
    expect(host!.querySelectorAll('form')).toHaveLength(0)
    expect(host!.querySelector('.acq__settings-foot')).toBeNull()
    const fieldset = host!.querySelector('fieldset')!
    expect(fieldset.disabled).toBe(true)
    const controls = [...fieldset.querySelectorAll('input, select, button')]
    expect(controls.length).toBeGreaterThan(0)
    expect(controls.every((c) => c.matches(':disabled'))).toBe(true)
  })
})

describe('leaving the page', () => {
  const asked = () => {
    const e = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(e)
    return e.defaultPrevented
  }

  test('is asked about only while something is unsaved', async () => {
    await show(fakeApi())
    expect(asked()).toBe(false)
    await sections[0].change(forms()[0])
    expect(asked()).toBe(true)
    await sections[0].back(forms()[0])
    expect(asked()).toBe(false)
  })

  test('is asked about while any one section is unsaved, and not after a cancel or a save', async () => {
    const api = fakeApi()
    await show(api)
    await sections[1].change(forms()[1])
    await sections[2].change(forms()[2])
    expect(asked()).toBe(true)
    await click(button(forms()[1], W.cancel))
    expect(asked()).toBe(true)
    await click(button(forms()[2], W.saveChanges))
    expect(asked()).toBe(false)
  })

  test('is not asked about after a failed save has been given up with cancel', async () => {
    await show(fakeApi(true))
    await sections[3].change(forms()[3])
    await click(button(forms()[3], W.saveChanges))
    expect(asked()).toBe(true)
    await click(button(forms()[3], W.cancel))
    expect(asked()).toBe(false)
    expect(failedBanner(forms()[3])).toBeNull()
  })

  test('is not asked about once the view is gone', async () => {
    await show(fakeApi())
    await sections[0].change(forms()[0])
    expect(asked()).toBe(true)
    await act(async () => root!.unmount())
    expect(asked()).toBe(false)
    root = undefined
  })
})
