import { useState } from 'react';
import { FormRow } from '@/components/common/FormRow';
import {
  Alert, Badge, Button, Group, NumberInput, SegmentedControl, Select, Stack, TagsInput, Text, TextInput, Textarea,
} from '@mantine/core';
import { IconAlertCircle, IconApi, IconCheck, IconDatabase, IconList, IconPlayerPlay } from '@tabler/icons-react';
import { apiFetch } from '@/api';
import {
  OPTION_DB_TYPES, headersFromText, headersToText, type LoadedOption, type OptionsSource, type OptionsSourceKind,
} from './optionsSource';

/** A saved connection, as the source list gives it. */
export interface OptionConnection {
  id: string;
  name: string;
  type: string;
  vhost?: string;
}

interface OptionsSourceEditorProps {
  options: string[];
  source?: OptionsSource;
  onChange: (patch: { options?: string[]; options_source?: OptionsSource }) => void;
  /** The form's vhost: whose secrets and connections the choices use. */
  vhost?: string;
  connections?: OptionConnection[];
}

const sameVHost = (a?: string, b?: string) => (a || 'default') === (b || 'default');
const mono = { input: { fontFamily: 'var(--mantine-font-family-monospace)' } };

/**
 * The options of a dropdown, single choice or checkboxes field: typed in, or
 * loaded by the server from an API or a saved database connection.
 */
export function OptionsSourceEditor({ options, source, onChange, vhost, connections = [] }: OptionsSourceEditorProps) {
  const kind: OptionsSourceKind = source?.kind ?? 'static';
  const [headersText, setHeadersText] = useState(() => headersToText(source?.headers));
  const [test, setTest] = useState<{ loading?: boolean; error?: string; options?: LoadedOption[]; count?: number }>({});

  const set = (patch: Partial<OptionsSource>) => {
    setTest({});
    onChange({ options_source: { ...(source ?? { kind }), ...patch } as OptionsSource });
  };
  const setKind = (k: string) => {
    setTest({});
    if (k === 'static') onChange({ options_source: undefined });
    else onChange({ options_source: { ...(source ?? {}), kind: k as OptionsSourceKind } });
  };

  const dbs = connections
    .filter((c) => OPTION_DB_TYPES.includes(c.type) && sameVHost(c.vhost, vhost))
    .map((c) => ({ value: c.id, label: `${c.name} (${c.type})` }));

  const runTest = async () => {
    setTest({ loading: true });
    try {
      const res = await apiFetch('/api/form-options/test', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ vhost: vhost ?? '', source }),
        silent: true,
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || data.message || `the test answered ${res.status}`);
      setTest({ options: data.options ?? [], count: data.count ?? 0 });
    } catch (e) {
      setTest({ error: e instanceof Error ? e.message : String(e) });
    }
  };

  return (
    <Stack gap="sm">
      <div>
        <Text size="sm" fw={500} mb={4}>Options come from</Text>
        <SegmentedControl
          fullWidth
          size="xs"
          value={kind}
          onChange={setKind}
          aria-label="Options come from"
          data={[
            { value: 'static', label: <Group gap={4} justify="center" wrap="nowrap"><IconList size={14} />Typed in</Group> },
            { value: 'api', label: <Group gap={4} justify="center" wrap="nowrap"><IconApi size={14} />API</Group> },
            { value: 'database', label: <Group gap={4} justify="center" wrap="nowrap"><IconDatabase size={14} />Database</Group> },
          ]}
        />
      </div>

      {kind === 'static' && (
        <TagsInput
          label="Options"
          description="Enter options and press Enter"
          placeholder="Option 1"
          value={options}
          onChange={(val) => onChange({ options: val })}
        />
      )}

      {kind === 'api' && (
        <>
          <Group gap="xs" align="flex-end" wrap="nowrap">
            <Select
              label="Method"
              w={92}
              allowDeselect={false}
              data={['GET', 'POST']}
              value={source?.method ?? 'GET'}
              onChange={(v) => set({ method: (v as 'GET' | 'POST') ?? 'GET' })}
            />
            <TextInput
              label="API address"
              style={{ flex: 1 }}
              placeholder="https://api.example.com/cities"
              value={source?.url ?? ''}
              onChange={(e) => set({ url: e.target.value })}
            />
          </Group>
          <Textarea
            label="Headers"
            description="One per line, as Name: value. Write tokens as {{secret.NAME}}; they stay on the server."
            placeholder="Authorization: Bearer {{secret.CITY_API_TOKEN}}"
            autosize
            minRows={2}
            styles={mono}
            value={headersText}
            onChange={(e) => {
              setHeadersText(e.target.value);
              set({ headers: headersFromText(e.target.value) });
            }}
          />
          {source?.method === 'POST' && (
            <Textarea label="Body" placeholder='{"active": true}' autosize minRows={2} styles={mono}
              value={source?.body ?? ''} onChange={(e) => set({ body: e.target.value })} />
          )}
          <TextInput
            label="Path to the list"
            description="Where the list sits in the reply, e.g. data.items. Leave empty when the reply is the list."
            placeholder="data.items"
            value={source?.items_path ?? ''}
            onChange={(e) => set({ items_path: e.target.value })}
          />
          <FormRow>
            <TextInput label="Value field" description="What is saved" placeholder="id"
              value={source?.value_path ?? ''} onChange={(e) => set({ value_path: e.target.value })} />
            <TextInput label="Label field" description="What people see" placeholder="name"
              value={source?.label_path ?? ''} onChange={(e) => set({ label_path: e.target.value })} />
          </FormRow>
        </>
      )}

      {kind === 'database' && (
        <>
          <Select
            label="Connection"
            description={dbs.length ? 'A saved database connection in this form’s vhost' : undefined}
            placeholder={dbs.length ? 'Choose a connection' : 'No database connections in this vhost'}
            data={dbs}
            value={source?.source_id ?? null}
            onChange={(v) => set({ source_id: v ?? '' })}
            searchable
            nothingFoundMessage="No connection by that name"
          />
          <Textarea
            label="Query"
            description="One SELECT. It runs read-only, so it can never change data."
            placeholder="SELECT id, name FROM cities WHERE active ORDER BY name"
            autosize
            minRows={3}
            styles={mono}
            value={source?.query ?? ''}
            onChange={(e) => set({ query: e.target.value })}
          />
          <FormRow>
            <TextInput label="Value column" description="Empty: the first column" placeholder="id"
              value={source?.value_column ?? ''} onChange={(e) => set({ value_column: e.target.value })} />
            <TextInput label="Label column" description="Empty: the value" placeholder="name"
              value={source?.label_column ?? ''} onChange={(e) => set({ label_column: e.target.value })} />
          </FormRow>
        </>
      )}

      {kind !== 'static' && (
        <>
          <NumberInput
            label="Refresh every (minutes)"
            description="Loaded choices are kept this long. If loading fails, the last ones stay for up to a day."
            min={0}
            max={1440}
            value={source?.cache_seconds ? source.cache_seconds / 60 : 5}
            onChange={(v) => set({ cache_seconds: Math.round((Number(v) || 0) * 60) })}
          />
          <Group justify="space-between" align="center">
            <Text size="xs" c="dimmed" style={{ flex: 1 }}>
              The server loads these when the page opens and checks each answer against them.
            </Text>
            <Button size="xs" variant="light" leftSection={<IconPlayerPlay size={14} />} loading={test.loading} onClick={runTest}>
              Test
            </Button>
          </Group>
          {test.error && (
            <Alert color="red" variant="light" icon={<IconAlertCircle size={16} />} title="The options could not be loaded">
              {test.error}
            </Alert>
          )}
          {test.options && (
            <Alert color="teal" variant="light" icon={<IconCheck size={16} />}
              title={`${test.count} ${test.count === 1 ? 'option' : 'options'} loaded`}>
              <Group gap={6}>
                {test.options.slice(0, 12).map((o) => (
                  <Badge key={o.value} variant="outline" color="gray" tt="none" title={`saved as ${o.value}`}>{o.label}</Badge>
                ))}
                {(test.count ?? 0) > 12 && <Text size="xs" c="dimmed">and {(test.count ?? 0) - 12} more</Text>}
              </Group>
            </Alert>
          )}
        </>
      )}
    </Stack>
  );
}
