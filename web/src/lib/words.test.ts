/// <reference types="vite/client" />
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
    expect(EVERYTHING.filter((t) => t.text.includes('·') || t.text.includes('•')).map((t) => t.path.join('.'))).toEqual([])
  })

  test('say each thing with one word: reason, disabled, seeders, status, time left, account left today', () => {
    for (const old of [/^error$/, /switched off/, /\bseeds\b/, /\bstate\b/, /on (its|their) way/, /holdings checked/]) {
      expect(EVERYTHING.filter((t) => old.test(t.text)).map((t) => `${t.path.join('.')}: ${t.text}`), String(old)).toEqual([])
    }
    const w = all.words
    expect(w.requests.columns.grab).toBe('grab')
    expect(w.downloads.facts.left).toBe('time left')
    expect(w.downloads.columns.left).toBe('time left')
    expect(w.subtitles.header.left).toBe('account left today')
    expect(w.subtitles.header.left).toBe(w.settings.subtitles.facts.left)
    expect(w.missing.columns.status).toBe('status')
    expect(w.search.columns.seeders).toBe('seeders')
    expect([w.clients.test.reason, w.sources.test.reason, w.downloads.clients.reason]).toEqual(['reason', 'reason', 'reason'])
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

describe('the console’s own source files', () => {
  /** A file that may keep a middle dot, by its path under src, and why. Empty: nothing joins facts with one. */
  const MAY_KEEP_A_MIDDLE_DOT: Record<string, string> = {}

  /** The views, the components, the helpers and the console itself, as text; the tests are not read. */
  const sources = import.meta.glob(['/src/views/*.{ts,tsx}', '/src/components/*.{ts,tsx}', '/src/lib/*.{ts,tsx}', '/src/*.{ts,tsx}', '!/src/**/*.test.{ts,tsx}'], {
    query: '?raw',
    import: 'default',
    eager: true,
  }) as Record<string, string>
  const files = Object.keys(sources).map((f) => f.replace('/src/', ''))
  /** The file's code and texts: its block comments and its line comments are not what a person reads. */
  const textsOf = (file: string) =>
    sources[`/src/${file}`]
      .replace(/\/\*[\s\S]*?\*\//g, (m) => m.replace(/[^\n]/g, ' '))
      .replace(/(^|\s)\/\/.*$/gm, '$1')
  const lines = (file: string, pattern: RegExp) =>
    textsOf(file)
      .split('\n')
      .flatMap((l, i) => (pattern.test(l) ? [`${file}:${i + 1}`] : []))

  test('are read: the views, the components and the helpers are there', () => {
    expect(files.length).toBeGreaterThan(30)
    expect(files).toEqual(expect.arrayContaining(['views/Title.tsx', 'views/Discover.tsx', 'lib/format.ts', 'components/Bits.tsx']))
  })

  test('have no middle dot in a string, a template or a text of the markup', () => {
    const found = files.filter((f) => !(f in MAY_KEEP_A_MIDDLE_DOT)).flatMap((f) => lines(f, /·/))
    expect(found).toEqual([])
  })

  test('have no bullet joining facts: the password placeholder (eight bullets in a row) is the one exception', () => {
    const PASSWORD_PLACEHOLDER = '••••••••'
    const found = files.flatMap((f) =>
      textsOf(f)
        .split(PASSWORD_PLACEHOLDER)
        .join('')
        .split('\n')
        .flatMap((l, i) => (l.includes('•') ? [`${f}:${i + 1}`] : [])),
    )
    expect(found).toEqual([])
  })

  test('list a file that may keep a middle dot only while it does', () => {
    for (const f of Object.keys(MAY_KEEP_A_MIDDLE_DOT)) expect(lines(f, /·/).length, f).toBeGreaterThan(0)
  })

  /**
   * What a person reads in some code: the text of each string, template and piece of markup, with a template's
   * `${…}` taken out. A SENTENCE is such a text of two words or more (letters, a space, letters); a name, a class or a
   * term of one word is not. A sentence is said in the word lists, never in the code that draws the box or a row.
   */
  const readings = (code: string): string[] =>
    [...code.matchAll(/'((?:[^'\\\n]|\\.)*)'|"((?:[^"\\\n]|\\.)*)"|`((?:[^`\\]|\\.)*)`|>([^<>{}=;()]*[A-Za-z][^<>{}=;()]*)<|\}([^<>{}=;()]*[A-Za-z][^<>{}=;()]*)</g)]
      .map((m) => (m[1] ?? m[2] ?? m[3] ?? m[4] ?? m[5] ?? '').replace(/\$\{[^}]*\}/g, ''))
  const isSentence = (s: string) => /[A-Za-z]+\s+[A-Za-z]+/.test(s)
  const functionBody = (file: string, name: string) =>
    new RegExp(`^(export )?function ${name}\\b[\\s\\S]*?^}`, 'm').exec(textsOf(file))?.[0] ?? ''
  /** The places the "in acquire" box and a season's row are drawn: the functions of the title page, and the status function. */
  const GUARDED: [file: string, names: string[]][] = [
    ['views/Title.tsx', ['holdingFacts', 'requestDetailFacts', 'InAcquire', 'pageSeasonColumns', 'Seasons', 'seasonOwnName']],
  ]
  const guarded = (): [string, string][] => [
    ...GUARDED.flatMap(([file, names]) => names.map((n): [string, string] => [`${file} ${n}`, functionBody(file, n)])),
    ['lib/holding.ts', textsOf('lib/holding.ts')],
  ]

  test('say no sentence in the "in acquire" box, in a season’s row or in the status function: their words are in the lists', () => {
    for (const [name, body] of guarded()) expect(body.length, name).toBeGreaterThan(50)
    const found = guarded().flatMap(([name, body]) => readings(body).filter(isSentence).map((t) => `${name}: ${t}`))
    expect(found).toEqual([])
  })

  test('read a sentence as a text of two words: the check finds one in a string, a template and the markup', () => {
    expect(readings(`const a = 'acquire tracks it'`).filter(isSentence)).toHaveLength(1)
    expect(readings('const a = `comes out on ${d}`').filter(isSentence)).toHaveLength(1)
    expect(readings('<div>nothing of it is grabbed</div>').filter(isSentence)).toHaveLength(1)
    expect(readings('<span>{state.text} and nothing more is searched</span>').filter(isSentence)).toHaveLength(1)
    expect(readings('<span>{state.text}</span>').filter(isSentence)).toEqual([])
    expect(readings(`const a = 'S${'${n}'}E${'${m}'}'; const b = "acq-title__state"; const c = W.no`).filter(isSentence)).toEqual([])
  })

  test('show no date as "3h ago", "in 3h" or "just now": a date is drawn through DateOrEmpty', () => {
    const found = files.flatMap((f) => lines(f, /\b(ago|until)\(|\bago\b|\bjust now\b|\bin \d+[mhd]\b/))
    expect(found).toEqual([])
  })
})

describe('the fixed lists', () => {
  const lists = Object.entries(all).filter(([name]) => name.endsWith('Words'))
  test('a status of a title’s page is one word or term, with no digit', () => {
    for (const [key, value] of Object.entries(all.holdingStatusWords)) {
      expect(value, key).not.toMatch(/\d/)
      expect(value.split(' ').length, key).toBeLessThanOrEqual(3)
    }
  })
  test('are named, and each value is one word or a short term', () => {
    expect(lists.map(([n]) => n).sort()).toEqual([
      'clientStateWords', 'downloadStateWords', 'gatewayStatusWords', 'grabStateWords', 'grabViaWords', 'grabbedFromWords', 'grabbedWords',
      'heldBackWords', 'holdingStatusWords', 'requestStatusWords', 'sourceHealthWords', 'subtitleSourceWords', 'targetStatusWords', 'titleStatusWords',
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
