import { describe, expect, test } from 'vitest'
import { CLIENT_POPIN } from '../components/Bits'
import { CLIENTS_POPIN as CLIENTS } from './Clients'
import { SOURCES_POPIN as SOURCES } from './Indexers'
import { POPIN as LIBRARY } from './Library'
import { REQUESTS_POPIN as REQUESTS } from './Requests'
import { POPIN as MISSING } from './Missing'
import { POPIN as SUBTITLES } from './Subtitles'
import { EPISODES_POPIN, GRABS_POPIN, SEASONS_POPIN } from './Tracked'

// The widths (px) at and below which a table moves its low and medium columns under the row. Each is what the table
// measured to need; a change here is a change to what a list shows at a width, and moves with a picture of it.
describe('the thresholds at which a table moves columns under the row', () => {
  test('the library’s', () => expect(LIBRARY).toEqual({ low: 870 }))
  test('the missing view’s', () => expect(MISSING).toEqual({ low: 804, medium: 610 }))
  test('the subtitles view’s', () => expect(SUBTITLES).toEqual({ low: 794, medium: 498 }))
  test('the requests view’s', () => expect(REQUESTS).toEqual({ low: 881, medium: 738 }))
  test('the search sources’', () => expect(SOURCES).toEqual({ low: 683, medium: 590 }))
  test('the clients’', () => expect(CLIENTS).toEqual({ low: 572, medium: 479 }))
  test('a title’s seasons, episodes and grabs', () => {
    expect(SEASONS_POPIN).toEqual({ low: 730, medium: 480 })
    expect(EPISODES_POPIN).toEqual({ low: 800, medium: 570 })
    expect(GRABS_POPIN).toEqual({ low: 1, medium: 1 })
  })
})

// The widest box the console gives a table (measured in the harness at a 1400 px screen, the same at 1920): a table
// whose top threshold is at or above it never shows all its columns at any screen width.
const WIDEST_BOX = 886
describe('every table shows all its columns in the widest box it gets', () => {
  const tops: [string, number][] = [
    ['library', LIBRARY.low],
    ['missing', MISSING.low],
    ['subtitles', SUBTITLES.low],
    ['requests', REQUESTS.low],
    ['search sources', SOURCES.low],
    ['clients', CLIENTS.low],
    ['the client table on downloads', CLIENT_POPIN.low],
    ['a title’s episodes', EPISODES_POPIN.low],
  ]
  test.each(tops)('%s keeps a few pixels to spare', (_name, top) => {
    expect(top).toBeLessThan(WIDEST_BOX - 4)
  })
})
