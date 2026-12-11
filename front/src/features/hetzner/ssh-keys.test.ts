import { describe, expect, it } from 'vitest'
import {
  formatSshFingerprint,
  sortedLabelEntries,
  sshPublicKeyPreview,
} from './ssh-keys'

describe('formatSshFingerprint', () => {
  it('returns the fingerprint or a dash', () => {
    expect(formatSshFingerprint('aa:bb:cc')).toBe('aa:bb:cc')
    expect(formatSshFingerprint('')).toBe('—')
  })
})

describe('sshPublicKeyPreview', () => {
  it('truncates long keys for table preview', () => {
    const key = 'ssh-rsa AAAA'.padEnd(80, 'x')
    expect(sshPublicKeyPreview(key, 20)).toBe(`${key.slice(0, 20)}…`)
  })

  it('returns dash when empty', () => {
    expect(sshPublicKeyPreview('')).toBe('—')
  })
})

describe('sortedLabelEntries', () => {
  it('sorts label keys for stable display', () => {
    expect(sortedLabelEntries({ z: '1', a: '2', m: '' })).toEqual([
      ['a', '2'],
      ['m', ''],
      ['z', '1'],
    ])
  })
})