import { useEffect, useState } from 'react';
import {
  Alert, Button, Code, CopyButton, Fieldset, Group, List, SegmentedControl, Stack, Switch, Tabs, TagsInput, Text,
} from '@mantine/core';
import { IconCheck, IconCopy, IconLock } from '@tabler/icons-react';
import { FormRow } from '@/components/common/FormRow';
import { formSlug } from './FormSourceSettings';

interface FormEmbedSettingsProps {
  config: Record<string, unknown>;
  updateConfig: (key: string, value: unknown) => void;
}

/** Where the loader is served; internal/forms/transport/http embedScriptPath. */
export const EMBED_SCRIPT_PATH = '/forms/_hermod/embed.js';

/** What the iframe may do: send itself and open links in a new tab, never move the page around it. */
const FRAME_SANDBOX = 'allow-forms allow-scripts allow-same-origin allow-popups allow-popups-to-escape-sandbox';

/**
 * A website as frame-ancestors reads it, or '' when the server would drop it
 * (internal/forms/transport/http embedOrigin): https, a host or "*." and a
 * host, an optional port, nothing else. A bare host is taken as https. Plain
 * http only for this machine.
 */
const ORIGIN = /^(?:https:\/\/(?:\*\.)?[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+|http:\/\/(?:localhost|127\.0\.0\.1))(?::(?:[1-9][0-9]{0,3}|[1-5][0-9]{4}|6[0-4][0-9]{3}|65[0-4][0-9]{2}|655[0-2][0-9]|6553[0-5]))?$/;
export function embedOrigin(raw: string): string {
  let o = raw.trim().toLowerCase().replace(/\/$/, '');
  if (o && !o.includes('://') && !o.includes(':') && !o.includes('/')) o = `https://${o}`;
  return ORIGIN.test(o) ? o : '';
}

const savedOrigins = (raw: unknown) =>
  String(raw ?? '').split(/[\s,]+/).map(embedOrigin).filter(Boolean);

/** A value written into an HTML attribute in a snippet. */
const attr = (s: string) => s.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;');

/** The loader's integrity hash, worked out from the file this server serves. */
function useIntegrity(url: string) {
  const [integrity, setIntegrity] = useState('');
  useEffect(() => {
    let live = true;
    (async () => {
      try {
        const res = await fetch(url, { credentials: 'omit' });
        if (!res.ok) return;
        const sum = await crypto.subtle.digest('SHA-384', new TextEncoder().encode(await res.text()));
        if (live) setIntegrity('sha384-' + btoa(String.fromCharCode(...new Uint8Array(sum))));
      } catch {
        // Without the hash the snippet still works; it is only unpinned.
      }
    })();
    return () => { live = false; };
  }, [url]);
  return integrity;
}

function Snippet({ code, testId }: { code: string; testId: string }) {
  return (
    <Stack gap={6}>
      <Code block data-testid={testId} style={{ fontSize: 'var(--mantine-font-size-xs)', whiteSpace: 'pre-wrap', wordBreak: 'break-all' }}>
        {code}
      </Code>
      <Group justify="flex-end">
        <CopyButton value={code}>
          {({ copied, copy }) => (
            <Button size="xs" variant={copied ? 'light' : 'filled'} leftSection={copied ? <IconCheck size={14} /> : <IconCopy size={14} />} onClick={copy}>
              {copied ? 'Copied' : 'Copy'}
            </Button>
          )}
        </CopyButton>
      </Group>
    </Stack>
  );
}

/**
 * Showing the form on another website: which websites may, and the snippet
 * they paste. The form runs in a frame on Hermod's origin, so the page around
 * it never sees what a visitor types; frame-ancestors, built from the list,
 * makes the browser refuse every other website.
 */
export function FormEmbedSettings({ config, updateConfig }: FormEmbedSettingsProps) {
  const origin = typeof window === 'undefined' ? '' : window.location.origin;
  const slug = formSlug(config.path);
  const on = config.embed === 'true' || config.embed === true;
  const origins = savedOrigins(config.embed_origins);
  const [refused, setRefused] = useState('');
  const [mode, setMode] = useState<'inline' | 'button'>('inline');
  const scriptURL = `${origin}${EMBED_SCRIPT_PATH}`;
  const integrity = useIntegrity(scriptURL);
  const title = String(config.form_title || config.title || 'Form');

  const setOrigins = (values: string[]) => {
    const kept: string[] = [];
    let bad = '';
    for (const v of values) {
      const o = embedOrigin(v);
      if (o && !kept.includes(o)) kept.push(o);
      else if (!o) bad = v;
    }
    setRefused(bad ? `"${bad}" is not a website address. Use one like https://www.example.com.` : '');
    updateConfig('embed_origins', kept.join(','));
  };

  const box = `<div data-hermod-form="${attr(slug)}" data-hermod-title="${attr(title)}"${mode === 'button' ? ' data-hermod-mode="button"' : ''}></div>`;
  const tag = `<script src="${attr(scriptURL)}"${integrity ? `\n  integrity="${integrity}"` : ''}\n  crossorigin="anonymous" async></script>`;
  const snippet = `${box}\n${tag}`;
  const iframe = `<iframe src="${attr(`${origin}/forms/${slug}`)}" title="${attr(title)}"\n  style="width:100%;height:720px;border:0" loading="lazy"\n  sandbox="${FRAME_SANDBOX}"></iframe>`;

  return (
    <Fieldset radius="md" legend="Embed on your website">
      <Stack gap="sm">
        <Switch
          label="Let other websites show this form"
          description="The form runs in a sealed frame served by Hermod. The page around it never sees what visitors type."
          checked={on}
          onChange={(e) => updateConfig('embed', e.currentTarget.checked ? 'true' : 'false')}
        />
        {on && (
          <>
            <TagsInput
              label="Allowed websites"
              description="Browsers refuse to show the form anywhere else. Press Enter after each. Use *.example.com for every subdomain."
              placeholder="https://www.example.com"
              value={origins}
              onChange={setOrigins}
              error={refused || undefined}
              clearable
            />
            {origins.length === 0 && (
              <Alert color="orange" variant="light" p="xs">
                No website can show this form yet. Add the address of each website you will paste the snippet into.
              </Alert>
            )}
            <FormRow>
              <Stack gap={4}>
                <Text size="sm" fw={500}>How it appears</Text>
                <SegmentedControl
                  value={mode}
                  onChange={(v) => setMode(v as 'inline' | 'button')}
                  data={[{ value: 'inline', label: 'In the page' }, { value: 'button', label: 'Button that opens it' }]}
                />
              </Stack>
              <Stack gap={4}>
                <Text size="sm" fw={500}>Thank-you page opens</Text>
                <SegmentedControl
                  value={config.embed_redirect === 'frame' ? 'frame' : 'page'}
                  onChange={(v) => updateConfig('embed_redirect', v === 'frame' ? 'frame' : '')}
                  data={[{ value: 'page', label: 'In the whole page' }, { value: 'frame', label: 'Inside the frame' }]}
                />
              </Stack>
            </FormRow>
            <Tabs defaultValue="script">
              <Tabs.List>
                <Tabs.Tab value="script">Script</Tabs.Tab>
                <Tabs.Tab value="iframe">iframe only</Tabs.Tab>
                <Tabs.Tab value="wordpress">WordPress</Tabs.Tab>
              </Tabs.List>
              <Tabs.Panel value="script" pt="sm">
                <Snippet code={snippet} testId="embed-snippet" />
                <Text size="xs" c="dimmed">
                  Paste it where the form should appear. The integrity value pins the script, so a changed copy will not run on
                  your site; copy the snippet again after you update Hermod.
                </Text>
              </Tabs.Panel>
              <Tabs.Panel value="iframe" pt="sm">
                <Snippet code={iframe} testId="embed-iframe" />
                <Text size="xs" c="dimmed">
                  For site builders that remove scripts. The frame keeps a fixed height, and the thank-you page opens inside it.
                </Text>
              </Tabs.Panel>
              <Tabs.Panel value="wordpress" pt="sm">
                <List size="sm" type="ordered" spacing={4}>
                  <List.Item>Edit the page and add a <b>Custom HTML</b> block where the form should go.</List.Item>
                  <List.Item>Paste the snippet from the Script tab into it and update the page.</List.Item>
                  <List.Item>Add your site's address, such as https://www.example.com, to Allowed websites above.</List.Item>
                </List>
              </Tabs.Panel>
            </Tabs>
            <Alert color="green" variant="light" p="xs" icon={<IconLock size={16} />} title="Always on for embedded forms">
              <Text size="xs">
                Answers go from the visitor straight to Hermod; the website&apos;s own scripts cannot read or change them.
                The frame cannot move the page around it, and the page accepts messages only from this form&apos;s frame.
                Each form carries a signed token, answers are checked against each field&apos;s rules, and sizes and sends
                per visitor are capped.
              </Text>
            </Alert>
          </>
        )}
      </Stack>
    </Fieldset>
  );
}
