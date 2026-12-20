// Interactive search: show what the search sources actually offer for a
// request or a missing episode, in the order acquire would pick, and let an
// admin choose a different release. For an episode the releases say what they
// hold — the episode alone, a file of several, a season pack — since a grab is
// bound to every wanted episode the release covers.
import { fill } from '../lib/fill'
import { useEffect, useState } from 'react'
import { Badge, Button, Modal, Table, Text, type TableColumn } from '@nalet/design-system'
import type { Candidate, SearchResult } from '../lib/api'
import { bytes } from '../lib/format'
import { candidateKey } from '../views/Search'
import { protocolName } from '../lib/connections'
import { words } from '../lib/words'
import { NoAnswerFacts } from './NoAnswer'
import { Loading } from './States'

const W = words.releasePicker
const S = words.search

export function ReleasePicker({
  title,
  load,
  pick,
  onClose,
  onGrabbed,
}: {
  title: string
  /** Runs the search: a request's free text, or a target's typed search. */
  load: () => Promise<SearchResult>
  /** Grabs the release picked. */
  pick: (c: Candidate) => Promise<unknown>
  onClose: () => void
  onGrabbed: () => void
}) {
  const [rows, setRows] = useState<Candidate[] | null>(null)
  const [noAnswer, setNoAnswer] = useState<Pick<SearchResult, 'incomplete' | 'incompleteBy'>>({ incomplete: [] })
  const [error, setError] = useState('')
  const [grabbing, setGrabbing] = useState('')

  useEffect(() => {
    let live = true
    load()
      .then((r) => {
        if (!live) return
        setRows(r.candidates)
        setNoAnswer({ incomplete: r.incomplete, incompleteBy: r.incompleteBy })
      })
      .catch((e) => live && setError(String(e.message || e)))
    return () => {
      live = false
    }
    // load is a fresh closure on every render of the caller: the search runs
    // once, when the picker opens.
  }, [])

  async function grab(c: Candidate) {
    setGrabbing(candidateKey(c))
    try {
      await pick(c)
      onGrabbed()
      onClose()
    } catch (e) {
      setError(String((e as Error).message || e))
    } finally {
      setGrabbing('')
    }
  }

  const columns: TableColumn<Candidate>[] = [
    {
      key: 'title',
      header: S.columns.release,
      render: (c) => (
        <div>
          <div className="acq__mono">
            {c.title}{' '}
            {c.covers && <Badge tone={c.pack ? 'amber' : 'neutral'}>{c.covers}</Badge>}{' '}
            {c.covers && c.pack && <Badge tone="amber">{W.seasonPack}</Badge>}
          </div>
          <div className="acq__sub">{c.reason}</div>
        </div>
      ),
    },
    {
      key: 'protocol',
      header: S.columns.protocol,
      render: (c) => (
        <Badge tone={c.protocol === 'usenet' ? 'green' : 'blue'}>
          {protocolName(c.protocol)}
        </Badge>
      ),
    },
    { key: 'indexer', header: S.columns.source },
    { key: 'size', header: S.columns.size, align: 'right', render: (c) => bytes(c.size) },
    {
      key: 'seeders',
      header: S.columns.seeders,
      align: 'right',
      render: (c) => (c.protocol === 'torrent' ? String(c.seeders) : W.noSeeders),
    },
    {
      key: 'source',
      header: '',
      align: 'right',
      render: (c) => (
        <Button
          size="sm"
          variant={c.best ? 'primary' : 'default'}
          loading={grabbing === candidateKey(c)}
          onClick={() => void grab(c)}
        >
          {S.grab.button}
        </Button>
      ),
    },
  ]

  return (
    <Modal open onClose={onClose} width={900} title={fill(W.title, { title: title })}>
      {error && <Text variant="muted">{error}</Text>}
      {!rows && !error && <Loading />}
      {rows && <NoAnswerFacts result={noAnswer} />}
      {rows && (
        <Table
          columns={columns}
          rows={rows}
          rowKey={candidateKey}
          dense
          empty={<Text variant="muted">{W.empty}</Text>}
        />
      )}
    </Modal>
  )
}
