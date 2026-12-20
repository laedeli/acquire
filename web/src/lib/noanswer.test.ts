// The sources of a search that did not answer, as facts: a name and the term of why.
import { describe, expect, test } from 'vitest'
import { noAnswerFacts, noAnswerTerm } from './noanswer'
import { noAnswerWords, sourceHealthWords } from './words'

const CODES = ['backingOff', 'queryLimit', 'cannotRun', 'settingsUnreadable', 'timedOut', 'signInRefused', 'rateLimited', 'unreachable', 'failed']

describe('the facts of the sources without an answer', () => {
  test('are one for each source: its name as it was sent, the term of its code', () => {
    const r = noAnswerFacts({
      incomplete: ['Alpha-Source', 'b_source'],
      incompleteBy: [{ name: 'Alpha-Source', code: 'timedOut' }, { name: 'b_source', code: 'signInRefused' }],
    })
    expect(r.why).toBe(true)
    expect(r.items.map((i) => [i.name, i.value])).toEqual([['Alpha-Source', 'timed out'], ['b_source', 'login failed']])
  })

  test('have a term for each code of the server, each one short, none a sentence', () => {
    expect(Object.keys(noAnswerWords)).toEqual(CODES)
    expect(CODES.map(noAnswerTerm)).toEqual([
      'backing off', 'limit reached', 'cannot run', 'key unreadable', 'timed out', 'login failed', 'rate limited', 'unreachable', 'failed',
    ])
  })

  test('are the sources list own words for the same states', () => {
    expect(noAnswerWords.backingOff).toBe(sourceHealthWords.backingOff)
    expect(noAnswerWords.queryLimit).toBe(sourceHealthWords.limitReached)
    expect(noAnswerWords.cannotRun).toBe(sourceHealthWords.cannotRun)
    expect(noAnswerWords.settingsUnreadable).toBe(sourceHealthWords.keyUnreadable)
    expect(noAnswerWords.signInRefused).toBe(sourceHealthWords.loginFailed)
  })

  test('have a word of each term at most three words long', () => {
    for (const term of CODES.map(noAnswerTerm)) expect(term.split(' ').length).toBeLessThanOrEqual(3)
  })

  test('read a code the console does not know as failed, and one that is a name of the object too', () => {
    for (const code of ['somethingNew', '', 'constructor', 'toString', '__proto__']) expect(noAnswerTerm(code)).toBe('failed')
  })

  test('are the old single fact, the names joined, where the server says no reason', () => {
    const r = noAnswerFacts({ incomplete: ['source-a', 'source-b'] })
    expect(r.why).toBe(false)
    expect(r.items.map((i) => [i.name, i.value])).toEqual([['no answer from', 'source-a, source-b']])
    expect(noAnswerFacts({ incomplete: ['source-a'], incompleteBy: [] }).items.map((i) => i.value)).toEqual(['source-a'])
  })

  test('are none where every source answered', () => {
    expect(noAnswerFacts({ incomplete: [] }).items).toEqual([])
    expect(noAnswerFacts({ incomplete: [], incompleteBy: [] }).items).toEqual([])
  })

  test('have an id of their own for two sources of one name', () => {
    const r = noAnswerFacts({ incomplete: ['x', 'x'], incompleteBy: [{ name: 'x', code: 'failed' }, { name: 'x', code: 'timedOut' }] })
    expect(new Set(r.items.map((i) => i.id)).size).toBe(2)
  })
})
