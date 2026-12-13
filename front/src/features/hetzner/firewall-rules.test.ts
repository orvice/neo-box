import {
  HetznerFirewallDirection as Dir,
  HetznerFirewallRuleChangeKind as Kind,
  HetznerFirewallRuleSchema,
} from '@/gen/neobox/v1/hetzner_pb'
import { create, type MessageInitShape } from '@bufbuild/protobuf'
import { describe, expect, it } from 'vitest'
import {
  buildRuleChanges,
  checkRuleDraft,
  checkRuleList,
  checkTarget,
  describeRule,
  draftFromRule,
  emptyDraft,
  normalizeCidr,
  ruleFromDraft,
  sameRule,
  splitPeers,
  type RuleDraft,
} from './firewall-rules'

const rule = (init: MessageInitShape<typeof HetznerFirewallRuleSchema>) =>
  create(HetznerFirewallRuleSchema, init)

const ssh = rule({
  direction: Dir.INBOUND,
  protocol: 'tcp',
  port: '22',
  sourceIps: ['10.0.0.0/8'],
  description: 'ssh',
})
const https = rule({
  direction: Dir.INBOUND,
  protocol: 'tcp',
  port: '443',
  sourceIps: ['0.0.0.0/0', '::/0'],
})
const icmp = rule({
  direction: Dir.OUTBOUND,
  protocol: 'icmp',
  destinationIps: ['0.0.0.0/0'],
})

describe('normalizeCidr', () => {
  it('turns bare addresses into host networks', () => {
    expect(normalizeCidr('192.0.2.7')).toBe('192.0.2.7/32')
    expect(normalizeCidr('2001:db8::1')).toBe('2001:db8::1/128')
    expect(normalizeCidr('::ffff:1.2.3.4')).toBeUndefined()
  })

  it('clears host bits and keeps networks', () => {
    expect(normalizeCidr('10.1.2.3/8')).toBe('10.0.0.0/8')
    expect(normalizeCidr('192.0.2.130/25')).toBe('192.0.2.128/25')
    expect(normalizeCidr('0.0.0.0/0')).toBe('0.0.0.0/0')
    expect(normalizeCidr('::/0')).toBe('::/0')
    expect(normalizeCidr('2001:DB8::5/32')).toBe('2001:db8::/32')
    expect(normalizeCidr(' 203.0.113.0/24 ')).toBe('203.0.113.0/24')
  })

  it('refuses what is not an address', () => {
    for (const bad of [
      '',
      'abc',
      '10.0.0',
      '10.0.0.256',
      '10.0.0.0/33',
      '2001:db8::/129',
      '1:2:3',
      '10.0.0.0/',
      '01.2.3.4',
    ]) {
      expect(normalizeCidr(bad), bad).toBeUndefined()
    }
  })
})

describe('checkRuleDraft', () => {
  const ok: RuleDraft = {
    direction: 'inbound',
    protocol: 'tcp',
    port: '8080-8090',
    peers: '192.0.2.7, 10.0.0.0/8',
    description: '',
  }

  it('accepts a good rule', () => {
    expect(checkRuleDraft(ok)).toEqual({})
    expect(checkRuleDraft({ ...ok, port: 'any' })).toEqual({})
    expect(checkRuleDraft({ ...ok, protocol: 'icmp', port: '' })).toEqual({})
  })

  it('checks ports by protocol', () => {
    expect(checkRuleDraft({ ...ok, port: '' }).port).toMatch(/Enter a port/)
    expect(checkRuleDraft({ ...ok, port: '70000' }).port).toMatch(/1 to 65535/)
    expect(checkRuleDraft({ ...ok, port: '90-80' }).port).toMatch(/ascend/)
    expect(checkRuleDraft({ ...ok, port: '0' }).port).toMatch(/1 to 65535/)
    expect(checkRuleDraft({ ...ok, port: 'http' }).port).toMatch(/Use a port/)
    expect(
      checkRuleDraft({ ...ok, protocol: 'icmp', port: '80' }).port
    ).toMatch(/Only tcp and udp/)
  })

  it('needs valid peers, and names them by direction', () => {
    expect(checkRuleDraft({ ...ok, peers: '' }).peers).toMatch(/source/)
    expect(
      checkRuleDraft({ ...ok, direction: 'outbound', peers: '' }).peers
    ).toMatch(/destination/)
    expect(checkRuleDraft({ ...ok, peers: '10.0.0.0/99' }).peers).toMatch(
      /not an IP address/
    )
    const many = Array.from({ length: 101 }, (_, i) => `10.0.${i}.1`).join(' ')
    expect(checkRuleDraft({ ...ok, peers: many }).peers).toMatch(/At most 100/)
  })

  it('rejects an unknown protocol and a long description', () => {
    expect(checkRuleDraft({ ...ok, protocol: 'foo' }).protocol).toBeTruthy()
    expect(
      checkRuleDraft({ ...ok, description: 'x'.repeat(256) }).description
    ).toMatch(/255/)
  })
})

describe('drafts and rules', () => {
  it('round trips a rule through a draft', () => {
    for (const r of [ssh, https, icmp]) {
      expect(sameRule(ruleFromDraft(draftFromRule(r, 0)), r)).toBe(true)
    }
  })

  it('normalises addresses and clears the port of port-less protocols', () => {
    const r = ruleFromDraft({
      direction: 'outbound',
      protocol: 'icmp',
      port: '80',
      peers: '1.1.1.1\n10.1.2.3/8',
      description: ' ping ',
    })
    expect(r.destinationIps).toEqual(['1.1.1.1/32', '10.0.0.0/8'])
    expect(r.sourceIps).toEqual([])
    expect(r.port).toBe('')
    expect(r.description).toBe('ping')
    expect(r.direction).toBe(Dir.OUTBOUND)
  })

  it('splits peers on whitespace and commas', () => {
    expect(splitPeers('a, b\nc  d,,')).toEqual(['a', 'b', 'c', 'd'])
  })

  it('describes a rule in a line', () => {
    expect(describeRule(ssh)).toBe('in tcp 22 from 10.0.0.0/8')
    expect(describeRule(icmp)).toBe('out icmp to 0.0.0.0/0')
  })

  it('treats equivalent addresses as the same rule', () => {
    const loose = rule({ ...ssh, sourceIps: ['10.1.2.3/8'] })
    expect(sameRule(loose, ssh)).toBe(true)
    expect(sameRule(rule({ ...ssh, port: '2222' }), ssh)).toBe(false)
  })
})

describe('buildRuleChanges', () => {
  const original = [ssh, https, icmp]
  const drafts = () => original.map((r, i) => draftFromRule(r, i))

  it('has no changes for untouched drafts', () => {
    expect(buildRuleChanges(original, drafts())).toEqual([])
  })

  it('adds a new rule', () => {
    const d = { ...emptyDraft(), port: '8080', peers: '192.0.2.7' }
    const changes = buildRuleChanges(original, [...drafts(), d])
    expect(changes).toHaveLength(1)
    expect(changes[0].kind).toBe(Kind.ADD)
    expect(changes[0].rule?.sourceIps).toEqual(['192.0.2.7/32'])
    expect(changes[0].expected).toBeUndefined()
  })

  it('updates an edited rule, carrying the loaded rule as expected', () => {
    const ds = drafts()
    ds[1] = { ...ds[1], port: '8443' }
    const changes = buildRuleChanges(original, ds)
    expect(changes).toHaveLength(1)
    expect(changes[0]).toMatchObject({ kind: Kind.UPDATE, index: 1 })
    expect(changes[0].expected).toBe(https)
    expect(changes[0].rule?.port).toBe('8443')
  })

  it('deletes a rule that was removed, by its original index', () => {
    const ds = drafts().filter((d) => d.originalIndex !== 0)
    const changes = buildRuleChanges(original, ds)
    expect(changes).toHaveLength(1)
    expect(changes[0]).toMatchObject({ kind: Kind.DELETE, index: 0 })
    expect(changes[0].expected).toBe(ssh)
  })

  it('combines changes in one request', () => {
    const ds = drafts().filter((d) => d.originalIndex !== 2)
    ds[0] = { ...ds[0], description: 'bastion' }
    ds.push({ ...emptyDraft(), protocol: 'udp', port: '53', peers: '::/0' })
    const kinds = buildRuleChanges(original, ds).map((c) => c.kind)
    expect(kinds).toEqual([Kind.UPDATE, Kind.ADD, Kind.DELETE])
  })

  it('deleting every rule is a valid edit', () => {
    const changes = buildRuleChanges(original, [])
    expect(changes.map((c) => c.index)).toEqual([0, 1, 2])
    expect(checkRuleList(original, [])).toBeUndefined()
  })
})

describe('checkRuleList', () => {
  const original = [ssh]

  it('needs a change', () => {
    expect(checkRuleList(original, [draftFromRule(ssh, 0)])).toBe(
      'No changes to save.'
    )
  })

  it('points at the rule that needs fixing', () => {
    const bad = { ...emptyDraft(), port: 'x', peers: '10.0.0.0/8' }
    expect(checkRuleList(original, [draftFromRule(ssh, 0), bad])).toBe(
      'Rule 2 needs fixing before it can be saved.'
    )
  })

  it('limits the number of rules', () => {
    const many = Array.from({ length: 51 }, () => ({
      ...emptyDraft(),
      port: '80',
      peers: '10.0.0.0/8',
    }))
    expect(checkRuleList([], many)).toMatch(/at most 50/)
  })

  it('accepts a good edit', () => {
    const d = { ...emptyDraft(), port: '80', peers: '10.0.0.0/8' }
    expect(checkRuleList(original, [draftFromRule(ssh, 0), d])).toBeUndefined()
  })
})

describe('checkTarget', () => {
  it('checks servers and selectors', () => {
    expect(checkTarget({ kind: 'server', value: '101' })).toBeUndefined()
    expect(checkTarget({ kind: 'server', value: '' })).toMatch(/Choose/)
    expect(checkTarget({ kind: 'server', value: 'abc' })).toMatch(/valid/)
    expect(checkTarget({ kind: 'selector', value: 'env=prod' })).toBeUndefined()
    expect(checkTarget({ kind: 'selector', value: ' ' })).toMatch(/selector/)
  })
})
