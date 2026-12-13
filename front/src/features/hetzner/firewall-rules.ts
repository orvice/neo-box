import {
  HetznerFirewallDirection,
  HetznerFirewallRuleChangeKind,
  HetznerFirewallRuleChangeSchema,
  HetznerFirewallRuleSchema,
  type HetznerFirewallRule,
  type HetznerFirewallRuleChange,
} from '@/gen/neobox/v1/hetzner_pb'
import { create } from '@bufbuild/protobuf'

export const MAX_FIREWALL_RULES = 50

export const PROTOCOLS = ['tcp', 'udp', 'icmp', 'esp', 'gre'] as const

/** A rule as it is edited: addresses and ports are plain text. */
export type RuleDraft = {
  /** Position in the rule list that was loaded; unset for a new rule. */
  originalIndex?: number
  direction: 'inbound' | 'outbound'
  protocol: string
  port: string
  /** Source (inbound) or destination (outbound) addresses, one per line. */
  peers: string
  description: string
}

export function protocolHasPort(protocol: string) {
  return protocol === 'tcp' || protocol === 'udp'
}

/**
 * An IP address or CIDR as Hetzner keeps it: a bare address becomes /32 or
 * /128 and host bits are cleared. Undefined when it is neither.
 */
export function normalizeCidr(raw: string): string | undefined {
  const v = raw.trim()
  if (!v) return undefined
  const slash = v.indexOf('/')
  const addr = slash < 0 ? v : v.slice(0, slash)
  const bitsText = slash < 0 ? undefined : v.slice(slash + 1)
  const v4 = parseV4(addr)
  if (v4) {
    const bits = bitsText === undefined ? 32 : parseBits(bitsText, 32)
    if (bits === undefined) return undefined
    return `${v4.map((n, i) => maskByte(n, bits, i)).join('.')}/${bits}`
  }
  const v6 = parseV6(addr)
  if (v6) {
    const bits = bitsText === undefined ? 128 : parseBits(bitsText, 128)
    if (bits === undefined) return undefined
    return `${formatV6(maskV6(v6, bits))}/${bits}`
  }
  return undefined
}

function parseBits(text: string, max: number): number | undefined {
  if (!/^\d{1,3}$/.test(text)) return undefined
  const n = Number(text)
  return n >= 0 && n <= max ? n : undefined
}

function parseV4(addr: string): number[] | undefined {
  const parts = addr.split('.')
  if (parts.length !== 4) return undefined
  const out: number[] = []
  for (const p of parts) {
    if (!/^\d{1,3}$/.test(p) || (p.length > 1 && p.startsWith('0'))) {
      return undefined
    }
    const n = Number(p)
    if (n > 255) return undefined
    out.push(n)
  }
  return out
}

function maskByte(n: number, bits: number, index: number) {
  const keep = Math.min(8, Math.max(0, bits - index * 8))
  if (keep >= 8) return n
  if (keep <= 0) return 0
  return n & (0xff << (8 - keep)) & 0xff
}

/** Eight 16-bit groups, or undefined when it is not an IPv6 address. */
function parseV6(addr: string): number[] | undefined {
  if (!addr.includes(':') || addr.includes(':::')) return undefined
  const halves = addr.split('::')
  if (halves.length > 2) return undefined
  const toGroups = (s: string): number[] | undefined => {
    if (s === '') return []
    const out: number[] = []
    for (const g of s.split(':')) {
      if (!/^[0-9a-fA-F]{1,4}$/.test(g)) return undefined
      out.push(parseInt(g, 16))
    }
    return out
  }
  const head = toGroups(halves[0])
  const tail = halves.length === 2 ? toGroups(halves[1]) : []
  if (!head || !tail) return undefined
  if (halves.length === 1) return head.length === 8 ? head : undefined
  const gap = 8 - head.length - tail.length
  if (gap < 1) return undefined
  return [...head, ...Array<number>(gap).fill(0), ...tail]
}

function maskV6(groups: number[], bits: number): number[] {
  return groups.map((g, i) => {
    const keep = Math.min(16, Math.max(0, bits - i * 16))
    if (keep >= 16) return g
    if (keep <= 0) return 0
    return g & (0xffff << (16 - keep)) & 0xffff
  })
}

/** RFC 5952 text: lower case, the longest run of zero groups as "::". */
function formatV6(groups: number[]): string {
  let bestStart = -1
  let bestLen = 0
  for (let i = 0; i < 8;) {
    if (groups[i] !== 0) {
      i++
      continue
    }
    let j = i
    while (j < 8 && groups[j] === 0) j++
    if (j - i > bestLen) {
      bestStart = i
      bestLen = j - i
    }
    i = j
  }
  const hex = groups.map((g) => g.toString(16))
  if (bestLen < 2) return hex.join(':')
  const head = hex.slice(0, bestStart).join(':')
  const tail = hex.slice(bestStart + bestLen).join(':')
  return `${head}::${tail}`
}

export function splitPeers(text: string): string[] {
  return text
    .split(/[\s,]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

export type DraftProblems = Partial<
  Record<'protocol' | 'port' | 'peers' | 'description', string>
>

/** The problems with a rule being edited; empty when it can be saved. */
export function checkRuleDraft(d: RuleDraft): DraftProblems {
  const problems: DraftProblems = {}
  if (!(PROTOCOLS as readonly string[]).includes(d.protocol)) {
    problems.protocol = 'Choose tcp, udp, icmp, esp or gre.'
  }
  const port = d.port.trim().toLowerCase()
  if (protocolHasPort(d.protocol)) {
    if (!port) {
      problems.port = 'Enter a port, a range like 3000-4000, or "any".'
    } else if (port !== 'any') {
      const m = /^(\d{1,5})(?:-(\d{1,5}))?$/.exec(port)
      if (!m) {
        problems.port = 'Use a port, a range like 3000-4000, or "any".'
      } else {
        const lo = Number(m[1])
        const hi = m[2] === undefined ? lo : Number(m[2])
        if (lo < 1 || hi > 65535 || lo > hi) {
          problems.port = 'Ports run from 1 to 65535, and a range must ascend.'
        }
      }
    }
  } else if (port) {
    problems.port = 'Only tcp and udp rules have a port.'
  }
  const peers = splitPeers(d.peers)
  const label = d.direction === 'inbound' ? 'source' : 'destination'
  if (peers.length === 0) {
    problems.peers = `Add at least one ${label} IP or CIDR (0.0.0.0/0 for any IPv4, ::/0 for any IPv6).`
  } else if (peers.length > 100) {
    problems.peers = 'At most 100 addresses.'
  } else {
    const bad = peers.find((p) => normalizeCidr(p) === undefined)
    if (bad) problems.peers = `"${bad}" is not an IP address or CIDR.`
  }
  if (d.description.trim().length > 255) {
    problems.description = 'Use at most 255 characters.'
  }
  return problems
}

export function draftFromRule(
  rule: HetznerFirewallRule,
  originalIndex?: number
): RuleDraft {
  const outbound = rule.direction === HetznerFirewallDirection.OUTBOUND
  return {
    originalIndex,
    direction: outbound ? 'outbound' : 'inbound',
    protocol: rule.protocol || 'tcp',
    port: rule.port,
    peers: (outbound ? rule.destinationIps : rule.sourceIps).join('\n'),
    description: rule.description,
  }
}

export function emptyDraft(): RuleDraft {
  return {
    direction: 'inbound',
    protocol: 'tcp',
    port: '',
    peers: '',
    description: '',
  }
}

/** A draft as the rule to send, with addresses normalised. */
export function ruleFromDraft(d: RuleDraft): HetznerFirewallRule {
  const peers = splitPeers(d.peers).map((p) => normalizeCidr(p) ?? p)
  const outbound = d.direction === 'outbound'
  return create(HetznerFirewallRuleSchema, {
    direction: outbound
      ? HetznerFirewallDirection.OUTBOUND
      : HetznerFirewallDirection.INBOUND,
    protocol: d.protocol,
    port: protocolHasPort(d.protocol) ? d.port.trim().toLowerCase() : '',
    sourceIps: outbound ? [] : peers,
    destinationIps: outbound ? peers : [],
    description: d.description.trim(),
  })
}

/** Whether two rules say the same once addresses are normalised. */
export function sameRule(a: HetznerFirewallRule, b: HetznerFirewallRule) {
  const norm = (ips: string[]) => ips.map((p) => normalizeCidr(p) ?? p)
  return (
    a.direction === b.direction &&
    a.protocol.toLowerCase() === b.protocol.toLowerCase() &&
    a.port.trim().toLowerCase() === b.port.trim().toLowerCase() &&
    a.description.trim() === b.description.trim() &&
    sameList(norm(a.sourceIps), norm(b.sourceIps)) &&
    sameList(norm(a.destinationIps), norm(b.destinationIps))
  )
}

function sameList(a: string[], b: string[]) {
  return a.length === b.length && a.every((v, i) => v === b[i])
}

/**
 * The changes that turn the loaded rules into the edited drafts: rules the
 * drafts no longer carry are deleted, edited ones updated and new ones added.
 * Each update and delete carries the rule that was loaded, so the server can
 * refuse the edit when the firewall changed meanwhile.
 */
export function buildRuleChanges(
  original: HetznerFirewallRule[],
  drafts: RuleDraft[]
): HetznerFirewallRuleChange[] {
  const changes: HetznerFirewallRuleChange[] = []
  const kept = new Set<number>()
  for (const d of drafts) {
    if (d.originalIndex === undefined) {
      changes.push(
        change(
          HetznerFirewallRuleChangeKind.ADD,
          0,
          undefined,
          ruleFromDraft(d)
        )
      )
      continue
    }
    const was = original[d.originalIndex]
    if (!was) continue
    kept.add(d.originalIndex)
    const now = ruleFromDraft(d)
    if (!sameRule(was, now)) {
      changes.push(
        change(HetznerFirewallRuleChangeKind.UPDATE, d.originalIndex, was, now)
      )
    }
  }
  original.forEach((was, i) => {
    if (!kept.has(i)) {
      changes.push(change(HetznerFirewallRuleChangeKind.DELETE, i, was))
    }
  })
  return changes
}

function change(
  kind: HetznerFirewallRuleChangeKind,
  index: number,
  expected?: HetznerFirewallRule,
  rule?: HetznerFirewallRule
): HetznerFirewallRuleChange {
  return create(HetznerFirewallRuleChangeSchema, {
    kind,
    index,
    expected,
    rule,
  })
}

/** A one-line description of a rule, for lists and confirmations. */
export function describeRule(r: HetznerFirewallRule): string {
  const outbound = r.direction === HetznerFirewallDirection.OUTBOUND
  const peers = (outbound ? r.destinationIps : r.sourceIps).join(', ')
  const port = r.port ? ` ${r.port}` : ''
  return `${outbound ? 'out' : 'in'} ${r.protocol}${port} ${outbound ? 'to' : 'from'} ${peers || '—'}`
}

/**
 * The problem with a whole rule list about to be saved, or undefined. A rule
 * list that ends empty is allowed (it blocks all inbound traffic once applied).
 */
export function checkRuleList(
  original: HetznerFirewallRule[],
  drafts: RuleDraft[]
): string | undefined {
  if (drafts.length > MAX_FIREWALL_RULES) {
    return `A firewall has at most ${MAX_FIREWALL_RULES} rules.`
  }
  for (const [i, d] of drafts.entries()) {
    if (Object.keys(checkRuleDraft(d)).length > 0) {
      return `Rule ${i + 1} needs fixing before it can be saved.`
    }
  }
  if (buildRuleChanges(original, drafts).length === 0) {
    return 'No changes to save.'
  }
  return undefined
}

export type TargetDraft =
  { kind: 'server'; value: string } | { kind: 'selector'; value: string }

/** The problem with a firewall target being added, or undefined. */
export function checkTarget(t: TargetDraft): string | undefined {
  const v = t.value.trim()
  if (!v) {
    return t.kind === 'server'
      ? 'Choose a server.'
      : 'Enter a label selector such as env=prod.'
  }
  if (t.kind === 'server') {
    return /^[1-9]\d*$/.test(v) ? undefined : 'Not a valid server id.'
  }
  if (v.length > 1000) return 'The selector is too long.'
  return undefined
}
