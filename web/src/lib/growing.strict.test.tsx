// @vitest-environment jsdom
// A growing table starts over at one page in StrictMode, as the harness's development mode runs the console.
import React, { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, it } from 'vitest'
import { DataTable } from '@nalet/design-system'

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

type Row = { id: string; code: string }
const ROWS: Row[] = Array.from({ length: 9 }, (_, i) => ({ id: `r${i}`, code: `row ${i}` }))
const COLUMNS = [{ id: 'code', header: 'code', cell: (r: Row) => r.code }]

function Table(props: { growing?: number; growingResetKey?: string; rows?: Row[] }) {
  return (
    <DataTable<Row>
      aria-label="growing"
      columns={COLUMNS}
      rows={props.rows ?? ROWS}
      rowKey={(r) => r.id}
      rowLabel={(r) => r.code}
      growing={props.growing}
      growingResetKey={props.growingResetKey}
    />
  )
}

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
})
const draw = (el: React.ReactElement) => {
  if (!root) {
    host = document.createElement('div')
    document.body.appendChild(host)
    root = createRoot(host)
  }
  act(() => root!.render(el))
}
const bodyRows = () => host!.querySelectorAll('tbody tr').length

describe('growing table reset', () => {
  it('plain: growing given after the first draw', () => {
    draw(<Table />)
    expect(bodyRows()).toBe(9)
    draw(<Table growing={2} />)
    expect(bodyRows()).toBe(2)
  })

  it('strict: growing given after the first draw', () => {
    draw(
      <React.StrictMode>
        <Table />
      </React.StrictMode>,
    )
    expect(bodyRows()).toBe(9)
    draw(
      <React.StrictMode>
        <Table growing={2} />
      </React.StrictMode>,
    )
    expect(bodyRows()).toBe(2)
  })

  it('strict: a changed reset key after the first draw', () => {
    draw(
      <React.StrictMode>
        <Table growing={2} growingResetKey="a" />
      </React.StrictMode>,
    )
    expect(bodyRows()).toBe(2)
    act(() => (host!.querySelector('.nc-dt__growing button') as HTMLButtonElement).click())
    expect(bodyRows()).toBe(4)
    draw(
      <React.StrictMode>
        <Table growing={2} growingResetKey="b" />
      </React.StrictMode>,
    )
    expect(bodyRows()).toBe(2)
  })
})
