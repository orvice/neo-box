import {
  HetznerOperationResultSchema,
  HetznerSnapshotPolicySchema,
  HetznerOperationStatus,
  HetznerServerPowerAction as P,
} from '@/gen/neobox/v1/hetzner_pb'
import { create } from '@bufbuild/protobuf'
import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { describe, expect, it } from 'vitest'
import {
  actionLabel,
  checkCronExpr,
  checkLabelsText,
  checkRetention,
  checkServerName,
  checkSshKeyName,
  checkSshPublicKey,
  checkVolumeResize,
  formatLabels,
  formatUTC,
  parseLabels,
  policyRunSummary,
  policyScheduleSummary,
  powerActionIsForced,
  powerActionNeedsConfirm,
  powerActionsFor,
  resultNotice,
  stateSummary,
  statusStyle,
  volumeResizeCostHint,
} from './manage'

describe('power actions', () => {
  it('offers the actions that fit the status', () => {
    expect(powerActionsFor('running')).toEqual([
      P.SHUTDOWN,
      P.REBOOT,
      P.POWER_OFF,
      P.RESET,
    ])
    expect(powerActionsFor('off')).toEqual([P.POWER_ON])
    expect(powerActionsFor('starting')).toEqual([])
    expect(powerActionsFor('')).toEqual([])
  })

  it('confirms everything that interrupts a running server', () => {
    expect(powerActionNeedsConfirm(P.POWER_ON)).toBe(false)
    for (const a of [P.SHUTDOWN, P.REBOOT, P.POWER_OFF, P.RESET]) {
      expect(powerActionNeedsConfirm(a)).toBe(true)
    }
    expect(powerActionIsForced(P.POWER_OFF)).toBe(true)
    expect(powerActionIsForced(P.RESET)).toBe(true)
    expect(powerActionIsForced(P.SHUTDOWN)).toBe(false)
  })
})

describe('server name and labels', () => {
  it('checks the hostname rules', () => {
    expect(checkServerName('web-01')).toBeUndefined()
    expect(checkServerName('a.b.c')).toBeUndefined()
    expect(checkServerName('  ')).toMatch(/Enter a name/)
    expect(checkServerName('-web')).toMatch(/hostname/)
    expect(checkServerName('web_01')).toMatch(/hostname/)
    expect(checkServerName('a'.repeat(64))).toMatch(/hostname/)
  })

  it('parses labels one per line or comma separated', () => {
    expect(parseLabels('env=prod\nteam = core, solo')).toEqual({
      ok: true,
      labels: { env: 'prod', team: 'core', solo: '' },
    })
    expect(parseLabels('')).toEqual({ ok: true, labels: {} })
  })

  it('refuses bad, reserved and repeated labels', () => {
    expect(parseLabels('bad key=x')).toMatchObject({ ok: false })
    expect(parseLabels('a=b c')).toMatchObject({ ok: false })
    expect(parseLabels('a='.concat('x'.repeat(64)))).toMatchObject({
      ok: false,
    })
    expect(parseLabels('neobox/scheduled-snapshot=true')).toMatchObject({
      ok: false,
      error: expect.stringContaining('reserved'),
    })
    expect(parseLabels('a=1\na=2')).toMatchObject({
      ok: false,
      error: expect.stringContaining('twice'),
    })
    expect(checkLabelsText('a=1')).toBeUndefined()
    expect(checkLabelsText('=x')).toMatch(/Invalid label key/)
  })

  it('formats labels so that parsing them returns the same labels', () => {
    const labels = { team: 'core', env: 'prod', flag: '' }
    const text = formatLabels(labels)
    expect(text).toBe('env=prod\nflag\nteam=core')
    expect(parseLabels(text)).toEqual({ ok: true, labels })
  })
})

describe('SSH keys', () => {
  const key =
    'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl user@example'

  it('accepts a public key', () => {
    expect(checkSshPublicKey(key)).toBeUndefined()
    expect(checkSshPublicKey(`  ${key}  `)).toBeUndefined()
  })

  it('refuses other input', () => {
    expect(checkSshPublicKey('')).toMatch(/Paste/)
    expect(
      checkSshPublicKey('-----BEGIN OPENSSH PRIVATE KEY-----\nabc')
    ).toMatch(/private key/)
    expect(checkSshPublicKey(`${key}\n${key}`)).toMatch(/one line/)
    expect(checkSshPublicKey('hello world')).toMatch(/Not an OpenSSH/)
    expect(checkSshPublicKey('ssh-ed25519 AAAA')).toMatch(/incomplete/)
  })

  it('checks the name', () => {
    expect(checkSshKeyName('laptop')).toBeUndefined()
    expect(checkSshKeyName(' ')).toMatch(/Enter a name/)
    expect(checkSshKeyName('x'.repeat(256))).toMatch(/255/)
  })
})

describe('volume resize', () => {
  it('only lets a volume grow, within the limit', () => {
    expect(checkVolumeResize(10, '50')).toBeUndefined()
    expect(checkVolumeResize(10, '')).toMatch(/Enter/)
    expect(checkVolumeResize(10, '1.5')).toMatch(/whole number/)
    expect(checkVolumeResize(10, '-5')).toMatch(/whole number/)
    expect(checkVolumeResize(10, '10')).toMatch(/only grow/)
    expect(checkVolumeResize(10, '5')).toMatch(/only grow/)
    expect(checkVolumeResize(10, '10241')).toMatch(/largest/)
    expect(checkVolumeResize(10, '10240')).toBeUndefined()
  })

  it('estimates the added monthly cost from the current price', () => {
    // €0.44 for 10 GB is €0.044 per GB.
    expect(volumeResizeCostHint(10, 0.44, 110)).toBe(
      'About €4.40 more per month (€4.84 in all, net). A resize cannot be undone.'
    )
    expect(volumeResizeCostHint(10, 0, 20)).toBe('')
    expect(volumeResizeCostHint(10, 0.44, 10)).toBe('')
  })
})

describe('snapshot policy', () => {
  it('checks the schedule', () => {
    expect(checkCronExpr('0 3 * * *')).toBeUndefined()
    expect(checkCronExpr('@daily')).toBeUndefined()
    expect(checkCronExpr('CRON_TZ=Europe/Berlin 30 2 * * 1')).toBeUndefined()
    expect(checkCronExpr('')).toMatch(/Enter a schedule/)
    expect(checkCronExpr('@sometimes')).toMatch(/Unknown/)
    expect(checkCronExpr('0 3 * *')).toMatch(/five fields/)
    expect(checkCronExpr('0 3 * * $')).toMatch(/characters/)
    expect(checkCronExpr('* * * * *')).toMatch(/at most one per hour/)
    expect(checkCronExpr('*/15 * * * *')).toMatch(/at most one per hour/)
  })

  it('checks the retention', () => {
    expect(checkRetention('7')).toBeUndefined()
    expect(checkRetention('50')).toBeUndefined()
    expect(checkRetention('0')).toMatch(/between 1 and 50/)
    expect(checkRetention('51')).toMatch(/between 1 and 50/)
    expect(checkRetention('abc')).toMatch(/Enter a number/)
  })

  it('words the last run', () => {
    expect(policyRunSummary('', '')).toEqual({
      label: 'Not run yet',
      tone: 'muted',
    })
    expect(policyRunSummary('succeeded', '')).toMatchObject({ tone: 'success' })
    expect(policyRunSummary('failed', 'read-only token')).toEqual({
      label: 'Last run failed: read-only token',
      tone: 'danger',
    })
  })
})

describe('operation log wording', () => {
  it('labels every status, and explains the uncertain ones', () => {
    expect(statusStyle[HetznerOperationStatus.SUCCEEDED].label).toBe(
      'Succeeded'
    )
    expect(statusStyle[HetznerOperationStatus.FAILED].label).toBe('Failed')
    const unknown = statusStyle[HetznerOperationStatus.UNKNOWN]
    expect(unknown.label).toBe('Result unknown')
    expect(unknown.hint).toMatch(/not sent again/)
    expect(statusStyle[HetznerOperationStatus.PENDING].hint).toBeTruthy()
  })

  it('words actions, with a fallback for new ones', () => {
    expect(actionLabel('power_off')).toBe('Power off')
    expect(actionLabel('scheduled_snapshot')).toBe('Scheduled snapshot')
    expect(actionLabel('change_something')).toBe('Change something')
    expect(actionLabel('')).toBe('—')
  })

  it('summarises a state without empty values', () => {
    expect(stateSummary({ status: 'off', rule_count: '3', labels: '' })).toBe(
      'rule count: 3; status: off'
    )
    expect(stateSummary({})).toBe('')
  })

  it('tells the outcome of a write', () => {
    const done = (init: object) => create(HetznerOperationResultSchema, init)
    expect(
      resultNotice(done({ completed: true }), 'Server powered off.')
    ).toEqual({ tone: 'success', message: 'Server powered off.' })
    expect(
      resultNotice(done({ noChange: true, completed: true }), 'x').tone
    ).toBe('info')
    const waiting = resultNotice(done({ completed: false }), 'x')
    expect(waiting.tone).toBe('warning')
    expect(waiting.message).toMatch(/Operations tab/)
  })
})

describe('formatUTC and policy schedule', () => {
  it('prints log times in UTC', () => {
    expect(formatUTC(timestampFromDate(new Date('2026-06-01T03:04:05Z')))).toBe(
      '2026-06-01 03:04:05 UTC'
    )
    expect(formatUTC(undefined)).toBe('-')
  })

  it('summarises a schedule, paused or not', () => {
    const base = { cronExpr: '0 3 * * *', retentionCount: 7 }
    expect(
      policyScheduleSummary(
        create(HetznerSnapshotPolicySchema, { ...base, enabled: false })
      )
    ).toBe('0 3 * * * · keep 7 · paused')
    expect(
      policyScheduleSummary(
        create(HetznerSnapshotPolicySchema, { ...base, enabled: true })
      )
    ).toBe('0 3 * * * · keep 7 · not scheduled')
  })
})
