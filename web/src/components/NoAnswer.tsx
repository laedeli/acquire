// The sources of a search that did not answer, one fact for each with the term of why. Built once: the search view and
// the release picker draw it. A source's name is data: the design system draws a fact's name in lowercase, so the name
// is kept as the server gives it.
import { Facts, KeepCase } from '@nalet/design-system'
import type { SearchResult } from '../lib/api'
import { noAnswerFacts } from '../lib/noanswer'
import { words } from '../lib/words'

export function NoAnswerFacts({ result }: { result: Pick<SearchResult, 'incomplete' | 'incompleteBy'> }) {
  const { why, items } = noAnswerFacts(result)
  if (!items.length) return null
  // without a reason the name of the fact is our own word, drawn as every word is
  const shown = items.map((f) => (why ? { ...f, name: <KeepCase>{f.name}</KeepCase> } : f))
  return <Facts aria-label={why ? words.search.noAnswerGroup : undefined} items={shown} />
}
