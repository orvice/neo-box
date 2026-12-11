import { ipAssigneeSummary } from './networking'
import { UnattachedHint } from './list-parts'

export function IpAssigneeCell({
  serverId,
  serverName,
}: {
  serverId: string
  serverName: string
}) {
  const assignee = ipAssigneeSummary(serverId, serverName)
  return (
    <div className='min-w-0'>
      <span>{assignee.label}</span>
      {assignee.unattached && <UnattachedHint />}
    </div>
  )
}