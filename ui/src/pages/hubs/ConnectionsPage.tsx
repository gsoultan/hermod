import { lazy, Suspense, useState, type ComponentType } from 'react';
import { Button } from '@mantine/core';
import { useNavigate } from '@tanstack/react-router';
import { IconPlus } from '@tabler/icons-react';
import { HubPage } from '@/components/layout/HubPage';
import { connectionsTabs } from '@/components/layout/nav';
import { getSessionRole } from '@/auth/session';
import { canEditRole } from '@/auth/roles';
import { useHubTab } from './useHubTab';

const SourcesPage = lazy(async () => ({ default: (await import('../sources/SourcesPage')).SourcesPage }));
const SinksPage = lazy(async () => ({ default: (await import('../sinks/SinksPage')).SinksPage }));
const AgentsPage = lazy(async () => ({ default: (await import('../agents/AgentsPage')).AgentsPage }));
const AddAgentModal = lazy(async () => ({ default: (await import('../agents/AddAgentModal')).AddAgentModal }));
const AIConnectionsPage = lazy(async () => ({ default: (await import('../ai/AIConnectionsPage')).AIConnectionsPage }));
const CommunityMarketplace = lazy(async () => ({ default: (await import('../Marketplace/CommunityMarketplace')).CommunityMarketplace }));

const PANELS: Record<string, ComponentType> = {
  sources: SourcesPage,
  sinks: SinksPage,
  agents: AgentsPage,
  ai: AIConnectionsPage,
  community: CommunityMarketplace,
};

/** Sources, sinks, the agents that read devices, the AI connections, and the community connectors, in one place. */
export function ConnectionsPage() {
  const tabs = connectionsTabs(getSessionRole());
  const [tab, setTab] = useHubTab(tabs);
  const navigate = useNavigate();
  const Panel = PANELS[tab] ?? SourcesPage;
  const canEdit = canEditRole(getSessionRole());
  const [addingAgent, setAddingAgent] = useState(false);
  // An agent is added in a dialog that then shows its token; the others have pages.
  const add = tab === 'sources' ? { label: 'Add source', onClick: () => navigate({ to: '/sources/new' }) }
    : tab === 'sinks' ? { label: 'Add sink', onClick: () => navigate({ to: '/sinks/new' }) }
    : tab === 'agents' ? { label: 'Add agent', onClick: () => setAddingAgent(true) }
    : null;
  return (
    <HubPage
      title="Connections"
      lede="Where data comes from and where it goes."
      tabs={tabs}
      value={tab}
      onChange={setTab}
      actions={canEdit && add ? <Button leftSection={<IconPlus size="1rem" />} onClick={add.onClick}>{add.label}</Button> : undefined}
    >
      <Panel />
      {addingAgent && (
        <Suspense fallback={null}>
          <AddAgentModal opened onClose={() => setAddingAgent(false)} />
        </Suspense>
      )}
    </HubPage>
  );
}
