// Discover: search TMDB and request what is missing. Titles already in the
// library are shown but not requestable. A card opens the title's own page
// (views/Title.tsx), the whole card its link; its request button requests
// without opening it. The search is in the view's address (#/discover?q=), and
// the last one's results are kept while the console is open, so going back
// from a title's page finds the list as it was.
import { useEffect, useReducer, useRef, useState, type MouseEvent } from 'react'
import { Button, Input } from '@nalet/design-system'
import { Search } from 'lucide-react'
import type { Api, DiscoverHit } from '../lib/api'
import { discoverFacts, lastSearch, markRequested, refOf, titleAddress, wasRequested, type TitleRef } from '../lib/discover'
import { CardFacts, NoPicture, TmdbNotice } from '../components/Bits'
import { FailureBanner, Loading, LoadFailed, NothingYet } from '../components/States'
import { failureOf, type Failure } from '../lib/states'
import { holdingStatusWords, words } from '../lib/words'

export function Discover({
  api,
  initialQuery,
  refresh,
  onOpen,
  onSearched,
}: {
  api: Api
  initialQuery: string
  refresh: () => void
  /** Open a hit's page, from the search it was found by. */
  onOpen: (ref: TitleRef, q: string) => void
  /** A search ran: the address carries it from now on. */
  onSearched: (q: string) => void
}) {
  const initial = initialQuery.trim()
  // The results this search had when the view was last open: the list again.
  const kept = initial !== '' && lastSearch.q === initial ? lastSearch.hits : null
  const [q, setQ] = useState(initialQuery)
  const [hits, setHits] = useState<DiscoverHit[] | null>(kept)
  // the search the results are of, which their pages carry
  const [searched, setSearched] = useState(kept ? initial : '')
  const [loading, setLoading] = useState(false)
  const [, requestedNow] = useReducer((n: number) => n + 1, 0)
  // the failure of the last search (the results on screen stay), and of a request
  const [searchFailure, setSearchFailure] = useState<Failure | null>(null)
  const [error, setError] = useState<Failure | null>(null)

  // Arriving from chino's "Request this" carries the title in ?q= — run that
  // search immediately instead of showing an empty box the user must re-submit.
  // Results kept from before are shown as they were instead.
  const autoRan = useRef(kept !== null)
  useEffect(() => {
    if (autoRan.current || !initial) return
    autoRan.current = true
    void search()
    // search() closes over the initial q, which is exactly what we want here.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [initialQuery])

  async function search() {
    const query = q.trim()
    if (!query) return
    setLoading(true)
    setError(null)
    setSearchFailure(null)
    try {
      const found = await api.discover(query)
      setHits(found)
      setSearched(query)
      lastSearch.q = query
      lastSearch.hits = found
      onSearched(query)
    } catch (e) {
      setSearchFailure(failureOf(e))
    } finally {
      setLoading(false)
    }
  }

  async function request(h: DiscoverHit) {
    setError(null)
    try {
      await api.request(h)
      markRequested(refOf(h))
      requestedNow()
      refresh()
    } catch (e) {
      setError(failureOf(e))
    }
  }

  // A plain click opens the page in place; one that asks for a new tab or
  // window goes by the link, which is the page's whole address.
  function open(e: MouseEvent<HTMLAnchorElement>, h: DiscoverHit) {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    e.preventDefault()
    onOpen(refOf(h), searched)
  }
  const href = (h: DiscoverHit) => window.location.pathname + window.location.search + titleAddress(refOf(h), searched)

  return (
    <>
      <div className="acq__searchbar">
        <Input
          value={q}
          placeholder={words.discover.placeholder}
          onChange={(e) => setQ(e.currentTarget.value)}
          onKeyDown={(e) => e.key === 'Enter' && void search()}
        />
        <Button variant="primary" loading={loading} leading={<Search size={15} />} onClick={() => void search()}>
          {words.search.search}
        </Button>
      </div>
      {error && <FailureBanner failure={error} onDismiss={() => setError(null)} />}
      {/* a search that failed over results on screen: they stay, the banner says why they may be old */}
      {searchFailure && hits && <FailureBanner failure={searchFailure} onRetry={() => void search()} />}
      {!hits && loading && <Loading />}
      {!hits && searchFailure && <LoadFailed failure={searchFailure} onRetry={() => void search()} />}
      {hits && !hits.length && <NothingYet title={words.discover.empty} />}
      <div className="acq__grid">
        {(hits || []).map((h) => {
          const requested = wasRequested(refOf(h))
          return (
            <div className="acq__card acq__card--opens" key={`${h.mediaType}-${h.tmdbId}`}>
              {h.posterUrl ? (
                <img src={h.posterUrl} alt="" loading="lazy" />
              ) : (
                <NoPicture of={h.mediaType === 'series' ? 'series' : 'movie'} className="acq__poster-blank" />
              )}
              <div className="acq__card-body">
                <a className="acq__mono acq__card-title acq__card-open" href={href(h)} onClick={(e) => open(e, h)}>
                  {h.title}
                </a>
                <CardFacts items={discoverFacts(h)} label={`${words.discover.facts.label} ${h.title}`} />
                <div className="acq__card-action">
                  {h.inLibrary ? (
                    <Button size="sm" disabled block>
                      {holdingStatusWords.inLibrary}
                    </Button>
                  ) : (
                    <Button size="sm" variant="primary" block disabled={requested} onClick={() => void request(h)}>
                      {requested ? words.titlePage.asked.requested : words.titlePage.request}
                    </Button>
                  )}
                </div>
              </div>
            </div>
          )
        })}
      </div>
      {hits && hits.length > 0 && <TmdbNotice />}
    </>
  )
}
