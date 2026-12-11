import type { HetznerVolume } from '@/api/hetzner'
import { volumeAttachmentSummary } from './storage'
import { UnattachedHint } from './list-parts'

export function VolumeAttachmentCell({ volume }: { volume: HetznerVolume }) {
  const attachment = volumeAttachmentSummary(volume.serverId, volume.serverName)
  return (
    <div className='min-w-0'>
      <span>{attachment.label}</span>
      {attachment.unattached && <UnattachedHint />}
    </div>
  )
}