import { createFileRoute } from '@tanstack/react-router'
import { HetznerServerPage } from '@/features/hetzner/server-page'

export const Route = createFileRoute(
  '/_authenticated/connections/$connectionId/servers/$serverId'
)({
  component: HetznerServerPage,
})