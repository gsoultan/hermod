import { Component } from 'react';
import type { ReactNode } from 'react';
import { Alert, Button, Group, Text } from '@mantine/core';
import { IconAlertTriangle, IconRefresh } from '@tabler/icons-react';

interface PanelBoundaryProps {
  /** What the panel is, as the user knows it: "Needs you", "Step settings". */
  name: string;
  children: ReactNode;
  /** When this changes, a failed panel is drawn again (a new step selected, say). */
  resetKey?: unknown;
}

interface PanelBoundaryState {
  error: Error | null;
  resetKey: unknown;
}

/**
 * Keeps an error thrown by one panel (a card, a drawer, a tab) inside that
 * panel. Only the whole page had a boundary, so one card that threw replaced
 * the page, including every part that still worked.
 *
 * Renders its children directly, with no wrapper element, so wrapping a panel
 * changes nothing about its layout. React reports what it caught to the root's
 * onCaughtError, which sends it to the server (src/lib/errorReporter.ts).
 */
export class PanelBoundary extends Component<PanelBoundaryProps, PanelBoundaryState> {
  public state: PanelBoundaryState = { error: null, resetKey: this.props.resetKey };

  public static getDerivedStateFromError(error: unknown): Partial<PanelBoundaryState> {
    return { error: error instanceof Error ? error : new Error(String(error)) };
  }

  public static getDerivedStateFromProps(props: PanelBoundaryProps, state: PanelBoundaryState): Partial<PanelBoundaryState> | null {
    if (props.resetKey !== state.resetKey) return { error: null, resetKey: props.resetKey };
    return null;
  }

  private retry = () => this.setState({ error: null });

  public render() {
    const { error } = this.state;
    if (!error) return this.props.children;
    return (
      <Alert color="red" variant="light" icon={<IconAlertTriangle size="1rem" />} title={`${this.props.name} could not be shown`}>
        <Group justify="space-between" wrap="nowrap" align="flex-start">
          <Text size="sm" style={{ wordBreak: 'break-word' }}>{error.message}</Text>
          <Button size="xs" variant="light" color="red" leftSection={<IconRefresh size="0.9rem" />} onClick={this.retry}>
            Try again
          </Button>
        </Group>
      </Alert>
    );
  }
}
