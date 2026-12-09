import { Paper, Table } from '@mantine/core';
import { useNavigate } from '@tanstack/react-router';
import type { MouseEvent, ReactNode } from 'react';

/**
 * The one list table: a bordered card, a quiet header row, rows separated by
 * a hairline. Every list page (Home's flows, Flows, Connections, Approvals,
 * Activity) uses it, so they line up and read alike.
 */
export function TableCard({ label, head, children, minWidth = 720, phoneFit }: {
  label: string; head: ReactNode; children: ReactNode; minWidth?: number;
  /**
   * On a phone, fit the screen instead of scrolling sideways: the minimum
   * width goes and cells marked `hermod-wide-col` are hidden. Without it the
   * table kept its desktop width and the name ran off the right edge.
   */
  phoneFit?: boolean;
}) {
  return (
    <Paper withBorder radius={10} className="hermod-table-card" data-phone-fit={phoneFit || undefined}>
      <Table.ScrollContainer minWidth={minWidth} type="native">
        <Table className="hermod-table" aria-label={label} withRowBorders={false} highlightOnHover>
          <Table.Thead>{head}</Table.Thead>
          <Table.Tbody>{children}</Table.Tbody>
        </Table>
      </Table.ScrollContainer>
    </Paper>
  );
}

/** Interactive controls inside a row keep their own click; the rest of the row opens it. */
function fromControl(e: MouseEvent): boolean {
  return Boolean((e.target as HTMLElement).closest('a,button,input,label,[role="menuitem"],[role="switch"],[data-row-ignore]'));
}

/**
 * A row that opens its page when clicked anywhere outside a control. The
 * row's name cell carries the real link, so the keyboard and a screen reader
 * reach the same page by the usual route.
 */
export function LinkRow({ to, params, children, selected }: { to: string; params?: Record<string, string>; children: ReactNode; selected?: boolean }) {
  const navigate = useNavigate();
  return (
    <Table.Tr
      className="hermod-link-row"
      data-selected={selected || undefined}
      onClick={(e) => { if (!fromControl(e)) navigate({ to, params } as never); }}
    >
      {children}
    </Table.Tr>
  );
}
