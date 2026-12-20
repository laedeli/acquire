// Manual search: query the search sources directly, scoped to whichever ones you
// choose, and grab a release without waiting for a request to exist. Results are
// scored by the active quality profile, so what would win automatically is
// marked — and what the profile refuses is shown, greyed, with the reason. A
// search answers within its deadline; sources that did not answer are named.
import { fill } from '../lib/fill'
import { useState } from 'react'
import { Button, Checkbox, DataTable, Input, Facts } from '@nalet/design-system'
import { Search as SearchIcon } from 'lucide-react'
import type { Api, Candidate, SearchResult, Source, Wanted } from '../lib/api'
import { NoAnswerFacts } from '../components/NoAnswer'
import { releaseColumns } from '../components/ReleaseColumns'
import { FailureBanner, Loading, LoadFailed, NothingYet } from '../components/States'
import { failureOf, type Failure } from '../lib/states'
import { words } from '../lib/words'

const W = words.search

/**
 * The table widths (px) at and below which the list of releases moves its low columns (source, seeders), and then its medium
 * ones (protocol, size, score), under the row. Measured in a production build of the harness's stand-in shell, in the main
 * area, on the widest value each column can show (the stand-in's `?releases=wide`: a source of twenty letters, the largest
 * size in MB, five digits of seeders, the widest score and the rejected badge, a name that wraps, the admin's button): the
 * table needs 653.6 px to show every column, and 388.1 for the release, protocol, size, score and the button (a box of 480
 * or less is narrow: the cells give up half their side padding). Each fold width is the widest box that still folds. A table
 * is never wider than its box above them. The name keeps 7rem and breaks anywhere past that.
 */
export const SEARCH_POPIN = { low: 653, medium: 388 } as const

/** What the sources a search asks are, as a fact: all that are enabled, or how many are ticked. */
export const scopeOf = (selected: number): string => (selected ? fill(W.scope.selected, { n: String(selected) }) : W.scope.all)

/** What a grab came to, as a fact: the request it fulfils, or the one made for it. */
export type GrabNote = { name: string; value: string }
export const grabNote = (requestTitle?: string): GrabNote => (requestTitle ? { name: W.grab.forRequest, value: requestTitle } : { name: W.grab.request, value: W.grab.created })

/** A candidate's identity: its sealed release reference, or the link itself. */
export function candidateKey(c: Candidate): string {
  return c.release || c.source
}

export function Search({
  api,
  sources,
  wanted,
  admin,
  refresh,
}: {
  api: Api
  sources: Source[]
  wanted: Wanted[]
  admin: boolean
  refresh: () => void
}) {
  const [q, setQ] = useState('')
  const [scope, setScope] = useState<Set<number>>(new Set())
  const [rows, setRows] = useState<Candidate[] | null>(null)
  const [noAnswer, setNoAnswer] = useState<Pick<SearchResult, 'incomplete' | 'incompleteBy'>>({ incomplete: [] })
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState('')
  // the failure of the last search (the results on screen stay), and of a grab
  const [searchFailure, setSearchFailure] = useState<Failure | null>(null)
  const [error, setError] = useState<Failure | null>(null)
  const [note, setNote] = useState<GrabNote | null>(null)

  const enabled = sources.filter((i) => i.enabled)

  async function run() {
    if (!q.trim()) return
    setLoading(true)
    setError(null)
    setSearchFailure(null)
    setNote(null)
    try {
      const res = await api.search(q.trim(), [...scope])
      setRows(res.candidates)
      setNoAnswer({ incomplete: res.incomplete, incompleteBy: res.incompleteBy })
    } catch (e) {
      setSearchFailure(failureOf(e))
    } finally {
      setLoading(false)
    }
  }

  async function grab(c: Candidate) {
    // Attach to a matching open request when there is one, so the download
    // fulfils it instead of creating a duplicate.
    const match = wanted.find(
      (w) =>
        (w.status === 'pending' || w.status === 'failed') &&
        c.title.toLowerCase().includes(w.title.toLowerCase().slice(0, 12)),
    )
    setBusy(candidateKey(c))
    setError(null)
    try {
      await api.grabFound(c, { wantedId: match?.id, title: q.trim() })
      setNote(grabNote(match?.title))
      refresh()
    } catch (e) {
      setError(failureOf(e))
    } finally {
      setBusy('')
    }
  }

  function toggle(id: number) {
    setScope((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  const columns = releaseColumns({
    scored: true,
    holds: false,
    action: (c) =>
      admin ? (
        <Button size="sm" variant={c.best ? 'primary' : 'default'} loading={busy === candidateKey(c)} onClick={() => void grab(c)}>
          {W.grab.button}
        </Button>
      ) : null,
  })

  return (
    <>
      <div className="acq__searchbar">
        <Input
          value={q}
          placeholder={W.placeholder}
          onChange={(e) => setQ(e.currentTarget.value)}
          onKeyDown={(e) => e.key === 'Enter' && void run()}
        />
        <Button variant="primary" loading={loading} leading={<SearchIcon size={15} />} onClick={() => void run()}>
          {W.search}
        </Button>
      </div>

      <div className="acq__scope">
        <Facts items={[{ id: 'sources', name: W.scope.name, value: scopeOf(scope.size) }]} />
        <div className="acq__scope-list">
          {enabled.map((i) => (
            <Checkbox
              key={i.id}
              checked={scope.has(i.id)}
              onChange={() => toggle(i.id)}
              label={`${i.name}${i.protocol === 'usenet' ? ` (${words.sources.nzb})` : ''}`}
            />
          ))}
        </div>
      </div>

      {error && <FailureBanner failure={error} onDismiss={() => setError(null)} />}
      {/* a search that failed over results on screen: they stay, the banner says why they may be old */}
      {searchFailure && rows && <FailureBanner failure={searchFailure} onRetry={() => void run()} />}
      {note && <Facts items={[{ id: 'grab', name: note.name, value: note.value }]} />}
      {rows && <NoAnswerFacts result={noAnswer} />}
      {!rows && loading && <Loading />}
      {!rows && searchFailure && <LoadFailed failure={searchFailure} onRetry={() => void run()} />}
      {rows && (
        <DataTable<Candidate>
          columns={columns}
          rows={rows}
          rowKey={candidateKey}
          popinBelow={SEARCH_POPIN}
          stickyHeader={false}
          dense
          className="acq-list"
          empty={<NothingYet title={W.empty} />}
        />
      )}
    </>
  )
}
