import { describe, expect, test } from 'vitest'
import { fill } from './fill'

describe('fill', () => {
  test('writes a value as it is, whatever characters it holds', () => {
    for (const value of ['Ca$$h Money', 'Show $& Co', 'Win $\' Lose', 'a$`b', '$1 and $<x>']) {
      expect(fill('releases for {title}', { title: value })).toBe(`releases for ${value}`)
    }
  })

  test('fills every placeholder it has a value for', () => {
    expect(fill('{shown} of {total}', { shown: '3', total: '$$' })).toBe('3 of $$')
    expect(fill('{n} and {n}', { n: 2 })).toBe('2 and 2')
  })

  test('does not read a placeholder in a value as another placeholder', () => {
    expect(fill('{a} {b}', { a: '{b}', b: 'x' })).toBe('{b} x')
  })

  test('leaves a placeholder it has no value for as it is', () => {
    expect(fill('{name} saved: {error}', { name: 'one' })).toBe('one saved: {error}')
    expect(fill('{toString}', {})).toBe('{toString}')
  })

  test('writes a number as it is given', () => {
    expect(fill('{n} left', { n: 0 })).toBe('0 left')
    expect(fill('{n} left', { n: 1234.5 })).toBe('1234.5 left')
  })
})
