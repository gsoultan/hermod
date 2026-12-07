import { useState } from 'react';
import { NumberInput, Stack, Switch, Text } from '@mantine/core';
import { DurationInput } from '@/components/shared/DurationInput';

interface RetryPolicyFieldsProps {
  maxRetries: string | number | undefined;
  retryInterval: string | undefined;
  onChangeMaxRetries: (value: string) => void;
  onChangeRetryInterval: (value: string) => void;
}

const isSet = (v: unknown) => String(v ?? '').trim() !== '';

/**
 * A sink's tries and wait. By default a sink uses its workflow's, set under
 * "When a message fails"; a sink that needs its own turns the switch off.
 * Empty fields are what "use the workflow's" is stored as: the engine falls
 * back to the workflow for each one left empty.
 */
export function RetryPolicyFields({
  maxRetries,
  retryInterval,
  onChangeMaxRetries,
  onChangeRetryInterval,
}: RetryPolicyFieldsProps) {
  const [own, setOwn] = useState(isSet(maxRetries) || isSet(retryInterval));

  return (
    <Stack gap="sm">
      <Switch
        label="Use the workflow's retry settings"
        description={own
          ? 'This sink keeps tries and a wait of its own, whatever the workflow says.'
          : 'Tries and the wait between them come from each workflow that writes here.'}
        checked={!own}
        onChange={(e) => {
          const useWorkflow = e.currentTarget.checked;
          setOwn(!useWorkflow);
          if (useWorkflow) {
            onChangeMaxRetries('');
            onChangeRetryInterval('');
          } else {
            if (!isSet(maxRetries)) onChangeMaxRetries('3');
            if (!isSet(retryInterval)) onChangeRetryInterval('1s');
          }
        }}
        size="xs"
      />
      {own && (
        <>
          <NumberInput
            label="Tries per message"
            description="The first try counts. 1 means no retry."
            value={isSet(maxRetries) ? Number(maxRetries) : ''}
            onChange={(v) => onChangeMaxRetries(v === '' ? '' : String(Math.max(1, Number(v) || 1)))}
            min={1}
            max={100}
            size="xs"
            w={160}
          />
          <DurationInput
            label="Wait before trying again"
            value={retryInterval ?? ''}
            onChange={onChangeRetryInterval}
          />
        </>
      )}
      {!own && <Text size="xs" c="dimmed">Set them on the workflow, under When a message fails.</Text>}
    </Stack>
  );
}
