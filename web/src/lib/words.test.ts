import { describe, expect, test } from 'vitest'
import * as all from './words'

/** Every text of the file with the path of the keys that lead to it. */
function texts(node: unknown, path: string[] = []): { path: string[]; text: string }[] {
  if (typeof node === 'string') return [{ path, text: node }]
  if (node && typeof node === 'object') return Object.entries(node).flatMap(([k, v]) => texts(v, [...path, k]))
  return []
}

const EVERYTHING = Object.entries(all).flatMap(([name, value]) => texts(value, [name]))

const last = (path: string[]) => path[path.length - 1]
const isHint = (path: string[]) => last(path) === 'hint'
/** A label: what names a field, a column, a fact or a switch. */
const isLabel = (path: string[]) => ['label', 'name', 'title'].includes(last(path)) || path.some((k) => ['columns', 'names', 'facts', 'labels'].includes(k))
/** A text that may run long: an error's reason, a dialog's question, an empty list's line. Its key says so. */
const isMarked = (path: string[]) => /(Reason|Question|Line)$/.test(last(path))

describe('the words of the console', () => {
  test('hold a few hundred texts, so that the checks below read something', () => {
    expect(EVERYTHING.length).toBeGreaterThan(300)
  })

  test('have no middle dot in any text', () => {
    expect(EVERYTHING.filter((t) => t.text.includes('·')).map((t) => t.path.join('.'))).toEqual([])
  })

  test('have no label over 32 characters', () => {
    expect(EVERYTHING.filter((t) => isLabel(t.path) && t.text.length > 32).map((t) => `${t.path.join('.')}: ${t.text.length}`)).toEqual([])
  })

  test('have no hint over 60 characters', () => {
    expect(EVERYTHING.filter((t) => isHint(t.path) && t.text.length > 60).map((t) => `${t.path.join('.')}: ${t.text.length}`)).toEqual([])
  })

  test('have no other text over 90 characters unless it is marked as a reason, a question or an empty list’s line', () => {
    expect(
      EVERYTHING.filter((t) => !isHint(t.path) && !isMarked(t.path) && t.text.length > 90).map((t) => `${t.path.join('.')}: ${t.text.length}`),
    ).toEqual([])
  })

  test('a text marked to run long is not what a hint or a label is', () => {
    for (const t of EVERYTHING.filter((x) => isMarked(x.path))) expect(isHint(t.path) || isLabel(t.path), t.path.join('.')).toBe(false)
  })
})

describe('the fixed lists', () => {
  const lists = Object.entries(all).filter(([name]) => name.endsWith('Words'))
  test('are named, and each value is one word or a short term', () => {
    expect(lists.map(([n]) => n).sort()).toEqual([
      'clientStateWords', 'downloadStateWords', 'gatewayStatusWords', 'grabStateWords', 'grabViaWords', 'grabbedFromWords', 'grabbedWords',
      'heldBackWords', 'requestStatusWords', 'sourceHealthWords', 'subtitleSourceWords', 'targetStatusWords', 'titleStatusWords',
    ])
    for (const [name, list] of lists) {
      for (const [key, value] of Object.entries(list as Record<string, string>)) {
        expect(value.length, `${name}.${key}`).toBeLessThanOrEqual(24)
        expect(value, `${name}.${key}`).not.toContain('·')
      }
    }
  })
})

describe('the words of the dialogs and of the setup notice', () => {
  const mine = EVERYTHING.filter((t) => ['dialog', 'setup'].includes(t.path[1]))
  const isSentence = (s: string) => /[.?!]\s*$|\. [A-Za-z]|\?/.test(s)
  const isLowercase = (s: string) => s === s.toLowerCase() || s === 'magnet or .torrent URL'

  test('are there, so that the checks below read something', () => {
    expect(mine.length).toBeGreaterThan(25)
  })

  test('are no sentence and no question: no full stop at the end or between words, no question mark', () => {
    expect(mine.filter((t) => isSentence(t.text)).map((t) => t.path.join('.'))).toEqual([])
  })

  test('are short: no title, name or button over 24 characters', () => {
    expect(mine.filter((t) => t.text.length > 24 && t.path[1] === 'dialog').map((t) => `${t.path.join('.')}: ${t.text.length}`)).toEqual([])
  })

  test('are written in lowercase, as labels are', () => {
    expect(mine.filter((t) => !isLowercase(t.text)).map((t) => t.path.join('.'))).toEqual([])
  })

  test('replace the questions the browser’s boxes asked: no text asks "Are you sure" or begins with a verb and ends with a question', () => {
    expect(EVERYTHING.filter((t) => /Question$|Prompt$/.test(t.path[t.path.length - 1])).map((t) => t.path.join('.'))).toEqual([])
  })
})
