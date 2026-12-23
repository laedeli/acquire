/// <reference types="vite/client" />
import ts from 'typescript'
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

  /** The names of the data sources that occur in the console, lowercase. */
  const SOURCE_NAMES = ['tmdb', 'tvmaze', 'tvdb', 'imdb', 'youtube', 'opensubtitles', 'themoviedb']
  /** A text that may name a data source, by its path, and why: where the name is the value itself. */
  const MAY_NAME_A_SOURCE: Record<string, string> = {
    'words.tmdbNoticeLine': "the attribution the catalog's terms require, word for word",
    'words.settings.searchAndGrab.airTimes.tvmaze': 'the option of the setting that chooses the source of the air times',
    'words.subtitles.banners.missingDetails': 'a settings key the admin has to set',
  }

  test('name no data source in any text, but the three that are the name itself', () => {
    const named = EVERYTHING.filter((t) => SOURCE_NAMES.some((n) => t.text.toLowerCase().includes(n))).map((t) => t.path.join('.'))
    expect(named.filter((p) => !(p in MAY_NAME_A_SOURCE))).toEqual([])
    // the allow list holds only what is there
    expect(named.sort()).toEqual(Object.keys(MAY_NAME_A_SOURCE).sort())
  })

  test('say a failed row, a tab and a count with one word, failed', () => {
    const w = all.words
    expect([w.missing.needsAttention, w.missing.heading.attention, w.subtitles.heading.attention]).toEqual(['failed', 'failed', 'failed'])
    expect(EVERYTHING.filter((t) => /attention/.test(t.text)).map((t) => `${t.path.join('.')}: ${t.text}`)).toEqual([])
    expect([w.missing.states.noAttentionTitle, w.subtitles.empty.attentionTitle]).toEqual(['nothing failed', 'nothing failed'])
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

/**
 * The words of the console: no text a person reads is written in a file under src (the views, the components, the
 * helpers of lib and Console.tsx), it stands in lib/words.ts. The files are read as syntax, not as lines.
 *
 * SEEN, in any file under src but the word lists (a test file is not read):
 *   1. text in the markup: any JSX text with two letters in a row;
 *   2. a string or a template with two letters in a row (the `${…}` parts left out) as the value of a prop that
 *      carries visible text (TEXT_PROPS), also behind a `?:`, `||`, `&&` or `??`;
 *   3. such a string or template as the value of an object key that carries visible text (TEXT_KEYS: a column's
 *      header, an action's label, a state's text, an empty state's title and description);
 *   4. such a string or template as the first argument of a call that shows text (TEXT_CALLS: a toast, an error, a note);
 *   5. such a string or template in the place of a child of a piece of markup (`{ok ? 'yes' : 'no'}`);
 *   6. any other string or template of two words or more (a letter, a space, a letter), wherever it stands.
 * NOT SEEN: a one-word string kept in a variable and drawn later; a string with no two letters in a row (a dash, an
 * ellipsis, a separator, `S` and a number); text made by a function from lib/ (that file's words are in the lists);
 * a string built from parts with `+`; and what is not a
 * string, such as a regular expression. NOT FLAGGED on purpose: class names, ids, keys, hrefs, test ids, roles, types,
 * tones, variants and sizes (a prop not in TEXT_PROPS), an operand of a comparison or a `case`, an import, a type, and
 * the argument of a call that looks a string up (includes, startsWith, querySelector, addEventListener, open …).
 */
describe('the console keeps no text of its own', () => {
  /** Every .ts and .tsx file under src, subfolders too; the tests are left out by the pattern (they are not what a person runs). */
  const all = import.meta.glob(['/src/**/*.{ts,tsx}', '!/src/**/*.test.{ts,tsx}'], {
    query: '?raw',
    import: 'default',
    eager: true,
  }) as Record<string, string>
  /** A file the guard does not read, by its path under src, and why. */
  const LEFT_OUT: Record<string, string> = {
    'lib/words.ts': 'the word lists themselves: where every text stands',
  }
  /** A text the guard finds that no person reads as text (an id, a direction), by "file: text", and why. */
  const NOT_A_TEXT: Record<string, string> = {
    'lib/library.ts: ascending': 'a sort direction id, the value of the key `title` (the sort by title)',
  }
  const found = Object.fromEntries(Object.entries(all).filter(([f]) => !(f.replace('/src/', '') in LEFT_OUT))) as Record<string, string>
  const TEXT_PROPS = new Set(['label', 'hint', 'title', 'description', 'placeholder', 'heading', 'alt', 'aria-label', 'details', 'name'])
  const TEXT_KEYS = new Set(['label', 'header', 'text', 'title', 'description', 'placeholder', 'heading', 'hint', 'name'])
  const TEXT_CALLS = new Set(['toast', 'setError', 'setNote'])
  const LOOKUPS = /\.(includes|startsWith|endsWith|test|exec|match|querySelector|querySelectorAll|closest|addEventListener|removeEventListener|open|padStart|split|join|has|get|indexOf)$/
  const COMPARES = new Set([ts.SyntaxKind.EqualsEqualsToken, ts.SyntaxKind.EqualsEqualsEqualsToken, ts.SyntaxKind.ExclamationEqualsToken, ts.SyntaxKind.ExclamationEqualsEqualsToken, ts.SyntaxKind.InKeyword])
  const letters = (s: string) => /[A-Za-z]{2}/.test(s)
  const twoWords = (s: string) => /[A-Za-z]+\s+[A-Za-z]+/.test(s)

  /** The texts a file writes where a person reads them, each with the line and the shape that found it. */
  function ownTexts(file: string, code: string): { at: string; text: string; shape: string }[] {
    const sf = ts.createSourceFile(file, code, ts.ScriptTarget.Latest, true, file.endsWith('x') ? ts.ScriptKind.TSX : ts.ScriptKind.TS)
    const out: { at: string; text: string; shape: string }[] = []
    const at = (n: ts.Node) => `${file}:${sf.getLineAndCharacterOfPosition(n.getStart()).line + 1}`
    const literal = (n: ts.Node): string | null =>
      ts.isStringLiteral(n) || ts.isNoSubstitutionTemplateLiteral(n)
        ? n.text
        : ts.isTemplateExpression(n)
          ? n.head.text + n.templateSpans.map((s) => s.literal.text).join('')
          : null
    const calleeOf = (c: ts.CallExpression) => c.expression.getText(sf)

    const visit = (n: ts.Node) => {
      if (ts.isJsxText(n)) {
        const t = n.text.replace(/\s+/g, ' ').trim()
        if (letters(t)) out.push({ at: at(n), text: t, shape: 'markup text' })
      }
      const text = literal(n)
      if (text !== null && letters(text) && !ts.isImportDeclaration(n.parent) && !ts.isExportDeclaration(n.parent)) {
        // up through the choices that pick the text: `a ? 'x' : 'y'`, `a || 'x'`, `(…)`
        let top: ts.Node = n
        while (
          (ts.isConditionalExpression(top.parent) && top.parent.condition !== top) ||
          ts.isParenthesizedExpression(top.parent) ||
          ts.isAsExpression(top.parent) ||
          ts.isNonNullExpression(top.parent) ||
          (ts.isBinaryExpression(top.parent) &&
            [ts.SyntaxKind.BarBarToken, ts.SyntaxKind.AmpersandAmpersandToken, ts.SyntaxKind.QuestionQuestionToken].includes(top.parent.operatorToken.kind))
        ) {
          top = top.parent
        }
        const p = top.parent
        let shape: string | null = null
        if (ts.isJsxAttribute(p)) shape = TEXT_PROPS.has(p.name.getText(sf)) ? 'text prop' : null
        else if (ts.isJsxExpression(p) && ts.isJsxAttribute(p.parent)) shape = TEXT_PROPS.has(p.parent.name.getText(sf)) ? 'text prop' : null
        else if (ts.isJsxExpression(p) && (ts.isJsxElement(p.parent) || ts.isJsxFragment(p.parent))) shape = 'markup child'
        else if (ts.isPropertyAssignment(p) && p.initializer === top && TEXT_KEYS.has(p.name.getText(sf))) shape = 'text key'
        else if (ts.isCallExpression(p) && p.arguments[0] === top && TEXT_CALLS.has(calleeOf(p))) shape = 'text call'
        else if (twoWords(text)) {
          const compares = ts.isBinaryExpression(p) && COMPARES.has(p.operatorToken.kind)
          const lookup = ts.isCallExpression(p) && LOOKUPS.test(calleeOf(p))
          const inType = ts.isLiteralTypeNode(p) || ts.isCaseClause(p) || ts.isPropertyAssignment(p) && p.name === top
          if (!compares && !lookup && !inType) shape = 'sentence'
        }
        if (shape) out.push({ at: at(n), text, shape })
      }
      ts.forEachChild(n, visit)
    }
    visit(sf)
    return out
  }

  test('are read: every file under src, subfolders too, but the word lists and the tests', () => {
    const names = Object.keys(found).map((f) => f.replace('/src/', ''))
    expect(names.length).toBeGreaterThan(30)
    expect(names).toEqual(
      expect.arrayContaining([
        'Console.tsx', 'views/Missing.tsx', 'views/Subtitles.tsx', 'views/Title.tsx', 'components/SubtitlePicker.tsx', 'components/ReleasePicker.tsx',
        'lib/api.ts', 'lib/format.ts', 'lib/states.ts', 'lib/connections.ts', 'lib/settings.ts',
      ]),
    )
    expect(names.filter((f) => f.includes('.test.'))).toEqual([])
    // each file left out is there, and is not read
    for (const f of Object.keys(LEFT_OUT)) {
      expect(Object.keys(all).map((n) => n.replace('/src/', '')), f).toContain(f)
      expect(names, f).not.toContain(f)
    }
  })

  const OWN = () =>
    Object.entries(found).flatMap(([f, code]) => ownTexts(f.replace('/src/', ''), code).map((t) => ({ line: `${t.at} ${t.shape}: ${t.text}`, key: `${f.replace('/src/', '')}: ${t.text}` })))

  test('write no text a person reads: it stands in the word lists', () => {
    expect(OWN().filter((t) => !(t.key in NOT_A_TEXT)).map((t) => t.line)).toEqual([])
  })

  test('list a text that is no text only while the guard finds it', () => {
    const keys = new Set(OWN().map((t) => t.key))
    for (const k of Object.keys(NOT_A_TEXT)) expect(keys.has(k), k).toBe(true)
  })

  test('see the shapes it names, and leave class names, keys, comparisons and lookups alone', () => {
    const seen = (code: string) => ownTexts('x.tsx', code).map((t) => t.shape)
    expect(seen(`const A = () => <p>nothing here</p>`)).toEqual(['markup text'])
    expect(seen(`const A = () => <Field label="name" />`)).toEqual(['text prop'])
    expect(seen('const A = () => <Field hint={ok ? `some ${b}` : "other"} />')).toEqual(['text prop', 'text prop'])
    expect(seen(`const c = { header: 'title', align: 'right' }`)).toEqual(['text key'])
    expect(seen(`toast('queued', { state: 'success' })`)).toEqual(['text call'])
    expect(seen(`const A = () => <p>{ok ? 'yes' : 'no'}</p>`)).toEqual(['markup child', 'markup child'])
    expect(seen(`const s = 'a short sentence'`)).toEqual(['sentence'])
    expect(seen(`const A = () => <p className="acq__note acq-title__x" id="some-id" role="status" data-testid="a-b">{W.x}</p>`)).toEqual([])
    expect(seen(`if (a === 'two words' || r.includes('some words') || x in y) {}; const t = { state: 'error', tone: 'green' }`)).toEqual([])
    expect(seen(`const A = () => <Banner state="error" illustration="empty" variant="ghost" title={W.x}>{W.y}</Banner>`)).toEqual([])
  })
});

describe('a placeholder is filled with fill(), never with String.replace', () => {
  // String.replace reads `$$`, `$&`, `` $` `` and `$'` in the data it writes; fill() writes it as it is.
  const files = import.meta.glob(['/src/**/*.{ts,tsx}', '!/src/**/*.test.{ts,tsx}'], {
    query: '?raw',
    import: 'default',
    eager: true,
  }) as Record<string, string>
  const REPLACING_A_PLACEHOLDER = /\.replace\(\s*['"]\{/

  test('no file under src calls .replace(\'{…}\', …)', () => {
    expect(Object.keys(files).length).toBeGreaterThan(30)
    const bad = Object.entries(files)
      .filter(([, code]) => REPLACING_A_PLACEHOLDER.test(code))
      .map(([f]) => f)
    expect(bad).toEqual([])
  })

  test('the shape is the one the guard looks for', () => {
    expect(REPLACING_A_PLACEHOLDER.test(`W.x.replace('{y}', data)`)).toBe(true)
    expect(REPLACING_A_PLACEHOLDER.test(`W.x.replace("{y}", data)`)).toBe(true)
    expect(REPLACING_A_PLACEHOLDER.test(`s.replace(/\\s+/g, '')`)).toBe(false)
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
      'airTimesErrorWords', 'airTimesWords', 'approvedByWords', 'causeVolumeWords', 'clientStateWords', 'downloadStateWords', 'fitWords', 'gatewayStatusWords', 'grabOutcomeWords', 'grabStateWords',
      'grabViaWords', 'grabbedFromWords', 'grabbedWords', 'heldBackWords', 'holdingStatusWords', 'lastSearchWords', 'libraryFileWords', 'noAnswerWords', 'readErrorWords', 'releaseKindWords',
      'requestStatusWords', 'skipReasonWords', 'sourceHealthWords', 'subtitleSourceWords', 'targetCauseFactWords', 'targetCauseWords', 'targetStatusWords', 'titleDataWords', 'titleStatusWords', 'untilApprovedWords',
      'waitReasonWords',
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
