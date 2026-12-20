// The columns of a list of releases are defined once: the importance of each, what the two lists differ in, and the empty
// seeders cell, which both lists draw the same way.
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, test } from 'vitest'
import type { Candidate } from '../lib/api'
import { words } from '../lib/words'
import { releaseColumns } from './ReleaseColumns'

const nzb: Candidate = {
  title: 'Specimen.S01E01.1080p.WEB', indexer: 'source-a', protocol: 'usenet', size: 2.1e9, seeders: 0, adapter: 'client-1', source: '',
  reason: 'best by score', best: true, score: 410, rejected: false, resolution: '1080p', codec: 'h264', sourceType: 'web', covers: 'S01E01-S01E04', pack: true,
}
const action = () => null
const search = releaseColumns({ scored: true, holds: false, action })
const dialog = releaseColumns({ scored: false, holds: true, action })
const importances = (cols: ReturnType<typeof releaseColumns>) => Object.fromEntries(cols.map((c) => [c.id, c.importance]))

describe('the columns of a list of releases', () => {
  test('the name and the action stay longest, protocol, size and score next, source and seeders go first', () => {
    expect(importances(search)).toEqual({ title: 'high', protocol: 'medium', indexer: 'low', size: 'medium', seeders: 'low', score: 'medium', action: 'high' })
  })
  test('the dialog has the same columns without the score, with the same importance', () => {
    expect(dialog.map((c) => c.id)).toEqual(['title', 'protocol', 'indexer', 'size', 'seeders', 'action'])
    const same = importances(search)
    for (const c of dialog) expect(c.importance, c.id).toBe(same[c.id])
  })
  test('the headers are the search view’s words', () => {
    expect(search.map((c) => c.header)).toEqual([...Object.values(words.search.columns).slice(0, 5), words.search.columns.score, ''])
  })
  test('an empty seeders cell is drawn the same way in both lists: the mark, read as the empty word', () => {
    const cell = (cols: typeof search) => renderToStaticMarkup(<>{cols.find((c) => c.id === 'seeders')!.cell(nzb)}</>)
    expect(cell(dialog)).toBe(cell(search))
    expect(cell(search)).toContain(words.search.noSeeders)
  })
  test('only the dialog says what a release holds, only the search view has a score', () => {
    const name = (cols: typeof search) => renderToStaticMarkup(<>{cols[0].cell(nzb)}</>)
    expect(name(dialog)).toContain('S01E01-S01E04')
    expect(name(dialog)).toContain(words.releasePicker.seasonPack)
    expect(name(search)).not.toContain('S01E01-S01E04')
    expect(search.some((c) => c.id === 'score')).toBe(true)
    expect(dialog.some((c) => c.id === 'score')).toBe(false)
  })
  test('a release the profile refuses is dimmed in the search view only', () => {
    const refused = { ...nzb, rejected: true }
    expect(renderToStaticMarkup(<>{search[0].cell(refused)}</>)).toContain('acq__dim')
    expect(renderToStaticMarkup(<>{dialog[0].cell(refused)}</>)).not.toContain('acq__dim')
  })
})
