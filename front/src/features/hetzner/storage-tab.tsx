import { useState } from 'react'
import {
  HetznerImageType,
  useHetznerImages,
  useHetznerVolumes,
  type HetznerImage,
  type HetznerVolume,
  type ImageListQuery,
  type ListQuery,
} from '@/api/hetzner'
import { Badge } from '@/components/ui/badge'
import { DataTable, type Column } from '@/components/data-table'
import { formatRelativeTime } from './format'
import {
  LabelBadges,
  ProblemAlert,
  ResourceSection,
  SearchBox,
} from './list-parts'
import {
  formatGiB,
  formatSizeGb,
  imageTitle,
  imageTypeLabel,
  sourceServerSummary,
  volumeDeviceSummary,
  volumeMonthlyCostLabel,
} from './storage'
import { SnapshotActions, SnapshotPoliciesTable, VolumeActions } from './storage-actions'
import { VolumeAttachmentCell } from './storage-parts'

export function HetznerStorageTab({
  connectionId,
}: {
  connectionId: string
}) {
  const [volumeQuery, setVolumeQuery] = useState('')
  const [imageQuery, setImageQuery] = useState('')
  const volumesQ: ListQuery = { query: volumeQuery }
  const imagesQ: ImageListQuery = {
    query: imageQuery,
    type: HetznerImageType.UNSPECIFIED,
  }
  const volumes = useHetznerVolumes(connectionId, volumesQ)
  const images = useHetznerImages(connectionId, imagesQ)

  const volumeColumns: Column<HetznerVolume>[] = [
    { header: 'Name', cell: (v) => v.name },
    {
      header: 'Size',
      cell: (v) => formatSizeGb(v.sizeGb),
    },
    { header: 'Location', cell: (v) => v.location || '—' },
    {
      header: 'Status',
      cell: (v) => (
        <Badge variant='outline' className='font-normal'>
          {v.status || '—'}
        </Badge>
      ),
    },
    {
      header: 'Attached server',
      cell: (v) => <VolumeAttachmentCell volume={v} />,
    },
    {
      header: 'Device · format',
      cell: (v) => (
        <span className='font-mono text-xs'>
          {volumeDeviceSummary(v.linuxDevice, v.format)}
        </span>
      ),
    },
    {
      header: 'Est. monthly',
      cell: (v) => (
        <span className='tabular-nums'>
          {volumeMonthlyCostLabel(v.estimatedMonthlyEurNet)}
        </span>
      ),
    },
    {
      header: 'Labels',
      cell: (v) => <LabelBadges labels={v.labels} />,
    },
    {
      header: 'Actions',
      cell: (v) => <VolumeActions connectionId={connectionId} volume={v} />,
    },
  ]

  const imageColumns: Column<HetznerImage>[] = [
    {
      header: 'Name',
      cell: (img) => imageTitle(img.name, img.description),
    },
    {
      header: 'Type',
      cell: (img) => (
        <Badge variant='secondary' className='font-normal'>
          {imageTypeLabel(img.type)}
        </Badge>
      ),
    },
    {
      header: 'Image size',
      cell: (img) => formatGiB(img.imageSizeGb),
    },
    {
      header: 'Disk size',
      cell: (img) => formatSizeGb(img.diskSizeGb),
    },
    {
      header: 'Source server',
      cell: (img) =>
        sourceServerSummary(img.sourceServerId, img.sourceServerName),
    },
    {
      header: 'Created',
      cell: (img) => formatRelativeTime(img.createdAt),
    },
    {
      header: 'Status',
      cell: (img) => img.status || '—',
    },
    {
      header: 'Labels',
      cell: (img) => <LabelBadges labels={img.labels} />,
    },
    {
      header: 'Actions',
      cell: (img) => (
        <SnapshotActions connectionId={connectionId} image={img} />
      ),
    },
  ]

  return (
    <div className='space-y-10'>
      <ResourceSection
        title='Volumes'
        description='Block storage volumes in this project. Attach, detach and resize need a Read & Write token.'
        action={
          <SearchBox
            value={volumeQuery}
            onChange={setVolumeQuery}
            placeholder='Search volumes'
          />
        }
      >
        {volumes.isError ? (
          <ProblemAlert error={volumes.error} />
        ) : (
          <DataTable
            columns={volumeColumns}
            data={volumes.data?.volumes}
            isLoading={volumes.isLoading}
            emptyMessage='No volumes in this project.'
          />
        )}
      </ResourceSection>

      <ResourceSection
        title='Snapshots & backups'
        description='User-owned images only — public system images are excluded. Deleting a snapshot cannot be undone.'
        action={
          <SearchBox
            value={imageQuery}
            onChange={setImageQuery}
            placeholder='Search snapshots and backups'
          />
        }
      >
        {images.isError ? (
          <ProblemAlert error={images.error} />
        ) : (
          <DataTable
            columns={imageColumns}
            data={images.data?.images}
            isLoading={images.isLoading}
            emptyMessage='No snapshots or backups in this project.'
          />
        )}
      </ResourceSection>

      <ResourceSection
        title='Scheduled snapshots'
        description='Snapshot schedules Neo Box runs. Only snapshots it took itself are pruned; manual snapshots are never deleted. Change a schedule on the server page.'
      >
        <SnapshotPoliciesTable connectionId={connectionId} />
      </ResourceSection>
    </div>
  )
}