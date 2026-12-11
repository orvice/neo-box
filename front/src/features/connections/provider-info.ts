import {
  Cloud,
  DatabaseBackup,
  Globe,
  Globe2,
  Server,
  Users,
  type LucideIcon,
} from 'lucide-react'
import { Provider } from '@/api/connections'

/**
 * What the app shell (sidebar, command menu) needs to know about a provider.
 * Pages and forms live in ./providers so they stay in their route chunks.
 */
export type ProviderInfo = {
  provider: Provider
  /** Key in URLs, e.g. `/connections?provider=nocodb`. */
  key: string
  label: string
  description: string
  icon: LucideIcon
}

export const providerInfos: ProviderInfo[] = [
  {
    provider: Provider.GOOGLE_WORKSPACE,
    key: 'google_workspace',
    label: 'Google Workspace',
    description:
      'Manage users across independent Workspace tenants with one Service Account.',
    icon: Users,
  },
  {
    provider: Provider.NOCODB,
    key: 'nocodb',
    label: 'NocoDB',
    description:
      'Snapshot the Bases of a self-hosted NocoDB, on demand or on a schedule.',
    icon: DatabaseBackup,
  },
  {
    provider: Provider.WASABI,
    key: 'wasabi',
    label: 'Wasabi',
    description:
      'Daily storage, egress, and an estimated cost for a Wasabi account.',
    icon: Cloud,
  },
  {
    provider: Provider.CLOUDFLARE,
    key: 'cloudflare',
    label: 'Cloudflare',
    description:
      'Zones and DNS records to edit, plus Workers and Pages with their addresses, for one Cloudflare account.',
    icon: Globe,
  },
  {
    provider: Provider.PORKBUN,
    key: 'porkbun',
    label: 'Porkbun',
    description:
      'Read-only view of domains, expiry dates, nameservers, DNS records, URL forwards, DNSSEC and glue records.',
    icon: Globe2,
  },
  {
    provider: Provider.HETZNER_CLOUD,
    key: 'hetzner_cloud',
    label: 'Hetzner Cloud',
    description:
      'Live read-only view of servers, storage, networking, and estimated monthly cost for one Hetzner Cloud project.',
    icon: Server,
  },
]

export function providerInfoByKey(key: string | undefined) {
  return providerInfos.find((p) => p.key === key)
}
