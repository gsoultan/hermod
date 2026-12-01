import { lazy, useEffect, type ComponentType } from 'react';
import { useNavigate, useSearch } from '@tanstack/react-router';
import { HubPage } from '@/components/layout/HubPage';
import { activityTabs, retiredHubTab } from '@/components/layout/nav';
import { getSessionRole } from '@/auth/session';
import { useHubTab } from './useHubTab';
import { useVHost } from '@/context/VHostContext';
import { useErrorsNeedingYou } from '@/lib/workflowErrors';

const WorkflowErrorsPage = lazy(async () => ({ default: (await import('../monitoring/WorkflowErrorsPage')).WorkflowErrorsPage }));
const LogsPage = lazy(async () => ({ default: (await import('../monitoring/LogsPage')).LogsPage }));
const DeadLettersPage = lazy(async () => ({ default: (await import('../monitoring/DeadLettersPage')).DeadLettersPage }));
const GlobalHealthPage = lazy(async () => ({ default: (await import('../monitoring/GlobalHealthPage')).default }));
const AuditLogsPage = lazy(async () => ({ default: (await import('../monitoring/AuditLogsPage')).AuditLogsPage }));
const LineagePage = lazy(async () => ({ default: (await import('../monitoring/LineagePage')).LineagePage }));
const ComplianceDashboard = lazy(async () => ({ default: (await import('../monitoring/ComplianceDashboard')).ComplianceDashboard }));
const ModelsPage = lazy(async () => ({ default: (await import('../ml/ModelsPage')).ModelsPage }));
const AIBudgetPage = lazy(async () => ({ default: (await import('../ai/AIBudgetPage')).AIBudgetPage }));

const PANELS: Record<string, ComponentType> = {
  errors: WorkflowErrorsPage,
  logs: LogsPage,
  'dead-letters': DeadLettersPage,
  health: GlobalHealthPage,
  audit: AuditLogsPage,
  lineage: LineagePage,
  compliance: ComplianceDashboard,
  ml: ModelsPage,
  'ai-budget': AIBudgetPage,
};

/** What happened and what is happening: errors, logs, dead letters, health and insights. */
export function ActivityPage() {
  const { selectedVHost } = useVHost();
  const tabs = activityTabs(getSessionRole(), useErrorsNeedingYou(selectedVHost));
  // Approvals moved to a place of its own; an old link to the tab lands there.
  const search = useSearch({ strict: false }) as Record<string, unknown>;
  const navigate = useNavigate();
  const moved = retiredHubTab('activity', typeof search.tab === 'string' ? search.tab : '');
  useEffect(() => {
    if (moved) navigate({ to: moved.to, search: moved.search as never, replace: true });
  }, [moved?.to, moved?.search?.tab]); // eslint-disable-line react-hooks/exhaustive-deps
  const [tab, setTab] = useHubTab(tabs);
  const Panel = PANELS[tab] ?? WorkflowErrorsPage;
  return (
    <HubPage title="Activity" lede="What happened, what failed, and what the platform noticed." tabs={tabs} value={tab} onChange={setTab}>
      <Panel />
    </HubPage>
  );
}
