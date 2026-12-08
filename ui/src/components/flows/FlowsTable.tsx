import { Box, Checkbox, Switch, Table, Text, VisuallyHidden } from '@mantine/core';
import { IconArrowRight, IconChevronRight } from '@tabler/icons-react';
import { Link } from '@tanstack/react-router';
import type { ReactNode } from 'react';
import type { Workflow } from '@/types';
import { StatePill } from '@/components/rows';
import { LinkRow, TableCard } from '@/components/table/TableCard';
import { Endpoint } from '@/components/connections/ConnectionLogo';
import { ago, flowEnds, rateText } from '@/pages/workflows/flowsModel';
import { flowState } from './FlowRow';

interface FlowsTableProps {
  flows: Workflow[];
  /** Sources and sinks by id, to draw each route with its ends' marks. */
  connections: Record<string, { name: string; type?: string }>;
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
 * Flows as a table: name, route (source → sink, each with its type's mark),
 * state, throughput, when it last moved, and optionally a switch, a ⋯ and a
 * selection box. Home shows the first few; Flows shows them all.
 */
export function FlowsTable({ flows, connections, rates, lastEvent, now = Date.now(), onToggle, togglingId, selection, menu, detail }: FlowsTableProps) {
  const allSelected = selection && flows.length > 0 && flows.every((f) => selection.selected.includes(f.id));
  return (
    <TableCard
      label="Flows"
      minWidth={860}
      head={(
        <Table.Tr>
          {selection && (
            <Table.Th w={44}>
              <Checkbox
                size="xs"
                aria-label="Select every flow shown"
                checked={Boolean(allSelected)}
                indeterminate={!allSelected && selection.selected.length > 0}
                onChange={(e) => selection.onChange(e.currentTarget.checked ? flows.map((f) => f.id) : [])}
              />
            </Table.Th>
          )}
          {/* The route rides under the name rather than in a column of its
              own: as a column, a long route kept its whole width and the name
              shrank to "Mu…". The name now has all the width the fixed
              columns leave. */}
          <Table.Th>Name</Table.Th>
          <Table.Th w={120}>Status</Table.Th>
          <Table.Th w={100} className="hermod-num">Throughput</Table.Th>
          <Table.Th w={110}>Last event</Table.Th>
          {onToggle && <Table.Th w={56}><VisuallyHidden>On</VisuallyHidden></Table.Th>}
          {menu && <Table.Th w={44}><VisuallyHidden>More</VisuallyHidden></Table.Th>}
          <Table.Th className="hermod-chev"><VisuallyHidden>Open</VisuallyHidden></Table.Th>
        </Table.Tr>
      )}
    >
      {flows.map((flow) => {
        const state = flowState(flow);
        const ends = flowEnds(flow, connections);
        const note = stateNote(flow);
        const isSelected = selection?.selected.includes(flow.id);
        return (
          <LinkRow key={flow.id} to="/workflows/$id" params={{ id: flow.id }} selected={isSelected}>
            {selection && (
              <Table.Td>
                <Checkbox
                  size="xs"
                  aria-label={`Select ${flow.name}`}
                  checked={Boolean(isSelected)}
                  onChange={(e) => selection.onChange(e.currentTarget.checked ? [...selection.selected, flow.id] : selection.selected.filter((id) => id !== flow.id))}
                />
              </Table.Td>
            )}
            <Table.Td style={{ maxWidth: 0 }}>
              <Text component={Link} to="/workflows/$id" params={{ id: flow.id } as never} className="hermod-name" truncate="end" display="block" title={flow.name}>
                {flow.name}
              </Text>
              <Box className="hermod-route hermod-route-under">
                {ends.from || ends.to ? (
                  <>
                    {ends.from ? <Endpoint type={ends.from.type} name={ends.from.name} /> : <Text inherit>no source yet</Text>}
                    <IconArrowRight size={13} aria-label="to" style={{ flex: 'none' }} />
                    {ends.to ? <Endpoint type={ends.to.type} name={ends.to.name} /> : <Text inherit>no sink yet</Text>}
                    {ends.moreSinks > 0 && <Text inherit style={{ flex: 'none' }}>+{ends.moreSinks}</Text>}
                  </>
                ) : (
                  <Text inherit>No steps yet</Text>
                )}
                {detail?.(flow) && (
                  <>
                    <span aria-hidden style={{ flex: 'none' }}>·</span>
                    <Text inherit style={{ flex: 'none' }}>{detail(flow)}</Text>
                  </>
                )}
              </Box>
            </Table.Td>
            <Table.Td>
              <StatePill tone={state.tone} quiet>{state.label}</StatePill>
              {note && <Text className="hermod-sub">{note}</Text>}
            </Table.Td>
            <Table.Td className="hermod-num">{flow.active ? rateText(rates[flow.id]) : '—'}</Table.Td>
            <Table.Td className="hermod-sub">{ago(lastEvent[flow.id], now)}</Table.Td>
            {onToggle && (
              <Table.Td>
                <Switch
                  size="sm"
                  checked={flow.active}
                  disabled={togglingId === flow.id}
                  onChange={() => onToggle(flow)}
                  aria-label={flow.active ? `Turn off ${flow.name}` : `Turn on ${flow.name}`}
                />
              </Table.Td>
            )}
            {menu && <Table.Td>{menu(flow)}</Table.Td>}
            <Table.Td className="hermod-chev"><IconChevronRight size={16} aria-hidden /></Table.Td>
          </LinkRow>
        );
      })}
    </TableCard>
  );
}
