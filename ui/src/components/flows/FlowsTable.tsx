import { Checkbox, Switch, Table, Text, VisuallyHidden } from '@mantine/core';
import { IconChevronRight } from '@tabler/icons-react';
import { Link } from '@tanstack/react-router';
import type { ReactNode } from 'react';
import type { Workflow } from '@/types';
import { StatePill } from '@/components/rows';
import { LinkRow, TableCard } from '@/components/table/TableCard';
import { ago, rateText } from '@/pages/workflows/flowsModel';
import { flowState } from './FlowRow';
import { useNow } from '@/hooks/useNow';

interface FlowsTableProps {
  flows: Workflow[];
  rates: Record<string, number>;
  lastEvent: Record<string, number>;
  now?: number;
  /** Omit for someone who may not turn flows on and off: no switch column. */
  onToggle?: (flow: Workflow) => void;
  togglingId?: string;
  /** A checkbox column, for acting on several at once. */
  selection?: { selected: string[]; onChange: (ids: string[]) => void };
  /** The ⋯ menu of a row. */
  menu?: (flow: Workflow) => ReactNode;
  /** A line under the name: virtual host, workspace, worker. */
  detail?: (flow: Workflow) => ReactNode;
}

/** What waits under a flow's state: messages at the source, or why it stopped. */
function stateNote(flow: Workflow): string | null {
  if (flow.halt) return 'a message failed for good';
  if (flow.active && (flow.total_lag ?? 0) > 0) return `${(flow.total_lag ?? 0).toLocaleString('en-US')} waiting`;
  return null;
}

/**
 * Flows as a table: name, state, throughput, when it last moved, and optionally a switch, a ⋯ and a
 * selection box. Home shows the first few; Flows shows them all.
 */
export function FlowsTable({ flows, rates, lastEvent, now: nowProp, onToggle, togglingId, selection, menu, detail }: FlowsTableProps) {
  // A clock, not Date.now() in render: "5m ago" keeps moving on an idle page,
  // and a re-render for any other reason does not change what it says.
  const clock = useNow(nowProp === undefined, 30_000);
  const now = nowProp ?? clock;
  const allSelected = selection && flows.length > 0 && flows.every((f) => selection.selected.includes(f.id));
  return (
    <TableCard
      label="Flows"
      minWidth={860}
      phoneFit
      head={(
        <Table.Tr>
          {selection && (
            <Table.Th w={44} className="hermod-wide-col">
              <Checkbox
                size="xs"
                aria-label="Select every flow shown"
                checked={Boolean(allSelected)}
                indeterminate={!allSelected && selection.selected.length > 0}
                onChange={(e) => selection.onChange(e.currentTarget.checked ? flows.map((f) => f.id) : [])}
              />
            </Table.Th>
          )}
          {/* No route, in a column or under the name: as a column a long
              route kept its whole width and the name shrank to "Mu…", and
              under the name it still crowded the row. The name has all the
              width the fixed columns leave. */}
          <Table.Th>Name</Table.Th>
          <Table.Th w={120} className="hermod-fit-col">Status</Table.Th>
          <Table.Th w={100} className="hermod-num hermod-wide-col">Throughput</Table.Th>
          <Table.Th w={110} className="hermod-wide-col">Last event</Table.Th>
          {onToggle && <Table.Th w={56} className="hermod-wide-col"><VisuallyHidden>On</VisuallyHidden></Table.Th>}
          {menu && <Table.Th w={44} className="hermod-wide-col"><VisuallyHidden>More</VisuallyHidden></Table.Th>}
          <Table.Th className="hermod-chev"><VisuallyHidden>Open</VisuallyHidden></Table.Th>
        </Table.Tr>
      )}
    >
      {flows.map((flow) => {
        const state = flowState(flow);
                const note = stateNote(flow);
        const isSelected = selection?.selected.includes(flow.id);
        return (
          <LinkRow key={flow.id} to="/workflows/$id" params={{ id: flow.id }} selected={isSelected}>
            {selection && (
              <Table.Td className="hermod-wide-col">
                <Checkbox
                  size="xs"
                  aria-label={`Select ${flow.name}`}
                  checked={Boolean(isSelected)}
                  onChange={(e) => selection.onChange(e.currentTarget.checked ? [...selection.selected, flow.id] : selection.selected.filter((id) => id !== flow.id))}
                />
              </Table.Td>
            )}
            <Table.Td style={{ maxWidth: 0 }}>
              <Text component={Link} to="/workflows/$id" params={{ id: flow.id } as never} className="hermod-name hermod-name-wrap" title={flow.name}>
                {flow.name}
              </Text>
              {detail?.(flow) && <Text className="hermod-sub" truncate="end">{detail(flow)}</Text>}
            </Table.Td>
            <Table.Td className="hermod-fit-col">
              <StatePill tone={state.tone} quiet>{state.label}</StatePill>
              {note && <Text className="hermod-sub">{note}</Text>}
            </Table.Td>
            <Table.Td className="hermod-num hermod-wide-col">{flow.active ? rateText(rates[flow.id]) : '—'}</Table.Td>
            <Table.Td className="hermod-sub hermod-wide-col">{ago(lastEvent[flow.id], now)}</Table.Td>
            {onToggle && (
              <Table.Td className="hermod-wide-col">
                <Switch
                  size="sm"
                  checked={flow.active}
                  disabled={togglingId === flow.id}
                  onChange={() => onToggle(flow)}
                  aria-label={flow.active ? `Turn off ${flow.name}` : `Turn on ${flow.name}`}
                />
              </Table.Td>
            )}
            {menu && <Table.Td className="hermod-wide-col">{menu(flow)}</Table.Td>}
            <Table.Td className="hermod-chev"><IconChevronRight size={16} aria-hidden /></Table.Td>
          </LinkRow>
        );
      })}
    </TableCard>
  );
}
