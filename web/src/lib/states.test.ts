import { describe, expect, test } from 'vitest'
import { ApiError } from './api'
import { LOADING, READ, afterRead, causeOf, causeWord, failureOf, listState } from './states'
import { words } from './words'

const C = words.states.cause

describe('the cause of a failure', () => {
  test('is one term of the list, by the status the server answered with', () => {
    expect(causeOf(new ApiError(401, 'session expired'))).toBe('signedOut')
    expect(causeOf(new ApiError(403, 'no'))).toBe('notAllowed')
    expect(causeOf(new ApiError(404, 'no such'))).toBe('notFound')
    expect(causeOf(new ApiError(500, 'x'))).toBe('serverError')
    expect(causeOf(new ApiError(502, 'x'))).toBe('serverError')
    expect(causeOf(new ApiError(400, 'x'))).toBe('failed')
    expect(causeOf(new ApiError(422, 'x'))).toBe('failed')
  })
  test('is unreachable where the network gave no answer, and failed for anything else', () => {
    expect(causeOf(new TypeError('Failed to fetch'))).toBe('unreachable')
    expect(causeOf(new Error('odd'))).toBe('failed')
    expect(causeOf('odd')).toBe('failed')
  })
  test('keeps the server’s own text for details, and says the cause in the list’s word', () => {
    const f = failureOf(new ApiError(502, 'upstream connect error'))
    expect(f).toEqual({ cause: 'serverError', detail: 'upstream connect error' })
    expect(causeWord(f)).toBe(C.serverError)
  })
  test('every cause has a short lowercase term and no sentence', () => {
    for (const w of Object.values(C)) expect(w).toMatch(/^[a-z]+( [a-z]+)?$/)
  })
})

describe('where a list stands', () => {
  const bad = failureOf(new ApiError(502, 'x'))
  test('loading until a read answers, failed where the first read failed, empty where it found nothing, data otherwise', () => {
    expect(listState(LOADING, 0)).toBe('loading')
    expect(listState(afterRead(LOADING, bad), 0)).toBe('failed')
    expect(listState(READ, 0)).toBe('empty')
    expect(listState(READ, 3)).toBe('data')
  })
  test('a list that was read keeps showing its data when a refresh fails', () => {
    const after = afterRead(READ, bad)
    expect(after).toEqual({ loaded: true, failure: bad })
    expect(listState(after, 3)).toBe('data')
    expect(listState(after, 0)).toBe('empty')
  })
  test('a good read clears the failure', () => {
    expect(afterRead({ loaded: false, failure: bad }, null)).toEqual(READ)
  })
})
