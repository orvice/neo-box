import type { ProviderViews } from '@/features/connections/types'
import { HetznerConnectionDetail } from './connection-detail'
import { HetznerConnectionForm } from './connection-form'
import { HetznerConnectionSummary } from './connection-summary'

export const hetznerViews: ProviderViews = {
  formHint:
    'One Hetzner Cloud project per connection. The API token is verified with a read-only list call before saving and stored encrypted; it is never returned by the API.',
  deleteWarning:
    'This connection will be removed from Neo Box. Nothing changes in Hetzner Cloud.',
  Form: HetznerConnectionForm,
  Summary: HetznerConnectionSummary,
  Detail: HetznerConnectionDetail,
}