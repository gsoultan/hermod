import { useState } from 'react';
import { Stepper, Button, Group, Stack, TextInput, Card, Text, Divider, Alert, Fieldset, Tooltip, ActionIcon } from '@mantine/core';
import { IconCheck, IconDatabase, IconActivity, IconInfoCircle, IconDeviceFloppy, IconRefresh, IconArrowsSplit2 } from '@tabler/icons-react';
import type { ReactNode } from 'react';
import { SinkBasics } from '../workflow/Sink/SinkBasics';
import { RetryPolicyFields } from '../workflow/Sink/RetryPolicyFields';
import { Suspense } from 'react';
import { validateName, validateType, validateVHost } from '@/hooks/useEntityBasicsForm';
import { missingConnectionFields } from '@/lib/connectorRequirements';

interface SinkWizardProps {
  sink: any;
  isEditing: boolean;
  embedded: boolean;
  availableVHostsList: string[];
  workers: any[];
  workspaces?: any[];
  sinkTypes: any[];
  testMutation: any;
  submitMutation: any;
  testResult: any;
  setTestResult: (res: any) => void;
  updateConfig: (key: string, value: any) => void;
  handleSinkChange: (field: string, value: any) => void;
  onCancel: () => void;
  configComponents: Record<string, any>;
  /** The row the editor says reaches this sink; a sink form may preview with it. */
  incomingPayload?: any;
  availableFields?: any[];
  upstreamSource?: any;
  /** Present inside the workflow editor, where the fields come from upstream. */
  onRefreshFields?: () => void;
  isRefreshing?: boolean;
  /** In the workflow editor: the node's step for what happens after the write. */
  afterWrite?: ReactNode;
  /**
   * Table and database discovery from useSinkForm. The database forms ask for
   * these and used to be rendered without them, so their table picker stayed
   * empty and typing a database name called a function that was not there.
   */
  discovery?: {
    tables: string[];
    loadingTables: boolean;
    tablesError: string | null;
    discoverTables: (force?: boolean) => void;
    discoveredDatabases: string[];
    isFetchingDBs: boolean;
    fetchDatabases: () => void;
  };
}

export function SinkWizard({
  sink,
  isEditing,
  embedded,
  availableVHostsList,
  workers,
  workspaces,
  sinkTypes,
  testMutation,
  submitMutation,
  testResult,
  setTestResult,
  updateConfig,
  handleSinkChange,
  onCancel,
  configComponents,
  incomingPayload,
  availableFields,
  upstreamSource,
  onRefreshFields,
  isRefreshing,
  discovery,
  afterWrite
}: SinkWizardProps) {
  const [active, setActive] = useState(0);
  const lastStep = afterWrite ? 4 : 3;

  // See SourceWizard: the wizard used to advance with every required field
  // blank and only fail at submit.
  const missingForStep = (step: number): string[] => {
    if (step === 0) {
      // Same validators the fields use, so the Next button and the inline
      // errors always agree about what is wrong.
      return [
        validateName(sink.name),
        validateType(sink.type),
        validateVHost(sink.vhost, !embedded),
      ].filter(Boolean) as string[];
    }
    if (step === 1) {
      // The connection step, gated the same way Basics is: what this sink
      // minimally needs, named in the user's words.
      return missingConnectionFields('sink', sink.type, sink.config);
    }
    return [];
  };
  const missing = missingForStep(active);

  const nextStep = () => {
    if (missingForStep(active).length > 0) return;
    setActive((current) => (current < lastStep ? current + 1 : current));
  };
  const prevStep = () => setActive((current) => (current > 0 ? current - 1 : current));

  // A last resort for a stored sink whose type is not offered in SINK_TYPES.
  // It is not a safety net for the offered ones: falling through to the
  // *database* form is how "API / Webhook" came to ask for a host and a table,
  // and because that form never writes a `url`, the Next button it gates could
  // never enable. sinkConfigCoverage.test.tsx fails if an offered type relies
  // on this line.
  const SelectedConfig = configComponents[sink.type] || configComponents['database'];

  const fieldCount = availableFields?.length ?? 0;

  return (
    <Stack gap="xl">
      {/* Every other node refreshes its fields beside the list it shows; a sink
          reads the same fields in its mapping and had no way to. Above the
          stepper so it is there on every step, not only the one that maps. */}
      {onRefreshFields && (
        <Group justify="space-between" data-testid="sink-upstream-fields">
          <Text size="sm" c="dimmed">
            {fieldCount === 0
              ? 'No fields from upstream yet'
              : `${fieldCount} ${fieldCount === 1 ? 'field arrives' : 'fields arrive'} from upstream`}
          </Text>
          <Tooltip label="Refresh sample data and fields">
            <ActionIcon
              aria-label="Refresh sample data and fields"
              variant="subtle"
              color="blue"
              onClick={onRefreshFields}
              loading={isRefreshing}
            >
              <IconRefresh size="1rem" />
            </ActionIcon>
          </Tooltip>
        </Group>
      )}
      <Stepper active={active} onStepClick={setActive} allowNextStepsSelect={false}>
        <Stepper.Step 
          label="Basics" 
          description="Type & Identity" 
          icon={<IconInfoCircle size="1.1rem" />}
          completedIcon={<IconCheck size="1.1rem" />}
        >
          <Card withBorder padding="lg" radius="md" mt="md">
            <Stack gap="md">
              <Text fw={600} size="lg">Step 1: Sink Basics</Text>
              <Text size="sm" c="dimmed">Provide a unique name and select the destination type.</Text>
              <Divider />
              <SinkBasics 
                embedded={embedded}
                name={sink.name}
                onChangeName={(val) => handleSinkChange('name', val)}
                vhost={sink.vhost}
                onChangeVHost={(val) => handleSinkChange('vhost', val)}
                workerId={sink.worker_id}
                onChangeWorkerId={(val) => handleSinkChange('worker_id', val)}
                workspaceId={sink.workspace_id}
                onChangeWorkspaceId={(val) => handleSinkChange('workspace_id', val)}
                type={sink.type}
                onChangeType={(val) => handleSinkChange('type', val)}
                sequential={sink.sequential}
                onChangeSequential={(val) => handleSinkChange('sequential', val)}
                vhostOptions={availableVHostsList}
                workerOptions={workers.map(w => ({ value: w.id, label: w.name || w.id }))}
                workspaces={workspaces}
                sinkTypes={sinkTypes}
              />
            </Stack>
          </Card>
        </Stepper.Step>

        <Stepper.Step 
          label="Connection" 
          description="Access Details" 
          icon={<IconDatabase size="1.1rem" />}
          completedIcon={<IconCheck size="1.1rem" />}
        >
          <Card withBorder padding="lg" radius="md" mt="md">
            <Stack gap="md">
              <Text fw={600} size="lg">Step 2: Connection Settings</Text>
              <Text size="sm" c="dimmed">Configure how Hermod connects to the destination.</Text>
              <Divider />
              {testResult && (
                <Alert 
                  color={testResult.status === 'ok' ? 'green' : 'red'} 
                  title={testResult.status === 'ok' ? 'Connected' : 'Connection Failed'}
                  withCloseButton
                  onClose={() => setTestResult(null)}
                  style={{ whiteSpace: 'pre-line' }}
                >
                  {testResult.message}
                </Alert>
              )}
              <Suspense fallback={<Text>Loading config fields...</Text>}>
                {SelectedConfig && (
                  <SelectedConfig 
                    type={sink.type}
                    vhost={sink.vhost}
                    config={sink.config} 
                    updateConfig={updateConfig} 
                    handleSinkChange={handleSinkChange}
                    availableFields={availableFields}
                    incomingPayload={incomingPayload}
                    upstreamSource={upstreamSource}
                    {...discovery}
                  />
                )}
              </Suspense>
              <Group justify="flex-end">
                <Button 
                  variant="light" 
                  onClick={() => testMutation.mutate(sink)} 
                  loading={testMutation.isPending}
                >
                  Test Connection
                </Button>
              </Group>
            </Stack>
          </Card>
        </Stepper.Step>

        <Stepper.Step 
          label="Reliability" 
          description="Retries & Batching" 
          icon={<IconActivity size="1.1rem" />}
          completedIcon={<IconCheck size="1.1rem" />}
        >
          <Card withBorder padding="lg" radius="md" mt="md">
            <Stack gap="md">
              <Text fw={600} size="lg">Step 3: Reliability & Performance</Text>
              <Text size="sm" c="dimmed">Tune how messages are delivered and retried.</Text>
              <Divider />
              <RetryPolicyFields 
                maxRetries={sink.config.max_retries}
                retryInterval={sink.config.retry_interval}
                onChangeMaxRetries={(val) => updateConfig('max_retries', val)}
                onChangeRetryInterval={(val) => updateConfig('retry_interval', val)}
              />
              <Fieldset legend="Batching" radius="md">
                 <Stack gap="sm">
                   <TextInput 
                     label="Batch Size" 
                     type="number"
                     placeholder="100"
                     value={sink.config.batch_size || ''}
                     onChange={(e) => updateConfig('batch_size', e.target.value)}
                   />
                   <TextInput 
                     label="Batch Timeout" 
                     placeholder="1s"
                     value={sink.config.batch_timeout || ''}
                     onChange={(e) => updateConfig('batch_timeout', e.target.value)}
                   />
                 </Stack>
              </Fieldset>
            </Stack>
          </Card>
        </Stepper.Step>

        {afterWrite && (
          <Stepper.Step
            label="After the write"
            description="Continue & outputs"
            icon={<IconArrowsSplit2 size="1.1rem" />}
            completedIcon={<IconCheck size="1.1rem" />}
          >
            <Card withBorder padding="lg" radius="md" mt="md">
              <Stack gap="md">
                <Text fw={600} size="lg">Step 4: After the write</Text>
                <Text size="sm" c="dimmed">
                  What this node does once the record is written. This belongs to this workflow, not to the connection.
                </Text>
                <Divider />
                {afterWrite}
              </Stack>
            </Card>
          </Stepper.Step>
        )}

        <Stepper.Completed>
          <Card withBorder padding="xl" radius="md" mt="md" bg="var(--mantine-color-blue-light)">
            <Stack align="center" gap="md">
              <IconCheck size="3rem" color="var(--mantine-color-blue-6)" />
              <Text fw={700} size="xl">Ready to Go!</Text>
              <Text ta="center">Your sink is configured and tested. Click below to save it and start using it in workflows.</Text>
              <Button 
                size="lg" 
                onClick={() => submitMutation.mutate(sink)} 
                loading={submitMutation.isPending}
              >
                {isEditing ? 'Update Sink' : 'Create Sink'}
              </Button>
            </Stack>
          </Card>
        </Stepper.Completed>
      </Stepper>

      <Group justify="space-between" mt="xl">
        <Button variant="default" onClick={onCancel}>Cancel</Button>
        <Group>
          {active !== 0 && (
            <Button variant="default" onClick={prevStep}>
              Back
            </Button>
          )}
          {/* See SourceWizard: an existing sink is edited, not walked through. */}
          {isEditing && (
            <Tooltip
              label={missing.length ? `Fix this step first: ${missing.join(', ')}` : ''}
              disabled={missing.length === 0}
              withArrow
            >
              <span>
                <Button
                  onClick={() => submitMutation.mutate(sink)}
                  loading={submitMutation.isPending}
                  disabled={missing.length > 0}
                  leftSection={<IconDeviceFloppy size="1rem" />}
                >
                  Update Sink
                </Button>
              </span>
            </Tooltip>
          )}
          {active < lastStep && (
            <Button 
              onClick={nextStep} 
              disabled={missing.length > 0}
              variant={isEditing ? 'default' : 'filled'}
            >
              Next Step
            </Button>
          )}
        </Group>
      </Group>
    </Stack>
  );
}
