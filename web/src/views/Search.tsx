// Manual search: query the search sources directly, scoped to whichever ones you
// choose, and grab a release without waiting for a request to exist. Results are
// scored by the active quality profile, so what would win automatically is
// marked — and what the profile refuses is shown, greyed, with the reason. A
// search answers within its deadline; sources that did not answer are named.
import { fill } from '../lib/fill'
import { useState } from 'react'
import {
  Badge,
  Button,
  Checkbox,
  Input,
  Facts,
  Table,
  type TableColumn,
} from '@nalet/design-system'
import { Search as SearchIcon } from 'lucide-react'
import type { Api, Candidate, Source, Wanted } from '../lib/api'
import { Empty } from '../components/Bits'
import { FailureBanner, Loading, LoadFailed, NothingYet } from '../components/States'
import { failureOf, type Failure } from '../lib/states'
import { bytes } from '../lib/format'
import { protocolName } from '../lib/connections'
import { words } from '../lib/words'

const W = words.search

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
  const [incomplete, setIncomplete] = useState<string[]>([])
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
      setIncomplete(res.incomplete)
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

  const columns: TableColumn<Candidate>[] = [
    {
      key: 'title',
      header: W.columns.release,
      render: (c) => (
        <div className={c.rejected ? 'acq__dim' : undefined}>
          <div className="acq__mono">{c.title}</div>
          <div className="acq__sub">{c.reason}</div>
        </div>
      ),
    },
    {
      key: 'protocol',
      header: W.columns.protocol,
      render: (c) => (
        <Badge tone={c.protocol === 'usenet' ? 'green' : 'blue'}>
          {protocolName(c.protocol)}
        </Badge>
      ),
    },
    { key: 'indexer', header: W.columns.source },
    { key: 'size', header: W.columns.size, align: 'right', render: (c) => bytes(c.size) },
    {
      key: 'seeders',
      header: W.columns.seeders,
      align: 'right',
      render: (c) => (c.protocol === 'torrent' ? String(c.seeders) : <Empty read={W.noSeeders} />),
    },
    {
      key: 'score',
      header: W.columns.score,
      align: 'right',
      render: (c) =>
        c.rejected ? <Badge tone="amber">{W.rejected}</Badge> : <span className="acq__sub">{c.score}</span>,
    },
    {
      key: 'source',
      header: '',
      align: 'right',
      render: (c) =>
        admin ? (
          <Button
            size="sm"
            variant={c.best ? 'primary' : 'default'}
            loading={busy === candidateKey(c)}
            onClick={() => void grab(c)}
          >
            {W.grab.button}
          </Button>
        ) : null,
    },
  ]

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
      {(note || (rows && incomplete.length > 0)) && (
        <Facts
          items={[
            ...(note ? [{ id: 'grab', name: note.name, value: note.value }] : []),
            ...(rows && incomplete.length > 0 ? [{ id: 'noAnswer', name: W.noAnswer, value: incomplete.join(', ') }] : []),
          ]}
        />
      )}
      {!rows && loading && <Loading />}
      {!rows && searchFailure && <LoadFailed failure={searchFailure} onRetry={() => void run()} />}
      {rows && <Table columns={columns} rows={rows} rowKey={candidateKey} dense empty={<NothingYet title={W.empty} />} />}
    </>
  )
}
