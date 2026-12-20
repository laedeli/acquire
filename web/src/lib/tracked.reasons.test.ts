// The reasons a grab left targets out: summed over the calls, and said in the notice after the three counts.
import { describe, expect, test } from 'vitest'
import { addSkipped, grabNotice, sendGrab, type GrabOutcome } from './tracked'

const outcome = (more: Partial<GrabOutcome>): GrabOutcome => ({ queued: ['a'], skipped: 0, notSent: [], error: '', ...more })
const by = (more: Partial<Record<'inLibrary' | 'onTheWay' | 'awaiting' | 'notFound' | 'other', number>>) => ({
  inLibrary: 0, onTheWay: 0, awaiting: 0, notFound: 0, other: 0, ...more,
})
const factsOf = (o: GrabOutcome) => {
  const n = grabNotice(o)
  if (n.kind !== 'banner') throw new Error('not a banner')
  return n.facts.map((f) => [f.name, f.value])
}

describe('the reasons of a grab', () => {
  test('are summed over the calls it was sent in', async () => {
    const ids = Array.from({ length: 450 }, (_, i) => `t${i}`)
    const answers = [
      { queued: ['t0'], skipped: 5, skippedBy: { inLibrary: 2, onTheWay: 1, awaiting: 1, notFound: 1 } },
      { queued: ['t200'], skipped: 4, skippedBy: { inLibrary: 0, onTheWay: 3, awaiting: 0, notFound: 1 } },
      { queued: [], skipped: 1, skippedBy: { inLibrary: 1, onTheWay: 0, awaiting: 0, notFound: 0 } },
    ]
    let call = 0
    const out = await sendGrab(async () => answers[call++], ids)
    expect(out.skipped).toBe(10)
    expect(out.skippedBy).toEqual(by({ inLibrary: 3, onTheWay: 4, awaiting: 1, notFound: 2 }))
    expect(Object.values(out.skippedBy!).reduce((a, b) => a + b, 0)).toBe(out.skipped)
  })

  test('are not there for an answer without them: no reason fact and no error', async () => {
    const out = await sendGrab(async (part) => ({ queued: part.slice(1), skipped: 1 }), ['a', 'b', 'c'])
    expect(out).toEqual({ queued: ['b', 'c'], skipped: 1, notSent: [], error: '' })
    expect(out.skippedBy).toBeUndefined()
    expect(factsOf(out)).toEqual([['queued', 2], ['skipped', 1], ['not sent', 0]])
  })

  test('sum to what was skipped: where one answer says why and another does not, the rest is other', async () => {
    const ids = Array.from({ length: 450 }, (_, i) => `t${i}`)
    const answers = [
      { queued: [], skipped: 5, skippedBy: { inLibrary: 3, onTheWay: 0, awaiting: 0, notFound: 0 } },
      { queued: [], skipped: 4 },
      { queued: [], skipped: 1, skippedBy: { inLibrary: 0, onTheWay: 1, awaiting: 0, notFound: 0 } },
    ]
    let call = 0
    const out = await sendGrab(async () => answers[call++], ids)
    expect(out.skipped).toBe(10)
    expect(out.skippedBy).toEqual(by({ inLibrary: 3, onTheWay: 1, other: 6 }))
    expect(Object.values(out.skippedBy!).reduce((a, b) => a + b, 0)).toBe(out.skipped)
    expect(factsOf(out).slice(3)).toEqual([['in library', 3], ['on the way', 1], ['other', 6]])
  })

  test('sum to what was skipped also where a later call failed', async () => {
    const ids = Array.from({ length: 450 }, (_, i) => `t${i}`)
    let call = 0
    const out = await sendGrab(async () => {
      if (call++ === 0) return { queued: [], skipped: 2, skippedBy: { inLibrary: 1, onTheWay: 0, awaiting: 0, notFound: 0 } }
      throw new Error('down')
    }, ids)
    expect(out.notSent.length).toBe(250)
    expect(out.skippedBy).toEqual(by({ inLibrary: 1, other: 1 }))
  })

  test('are none where no answer said why, however much was skipped', async () => {
    const out = await sendGrab(async () => ({ queued: [], skipped: 3 }), ['a', 'b', 'c'])
    expect(out.skippedBy).toBeUndefined()
    expect(factsOf(out)).toEqual([['queued', 0], ['skipped', 3], ['not sent', 0]])
  })

  test('a key the console does not know is summed under other', () => {
    expect(addSkipped(undefined, { inLibrary: 1, tooNew: 2, another: 3 })).toEqual(by({ inLibrary: 1, other: 5 }))
    expect(addSkipped(by({ other: 1 }), { other: 2 })).toEqual(by({ other: 3 }))
    // a value that is no number is no count
    expect(addSkipped(undefined, { inLibrary: Number.NaN, awaiting: '3' as unknown as number })).toEqual(by({}))
  })
})

describe('the notice of a grab that left targets out', () => {
  test('says the three counts, then one fact for each reason above zero, in the order of the list', () => {
    const o = outcome({ queued: ['a', 'b'], skipped: 7, skippedBy: by({ notFound: 2, inLibrary: 3, awaiting: 1, other: 1 }) })
    expect(factsOf(o)).toEqual([
      ['queued', 2], ['skipped', 7], ['not sent', 0],
      ['in library', 3], ['awaiting', 1], ['not found', 2], ['other', 1],
    ])
  })

  test('says no reason with a count of zero', () => {
    const o = outcome({ skipped: 2, skippedBy: by({ onTheWay: 2 }) })
    expect(factsOf(o)).toEqual([['queued', 1], ['skipped', 2], ['not sent', 0], ['on the way', 2]])
  })

  test('has the same ids as the reasons, and uses the words of the same states elsewhere', () => {
    const n = grabNotice(outcome({ skipped: 4, skippedBy: by({ inLibrary: 1, onTheWay: 1, awaiting: 1, notFound: 1 }) }))
    expect(n.kind === 'banner' && n.facts.map((f) => f.id)).toEqual(['queued', 'skipped', 'notSent', 'inLibrary', 'onTheWay', 'awaiting', 'notFound'])
  })

  test('is still a toast where all was sent and none skipped, whatever the reasons say', () => {
    expect(grabNotice(outcome({ queued: ['a', 'b'], skippedBy: by({}) }))).toEqual({ kind: 'toast', text: '2 queued' })
  })

  test('is a banner with the reasons where a later call failed after one skipped', async () => {
    const ids = Array.from({ length: 250 }, (_, i) => `t${i}`)
    let call = 0
    const out = await sendGrab(async () => {
      if (call++) throw new Error('refused')
      return { queued: ['t0'], skipped: 3, skippedBy: { inLibrary: 3, onTheWay: 0, awaiting: 0, notFound: 0 } }
    }, ids)
    expect(factsOf(out)).toEqual([['queued', 1], ['skipped', 3], ['not sent', 50], ['in library', 3]])
  })
})
