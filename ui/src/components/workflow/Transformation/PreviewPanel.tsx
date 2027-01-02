import { Alert, Badge, Button, Card, Code, Divider, Group, ScrollArea, Stack, Text, SegmentedControl, ActionIcon, Tooltip as MantineTooltip, Box } from '@mantine/core';
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { IconAlertCircle, IconCheck, IconCopy, IconEye, IconGitCompare, IconInfoCircle, IconPlayerPlay } from '@tabler/icons-react';
import { getValByPath, preparePayload } from '../../../utils/transformationUtils';

interface PreviewPanelProps {
  title?: string;
  loading?: boolean;
  error?: string | null;
  result?: unknown;
  original?: unknown;
  onRun?: () => void;
  /**
   * The field this node writes its output to, when it has one. The panel states
   * what happened to it, because the raw JSON does not: an enrichment that found
   * no row passes the message through unchanged and without an error, so a miss
   * and a working lookup render identically.
   */
  targetField?: string;
  /**
   * Pulls a sample from the upstream source. Offered only when there is no
   * input to preview: a queue is never read until someone asks, so a node behind
   * one starts with nothing to run on.
   */
  onFetchSample?: () => void;
  fetchingSample?: boolean;
  /**
   * The node previews only when Run Preview is pressed -- it writes, or it
   * costs money -- so a
   * fetched sample does not start a run.
   */
  runsOnDemand?: boolean;
  /**
   * The branch a routing node (If, Switch, Router) sent the message down. Such
   * a node never changes the message, so without this the panel had nothing to
   * show but the input again -- and called that a mismatch.
   */
  branch?: string | null;
  /** What running the node costs, for one that calls a paid service. */
  cost?: ReactNode;
}

/** Short enough to sit on one line; the full value is in the JSON below. */
function summarise(value: unknown): string {
  let text: string;
  try {
    text = typeof value === 'string' ? value : JSON.stringify(value);
  } catch {
    return '(unserialisable)';
  }
  if (text === undefined) return String(value);
  return text.length > 120 ? text.slice(0, 120) + '…' : text;
}

// stableJson serialises with sorted keys so two equal messages compare equal
// regardless of the order their fields happened to arrive in.
const stableJson = (v: unknown): string => {
  const seen = new WeakSet<object>();
  const walk = (x: any): any => {
    if (x === null || typeof x !== 'object') return x;
    if (seen.has(x)) return '[circular]';
    seen.add(x);
    if (Array.isArray(x)) return x.map(walk);
    return Object.keys(x)
      .sort()
      .reduce((acc: Record<string, any>, k) => {
        acc[k] = walk(x[k]);
        return acc;
      }, {});
  };
  try {
    return JSON.stringify(walk(v));
  } catch {
    return '';
  }
};

type ViewMode = 'transformed' | 'original' | 'diff';

/** Shallow-ish diff used when the worker is unavailable. Mirrors diffWorker. */
function simpleDiff(orig: any, trans: any): any {
  if (orig === trans) return {};
  if (!orig || typeof orig !== 'object' || !trans || typeof trans !== 'object') return trans;
  const d: any = {};
  for (const k of Object.keys(trans)) {
    if (JSON.stringify(orig[k]) !== JSON.stringify(trans[k])) d[k] = trans[k];
  }
  return d;
}

export function PreviewPanel({ title = 'Preview', loading, error, result, original, onRun, targetField, onFetchSample, fetchingSample, runsOnDemand, branch, cost }: PreviewPanelProps) {
  const [viewMode, setViewMode] = useState<ViewMode>('transformed');
  const [copied, setCopied] = useState(false);

  const isArray = Array.isArray(result);

  const workerRef = useRef<Worker | null>(null);
  const seqRef = useRef(0);
  const [diffData, setDiffData] = useState<any | null>(null);
  // The inputs diffData was computed from. The diff is loading whenever the
  // pane wants a diff of inputs other than those, which is derived here rather
  // than flagged from the effect, so no extra render is needed to show it.
  const [diffOf, setDiffOf] = useState<{ original: unknown; result: unknown } | null>(null);

  useEffect(() => {
    return () => {
      workerRef.current?.terminate();
      workerRef.current = null;
    };
  }, []);

  // Only diff when the diff tab is actually showing.
  //
  // This effect used to run on every change of `original`/`result` regardless of
  // tab, so the worker was spun up and re-posted even for users who never opened
  // Diff — and because it flipped `diffLoading` on each pass, the pane swapped to
  // a "computing diff…" placeholder and back once per preview.
  const wantsDiff = viewMode === 'diff' && !!original;

  useEffect(() => {
    if (!wantsDiff) return;

    const id = ++seqRef.current;
    const settle = (value: any) => {
      // Ignore anything but the newest request: an older, slower diff must never
      // overwrite a newer one.
      if (id !== seqRef.current) return;
      setDiffData(value);
      setDiffOf({ original, result });
    };
    const fallback = () => settle(simpleDiff(original as any, result as any));

    try {
      if (!workerRef.current) {
        workerRef.current = new Worker(new URL('../../../workers/diffWorker.ts', import.meta.url), { type: 'module' });
        workerRef.current.onerror = fallback;
        workerRef.current.onmessageerror = fallback;
      }
      workerRef.current.onmessage = (ev: MessageEvent<{ id: number; result: any }>) => {
        if (ev.data?.id === seqRef.current) settle(ev.data.result);
      };
      workerRef.current.postMessage({ id, original, transformed: result });
    } catch {
      fallback();
    }
  }, [wantsDiff, original, result]);

  const displayData = viewMode === 'original' ? original : viewMode === 'diff' ? diffData : result;

  // Serialise once per change rather than on every render.
  //
  // Nothing here clears the displayed value while a refresh is in flight:
  // `previewResult` upstream is only ever assigned on success, and `diffData`
  // below is only replaced by a completed diff. That is what keeps the pane
  // stable — it holds the last result and dims it, rather than dropping to
  // "// Loading..." and back on every re-run.
  const serialised = useMemo(() => {
    if (displayData === undefined || displayData === null) return null;
    try {
      return JSON.stringify(displayData, null, 2);
    } catch {
      return '// Result contains a circular reference and cannot be displayed.';
    }
  }, [displayData]);

  // Resolve the target field the same way the rest of the editor does: through
  // preparePayload, which hoists a CDC "after" image to the root. Without that
  // the panel would report "not produced" for a field that is plainly there,
  // just one level down from where every field picker says it lives.
  const targetOutcome = useMemo(() => {
    const path = (targetField || '').replace(/^\$\./, '');
    if (!path || result === undefined || result === null) return null;
    const message = Array.isArray(result) ? result[0] : result;
    const value = getValByPath(preparePayload(message), path);
    return { path, value, found: value !== undefined };
  }, [targetField, result]);

  const diffLoading = wantsDiff && (diffOf?.original !== original || diffOf?.result !== result);
  const busy = !!loading || diffLoading;
  // Nothing to run the node on. Run Preview returned without doing or saying
  // anything in this state, and the reason sat in another column of the drawer.
  const noInput = original === undefined || original === null;
  const body = serialised ?? (busy ? '// Loading…' : '// No preview yet');
  const showsStaleWhileBusy = busy && serialised !== null;
  const diffIsEmpty =
    viewMode === 'diff' && !busy && !!diffData && typeof diffData === 'object' && Object.keys(diffData).length === 0;

  // A node that returns its input unchanged is reported in every view, not only
  // in Diff.
  //
  // "No changes detected" already existed, but only once the reader thought to
  // open the Diff tab — so the default view showed a node quietly doing nothing
  // and looking exactly like a node that had worked. That is the shape of a
  // decrypt node pointed at a field it cannot read: the value comes back
  // identical, with no error anywhere to say why.
  // A routing node leaves the message as it is by design; which way it sent the
  // message is its result, shown on its own line below.
  const routed = typeof branch === 'string' && !busy && !error;
  const madeNoChange = useMemo(() => {
    if (routed || busy || error || result === undefined || result === null || original === undefined || original === null) {
      return false;
    }
    const a = stableJson(original);
    return a !== '' && a === stableJson(result);
  }, [routed, busy, error, original, result]);

  const copyToClipboard = () => {
    navigator.clipboard.writeText(body);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  return (
    <Card withBorder shadow="sm" radius="md" p="md" h="100%" style={{ display: 'flex', flexDirection: 'column' }} data-testid="live-preview">
      <Stack h="100%" gap="xs">
        <Group justify="space-between" align="center">
          <Group gap="xs">
            <IconEye size="1.2rem" color="var(--mantine-color-blue-7)" />
            <Text size="xs" fw={700} c="dimmed">{title}</Text>
            {/* Trailing item of a space-between row, so showing it shifts
                nothing; the pane's stability comes from holding the last body
                text below, not from reserving this badge's box. */}
            {busy && <Badge color="blue" variant="light" size="xs">Running</Badge>}
          </Group>
          <Button size="compact-xs" variant="light" leftSection={<IconPlayerPlay size="0.8rem" />} onClick={onRun} loading={!!loading} disabled={noInput}>
            Run Preview
          </Button>
        </Group>

        {cost}

        <Divider />

        <Group justify="space-between" align="center">
          <SegmentedControl
            size="xs"
            value={viewMode}
            onChange={(val) => setViewMode(val as ViewMode)}
            data={[
              { label: 'Result', value: 'transformed' },
              { label: 'Diff', value: 'diff', disabled: !original },
              { label: 'Input', value: 'original', disabled: !original },
            ]}
          />
          <MantineTooltip label={copied ? 'Copied!' : 'Copy to clipboard'}>
            <ActionIcon
              aria-label={copied ? 'Copied to clipboard' : 'Copy preview to clipboard'}
              variant="subtle"
              color={copied ? 'green' : 'gray'}
              onClick={copyToClipboard}
              size="sm"
            >
              {copied ? <IconCheck size="1rem" /> : <IconCopy size="1rem" />}
            </ActionIcon>
          </MantineTooltip>
        </Group>

        {targetOutcome && !error && (
          <Stack gap={2} data-testid="preview-target-field">
            <Group gap={6} wrap="nowrap">
              <Badge size="xs" variant="light" color={targetOutcome.found ? 'teal' : 'orange'}>
                {targetOutcome.found ? 'Target field' : 'Not produced'}
              </Badge>
              <Text size="xs" fw={600} truncate>{targetOutcome.path}</Text>
            </Group>
            {/* Its own line, wrapping rather than truncating. Inline beside the
                path, the panel's width cut the miss explanation down to
                "nothing at t…" — which is the one line a confused operator
                most needs to read. */}
            <Text size="xs" c="dimmed" lineClamp={2}>
              {targetOutcome.found
                ? summarise(targetOutcome.value)
                : 'nothing at this path — the lookup matched no row, or the key path resolved to nothing'}
            </Text>
          </Stack>
        )}

        {routed && (
          <Group gap={6} wrap="nowrap" data-testid="preview-branch">
            <Badge size="sm" variant="light" color={branch === 'false' ? 'orange' : 'teal'}>
              Branch taken
            </Badge>
            <Text size="sm" fw={700} ff="monospace" truncate>{branch}</Text>
          </Group>
        )}

        {madeNoChange && (
          <Alert color="yellow" icon={<IconAlertCircle size="1rem" />} p="xs">
            <Text size="xs">
              This node returned the message unchanged. If you expected it to
              change something, the configuration is not matching your data —
              check that the field names exist on the message, and that any
              format or encoding settings describe how the value was written.
            </Text>
          </Alert>
        )}

        {error ? (
          <Alert color="red" icon={<IconAlertCircle size="1rem" />} p="xs">
            <Text size="xs">{error}</Text>
          </Alert>
        ) : noInput && serialised === null ? (
          <Alert color="blue" icon={<IconInfoCircle size="1rem" />} p="xs" data-testid="preview-no-input">
            <Stack gap="xs" align="flex-start">
              <Text size="xs">
                No sample message yet, so there is nothing to run this node on. A
                queue or stream is only read when you ask —{' '}
                {runsOnDemand
                  ? 'fetch one message, then press Run Preview.'
                  : 'fetch one message and the preview runs on it.'}
              </Text>
              {onFetchSample && (
                <Button size="compact-xs" variant="light" onClick={onFetchSample} loading={!!fetchingSample}>
                  Fetch a sample
                </Button>
              )}
            </Stack>
          </Alert>
        ) : (
          <Box flex={1} style={{ position: 'relative', overflow: 'hidden' }}>
            <ScrollArea h="100%" offsetScrollbars type="auto">
              <Code
                block
                style={{
                  fontSize: 'var(--mantine-font-size-xs)',
                  background: 'transparent',
                  // Dim rather than blank: the reader keeps their place and the
                  // pane keeps its height while the next result arrives.
                  opacity: showsStaleWhileBusy ? 0.55 : 1,
                  transition: 'opacity 120ms linear',
                }}
                aria-busy={busy || undefined}
              >
                {body}
              </Code>
            </ScrollArea>
            {diffIsEmpty && (
              <Box style={{ position: 'absolute', inset: 0, display: 'flex', alignItems: 'center', justifyContent: 'center', background: 'var(--mantine-color-body)', opacity: 0.85 }}>
                <Group gap="xs">
                  <IconGitCompare size="1rem" color="gray" />
                  <Text size="xs" c="dimmed">No changes detected</Text>
                </Group>
              </Box>
            )}
          </Box>
        )}

        {isArray && !error && (
          <Text size="xs" c="dimmed" ta="right">
            {(result as any[]).length} items in result
          </Text>
        )}
      </Stack>
    </Card>
  );
}
