import { describe, expect, test } from 'vitest'
import { DialogRun, failureText, magnetProblem } from './dialog'
import { words } from './words'

/** A send that stays open until the test lets it go. */
function held() {
  let go!: (v?: unknown) => void
  let stop!: (e: unknown) => void
  const run = () => new Promise((resolve, reject) => ((go = resolve), (stop = reject)))
  return { run, go: () => go(), stop: (e: unknown) => stop(e) }
}

describe('a dialog’s send', () => {
  test('goes out once however often it is pressed while it runs', async () => {
    const d = new DialogRun()
    const send = held()
    let calls = 0
    const run = () => (calls++, send.run())
    const first = d.confirm(run)
    expect(d.snapshot().busy).toBe(true)
    expect(await d.confirm(run)).toBe('refused')
    expect(await d.confirm(run)).toBe('refused')
    send.go()
    expect(await first).toBe('done')
    expect(calls).toBe(1)
    expect(d.snapshot()).toEqual({ busy: false, failure: null })
  })

  test('that fails keeps the server’s own text, and a second try goes out', async () => {
    const d = new DialogRun()
    let calls = 0
    expect(await d.confirm(async () => (calls++, Promise.reject(new Error('the server refused it'))))).toBe('failed')
    expect(d.snapshot()).toEqual({ busy: false, failure: 'the server refused it' })
    expect(await d.confirm(async () => calls++)).toBe('done')
    expect(calls).toBe(2)
    expect(d.snapshot().failure).toBeNull()
  })

  test('tells whoever listens when it starts and when it ends', async () => {
    const d = new DialogRun()
    const seen: boolean[] = []
    d.subscribe(() => seen.push(d.snapshot().busy))
    await d.confirm(async () => undefined)
    expect(seen).toEqual([true, false])
  })

  test('reads what was thrown as text, an error by its message', () => {
    expect(failureText(new Error('no answer'))).toBe('no answer')
    expect(failureText('plain')).toBe('plain')
  })
})

describe('the magnet link', () => {
  test('is checked on save: nothing typed is the one problem, in the word of the list', () => {
    expect(magnetProblem('')).toBe(words.dialog.empty)
    expect(magnetProblem('   ')).toBe(words.dialog.empty)
    expect(magnetProblem('magnet:?xt=urn:btih:0000')).toBeNull()
    expect(magnetProblem('https://example.invalid/a.torrent')).toBeNull()
  })
})
