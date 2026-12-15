import { describe, expect, test } from 'vitest'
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
  test('the library’s', () => expect(LIBRARY).toEqual({ low: 888 }))
  test('the missing view’s', () => expect(MISSING).toEqual({ low: 825, medium: 616 }))
  test('the subtitles view’s', () => expect(SUBTITLES).toEqual({ low: 811, medium: 516 }))
  test('the requests view’s', () => expect(REQUESTS).toEqual({ low: 897, medium: 754 }))
  test('the search sources’', () => expect(SOURCES).toEqual({ low: 699, medium: 606 }))
  test('the clients’', () => expect(CLIENTS).toEqual({ low: 589, medium: 495 }))
  test('a title’s seasons, episodes and grabs', () => {
    expect(SEASONS_POPIN).toEqual({ low: 730, medium: 480 })
    expect(EPISODES_POPIN).toEqual({ low: 800, medium: 570 })
    expect(GRABS_POPIN).toEqual({ low: 1, medium: 1 })
  })
})
