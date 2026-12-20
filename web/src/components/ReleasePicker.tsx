// Interactive search: show what the search sources actually offer for a
// request or a missing episode, in the order acquire would pick, and let an
// admin choose a different release. For an episode the releases say what they
// hold — the episode alone, a file of several, a season pack — since a grab is
// bound to every wanted episode the release covers.
import { fill } from '../lib/fill'
import { useEffect, useState } from 'react'
import { Button, DataTable, Modal, Text } from '@nalet/design-system'
import type { Candidate, SearchResult } from '../lib/api'
import { candidateKey } from '../views/Search'
import { words } from '../lib/words'
import { NoAnswerFacts } from './NoAnswer'
import { releaseColumns } from './ReleaseColumns'
import { Loading } from './States'

const W = words.releasePicker
const S = words.search

/**
 * The table widths (px) at and below which the dialog's list of releases moves its low columns (source, seeders), and then
 * its medium ones (protocol, size), under the row. Measured in a production build of the harness's stand-in shell, inside
 * the dialog, on the widest value each column can show (the stand-in's `?releases=wide`: a source of twenty letters, the
 * largest size in MB, five digits of seeders, a name that wraps with what it holds and the season pack badge, the button):
 * the table needs 565.1 px to show every column, and 312.8 for the release, protocol, size and the button (a box of 480 or
 * less is narrow: the cells give up half their side padding). Each fold width is the widest box that still folds. The
 * dialog is 900 px wide at most, which gives the table 864 px: every column is in the row there.
 */
export const PICKER_POPIN = { low: 565, medium: 312 } as const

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

  const columns = releaseColumns({
    scored: false,
    holds: true,
    action: (c) => (
      <Button size="sm" variant={c.best ? 'primary' : 'default'} loading={grabbing === candidateKey(c)} onClick={() => void grab(c)}>
        {S.grab.button}
      </Button>
    ),
  })

  return (
    <Modal open onClose={onClose} width={900} title={fill(W.title, { title: title })}>
      {error && <Text variant="muted">{error}</Text>}
      {!rows && !error && <Loading />}
      {rows && <NoAnswerFacts result={noAnswer} />}
      {rows && (
        <DataTable<Candidate>
          columns={columns}
          rows={rows}
          rowKey={candidateKey}
          popinBelow={PICKER_POPIN}
          stickyHeader={false}
          dense
          className="acq-list"
          empty={<Text variant="muted">{W.empty}</Text>}
        />
      )}
    </Modal>
  )
}
