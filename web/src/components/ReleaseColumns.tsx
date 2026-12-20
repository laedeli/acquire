// The columns of a list of releases, once: the search view's list and the release dialog's list are the same columns
// with the differences they had, each a parameter. What stays in the row longest is what an admin compares to pick a
// release: the release's name and the action (high), then how it is fetched, how big it is and what the profile makes of
// it (medium); where it comes from stays last (low).
import type { ReactNode } from 'react'
import { Badge, type DataTableColumn } from '@nalet/design-system'
import type { Candidate } from '../lib/api'
import { protocolName } from '../lib/connections'
import { bytes } from '../lib/format'
import { words } from '../lib/words'
import { Empty } from './Bits'

const S = words.search
const P = words.releasePicker

/**
 * The columns of a list of releases, in their order: release, protocol, source, size, seeders, score (where `scored`), and
 * the action. `scored`: the list shows the profile's verdict, so a score (or the rejected badge) stands in a column and a
 * release the profile refuses has its name dimmed. `holds`: the name says what the release holds (the episodes, a season
 * pack). `action`: the cell of the last column.
 */
export function releaseColumns({ scored, holds, action }: { scored: boolean; holds: boolean; action: (c: Candidate) => ReactNode }): DataTableColumn<Candidate>[] {
  return [
    {
      id: 'title',
      header: S.columns.release,
      importance: 'high',
      sortable: false,
      cell: (c) => (
        <div className={scored && c.rejected ? 'acq__dim' : undefined}>
          <div className="acq__mono">
            {c.title}
            {holds && (
              <>
                {' '}
                {c.covers && <Badge tone={c.pack ? 'amber' : 'neutral'}>{c.covers}</Badge>}{' '}
                {c.covers && c.pack && <Badge tone="amber">{P.seasonPack}</Badge>}
              </>
            )}
          </div>
          <div className="acq__sub">{c.reason}</div>
        </div>
      ),
    },
    {
      id: 'protocol',
      header: S.columns.protocol,
      importance: 'medium',
      sortable: false,
      cell: (c) => <Badge tone={c.protocol === 'usenet' ? 'green' : 'blue'}>{protocolName(c.protocol)}</Badge>,
    },
    { id: 'indexer', header: S.columns.source, importance: 'low', sortable: false, cell: (c) => c.indexer },
    { id: 'size', header: S.columns.size, align: 'right', importance: 'medium', sortable: false, cell: (c) => bytes(c.size) },
    {
      id: 'seeders',
      header: S.columns.seeders,
      align: 'right',
      importance: 'low',
      sortable: false,
      cell: (c) => (c.protocol === 'torrent' ? String(c.seeders) : <Empty read={S.noSeeders} />),
    },
    ...(scored
      ? [
          {
            id: 'score',
            header: S.columns.score,
            align: 'right' as const,
            importance: 'medium' as const,
            sortable: false,
            cell: (c: Candidate) => (c.rejected ? <Badge tone="amber">{S.rejected}</Badge> : <span className="acq__sub">{c.score}</span>),
          },
        ]
      : []),
    { id: 'action', header: '', align: 'right', importance: 'high', sortable: false, cell: action },
  ]
}
