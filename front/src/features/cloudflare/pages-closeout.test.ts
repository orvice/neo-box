import {
  CloudflarePagesRuntimeSchema,
  GetCloudflarePagesProjectResponseSchema,
  PruneCloudflarePagesDeploymentsResponseSchema,
} from '@/gen/neobox/v1/cloudflare_pb'
import { create } from '@bufbuild/protobuf'
import { describe, expect, it } from 'vitest'
import {
  actionLabel,
  buildImageLabel,
  functionsLabel,
  parseCount,
  placementLabel,
  placementModeFor,
  pruneKeepProblem,
  pruneMaxProblem,
  pruneOutcome,
  pruneScanSummary,
  pruneSkipNotes,
  runtimeSwitchPatch,
  usageModelLabel,
  webAnalyticsLabel,
  wranglerLabel,
  WRANGLER_NOTICE,
} from './manage'

describe('project metadata labels', () => {
  it('says what Cloudflare reported, and nothing else', () => {
    const p = create(GetCloudflarePagesProjectResponseSchema, {
      usesFunctions: true,
      buildImageMajorVersion: 3,
      webAnalyticsEnabled: true,
      webAnalyticsTag: 'tag-1',
      wranglerManaged: true,
    })
    expect(functionsLabel(p)).toBe('Enabled')
    expect(buildImageLabel(p)).toBe('v3')
    expect(webAnalyticsLabel(p)).toBe('On · tag-1')
    expect(wranglerLabel(p)).toMatch(/^Managed by a Wrangler config/)

    const bare = create(GetCloudflarePagesProjectResponseSchema)
    expect(functionsLabel(bare)).toBe('Not used')
    expect(buildImageLabel(bare)).toBe('Cloudflare default')
    expect(webAnalyticsLabel(bare)).toBe('Off')
    expect(wranglerLabel(bare)).toBe('Not managed by Wrangler')
  })

  it('warns that Wrangler config can override edits', () => {
    expect(WRANGLER_NOTICE).toMatch(/wrangler/i)
    expect(WRANGLER_NOTICE).toMatch(/overwritten/)
  })
})

describe('runtime labels and switches', () => {
  it('names placement and usage models', () => {
    expect(placementLabel('smart')).toBe('Smart Placement')
    expect(placementLabel('')).toBe('Default placement')
    expect(usageModelLabel('standard')).toBe('Standard')
    expect(usageModelLabel('unbound')).toBe('Unbound (legacy)')
    expect(usageModelLabel('')).toBe('Cloudflare default')
    expect(usageModelLabel('future')).toBe('future')
    expect(placementModeFor(true)).toBe('smart')
    expect(placementModeFor(false)).toBe('off')
  })

  it('sends only the switches that changed', () => {
    const rt = create(CloudflarePagesRuntimeSchema, {
      placementMode: 'smart',
      alwaysUseLatestCompatibilityDate: false,
    })
    expect(
      runtimeSwitchPatch(rt, { alwaysLatest: false, smartPlacement: true })
    ).toEqual({})
    expect(
      runtimeSwitchPatch(rt, { alwaysLatest: true, smartPlacement: true })
    ).toEqual({ alwaysUseLatestCompatibilityDate: true })
    expect(
      runtimeSwitchPatch(rt, { alwaysLatest: false, smartPlacement: false })
    ).toEqual({ placementMode: 'off' })
    // Unset "always latest" reads as off; unset placement as off.
    const bare = create(CloudflarePagesRuntimeSchema)
    expect(
      runtimeSwitchPatch(bare, { alwaysLatest: false, smartPlacement: false })
    ).toEqual({})
    expect(
      runtimeSwitchPatch(bare, { alwaysLatest: true, smartPlacement: true })
    ).toEqual({
      alwaysUseLatestCompatibilityDate: true,
      placementMode: 'smart',
    })
  })
})

describe('prune input checks', () => {
  it('reads whole numbers only', () => {
    expect(parseCount(' 5 ')).toBe(5)
    expect(parseCount('0')).toBe(0)
    expect(parseCount('')).toBeUndefined()
    expect(parseCount('-1')).toBeUndefined()
    expect(parseCount('2.5')).toBeUndefined()
    expect(parseCount('abc')).toBeUndefined()
  })

  it('allows keeping none, and 1 to 50 deletions', () => {
    expect(pruneKeepProblem('0')).toBeUndefined()
    expect(pruneKeepProblem('5')).toBeUndefined()
    expect(pruneKeepProblem('-1')).toBeDefined()
    expect(pruneKeepProblem('')).toBeDefined()
    expect(pruneMaxProblem('1')).toBeUndefined()
    expect(pruneMaxProblem('50')).toBeUndefined()
    expect(pruneMaxProblem('0')).toBeDefined()
    expect(pruneMaxProblem('51')).toMatch(/1 to 50/)
    expect(pruneMaxProblem('x')).toBeDefined()
  })
})

describe('prune wording', () => {
  const plan = create(PruneCloudflarePagesDeploymentsResponseSchema, {
    scannedCount: 125,
    truncated: true,
    skippedLiveCount: 1,
    skippedKeptCount: 5,
    skippedInProgressCount: 1,
    skippedNotMatchingCount: 4,
    skippedOverLimitCount: 30,
  })

  it('lists why deployments stay, and always the live one', () => {
    const notes = pruneSkipNotes(plan)
    expect(notes[0]).toBe('1 live production deployment protected')
    expect(notes).toContain('5 newest deployments kept')
    expect(notes).toContain('1 running build skipped')
    expect(notes.join('|')).toMatch(/30 more over the limit/)
    expect(
      pruneSkipNotes(create(PruneCloudflarePagesDeploymentsResponseSchema))
    ).toEqual([])
  })

  it('says when older deployments were not checked', () => {
    expect(pruneScanSummary(plan)).toMatch(
      /newest 125 deployments.*not checked/
    )
    expect(
      pruneScanSummary(
        create(PruneCloudflarePagesDeploymentsResponseSchema, {
          scannedCount: 1,
        })
      )
    ).toBe('Looked at the newest 1 deployment.')
  })

  it('reports deleted and failed counts', () => {
    const base = { applied: true, deletedIds: ['a', 'b'], failures: [] }
    expect(pruneOutcome(base)).toEqual({
      kind: 'success',
      message: '2 deployments deleted',
    })
    expect(pruneOutcome({ ...base, deletedIds: ['a'] }).message).toBe(
      '1 deployment deleted'
    )
    expect(
      pruneOutcome({
        ...base,
        failures: [{ id: 'x', shortId: 'x', error: 'no' }] as never,
      })
    ).toEqual({
      kind: 'warning',
      message: '2 deployments deleted, 1 could not be deleted',
    })
    expect(
      pruneOutcome({ applied: false, deletedIds: [], failures: [] }).kind
    ).toBe('info')
  })

  it('labels the prune in the operation log', () => {
    expect(actionLabel({ action: 'prune_deployments' })).toBe(
      'Pruned deployments'
    )
  })
})
