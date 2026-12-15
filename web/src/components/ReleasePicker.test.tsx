// @vitest-environment jsdom
// Data is shown as it is: a title with `$` characters is read whole in a dialog's title and in a back label.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test } from 'vitest'
import { backLabel } from '../lib/tracked'
import { ReleasePicker } from './ReleasePicker'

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
  w.requestAnimationFrame = (cb: FrameRequestCallback) => window.setTimeout(() => cb(0), 0)
  w.cancelAnimationFrame = (id: number) => window.clearTimeout(id)
})

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
})

describe('a title with dollar signs', () => {
  test('is the release picker\'s title as it is', async () => {
    host = document.createElement('div')
    document.body.append(host)
    root = createRoot(host)
    await act(async () =>
      root!.render(<ReleasePicker title="Ca$$h Money $& Co $' $`" load={() => Promise.resolve({ candidates: [], incomplete: [] })} pick={() => Promise.resolve()} onClose={() => undefined} onGrabbed={() => undefined} />),
    )
    const dialog = document.querySelector('[role="dialog"]')
    expect(dialog?.textContent).toContain("releases for Ca$$h Money $& Co $' $`")
  })

  test('is the back label as it is', () => {
    expect(backLabel('Ca$$h $& Money')).toBe('back to Ca$$h $& Money')
  })
})
