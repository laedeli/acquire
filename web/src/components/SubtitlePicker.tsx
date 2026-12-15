// Pick a version: what OpenSubtitles.com has for one title in one language,
// in the order an automatic choice ranks it — a subtitle made for this very
// file first, then one made for a release of its name, then by downloads and
// rating — and a person takes one. A search costs no download; taking one
// does, from the account's own downloads, at once.
//
// Each row is its release's name, with how it fits ("matches this file",
// "matches this release", "may be out of sync"), its downloads and rating,
// and the quiet flags that say more: AI for a machine translation, hearing
// impaired, Traditional. One that can't fit a single file — in parts, made
// for another title — says so and can't be taken; a machine translation can,
// by a person. How the search was made is under details.
import { useEffect, useState } from 'react'
import { Badge, Banner, Button, KeepCase, Modal, Table, Text, formatCount, type TableColumn } from '@nalet/design-system'
import type { Api, SubtitleCandidate, SubtitleItem, SubtitleSearch } from '../lib/api'
import { fitWords } from '../lib/format'
import { words } from '../lib/words'
import { Loading } from './States'

const W = words.subtitlePicker
const S = words.subtitles

/** Why a person can't take a candidate, in a few words: what can't fit the one file; "" when they can. */
function unusable(c: SubtitleCandidate): string {
  const why = c.excluded ?? ''
  if (!why || why === 'machine-translated' || why === 'AI-translated') return ''
  const parts = /^in (\d+) files$/.exec(why)
  if (parts) return W.comesInParts.replace('{n}', parts[1])
  if (why === 'foreign parts only') return W.foreignPartsOnly
  return why
}

const LANGUAGE: Record<string, string> = W.languages

function languageName(c: SubtitleCandidate, fallback: string): string {
  return LANGUAGE[c.tag] ?? fallback
}

const FIT_TONE = { file: 'green', release: 'blue', unknown: 'amber' } as const

export function SubtitlePicker({
  api,
  row,
  name,
  source: sourceName,
  onClose,
  onPicked,
}: {
  api: Api
  row: SubtitleItem
  /** The row as people name it: "The Quiet Orchard · S01E08 · German". */
  name: string
  /** The subtitle source's name, as the data gives it (the search's own once it answers). */
  source: string
  onClose: () => void
  onPicked: () => void
}) {
  const [result, setResult] = useState<SubtitleSearch | null>(null)
  const [error, setError] = useState('')
  const [taking, setTaking] = useState(0)

  useEffect(() => {
    let live = true
    api
      .subtitleSearch(row.itemId, row.language)
      .then((r) => live && setResult(r))
      .catch((e) => live && setError(String((e as Error).message || e)))
    return () => {
      live = false
    }
    // the search runs once, when the picker opens
  }, [])

  async function take(c: SubtitleCandidate) {
    setTaking(c.fileId)
    setError('')
    try {
      await api.pickSubtitle(row.itemId, row.language, c)
      onPicked()
      onClose()
    } catch (e) {
      setError(String((e as Error).message || e))
    } finally {
      setTaking(0)
    }
  }

  const quota = result?.quota
  const source = result?.source || sourceName
  // the one number the header shows too: what the account has left today, which a pick takes from
  const left = result?.left ?? null
  const noneLeft = left != null && left <= 0

  const columns: TableColumn<SubtitleCandidate>[] = [
    {
      key: 'release',
      header: S.columns.version,
      render: (c) => (
        <div>
          <div className="acq__mono">
            {c.release || c.fileName}{' '}
            {(c.aiTranslated || c.machineTranslated) && (
              <Badge tone="neutral">
                <KeepCase>{S.version.ai}</KeepCase>
              </Badge>
            )}{' '}
            {c.hearingImpaired && <Badge tone="neutral">{S.facts.hearingImpaired}</Badge>}{' '}
            {c.traditional && <Badge tone="neutral">{W.traditional}</Badge>}{' '}
            {unusable(c) && <Badge tone="amber">{W.unusable}</Badge>}
          </div>
          {unusable(c) && <div className="acq__sub">{unusable(c)}</div>}
        </div>
      ),
    },
    { key: 'language', header: S.columns.language, render: (c) => languageName(c, row.languageName) },
    { key: 'fromTrusted', header: S.facts.source, render: (c) => c.source || source },
    {
      key: 'match',
      header: S.facts.fit,
      render: (c) => <Badge tone={FIT_TONE[c.match] ?? 'amber'}>{fitWords(c.match)}</Badge>,
    },
    { key: 'downloads', header: S.facts.downloads, align: 'right', render: (c) => formatCount(c.downloads) },
    { key: 'rating', header: S.facts.rating, align: 'right', render: (c) => (c.votes > 0 ? c.rating.toFixed(1) : W.noRating) },
    {
      key: 'fileId',
      header: '',
      align: 'right',
      render: (c) => (
        <Button
          size="sm"
          variant={c.best ? 'primary' : 'default'}
          disabled={!!unusable(c) || noneLeft || (taking !== 0 && taking !== c.fileId)}
          loading={taking === c.fileId}
          onClick={() => void take(c)}
        >
          {W.useThisOne}
        </Button>
      ),
    },
  ]

  const how: string[] = []
  if (result) {
    how.push(
      result.hash ? W.how.byFile : `${W.how.byTitle}${result.original ? W.how.noFingerprint.replace('{original}', result.original) : ''}`,
    )
    if (result.release) how.push(W.how.release.replace('{release}', result.release))
    if (quota?.known) {
      how.push(
        W.how.account
          .replace('{source}', source)
          .replace('{left}', formatCount(Math.max(quota.remaining, 0)))
          .replace('{allowed}', formatCount(quota.allowed)),
      )
    }
  }
  const using =
    left == null
      ? W.using.unknown
      : noneLeft
        ? W.using.none
        : W.using.some.replace('{n}', formatCount(left)).replace('{what}', left === 1 ? W.using.download : W.using.downloads)

  return (
    <Modal open onClose={onClose} width={980} title={<KeepCase>{name}</KeepCase>}>
      {error && (
        <Banner state="error" details={error}>
          {result ? W.addFailed : W.searchFailed}
        </Banner>
      )}
      {!result && !error && <Loading />}
      {result && (
        <>
          <Text variant="muted" as="p">
            {result.hash ? W.foundForFile : W.foundForTitle}
            {using}
          </Text>
          <details className="acq__details">
            <summary>{S.dialog.details}</summary>
            <div className="acq__lines">
              {how.map((l) => (
                <span key={l} className="acq__sub">
                  {l}
                </span>
              ))}
            </div>
          </details>
          <Table
            columns={columns}
            rows={result.candidates}
            rowKey={(c) => String(c.fileId)}
            dense
            empty={<Text variant="muted">{W.nothingIn.replace('{language}', row.languageName)}</Text>}
          />
        </>
      )}
    </Modal>
  )
}
