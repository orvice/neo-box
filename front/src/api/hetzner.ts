import {
  keepPreviousData,
  useIsFetching,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import {
  HetznerService,
  type HetznerImageType,
  type HetznerMetricsWindow,
} from '@/gen/neobox/v1/hetzner_pb'
import { makeClient } from './transport'

export {
  HetznerFindingKind,
  HetznerFirewallDirection,
  HetznerImageType,
  HetznerIpType,
  HetznerLoadBalancerHealthStatus,
  HetznerMetricsWindow,
  type GetHetznerOverviewResponse,
  type GetHetznerServerMetricsResponse,
  type GetHetznerServerResponse,
  type HetznerFinding,
  type HetznerFirewall,
  type HetznerFloatingIp,
  type HetznerImage,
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
}

export function useHetznerOverview(connectionId: string, enabled = true) {
  return useQuery({
    queryKey: keys.overview(connectionId),
    queryFn: async () =>
      await client.getHetznerOverview({ connectionId }),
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

export function useRefreshHetzner(connectionId: string) {
  const qc = useQueryClient()
  return () => qc.invalidateQueries({ queryKey: keys.all(connectionId) })
}

export function useHetznerFetching(connectionId: string) {
  return useIsFetching({ queryKey: keys.all(connectionId) })
}