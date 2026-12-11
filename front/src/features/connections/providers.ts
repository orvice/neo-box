import { Provider } from '@/api/connections'
import { cloudflareViews } from '@/features/cloudflare/provider'
import { workspaceViews } from '@/features/google-workspace/provider'
import { nocodbViews } from '@/features/nocodb/provider'
import { hetznerViews } from '@/features/hetzner/provider'
import { porkbunViews } from '@/features/porkbun/provider'
import { wasabiViews } from '@/features/wasabi/provider'
import { providerInfos, type ProviderInfo } from './provider-info'
import type { ProviderViews } from './types'

export type ProviderDef = ProviderInfo & ProviderViews

const views: Partial<Record<Provider, ProviderViews>> = {
  [Provider.NOCODB]: nocodbViews,
  [Provider.WASABI]: wasabiViews,
  [Provider.CLOUDFLARE]: cloudflareViews,
  [Provider.PORKBUN]: porkbunViews,
  [Provider.GOOGLE_WORKSPACE]: workspaceViews,
  [Provider.HETZNER_CLOUD]: hetznerViews,
}

/** Every provider the dashboard can show, in sidebar order. */
export const providers: ProviderDef[] = providerInfos.flatMap((info) => {
  const v = views[info.provider]
  return v ? [{ ...info, ...v }] : []
})

export function providerOf(p: Provider) {
  return providers.find((d) => d.provider === p)
}

export function providerByKey(key: string | undefined) {
  return providers.find((d) => d.key === key)
}
