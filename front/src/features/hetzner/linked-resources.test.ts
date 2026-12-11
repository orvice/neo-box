import { describe, expect, it } from 'vitest'
import {
  linkedResourceNamesById,
  resolveLinkedResourceLabel,
} from './linked-resources'

describe('resolveLinkedResourceLabel', () => {
  const names = linkedResourceNamesById([
    { id: '7', name: 'app-1' },
    { id: '55', name: 'private-a' },
  ])

  it('returns the cached name for a known id', () => {
    expect(resolveLinkedResourceLabel('7', names)).toBe('app-1')
  })

  it('falls back to the id while names are loading or missing', () => {
    expect(resolveLinkedResourceLabel('999', names)).toBe('999')
    expect(resolveLinkedResourceLabel('7', new Map())).toBe('7')
  })
})