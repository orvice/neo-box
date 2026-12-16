import {
  keepPreviousData,
  useIsFetching,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import {
  HetznerService,
  type HetznerFirewallRuleChange,
  type HetznerFirewallTarget,
  type HetznerImageType,
  type HetznerMetricsWindow,
  type HetznerResourceKind,
  type HetznerServerPowerAction,
} from '@/gen/neobox/v1/hetzner_pb'
import { makeClient } from './transport'

export {
  HetznerFindingKind,
  HetznerOperationStatus,
  HetznerResourceKind,
  HetznerServerPowerAction,
  HetznerFirewallDirection,
  HetznerFirewallTargetSchema,
  HetznerImageType,
  HetznerIpType,
  HetznerLoadBalancerHealthStatus,
  HetznerMetricsWindow,
  type GetHetznerOverviewResponse,
  type GetHetznerServerMetricsResponse,
  type GetHetznerServerResponse,
  type HetznerDailySnapshot,
  type HetznerFinding,
  type HetznerFirewall,
  type HetznerFirewallTarget,
  type HetznerFloatingIp,
  type HetznerImage,
  type HetznerOperationResult,
  type HetznerResourceOperation,
  type HetznerSnapshotPolicy,
  type HetznerLoadBalancer,
  type HetznerMetricsSeries,
  type HetznerMonthlyCostEstimate,
  type HetznerNetwork,
  type HetznerPrimaryIp,
  type HetznerReadIssue,
  type HetznerResourceCounts,
  type HetznerServerDetail,
  type HetznerServerSummary,
  type HetznerSshKey,
  type HetznerVolume,
  type ListHetznerFirewallsResponse,
  type ListHetznerFloatingIPsResponse,
  type ListHetznerImagesResponse,
  type ListHetznerLoadBalancersResponse,
  type ListHetznerNetworksResponse,
  type ListHetznerPrimaryIPsResponse,
  type ListHetznerServersResponse,
  type ListHetznerSSHKeysResponse,
  type ListHetznerVolumesResponse,
} from '@/gen/neobox/v1/hetzner_pb'

const client = makeClient(HetznerService)

const STALE_MS = 30_000

export type ServerListQuery = {
  query: string
  status: string
  location: string
  labelKey: string
  labelValue: string
}

export type ImageListQuery = {
  query: string
  type: HetznerImageType
}

export type ListQuery = { query: string }

const keys = {
  all: (connectionId: string) => ['hetzner', connectionId] as const,
  overview: (connectionId: string) =>
    ['hetzner', connectionId, 'overview'] as const,
  servers: (connectionId: string, q: ServerListQuery) =>
    ['hetzner', connectionId, 'servers', q] as const,
  server: (connectionId: string, serverId: string) =>
    ['hetzner', connectionId, 'server', serverId] as const,
  serverMetrics: (
    connectionId: string,
    serverId: string,
    window: HetznerMetricsWindow
  ) => ['hetzner', connectionId, 'server-metrics', serverId, window] as const,
  volumes: (connectionId: string, q: ListQuery) =>
    ['hetzner', connectionId, 'volumes', q] as const,
  images: (connectionId: string, q: ImageListQuery) =>
    ['hetzner', connectionId, 'images', q] as const,
  firewalls: (connectionId: string, q: ListQuery) =>
    ['hetzner', connectionId, 'firewalls', q] as const,
  networks: (connectionId: string, q: ListQuery) =>
    ['hetzner', connectionId, 'networks', q] as const,
  loadBalancers: (connectionId: string, q: ListQuery) =>
    ['hetzner', connectionId, 'load-balancers', q] as const,
  primaryIps: (connectionId: string, q: ListQuery) =>
    ['hetzner', connectionId, 'primary-ips', q] as const,
  floatingIps: (connectionId: string, q: ListQuery) =>
    ['hetzner', connectionId, 'floating-ips', q] as const,
  sshKeys: (connectionId: string, q: ListQuery) =>
    ['hetzner', connectionId, 'ssh-keys', q] as const,
  operations: (
    connectionId: string,
    kind: HetznerResourceKind,
    resourceId: string,
    page: number
  ) => ['hetzner', connectionId, 'operations', kind, resourceId, page] as const,
  policies: (connectionId: string) =>
    ['hetzner', connectionId, 'snapshot-policies'] as const,
  policy: (connectionId: string, serverId: string) =>
    ['hetzner', connectionId, 'snapshot-policy', serverId] as const,
  dailySnapshots: (connectionId: string, days: number) =>
    ['hetzner', connectionId, 'daily-snapshots', days] as const,
}

export const OPERATIONS_PAGE_SIZE = 25

export function useHetznerOverview(connectionId: string, enabled = true) {
  return useQuery({
    queryKey: keys.overview(connectionId),
    queryFn: async () => await client.getHetznerOverview({ connectionId }),
    enabled: Boolean(connectionId) && enabled,
    staleTime: STALE_MS,
  })
}

export function useHetznerServers(
  connectionId: string,
  q: ServerListQuery,
  enabled = true
) {
  return useQuery({
    queryKey: keys.servers(connectionId, q),
    queryFn: async () =>
      await client.listHetznerServers({
        connectionId,
        query: q.query,
        status: q.status,
        location: q.location,
        labelKey: q.labelKey,
        labelValue: q.labelValue,
      }),
    placeholderData: keepPreviousData,
    enabled: Boolean(connectionId) && enabled,
    staleTime: STALE_MS,
  })
}

export function useHetznerServer(
  connectionId: string,
  serverId: string,
  enabled = true
) {
  return useQuery({
    queryKey: keys.server(connectionId, serverId),
    queryFn: async () =>
      await client.getHetznerServer({ connectionId, serverId }),
    enabled: Boolean(connectionId && serverId) && enabled,
    staleTime: STALE_MS,
  })
}

export function useHetznerServerMetrics(
  connectionId: string,
  serverId: string,
  window: HetznerMetricsWindow,
  enabled = true
) {
  return useQuery({
    queryKey: keys.serverMetrics(connectionId, serverId, window),
    queryFn: async () =>
      await client.getHetznerServerMetrics({
        connectionId,
        serverId,
        window,
      }),
    enabled: Boolean(connectionId && serverId) && enabled,
    staleTime: STALE_MS,
  })
}

export function useHetznerVolumes(
  connectionId: string,
  q: ListQuery,
  enabled = true
) {
  return useQuery({
    queryKey: keys.volumes(connectionId, q),
    queryFn: async () =>
      await client.listHetznerVolumes({ connectionId, query: q.query }),
    placeholderData: keepPreviousData,
    enabled: Boolean(connectionId) && enabled,
    staleTime: STALE_MS,
  })
}

export function useHetznerImages(
  connectionId: string,
  q: ImageListQuery,
  enabled = true
) {
  return useQuery({
    queryKey: keys.images(connectionId, q),
    queryFn: async () =>
      await client.listHetznerImages({
        connectionId,
        query: q.query,
        type: q.type,
      }),
    placeholderData: keepPreviousData,
    enabled: Boolean(connectionId) && enabled,
    staleTime: STALE_MS,
  })
}

export function useHetznerFirewalls(
  connectionId: string,
  q: ListQuery,
  enabled = true
) {
  return useQuery({
    queryKey: keys.firewalls(connectionId, q),
    queryFn: async () =>
      await client.listHetznerFirewalls({ connectionId, query: q.query }),
    placeholderData: keepPreviousData,
    enabled: Boolean(connectionId) && enabled,
    staleTime: STALE_MS,
  })
}

export function useHetznerNetworks(
  connectionId: string,
  q: ListQuery,
  enabled = true
) {
  return useQuery({
    queryKey: keys.networks(connectionId, q),
    queryFn: async () =>
      await client.listHetznerNetworks({ connectionId, query: q.query }),
    placeholderData: keepPreviousData,
    enabled: Boolean(connectionId) && enabled,
    staleTime: STALE_MS,
  })
}

export function useHetznerLoadBalancers(
  connectionId: string,
  q: ListQuery,
  enabled = true
) {
  return useQuery({
    queryKey: keys.loadBalancers(connectionId, q),
    queryFn: async () =>
      await client.listHetznerLoadBalancers({ connectionId, query: q.query }),
    placeholderData: keepPreviousData,
    enabled: Boolean(connectionId) && enabled,
    staleTime: STALE_MS,
  })
}

export function useHetznerPrimaryIPs(
  connectionId: string,
  q: ListQuery,
  enabled = true
) {
  return useQuery({
    queryKey: keys.primaryIps(connectionId, q),
    queryFn: async () =>
      await client.listHetznerPrimaryIPs({ connectionId, query: q.query }),
    placeholderData: keepPreviousData,
    enabled: Boolean(connectionId) && enabled,
    staleTime: STALE_MS,
  })
}

export function useHetznerFloatingIPs(
  connectionId: string,
  q: ListQuery,
  enabled = true
) {
  return useQuery({
    queryKey: keys.floatingIps(connectionId, q),
    queryFn: async () =>
      await client.listHetznerFloatingIPs({ connectionId, query: q.query }),
    placeholderData: keepPreviousData,
    enabled: Boolean(connectionId) && enabled,
    staleTime: STALE_MS,
  })
}

export function useHetznerSSHKeys(
  connectionId: string,
  q: ListQuery,
  enabled = true
) {
  return useQuery({
    queryKey: keys.sshKeys(connectionId, q),
    queryFn: async () =>
      await client.listHetznerSSHKeys({ connectionId, query: q.query }),
    placeholderData: keepPreviousData,
    enabled: Boolean(connectionId) && enabled,
    staleTime: STALE_MS,
  })
}

/** Daily resource and cost snapshots of the last `days` days, oldest first. */
export function useHetznerDailySnapshots(connectionId: string, days: number) {
  return useQuery({
    queryKey: keys.dailySnapshots(connectionId, days),
    queryFn: async () =>
      (await client.listHetznerDailySnapshots({ connectionId, days }))
        .snapshots,
    placeholderData: keepPreviousData,
    enabled: Boolean(connectionId),
    staleTime: STALE_MS,
    retry: false,
  })
}

/** Reads the project now and stores (or replaces) today's snapshot. */
export function useSyncHetznerDailySnapshot(connectionId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async () =>
      (await client.syncHetznerDailySnapshot({ connectionId })).snapshot,
    onSuccess: () =>
      qc.invalidateQueries({
        queryKey: [...keys.all(connectionId), 'daily-snapshots'],
      }),
  })
}

export function useRefreshHetzner(connectionId: string) {
  const qc = useQueryClient()
  return () => qc.invalidateQueries({ queryKey: keys.all(connectionId) })
}

export function useHetznerFetching(connectionId: string) {
  return useIsFetching({ queryKey: keys.all(connectionId) })
}

export function useHetznerOperations(
  connectionId: string,
  kind: HetznerResourceKind,
  resourceId: string,
  page: number
) {
  return useQuery({
    queryKey: keys.operations(connectionId, kind, resourceId, page),
    queryFn: async () =>
      await client.listHetznerResourceOperations({
        connectionId,
        resourceKind: kind,
        resourceId,
        offset: (page - 1) * OPERATIONS_PAGE_SIZE,
        limit: OPERATIONS_PAGE_SIZE,
      }),
    placeholderData: keepPreviousData,
    enabled: Boolean(connectionId),
    retry: false,
  })
}

export function useHetznerSnapshotPolicy(
  connectionId: string,
  serverId: string
) {
  return useQuery({
    queryKey: keys.policy(connectionId, serverId),
    queryFn: async () =>
      (await client.getHetznerSnapshotPolicy({ connectionId, serverId }))
        .policy ?? null,
    enabled: Boolean(connectionId && serverId),
    staleTime: STALE_MS,
    retry: false,
  })
}

export function useHetznerSnapshotPolicies(connectionId: string) {
  return useQuery({
    queryKey: keys.policies(connectionId),
    queryFn: async () =>
      (await client.listHetznerSnapshotPolicies({ connectionId })).policies,
    enabled: Boolean(connectionId),
    staleTime: STALE_MS,
    retry: false,
  })
}

export type SnapshotPolicyInput = {
  enabled: boolean
  cronExpr: string
  retentionCount: number
  descriptionPrefix: string
}

/**
 * Every change to Hetzner resources. A change can leave anything stale (the
 * resource, lists that show it, the operation log), so each one refreshes
 * everything cached for the connection.
 */
export function useHetznerChanges(connectionId: string) {
  const qc = useQueryClient()
  const onSettled = () =>
    qc.invalidateQueries({ queryKey: keys.all(connectionId) })
  const opts = { onSettled }
  return {
    power: useMutation({
      mutationFn: async (v: {
        serverId: string
        action: HetznerServerPowerAction
      }) => (await client.powerHetznerServer({ connectionId, ...v })).result,
      ...opts,
    }),
    setBackups: useMutation({
      mutationFn: async (v: { serverId: string; enabled: boolean }) =>
        (await client.setHetznerServerBackups({ connectionId, ...v })).result,
      ...opts,
    }),
    setProtection: useMutation({
      mutationFn: async (v: {
        serverId: string
        delete: boolean
        rebuild: boolean
      }) =>
        (await client.setHetznerServerProtection({ connectionId, ...v }))
          .result,
      ...opts,
    }),
    updateServer: useMutation({
      mutationFn: async (v: {
        serverId: string
        name: string
        labels: Record<string, string>
      }) => (await client.updateHetznerServer({ connectionId, ...v })).result,
      ...opts,
    }),
    editFirewallRules: useMutation({
      mutationFn: async (v: {
        firewallId: string
        changes: HetznerFirewallRuleChange[]
      }) =>
        (await client.editHetznerFirewallRules({ connectionId, ...v })).result,
      ...opts,
    }),
    applyFirewall: useMutation({
      mutationFn: async (v: {
        firewallId: string
        targets: HetznerFirewallTarget[]
      }) => (await client.applyHetznerFirewall({ connectionId, ...v })).result,
      ...opts,
    }),
    removeFirewall: useMutation({
      mutationFn: async (v: {
        firewallId: string
        targets: HetznerFirewallTarget[]
      }) => (await client.removeHetznerFirewall({ connectionId, ...v })).result,
      ...opts,
    }),
    createSnapshot: useMutation({
      mutationFn: async (v: {
        serverId: string
        description: string
        labels: Record<string, string>
      }) => (await client.createHetznerSnapshot({ connectionId, ...v })).result,
      ...opts,
    }),
    deleteSnapshot: useMutation({
      mutationFn: async (v: { imageId: string }) =>
        (await client.deleteHetznerSnapshot({ connectionId, ...v })).result,
      ...opts,
    }),
    attachVolume: useMutation({
      mutationFn: async (v: {
        volumeId: string
        serverId: string
        automount: boolean
      }) => (await client.attachHetznerVolume({ connectionId, ...v })).result,
      ...opts,
    }),
    detachVolume: useMutation({
      mutationFn: async (v: { volumeId: string }) =>
        (await client.detachHetznerVolume({ connectionId, ...v })).result,
      ...opts,
    }),
    resizeVolume: useMutation({
      mutationFn: async (v: { volumeId: string; sizeGb: bigint }) =>
        (await client.resizeHetznerVolume({ connectionId, ...v })).result,
      ...opts,
    }),
    createSshKey: useMutation({
      mutationFn: async (v: {
        name: string
        publicKey: string
        labels: Record<string, string>
      }) => (await client.createHetznerSSHKey({ connectionId, ...v })).result,
      ...opts,
    }),
    deleteSshKey: useMutation({
      mutationFn: async (v: { sshKeyId: string }) =>
        (await client.deleteHetznerSSHKey({ connectionId, ...v })).result,
      ...opts,
    }),
    upsertPolicy: useMutation({
      mutationFn: async (v: { serverId: string } & SnapshotPolicyInput) =>
        (await client.upsertHetznerSnapshotPolicy({ connectionId, ...v }))
          .policy,
      ...opts,
    }),
    deletePolicy: useMutation({
      mutationFn: async (v: { serverId: string }) => {
        await client.deleteHetznerSnapshotPolicy({ connectionId, ...v })
      },
      ...opts,
    }),
  }
}
