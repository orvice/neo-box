import {
  CloudflarePagesGitBuildConfigSchema,
  CloudflarePagesLatestDeploymentSchema,
  CloudflarePagesProjectSchema,
} from '@/gen/neobox/v1/cloudflare_pb'
import { create } from '@bufbuild/protobuf'
import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { describe, expect, it } from 'vitest'
import {
  actionLabel,
  buildsPaused,
  latestProductionBadge,
  MAX_IMPORT_VARIABLES,
  parseDotenv,
  parsePatterns,
  patternsProblem,
  previewSettingLabel,
  projectSource,
  sameList,
  stageBadge,
  switchLabel,
  syncSummary,
} from './manage'

describe('parseDotenv', () => {
  it('reads plain, exported, commented and quoted lines', () => {
    const { entries, problems } = parseDotenv(
      [
        '# a comment',
        '',
        'API_URL=https://api.example.com',
        'export MODE = prod  # inline comment',
        'QUOTED="a b # not a comment"',
        "SINGLE='x\\ny'",
        'ESCAPED="line1\\nline2"',
        'URL_HASH=https://x.com/#frag',
      ].join('\n')
    )
    expect(problems).toEqual([])
    expect(Object.fromEntries(entries.map((e) => [e.name, e.value]))).toEqual({
      API_URL: 'https://api.example.com',
      MODE: 'prod',
      QUOTED: 'a b # not a comment',
      SINGLE: 'x\\ny',
      ESCAPED: 'line1\nline2',
      URL_HASH: 'https://x.com/#frag',
    })
  })

  it('keeps the last of a repeated name, in its last position', () => {
    const { entries } = parseDotenv('A=1\nB=2\nA=3\r\n')
    expect(entries.map((e) => [e.name, e.value])).toEqual([
      ['B', '2'],
      ['A', '3'],
    ])
  })

  it('reports bad lines with their number and never a value', () => {
    const secret = 'super-secret-value'
    const { entries, problems } = parseDotenv(
      [
        'OK=1',
        'no equals sign',
        `1BAD=${secret}`,
        'EMPTY=',
        `UNTERMINATED="${secret}`,
        `TRAILING="a" ${secret}`,
        `BIG=${'x'.repeat(5 * 1024 + 1)}`,
      ].join('\n')
    )
    expect(entries.map((e) => e.name)).toEqual(['OK'])
    expect(problems.map((p) => p.line)).toEqual([2, 3, 4, 5, 6, 7])
    expect(JSON.stringify(problems)).not.toContain(secret)
    expect(problems[2].message).toMatch(/empty/)
    expect(problems[5].message).toMatch(/5 KB/)
  })

  it('counts bytes, not characters, against the 5 KB limit', () => {
    const emoji = '😀'.repeat(1281) // 4 bytes each
    expect(parseDotenv(`A=${emoji}`).problems).toHaveLength(1)
    expect(parseDotenv(`A=${'😀'.repeat(1280)}`).problems).toHaveLength(0)
  })

  it('has a batch limit the dialog can check', () => {
    expect(MAX_IMPORT_VARIABLES).toBe(100)
  })
})

describe('Git build policy helpers', () => {
  it('parses patterns from lines and commas', () => {
    expect(parsePatterns(' feat/* ,dev\n\nfeat/*\n docs/** ')).toEqual([
      'feat/*',
      'dev',
      'docs/**',
    ])
    expect(parsePatterns('')).toEqual([])
  })

  it('checks patterns', () => {
    expect(patternsProblem('src/*\ndocs/**')).toBeUndefined()
    expect(patternsProblem('a b')).toMatch(/"a b"/)
    expect(patternsProblem('x'.repeat(256))).toMatch(/255/)
    expect(
      patternsProblem(Array.from({ length: 101 }, (_, i) => `p${i}`).join('\n'))
    ).toMatch(/100/)
  })

  it('compares lists and words the switches', () => {
    expect(sameList(['a', 'b'], ['a', 'b'])).toBe(true)
    expect(sameList(['a', 'b'], ['b', 'a'])).toBe(false)
    expect(switchLabel(undefined)).toBe('Cloudflare default')
    expect(switchLabel(true)).toBe('On')
    expect(switchLabel(false)).toBe('Off')
    expect(previewSettingLabel('custom')).toBe('Custom branches')
    expect(previewSettingLabel('')).toBe('Cloudflare default')
  })

  it('sees paused builds only when explicitly off', () => {
    const g = (v?: boolean) =>
      create(CloudflarePagesGitBuildConfigSchema, { deploymentsEnabled: v })
    expect(buildsPaused(g(false))).toBe(true)
    expect(buildsPaused(g(true))).toBe(false)
    expect(buildsPaused(g(undefined))).toBe(false)
    expect(buildsPaused(undefined)).toBe(false)
  })

  it('labels the new logged actions', () => {
    expect(actionLabel({ action: 'update_git_build_config' })).toBe(
      'Changed build triggers'
    )
    expect(actionLabel({ action: 'trigger_deployment' })).toBe(
      'Triggered deployment'
    )
    expect(actionLabel({ action: 'set_env_vars' })).toBe('Imported variables')
    expect(actionLabel({ action: 'sync_env_vars' })).toBe('Synced variables')
  })
})

describe('Pages list', () => {
  it('shows where a project builds from', () => {
    expect(
      projectSource({ sourceType: 'git', gitRepository: 'acme/site' })
    ).toBe('acme/site')
    expect(projectSource({ sourceType: 'git', gitRepository: '' })).toBe('Git')
    expect(
      projectSource({ sourceType: 'direct_upload', gitRepository: '' })
    ).toBe('Direct upload')
  })

  it('badges the latest production deployment', () => {
    const project = (stage: string, status: string) =>
      create(CloudflarePagesProjectSchema, {
        name: 'site',
        latestProductionDeployment: create(
          CloudflarePagesLatestDeploymentSchema,
          {
            stage,
            status,
            createdAt: timestampFromDate(new Date('2026-09-01T00:00:00Z')),
          }
        ),
      })
    expect(latestProductionBadge(project('deploy', 'success'))?.label).toBe(
      'Success'
    )
    expect(latestProductionBadge(project('build', 'failure'))?.label).toBe(
      'Failed · build'
    )
    expect(latestProductionBadge(project('build', 'active'))?.label).toBe(
      'build · active'
    )
    expect(
      latestProductionBadge(create(CloudflarePagesProjectSchema, { name: 'x' }))
    ).toBeUndefined()
    expect(stageBadge('deploy', 'success', true).label).toBe('Skipped')
  })
})

describe('env sync summary', () => {
  it('counts what a sync does', () => {
    expect(
      syncSummary({
        addedNames: ['A'],
        overwrittenNames: ['B', 'C'],
        skippedSecretNames: [],
      })
    ).toBe('1 added · 2 overwritten')
    expect(
      syncSummary({
        addedNames: [],
        overwrittenNames: [],
        skippedSecretNames: ['T'],
      })
    ).toBe('0 added · 0 overwritten · 1 secrets skipped')
  })
})
