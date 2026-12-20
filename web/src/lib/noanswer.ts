// The sources of a search that did not answer, as facts: the source's name and the term of why. Pure, so each is
// tested on its own; the search view and the release picker draw the same facts (components/NoAnswer.tsx).
import type { SearchResult } from './api'
import { noAnswerWords, words } from './words'

/** The term of a code the server sent; a code this list does not know reads "failed". */
export const noAnswerTerm = (code: string): string =>
  Object.prototype.hasOwnProperty.call(noAnswerWords, code) ? noAnswerWords[code as keyof typeof noAnswerWords] : noAnswerWords.failed

export type NoAnswerFact = { id: string; name: string; value: string }

/**
 * The facts of the sources without an answer. Where the server says why, one fact for each source: its name exactly as
 * the server gives it, its value the term of its code. Where it does not (an older server), one fact with the names
 * joined, as before. None where every source answered.
 */
export function noAnswerFacts(r: Pick<SearchResult, 'incomplete' | 'incompleteBy'>): { why: boolean; items: NoAnswerFact[] } {
  if (r.incompleteBy?.length) {
    return { why: true, items: r.incompleteBy.map((n, i) => ({ id: `${i}:${n.name}`, name: n.name, value: noAnswerTerm(n.code) })) }
  }
  if (r.incomplete?.length) return { why: false, items: [{ id: 'noAnswer', name: words.search.noAnswer, value: r.incomplete.join(', ') }] }
  return { why: false, items: [] }
}
