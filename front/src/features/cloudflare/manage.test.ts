import {
  CloudflarePagesBindingSchema,
  CloudflarePagesDeploymentSchema,
  CloudflarePagesDomainSchema,
  CloudflarePagesLogLineSchema,
  CloudflarePagesStageSchema,
  CloudflareResourceOperationSchema,
  CloudflareTunnelRecordResultSchema,
  CloudflareWorkerDeploymentSchema,
} from '@/gen/neobox/v1/cloudflare_pb'
import { create } from '@bufbuild/protobuf'
import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { describe, expect, it } from 'vitest'
import { CloudflareTunnelRecordStatus as RecordStatus } from '@/api/cloudflare'
import {
  actionDetail,
  actionLabel,
  bindingNameProblem,
  branchProblem,
  buildLogText,
  canRetryDomainValidation,
  canRollbackTo,
  changeOutcome,
  compatibilityDateProblem,
  compatibilityFlagsProblem,
  cronProblem,
  deploymentStatus,
  deploymentSucceeded,
  domainDiagnosis,
  domainProblem,
  domainStatus,
  failedStage,
  groupBindings,
  nameConfirmed,
  pagesRecordOutcome,
  parseFlags,
  projectNameProblem,
  routeProblem,
  sameFlags,
  secretValueProblem,
  servedVersions,
  stageDuration,
  stageLabel,
  stageStatus,
  stateSummary,
  workersDevUrl,
} from './manage'

describe('input checks', () => {
  it('checks custom domains', () => {
    expect(domainProblem('app.example.com')).toBeUndefined()
    expect(domainProblem(' App.Example.com ')).toBeUndefined()
    expect(domainProblem('')).toBeTruthy()
    expect(domainProblem('*.example.com')).toMatch(/wildcard/)
    expect(domainProblem('localhost')).toBeTruthy()
    expect(domainProblem('https://app.example.com')).toBeTruthy()
  })

  it('checks route patterns', () => {
    expect(routeProblem('example.com/*')).toBeUndefined()
    expect(routeProblem('*.example.com/api/*')).toBeUndefined()
    expect(routeProblem('')).toBeTruthy()
    expect(routeProblem('example.com')).toMatch(/path/)
    expect(routeProblem('https://example.com/*')).toMatch(/scheme/)
    expect(routeProblem('example.com:8080/*')).toMatch(/port/)
    expect(routeProblem('a b.com/*')).toBeTruthy()
    expect(routeProblem('*/*')).toBeTruthy()
    expect(routeProblem('com/*')).toBeTruthy()
  })

  it('checks cron triggers', () => {
    expect(cronProblem('*/15 * * * *')).toBeUndefined()
    expect(cronProblem('0 9 * * MON-FRI')).toBeUndefined()
    expect(cronProblem('* * * *')).toMatch(/five/)
    expect(cronProblem('* * * * * *')).toMatch(/five/)
    expect(cronProblem('* * * * $')).toMatch(/\$/)
  })

  it('checks binding names and secret values', () => {
    expect(bindingNameProblem('API_KEY')).toBeUndefined()
    expect(bindingNameProblem('')).toBeTruthy()
    expect(bindingNameProblem('1KEY')).toBeTruthy()
    expect(bindingNameProblem('my-key')).toBeTruthy()
    expect(secretValueProblem('x')).toBeUndefined()
    expect(secretValueProblem('')).toBeTruthy()
    expect(secretValueProblem('x'.repeat(5 * 1024))).toBeUndefined()
    expect(secretValueProblem('x'.repeat(5 * 1024 + 1))).toBeTruthy()
    // The limit is in bytes, not characters.
    expect(secretValueProblem('é'.repeat(3000))).toBeTruthy()
  })

  it('checks project names and branches', () => {
    expect(projectNameProblem('my-site')).toBeUndefined()
    expect(projectNameProblem('My-Site')).toBeTruthy()
    expect(projectNameProblem('-site')).toBeTruthy()
    expect(projectNameProblem('a'.repeat(59))).toBeTruthy()
    expect(branchProblem('main')).toBeUndefined()
    expect(branchProblem('release/1.0')).toBeUndefined()
    expect(branchProblem('')).toBeTruthy()
    expect(branchProblem('has space')).toBeTruthy()
  })

  it('matches a typed name exactly, ignoring outer spaces', () => {
    expect(nameConfirmed(' my-worker ', 'my-worker')).toBe(true)
    expect(nameConfirmed('My-Worker', 'my-worker')).toBe(false)
    expect(nameConfirmed('', 'my-worker')).toBe(false)
  })
})

describe('Workers', () => {
  it('builds the workers.dev address', () => {
    expect(workersDevUrl('api', 'me')).toBe('https://api.me.workers.dev')
    expect(workersDevUrl('api', '')).toBeUndefined()
  })

  it('reads the serving versions from the newest deployment', () => {
    const served = servedVersions([
      create(CloudflareWorkerDeploymentSchema, {
        id: 'd2',
        versions: [
          { versionId: 'v2', percentage: 90 },
          { versionId: 'v1', percentage: 10 },
        ],
      }),
      create(CloudflareWorkerDeploymentSchema, {
        id: 'd1',
        versions: [{ versionId: 'v1', percentage: 100 }],
      }),
    ])
    expect(served.get('v2')).toBe(90)
    expect(served.get('v1')).toBe(10)
    expect(canRollbackTo('v1', served)).toBe(true)
    expect(canRollbackTo('v3', served)).toBe(true)
    expect(canRollbackTo('v2', new Map([['v2', 100]]))).toBe(false)
    expect(servedVersions([]).size).toBe(0)
  })
})

describe('Pages deployments', () => {
  const d = (over: object) =>
    create(CloudflarePagesDeploymentSchema, { id: 'x', ...over })

  it('reads the status', () => {
    expect(
      deploymentStatus(d({ stage: 'deploy', stageStatus: 'success' })).label
    ).toBe('Success')
    expect(
      deploymentStatus(d({ stage: 'build', stageStatus: 'failure' })).label
    ).toBe('Failed · build')
    expect(
      deploymentStatus(d({ stage: 'build', stageStatus: 'active' })).label
    ).toBe('build · active')
    expect(deploymentStatus(d({ isSkipped: true })).label).toBe('Skipped')
    expect(deploymentStatus(d({ stageStatus: 'canceled' })).label).toBe(
      'Canceled'
    )
    expect(deploymentStatus(d({})).label).toBe('Pending')
  })

  it('knows which deployments went live', () => {
    expect(
      deploymentSucceeded(d({ stage: 'deploy', stageStatus: 'success' }))
    ).toBe(true)
    expect(
      deploymentSucceeded(d({ stage: 'build', stageStatus: 'success' }))
    ).toBe(false)
    expect(
      deploymentSucceeded(d({ stage: 'deploy', stageStatus: 'failure' }))
    ).toBe(false)
  })
})

describe('the operation log', () => {
  const op = (over: object) =>
    create(CloudflareResourceOperationSchema, { id: 'o', ...over })

  it('words actions, keeping unknown ones readable', () => {
    expect(actionLabel({ action: 'attach_domain' })).toBe('Attached domain')
    expect(actionLabel({ action: 'do_something_new' })).toBe('do something new')
  })

  it('says what a workers.dev change did', () => {
    expect(
      actionDetail(op({ action: 'set_workers_dev', after: { enabled: true } }))
    ).toBe('enabled')
    expect(
      actionDetail(
        op({ action: 'set_workers_dev', requested: { enabled: false } })
      )
    ).toBe('disabled')
    expect(actionDetail(op({ action: 'add_route' }))).toBe('')
  })

  it('flattens states', () => {
    expect(stateSummary(undefined)).toBe('')
    expect(stateSummary({ hostname: 'a.com', zone: 'a.com' })).toBe(
      'hostname: a.com · zone: a.com'
    )
    expect(stateSummary({ crons: [] })).toBe('crons: none')
    expect(stateSummary({ crons: ['* * * * *', '0 0 * * *'] })).toBe(
      'crons: * * * * *, 0 0 * * *'
    )
    expect(
      stateSummary({ versions: [{ version_id: 'v1', percentage: 100 }] })
    ).toBe('versions: version_id=v1, percentage=100')
    expect(stateSummary({ replaces: false, note: '' })).toBe(
      'replaces: false · note: -'
    )
  })
})

describe('outcomes', () => {
  it('reports a change, or that nothing needed changing', () => {
    expect(
      changeOutcome('Done', { changed: true, operationLogError: '' })
    ).toEqual({
      kind: 'success',
      title: 'Done',
      warning: undefined,
    })
    expect(
      changeOutcome('Done', { changed: false, operationLogError: '' }).kind
    ).toBe('info')
    expect(
      changeOutcome('Done', { changed: true, operationLogError: 'no log' })
        .warning
    ).toBe('no log')
  })

  it('tells how the CNAME for a Pages domain went', () => {
    const r = (status: RecordStatus, message = '') =>
      create(CloudflareTunnelRecordResultSchema, { status, message })
    expect(pagesRecordOutcome(undefined).tone).toBe('none')
    expect(pagesRecordOutcome(r(RecordStatus.CREATED)).message).toMatch(
      /project/
    )
    expect(pagesRecordOutcome(r(RecordStatus.EXISTS)).tone).toBe('success')
    const conflict = pagesRecordOutcome(
      r(RecordStatus.CONFLICT, 'A record exists')
    )
    expect(conflict).toEqual({ tone: 'warning', message: 'A record exists' })
  })
})

describe('email routing log wording', () => {
  it('words the Email Routing actions', () => {
    expect(actionLabel({ action: 'enable_routing' })).toBe(
      'Enabled Email Routing'
    )
    expect(actionLabel({ action: 'create_rule' })).toBe('Added routing rule')
    expect(actionLabel({ action: 'disable_rule' })).toBe(
      'Disabled routing rule'
    )
    expect(actionLabel({ action: 'set_catch_all' })).toBe('Changed catch-all')
    expect(actionLabel({ action: 'delete_address' })).toBe(
      'Deleted destination address'
    )
  })
})

describe('zone rules log wording', () => {
  it('words the Zone Rules HTTP rule actions distinctly from Email Routing', () => {
    expect(actionLabel({ action: 'create_http_rule' })).toBe('Added HTTP rule')
    expect(actionLabel({ action: 'update_http_rule' })).toBe(
      'Changed HTTP rule'
    )
    expect(actionLabel({ action: 'enable_http_rule' })).toBe(
      'Enabled HTTP rule'
    )
    expect(actionLabel({ action: 'disable_http_rule' })).toBe(
      'Disabled HTTP rule'
    )
    expect(actionLabel({ action: 'delete_http_rule' })).toBe(
      'Deleted HTTP rule'
    )
    expect(actionLabel({ action: 'reorder_http_rules' })).toBe(
      'Reordered HTTP rules'
    )
  })
})

describe('Pages log wording', () => {
  it('words the new Pages actions', () => {
    expect(actionLabel({ action: 'purge_build_cache' })).toBe(
      'Purged build cache'
    )
    expect(actionLabel({ action: 'retry_domain_validation' })).toBe(
      'Retried domain validation'
    )
    expect(actionLabel({ action: 'update_runtime_config' })).toBe(
      'Changed runtime settings'
    )
  })

  it('tells that a Pages domain CNAME was deleted', () => {
    const r = create(CloudflareTunnelRecordResultSchema, {
      status: RecordStatus.DELETED,
    })
    expect(pagesRecordOutcome(r)).toEqual({
      tone: 'success',
      message: 'The CNAME to the project was deleted.',
    })
    const kept = create(CloudflareTunnelRecordResultSchema, {
      status: RecordStatus.KEPT,
      message: 'left alone',
    })
    expect(pagesRecordOutcome(kept)).toEqual({
      tone: 'warning',
      message: 'left alone',
    })
  })
})

describe('Pages deployment stages and build logs', () => {
  const at = (s: number, ms = 0) => timestampFromDate(new Date(s * 1000 + ms))
  const stage = (over: object) =>
    create(CloudflarePagesStageSchema, { name: 'build', ...over })

  it('words stages and their status', () => {
    expect(stageLabel('clone_repo')).toBe('Clone repository')
    expect(stageLabel('some_new_stage')).toBe('some new stage')
    expect(stageStatus(stage({ status: 'success' })).label).toBe('Success')
    expect(stageStatus(stage({ status: 'failure' })).label).toBe('Failed')
    expect(stageStatus(stage({ status: 'active' })).label).toBe('Running')
    expect(stageStatus(stage({ status: 'idle' })).label).toBe('Not started')
    expect(stageStatus(stage({ status: 'weird' })).label).toBe('weird')
  })

  it('measures how long a stage took', () => {
    expect(stageDuration(stage({}))).toBe('-')
    expect(stageDuration(stage({ startedAt: at(10) }))).toBe('-')
    expect(
      stageDuration(stage({ startedAt: at(10), endedAt: at(10, 250) }))
    ).toBe('250ms')
    expect(stageDuration(stage({ startedAt: at(10), endedAt: at(22) }))).toBe(
      '12s'
    )
    expect(stageDuration(stage({ startedAt: at(0), endedAt: at(65) }))).toBe(
      '1m 05s'
    )
    expect(stageDuration(stage({ startedAt: at(10), endedAt: at(5) }))).toBe(
      '-'
    )
  })

  it('finds the failed stage', () => {
    const ok = stage({ name: 'clone_repo', status: 'success' })
    const bad = stage({ name: 'build', status: 'failure' })
    expect(failedStage([ok, bad])?.name).toBe('build')
    expect(failedStage([ok])).toBeUndefined()
    expect(failedStage([])).toBeUndefined()
  })

  it('renders the build log as text, with times when known', () => {
    const line = (text: string, time?: ReturnType<typeof at>) =>
      create(CloudflarePagesLogLineSchema, { text, time })
    expect(buildLogText([])).toBe('')
    expect(
      buildLogText([
        line('Cloning', at(1_800_000_000, 5)),
        line('no time here'),
      ])
    ).toBe('08:00:00.005  Cloning\nno time here')
  })
})

describe('Pages domain diagnostics', () => {
  const dom = (over: object) =>
    create(CloudflarePagesDomainSchema, { name: 'www.example.com', ...over })

  it('offers a retry for a domain that is not active', () => {
    expect(canRetryDomainValidation(dom({ status: 'active' }))).toBe(false)
    expect(canRetryDomainValidation(dom({ status: 'pending' }))).toBe(true)
    expect(canRetryDomainValidation(dom({ status: 'error' }))).toBe(true)
    expect(canRetryDomainValidation(dom({ status: '' }))).toBe(true)
  })

  it('colours the domain status', () => {
    expect(domainStatus(dom({ status: 'active' })).label).toBe('active')
    expect(domainStatus(dom({ status: 'active' })).className).toMatch(/success/)
    expect(domainStatus(dom({ status: 'error' })).className).toMatch(/danger/)
    expect(domainStatus(dom({ status: 'pending' })).className).toMatch(
      /warning/
    )
    expect(domainStatus(dom({ status: '' })).label).toBe('unknown')
  })

  it('explains why a domain is not active, and what to add to DNS', () => {
    expect(domainDiagnosis(dom({ status: 'active' }))).toEqual({ lines: [] })
    const d = dom({
      status: 'pending',
      validation: {
        status: 'pending',
        method: 'txt',
        txtName: '_acme-challenge.www.example.com',
        txtValue: 'token-abc',
        errorMessage: 'waiting for the TXT record',
      },
      verification: { status: 'pending', errorMessage: 'CNAME not found' },
    })
    expect(domainDiagnosis(d)).toEqual({
      lines: [
        'Verification: CNAME not found',
        'Certificate: waiting for the TXT record',
      ],
      txt: { name: '_acme-challenge.www.example.com', value: 'token-abc' },
    })
    // Without error messages the statuses are all there is to say.
    const quiet = dom({
      status: 'pending',
      validation: { status: 'initializing', method: 'http' },
      verification: { status: 'pending' },
    })
    expect(domainDiagnosis(quiet)).toEqual({
      lines: [
        'Verification pending',
        'Certificate validation initializing (http)',
      ],
    })
    expect(domainDiagnosis(dom({ status: 'pending' }))).toEqual({ lines: [] })
  })
})

describe('Pages runtime and bindings', () => {
  it('groups bindings by kind', () => {
    const b = (name: string, type: string) =>
      create(CloudflarePagesBindingSchema, { name, type })
    expect(groupBindings([])).toEqual([])
    expect(
      groupBindings([
        b('CACHE', 'kv_namespace'),
        b('SESSIONS', 'kv_namespace'),
        b('DB', 'd1'),
        b('X', 'brand_new'),
      ])
    ).toEqual([
      {
        type: 'kv_namespace',
        label: 'KV namespace',
        names: ['CACHE', 'SESSIONS'],
      },
      { type: 'd1', label: 'D1 database', names: ['DB'] },
      { type: 'brand_new', label: 'brand new', names: ['X'] },
    ])
  })

  it('checks the compatibility date', () => {
    expect(compatibilityDateProblem('2026-01-31')).toBeUndefined()
    expect(compatibilityDateProblem(' 2026-01-31 ')).toBeUndefined()
    expect(compatibilityDateProblem('')).toBeUndefined()
    expect(compatibilityDateProblem('2026-02-30')).toMatch(/calendar/)
    expect(compatibilityDateProblem('2026-13-01')).toBeTruthy()
    expect(compatibilityDateProblem('31/01/2026')).toMatch(/2026-01-31/)
    expect(compatibilityDateProblem('tomorrow')).toBeTruthy()
  })

  it('parses and checks compatibility flags', () => {
    expect(parseFlags('')).toEqual([])
    expect(parseFlags(' nodejs_compat,nodejs_als  nodejs_compat\n x ')).toEqual(
      ['nodejs_compat', 'nodejs_als', 'x']
    )
    expect(
      compatibilityFlagsProblem('nodejs_compat, nodejs_als')
    ).toBeUndefined()
    expect(compatibilityFlagsProblem('')).toBeUndefined()
    expect(compatibilityFlagsProblem('Bad-Flag')).toMatch(/Bad-Flag/)
    expect(compatibilityFlagsProblem('1abc')).toBeTruthy()
    expect(
      compatibilityFlagsProblem(
        Array.from(
          { length: 65 },
          (_, i) =>
            `f_${String.fromCharCode(97 + (i % 26))}${String.fromCharCode(97 + Math.floor(i / 26))}`
        ).join(' ')
      )
    ).toMatch(/64/)
  })

  it('compares flag lists', () => {
    expect(sameFlags(['a', 'b'], ['a', 'b'])).toBe(true)
    expect(sameFlags(['a', 'b'], ['b', 'a'])).toBe(false)
    expect(sameFlags([], ['a'])).toBe(false)
  })
})
