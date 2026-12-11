/** TanStack Router target for a server detail page (stable for list rows). */
export function serverDetailLink(connectionId: string, serverId: string) {
  return {
    to: '/connections/$connectionId/servers/$serverId' as const,
    params: { connectionId, serverId },
  }
}