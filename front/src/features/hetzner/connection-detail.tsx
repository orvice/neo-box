import { Link } from '@tanstack/react-router'
import { ChevronLeft } from 'lucide-react'
import { type Connection } from '@/api/connections'
import { useHetznerOverview } from '@/api/hetzner'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Page, PageHeader, PageScroll } from '@/components/common/page-parts'
import { hetznerConfig } from './format'
import { HetznerNetworkingTab } from './networking-tab'
import { HetznerOperationsTab } from './operations-tab'
import { HetznerOverviewTab } from './overview-tab'
import { RefreshButton } from './list-parts'
import { HetznerServersTab } from './servers-tab'
import { HetznerSSHKeysTab } from './ssh-keys-tab'
import { HetznerStorageTab } from './storage-tab'

/** Hetzner Cloud connection: Overview plus resource tabs (live read). */
export function HetznerConnectionDetail({
  connection,
}: {
  connection: Connection
}) {
  const overview = useHetznerOverview(connection.id)
  const data = overview.data

  return (
    <Page>
      <PageHeader
        breadcrumb={
          <Link
            to='/connections'
            search={{ provider: 'hetzner_cloud' }}
            className='inline-flex items-center gap-1'
          >
            <ChevronLeft className='h-3 w-3' /> Hetzner Cloud connections
          </Link>
        }
        title={connection.name}
        subtitle='Live view of Hetzner Cloud, with day-2 operations (a Read & Write token is needed to make changes)'
        actions={<RefreshButton connectionId={connection.id} />}
      />
      <PageScroll>
        <Tabs defaultValue='overview'>
          <TabsList>
            <TabsTrigger value='overview'>Overview</TabsTrigger>
            <TabsTrigger value='servers'>Servers</TabsTrigger>
            <TabsTrigger value='storage'>Storage</TabsTrigger>
            <TabsTrigger value='networking'>Networking</TabsTrigger>
            <TabsTrigger value='ssh-keys'>SSH Keys</TabsTrigger>
            <TabsTrigger value='operations'>Operations</TabsTrigger>
          </TabsList>
          <TabsContent value='overview' className='pt-4'>
            <HetznerOverviewTab
              connectionId={connection.id}
              budgetEur={hetznerConfig(connection)?.monthlyBudgetEur ?? 0}
              loading={overview.isLoading}
              error={overview.error}
              counts={data?.counts}
              costEstimate={data?.costEstimate}
              findings={data?.findings ?? []}
              issues={data?.issues ?? []}
            />
          </TabsContent>
          <TabsContent value='servers' className='pt-4'>
            <HetznerServersTab connectionId={connection.id} />
          </TabsContent>
          <TabsContent value='storage' className='pt-4'>
            <HetznerStorageTab connectionId={connection.id} />
          </TabsContent>
          <TabsContent value='networking' className='pt-4'>
            <HetznerNetworkingTab connectionId={connection.id} />
          </TabsContent>
          <TabsContent value='ssh-keys' className='pt-4'>
            <HetznerSSHKeysTab connectionId={connection.id} />
          </TabsContent>
          <TabsContent value='operations' className='pt-4'>
            <HetznerOperationsTab connectionId={connection.id} />
          </TabsContent>
        </Tabs>
      </PageScroll>
    </Page>
  )
}