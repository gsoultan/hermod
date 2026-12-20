import { useEffect, useRef, useState } from 'react';
import {
  Accordion,
  Alert,
  Badge,
  Button,
  Code,
  Group,
  Loader,
  Paper,
  Progress,
  Stack,
  Table,
  Text,
  TextInput,
  Textarea,
  ThemeIcon,
} from '@mantine/core';
import {
  IconAlertTriangle,
  IconArrowUp,
  IconBell,
  IconCircleCheck,
  IconDeviceMobile,
  IconPhoto,
  IconSend,
} from '@tabler/icons-react';
import { apiFetch } from '@/api';
import { errorBodyText, errorMessage } from '@/lib/errorFields';

/** What POST /api/sinks/fcm/preview answers with. */
interface FcmPreview {
  /** The FCM message as it goes on the wire. Absent when the sink refuses the row. */
  message?: {
    token?: string;
    topic?: string;
    condition?: string;
    notification?: { title?: string; body?: string; image?: string };
    data?: Record<string, string>;
    [key: string]: unknown;
  };
  recipients: number;
  /** The data map's size before the oversize choice acted on it, and after. */
  data_bytes: number;
  sent_data_bytes: number;
  limit: number;
  largest?: Array<{ key: string; bytes: number }>;
  /** The failure a run would report for this row. */
  refused?: string;
  /** The setting it is about, its label on the form, and what to change. */
  refused_field?: string;
  refused_label?: string;
  refused_fix?: string;
  sample: Record<string, unknown>;
}

/** How long the form must sit still before it is previewed again. */
const SETTLE_MS = 350;

const count = (n: number) => n.toLocaleString('en-US');

/** What the form shows under a setting the preview says a row gets wrong. */
export interface FcmRefusal {
  /** The configuration key; empty when the refusal is about no one setting. */
  field: string;
  label: string;
  /** What is wrong, without the sink's prefix or the setting's name. */
  problem: string;
  fix: string;
}

/**
 * The refusal as a reader wants it: what is wrong with which setting, and
 * apart from it, what to change. The server writes one sentence for logs;
 * here the setting leads, as a heading, and the fix gets its own line.
 */
export function splitRefusal(preview: Pick<FcmPreview, 'refused' | 'refused_field' | 'refused_label' | 'refused_fix'>): FcmRefusal | null {
  if (!preview.refused) return null;
  let problem = preview.refused.replace(/^fcm sink: /, '').replace(/^message \S+:? /, '');
  const field = preview.refused_field ?? '';
  const label = preview.refused_label ?? '';
  if (label && problem.startsWith(`${label} (${field}) `)) problem = problem.slice(label.length + field.length + 4);
  const fix = preview.refused_fix ?? '';
  const at = fix ? problem.indexOf(`. To fix: ${fix}`) : -1;
  if (at >= 0) problem = problem.slice(0, at) + problem.slice(at + `. To fix: ${fix}`.length);
  problem = problem.charAt(0).toUpperCase() + problem.slice(1);
  if (!/[.!?]$/.test(problem)) problem += '.';
  return { field, label, problem, fix: fix ? fix.charAt(0).toUpperCase() + fix.slice(1) + (/[.!?]$/.test(fix) ? '' : '.') : '' };
}

function isJsonOrBlank(text: string): boolean {
  if (!text.trim()) return true;
  try {
    JSON.parse(text);
    return true;
  } catch {
    return false;
  }
}

/** A row the preview can be built from: an object, not a list or a scalar. */
function asSampleRow(value: unknown): string {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return '';
  return JSON.stringify(value, null, 2);
}

function destination(preview: FcmPreview): string {
  const message = preview.message;
  if (!message) return '';
  if (message.topic) return `everyone subscribed to topic ${message.topic}`;
  if (message.condition) return `devices matching ${message.condition}`;
  return preview.recipients === 1 ? '1 device' : `${count(preview.recipients)} devices`;
}

/** What POST /api/sinks/fcm/test-send answers with. */
type TestSendAnswer =
  | { ok: true; message_id: string; to: string }
  | { ok: false; error: string; field?: string; fix?: string };

/**
 * Sends the previewed message for real, to one device.
 *
 * Test connection proves the service account and nothing about the message,
 * so it passed for sinks whose every real message FCM refused — and people
 * read its success as "notifications will arrive". This sends what a run
 * sends, built from the same row, so a success means a phone should show it.
 */
function TestSend({
  config,
  row,
  byDevice,
  onGoTo,
}: {
  config: Record<string, any>;
  /** The row the preview is built from; undefined for the example row. */
  row: unknown;
  /** Whether the sink addresses devices; a topic would notify everyone on it. */
  byDevice: boolean;
  onGoTo?: (field: string) => void;
}) {
  const [device, setDevice] = useState('');
  const [sending, setSending] = useState(false);
  const [answer, setAnswer] = useState<TestSendAnswer | null>(null);
  const needsDevice = !byDevice && !device.trim();

  const send = async () => {
    setSending(true);
    setAnswer(null);
    try {
      const res = await apiFetch('/api/sinks/fcm/test-send', {
        method: 'POST',
        silent: true,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ type: 'fcm', config, sample: row, device: device.trim() }),
      });
      const data = await res.json();
      setAnswer({ ok: true, ...data });
    } catch (err) {
      setAnswer({
        ok: false,
        error: (errorBodyText(err, 'error') || errorMessage(err) || 'The test send failed.').replace(/^fcm sink: /, ''),
        field: errorBodyText(err, 'field'),
        fix: errorBodyText(err, 'fix'),
      });
    } finally {
      setSending(false);
    }
  };

  return (
    <Paper withBorder radius="md" p="sm" component="section" aria-label="Send a test notification">
      <Stack gap="xs">
        <Group gap={6}>
          <IconDeviceMobile size="1rem" aria-hidden />
          <Text size="sm" fw={600}>
            Send a test notification
          </Text>
        </Group>
        <Text size="xs" c="dimmed">
          Sends this message for real, to one device, the way a run would. Test connection only checks the service
          account; this checks the message too, so if it is accepted the device should show it.
        </Text>
        <TextInput
          label="Device token for the test"
          placeholder={byDevice ? "Leave empty to use this row's device" : 'Paste the registration token of your device'}
          description={
            byDevice
              ? 'Paste your own device’s token to receive the test yourself.'
              : 'Required: this sink sends to a topic, and a test should not notify everyone on it.'
          }
          value={device}
          onChange={(e) => setDevice(e.currentTarget.value)}
          styles={{ input: { fontFamily: 'var(--mantine-font-family-monospace)', fontSize: 'var(--mantine-font-size-xs)' } }}
        />
        <Group>
          <Button
            size="xs"
            leftSection={<IconSend size="0.9rem" />}
            loading={sending}
            disabled={needsDevice}
            onClick={() => void send()}
          >
            Send test notification
          </Button>
        </Group>
        {answer?.ok && (
          <Alert color="teal" icon={<IconCircleCheck size="1rem" />} title="Sent: FCM accepted it">
            <Stack gap={4}>
              <Text size="sm">
                Sent to {answer.to}. It should appear on the device within a few seconds.
              </Text>
              <Text size="xs" c="dimmed">
                Not showing? Check that the app is installed with notifications allowed, and that the token is current:
                it changes when the app is reinstalled or its data is cleared. FCM message id:{' '}
                <Code>{answer.message_id}</Code>
              </Text>
            </Stack>
          </Alert>
        )}
        {answer && !answer.ok && (
          <Alert color="red" icon={<IconAlertTriangle size="1rem" />} title="Not sent">
            <Stack gap={6}>
              <Text size="sm" style={{ wordBreak: 'break-word' }}>
                {answer.error}
              </Text>
              {answer.field && onGoTo && (
                <Group>
                  <Button
                    size="compact-xs"
                    variant="light"
                    color="red"
                    leftSection={<IconArrowUp size="0.8rem" />}
                    onClick={() => onGoTo(answer.field!)}
                  >
                    Go to the setting
                  </Button>
                </Group>
              )}
            </Stack>
          </Alert>
        )}
      </Stack>
    </Paper>
  );
}

/** The notification as a phone would draw it, or a note that it draws nothing. */
function NotificationMock({ notification }: { notification?: { title?: string; body?: string; image?: string } }) {
  if (!notification) {
    return (
      <Paper radius="lg" p="sm" withBorder style={{ borderStyle: 'dashed' }}>
        <Text size="sm" fw={500}>
          Silent push
        </Text>
        <Text size="xs" c="dimmed">
          Nothing appears on screen. The app receives the data in the background and decides what to show.
        </Text>
      </Paper>
    );
  }
  return (
    <Paper radius="lg" p="sm" bg="var(--mantine-color-default-hover)" style={{ maxWidth: 420 }}>
      <Group gap={6} mb={4}>
        <ThemeIcon size={16} radius="sm" color="orange" aria-hidden>
          <IconBell size={11} />
        </ThemeIcon>
        <Text size="xs" c="dimmed">
          Your app · now
        </Text>
      </Group>
      <Group wrap="nowrap" align="flex-start" justify="space-between" gap="sm">
        <div style={{ minWidth: 0 }}>
          {notification.title && (
            <Text size="sm" fw={600} lineClamp={1}>
              {notification.title}
            </Text>
          )}
          {notification.body && (
            <Text size="sm" lineClamp={3}>
              {notification.body}
            </Text>
          )}
        </div>
        {notification.image && (
          // The URL, not the picture: loading an operator's arbitrary URL into
          // the editor is a request to a host nobody chose to contact.
          <ThemeIcon variant="light" size="xl" radius="md" title={notification.image} aria-label="Has an image">
            <IconPhoto size="1.2rem" />
          </ThemeIcon>
        )}
      </Group>
    </Paper>
  );
}

/**
 * The message one row becomes, kept up to date as the form changes.
 *
 * It used to sit behind a "Check with a sample row" button below the fields,
 * and most people never pressed it — so the first sign a data map was too big,
 * or a field name was wrong, was the run that failed on it. The server builds
 * the message with the sink's own code, so what is shown is what a run sends;
 * there is no second implementation here to drift.
 */
export function FcmMessagePreview({
  config,
  incomingPayload,
  onRefusal,
  onGoTo,
}: {
  config: Record<string, any>;
  /** The row the editor says reaches this sink. */
  incomingPayload?: unknown;
  /** Told what the current row gets wrong, so the form can say it under the setting. */
  onRefusal?: (refusal: FcmRefusal | null) => void;
  /** Takes the reader to a setting by its key. */
  onGoTo?: (field: string) => void;
}) {
  const editorRow = asSampleRow(incomingPayload);
  // The sample is the editor's row until someone edits it; after that it is
  // theirs, and a new row arriving from the editor does not overwrite it.
  const [ownSample, setOwnSample] = useState<string | null>(null);
  const sampleText = ownSample ?? editorRow;

  const [answering, setAnswering] = useState(false);
  const [answerError, setAnswerError] = useState<string | null>(null);
  const [answer, setAnswer] = useState<FcmPreview | null>(null);

  // A sample that is not JSON is said straight away, and asks the server
  // nothing; the last answer is not shown as if it were about this row.
  const sampleInvalid = !isJsonOrBlank(sampleText);
  const preview = sampleInvalid ? null : answer;
  const error = sampleInvalid ? 'The sample row is not valid JSON.' : answerError;
  const busy = !sampleInvalid && answering;

  // Rendering a message authenticates to nothing, so the service account
  // stays in the form rather than travelling for a question about a title.
  const { credentials_json: _withheld, ...rest } = config;
  const configKey = JSON.stringify(rest);

  // Only the newest request may answer: typing quickly sends several, and they
  // need not come back in order.
  const latest = useRef(0);

  useEffect(() => {
    if (sampleInvalid) {
      // Bumped so a request already in flight cannot answer over this.
      latest.current++;
      return;
    }
    const row: unknown = sampleText.trim() ? JSON.parse(sampleText) : undefined;

    const id = ++latest.current;
    const timer = setTimeout(async () => {
      setAnswering(true);
      try {
        // silent: the answer belongs here, beside the fields that caused it,
        // not in a toast that outlives the question.
        const res = await apiFetch('/api/sinks/fcm/preview', {
          method: 'POST',
          silent: true,
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ type: 'fcm', config: JSON.parse(configKey), sample: row }),
        });
        const data: FcmPreview = await res.json();
        if (id !== latest.current) return;
        setAnswer(data);
        setAnswerError(null);
      } catch (err) {
        if (id !== latest.current) return;
        setAnswer(null);
        setAnswerError(errorBodyText(err, 'error') || errorMessage(err) || 'The preview failed.');
      } finally {
        if (id === latest.current) setAnswering(false);
      }
    }, SETTLE_MS);
    return () => clearTimeout(timer);
  }, [configKey, sampleText, sampleInvalid]);

  const over = preview ? preview.data_bytes > preview.limit : false;
  const used = preview ? Math.min(100, (preview.data_bytes / preview.limit) * 100) : 0;
  const shortened = preview ? !preview.refused && preview.sent_data_bytes < preview.data_bytes : false;
  const data = preview?.message?.data ?? {};
  const dataKeys = Object.keys(data).sort();

  // With no row of its own, the server says which example it used.
  const shownSample = sampleText || (preview?.sample ? JSON.stringify(preview.sample, null, 2) : '');
  const sampleSource =
    ownSample !== null
      ? 'Built from your sample row.'
      : editorRow
        ? 'Built from the row the previous step sends here.'
        : 'Built from an example row. Test the workflow to preview with your own data.';

  // The package prefix is for logs; the reader already knows which sink this is.
  const refusal = preview?.refused?.replace(/^fcm sink: /, '');
  // With no recipient entered the refusal is true but not news: it is a form
  // still being filled in, and calling it a failure in red alarms for nothing.
  const noRecipient = !config.device_token && !config.topic && !config.condition;
  const awaitingRecipient = Boolean(refusal) && noRecipient;

  const explained = preview && !awaitingRecipient ? splitRefusal(preview) : null;
  const explainedKey = JSON.stringify(explained);
  useEffect(() => {
    onRefusal?.(explainedKey === 'null' ? null : JSON.parse(explainedKey));
    // onRefusal is a fresh function each render; the refusal is what changed.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [explainedKey]);

  let status: { label: string; color: string } | null = null;
  if (error) status = { label: 'Cannot build yet', color: 'gray' };
  else if (awaitingRecipient) status = { label: 'Needs a recipient', color: 'gray' };
  else if (refusal) status = { label: 'Would fail', color: 'red' };
  else if (preview) status = { label: 'Ready to send', color: 'teal' };

  return (
    <Paper withBorder radius="md" p="md" component="section" aria-label="Message preview">
      <Stack gap="sm" aria-live="polite">
        <Group justify="space-between" gap="xs">
          <Group gap="xs">
            <Text fw={600} size="sm">
              Preview
            </Text>
            {busy && <Loader size={14} aria-label="Updating the preview" />}
          </Group>
          {status && (
            <Badge color={status.color} variant="light">
              {status.label}
            </Badge>
          )}
        </Group>
        <Text size="xs" c="dimmed">
          {sampleSource}
        </Text>

        {error && (
          <Alert color="gray" icon={<IconAlertTriangle size="1rem" />} title="The message cannot be built">
            {error}
          </Alert>
        )}

        {refusal &&
          (awaitingRecipient ? (
            <Alert color="gray" icon={<IconSend size="1rem" />} title="Who should receive it?">
              <Text size="sm">Choose devices, a topic or a combination of topics under Recipients.</Text>
              <Text size="xs" c="dimmed" mt={4}>
                {refusal}
              </Text>
            </Alert>
          ) : (
            <Alert
              color="red"
              icon={<IconAlertTriangle size="1rem" />}
              title={explained?.label ? `This row would fail: ${explained.label}` : 'This row would fail'}
            >
              <Stack gap={6}>
                <Text size="sm">{explained?.problem ?? refusal}</Text>
                {explained?.fix && (
                  <Text size="sm">
                    <Text span fw={600} inherit>
                      How to fix:{' '}
                    </Text>
                    {explained.fix}
                  </Text>
                )}
                {explained?.field && onGoTo && (
                  <Group>
                    <Button
                      size="compact-xs"
                      variant="light"
                      color="red"
                      leftSection={<IconArrowUp size="0.8rem" />}
                      onClick={() => onGoTo(explained.field)}
                    >
                      Go to {explained.label.split(' → ').pop()}
                    </Button>
                  </Group>
                )}
              </Stack>
            </Alert>
          ))}

        {preview?.message && (
          <>
            <Group gap={6} wrap="nowrap">
              <IconSend size="0.9rem" aria-hidden />
              <Text size="sm">
                <Text span fw={600}>
                  To:{' '}
                </Text>
                {destination(preview)}
              </Text>
            </Group>
            <NotificationMock notification={preview.message.notification} />
            <TestSend
              config={config}
              row={sampleText.trim() ? JSON.parse(sampleText) : undefined}
              byDevice={Boolean(preview.message.token)}
              onGoTo={onGoTo}
            />
          </>
        )}

        {preview && (
          <Stack gap={6}>
            <Group justify="space-between" gap="xs">
              <Text size="sm" fw={500}>
                App data
              </Text>
              <Text size="xs" c={over ? 'red' : 'dimmed'}>
                {count(preview.data_bytes)} of {count(preview.limit)} bytes
                {over && ` — ${count(preview.data_bytes - preview.limit)} over`}
              </Text>
            </Group>
            <Progress
              size="sm"
              value={used}
              color={over ? 'red' : used >= 80 ? 'yellow' : 'teal'}
              aria-label="Share of FCM's data limit this row uses"
            />
            {preview.refused && preview.largest && preview.largest.length > 0 && (
              <Text size="xs" c="dimmed">
                Largest: {preview.largest.map((entry) => `${entry.key} (${count(entry.bytes)} bytes)`).join(', ')}
              </Text>
            )}
            {shortened && (
              <Text size="xs">
                {preview.sent_data_bytes === 0
                  ? `The data is dropped: it was ${count(preview.data_bytes)} bytes.`
                  : `The data is shortened from ${count(preview.data_bytes)} bytes to ${count(preview.sent_data_bytes)} to fit.`}
              </Text>
            )}
            {preview.message &&
              (dataKeys.length > 0 ? (
                <Table.ScrollContainer minWidth={260} maxHeight={240}>
                  <Table striped withTableBorder verticalSpacing={4} fz="xs">
                    <Table.Thead>
                      <Table.Tr>
                        <Table.Th>Key</Table.Th>
                        <Table.Th>Value</Table.Th>
                      </Table.Tr>
                    </Table.Thead>
                    <Table.Tbody>
                      {dataKeys.map((key) => (
                        <Table.Tr key={key}>
                          <Table.Td ff="monospace" style={{ whiteSpace: 'nowrap', verticalAlign: 'top' }}>
                            {key}
                          </Table.Td>
                          <Table.Td ff="monospace" style={{ wordBreak: 'break-all' }}>
                            <Text span inherit lineClamp={2} title={data[key]}>
                              {data[key]}
                            </Text>
                          </Table.Td>
                        </Table.Tr>
                      ))}
                    </Table.Tbody>
                  </Table>
                </Table.ScrollContainer>
              ) : (
                <Text size="xs" c="dimmed">
                  No data: the app receives the notification alone.
                </Text>
              ))}
          </Stack>
        )}

        <Accordion variant="contained" radius="md" chevronPosition="left" multiple>
          <Accordion.Item value="sample">
            <Accordion.Control>
              <Text size="sm">Sample row</Text>
            </Accordion.Control>
            <Accordion.Panel>
              <Stack gap="xs">
                <Textarea
                  aria-label="Sample row"
                  description="The row the preview is built from. Edit it to try another."
                  value={shownSample}
                  onChange={(e) => setOwnSample(e.currentTarget.value)}
                  autosize
                  minRows={3}
                  maxRows={10}
                  spellCheck={false}
                  styles={{
                    input: { fontFamily: 'var(--mantine-font-family-monospace)', fontSize: 'var(--mantine-font-size-xs)' },
                  }}
                />
                {ownSample !== null && (
                  <Group justify="flex-end">
                    <Button size="compact-xs" variant="default" onClick={() => setOwnSample(null)}>
                      {editorRow ? "Use the previous step's row" : 'Use the example row'}
                    </Button>
                  </Group>
                )}
              </Stack>
            </Accordion.Panel>
          </Accordion.Item>
          {preview?.message && (
            <Accordion.Item value="wire">
              <Accordion.Control>
                <Text size="sm">Message as FCM receives it</Text>
              </Accordion.Control>
              <Accordion.Panel>
                <Code block aria-label="The message as FCM receives it" style={{ maxHeight: 260, overflow: 'auto' }}>
                  {JSON.stringify(preview.message, null, 2)}
                </Code>
              </Accordion.Panel>
            </Accordion.Item>
          )}
        </Accordion>
      </Stack>
    </Paper>
  );
}
