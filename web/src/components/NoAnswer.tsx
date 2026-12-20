// The sources of a search that did not answer, one fact for each with the term of why. Built once: the search view and
// the release picker draw it.
import { Facts } from '@nalet/design-system'
import type { SearchResult } from '../lib/api'
import { noAnswerFacts } from '../lib/noanswer'
import { words } from '../lib/words'

export function NoAnswerFacts({ result }: { result: Pick<SearchResult, 'incomplete' | 'incompleteBy'> }) {
  const { why, items } = noAnswerFacts(result)
  if (!items.length) return null
  return <Facts aria-label={why ? words.search.noAnswerGroup : undefined} items={items} />
}
