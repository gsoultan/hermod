import { Table, Text, UnstyledButton, VisuallyHidden } from '@mantine/core';
import { IconChevronRight } from '@tabler/icons-react';
import { StatePill, type Tone } from '@/components/rows';
import { TableCard } from '@/components/table/TableCard';
import { ago } from '@/pages/workflows/flowsModel';
import { formatDateTime } from '@/utils/dateUtils';
import { useNow } from '@/hooks/useNow';

export interface FlowLog {
  id: string;
  timestamp: string;
  level: string;
  message: string;
  action?: string;
}

const LEVEL_TONE: Record<string, Tone> = { ERROR: 'err', WARN: 'warn', WARNING: 'warn', INFO: 'info', DEBUG: 'off' };

/** "CREATE" → "Create", "WORKFLOW_START" → "Workflow start". */
function words(s: string): string {
  const t = s.replace(/_/g, ' ').toLowerCase();
  return t.charAt(0).toUpperCase() + t.slice(1);
}

/**
 * A flow's log lines as the one list table: when, a quiet level dot, the
 * message with room for two lines, and what it was about. The whole row opens
 * the line; the message is its button, so the keyboard reaches it too.
 */
export function FlowLogsTable({ logs, onOpen, now: nowProp }: { logs: FlowLog[]; onOpen: (log: FlowLog) => void; now?: number }) {
  const clock = useNow(nowProp === undefined, 30_000);
  const now = nowProp ?? clock;
  return (
    <TableCard
      label="Logs"
      minWidth={720}
      phoneFit
      head={(
        <Table.Tr>
          <Table.Th w={120} className="hermod-fit-col">Time</Table.Th>
          <Table.Th w={100} className="hermod-wide-col">Level</Table.Th>
          <Table.Th>Message</Table.Th>
          <Table.Th w={140} className="hermod-wide-col">Action</Table.Th>
          <Table.Th className="hermod-chev"><VisuallyHidden>Open</VisuallyHidden></Table.Th>
        </Table.Tr>
      )}
    >
      {logs.length === 0 ? (
        <Table.Tr>
          <Table.Td colSpan={5}>
            <Text size="sm" c="dimmed" ta="center" py="lg">No logs for this flow yet.</Text>
          </Table.Td>
        </Table.Tr>
      ) : logs.map((log) => {
        const at = Date.parse(log.timestamp);
        return (
          <Table.Tr key={log.id} className="hermod-link-row" onClick={() => onOpen(log)}>
            <Table.Td className="hermod-sub hermod-fit-col" title={formatDateTime(log.timestamp)}>
              {Number.isNaN(at) ? '—' : ago(at, now)}
            </Table.Td>
            <Table.Td className="hermod-wide-col">
              <StatePill tone={LEVEL_TONE[log.level?.toUpperCase()] ?? 'off'} quiet>{words(log.level || 'Info')}</StatePill>
            </Table.Td>
            <Table.Td style={{ maxWidth: 0 }}>
              <UnstyledButton
                className="hermod-name hermod-name-wrap hermod-log-message"
                title={log.message}
                onClick={(e) => { e.stopPropagation(); onOpen(log); }}
              >
                {log.message}
              </UnstyledButton>
            </Table.Td>
            <Table.Td className="hermod-sub hermod-wide-col">{log.action ? words(log.action) : '—'}</Table.Td>
            <Table.Td className="hermod-chev"><IconChevronRight size={16} aria-hidden /></Table.Td>
          </Table.Tr>
        );
      })}
    </TableCard>
  );
}
