import { describe, expect, it } from 'vitest'
import { HetznerImageType } from '@/gen/neobox/v1/hetzner_pb'
import {
  formatGiB,
  formatSizeGb,
  imageTitle,
  imageTypeLabel,
  sourceServerSummary,
  volumeAttachmentSummary,
  volumeDeviceSummary,
  volumeMonthlyCostLabel,
} from './storage'

describe('formatSizeGb', () => {
  it('formats whole gibibytes for volumes', () => {
    expect(formatSizeGb(100n)).toBe('100 GB')
    expect(formatSizeGb(10)).toBe('10 GB')
  })
})

describe('volumeAttachmentSummary', () => {
  it('marks an empty server id as unattached', () => {
    expect(volumeAttachmentSummary('', '')).toEqual({
      label: 'Unattached',
      unattached: true,
    })
  })

  it('prefers the server name when attached', () => {
    expect(volumeAttachmentSummary('srv-1', 'web-01')).toEqual({
      label: 'web-01',
      unattached: false,
    })
  })

  it('falls back to the server id', () => {
    expect(volumeAttachmentSummary('srv-1', '')).toEqual({
      label: 'srv-1',
      unattached: false,
    })
  })
})

describe('volumeDeviceSummary', () => {
  it('joins linux device and filesystem format', () => {
    expect(volumeDeviceSummary('/dev/disk/by-id/...', 'ext4')).toBe(
      '/dev/disk/by-id/... · ext4'
    )
  })

  it('returns a dash when both are empty', () => {
    expect(volumeDeviceSummary('', '')).toBe('—')
  })
})

describe('volumeMonthlyCostLabel', () => {
  it('shows EUR when pricing is present', () => {
    expect(volumeMonthlyCostLabel(4.8)).toBe('€4.80')
  })

  it('shows an em dash when estimate is zero', () => {
    expect(volumeMonthlyCostLabel(0)).toBe('—')
  })
})

describe('imageTypeLabel', () => {
  it('labels user-owned image kinds', () => {
    expect(imageTypeLabel(HetznerImageType.SNAPSHOT)).toBe('Snapshot')
    expect(imageTypeLabel(HetznerImageType.BACKUP)).toBe('Backup')
    expect(imageTypeLabel(HetznerImageType.UNSPECIFIED)).toBe('—')
  })
})

describe('imageTitle', () => {
  it('prefers name over description', () => {
    expect(imageTitle('snap-1', 'nightly')).toBe('snap-1')
  })

  it('falls back to description then dash', () => {
    expect(imageTitle('', 'nightly')).toBe('nightly')
    expect(imageTitle('', '')).toBe('—')
  })
})

describe('formatGiB', () => {
  it('formats compressed image size', () => {
    expect(formatGiB(12.5)).toBe('12.5 GiB')
  })
})

describe('sourceServerSummary', () => {
  it('returns dash when there is no source server', () => {
    expect(sourceServerSummary('', '')).toBe('—')
  })

  it('prefers the source server name', () => {
    expect(sourceServerSummary('srv-2', 'db-01')).toBe('db-01')
  })
})