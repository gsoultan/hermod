import { Box, Center, Group, Loader, SegmentedControl, Text } from '@mantine/core';
import { IconDeviceDesktop, IconDeviceMobile } from '@tabler/icons-react';
import { useEffect, useState } from 'react';
import { apiFetch } from '@/api';
import type { FormStyle } from './formStyle';

export type PreviewDevice = 'desktop' | 'phone';

export interface FormDraft {
  fields: unknown[];
  form_title?: string;
  form_description?: string;
  form_style: FormStyle;
  submit_label?: string;
}

/** A phone's width in CSS pixels, an iPhone 15 or a mid-range Android. */
export const PHONE_WIDTH = 390;

/**
 * The page the server will publish, drawn from the unsaved form: the builder
 * sends its draft and frames the link it gets back, so the preview is the real
 * page rather than a second rendering of it.
 */
export function FormPagePreview({ draft, device, onDevice }: { draft: FormDraft; device: PreviewDevice; onDevice: (d: PreviewDevice) => void }) {
  const [url, setUrl] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const body = JSON.stringify(draft);

  useEffect(() => {
    const ctl = new AbortController();
    const timer = setTimeout(async () => {
      try {
        const res = await apiFetch('/api/form-preview', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body,
          signal: ctl.signal,
          silent: true,
        });
        if (!res.ok) throw new Error(`the preview answered ${res.status}`);
        const { url } = (await res.json()) as { url: string };
        setUrl(url);
        setError(null);
      } catch (e) {
        if (!ctl.signal.aborted) setError(e instanceof Error ? e.message : String(e));
      }
    }, 300);
    return () => {
      clearTimeout(timer);
      ctl.abort();
    };
  }, [body]);

  return (
    <Box>
      <Group justify="center" mb="md">
        <SegmentedControl
          size="xs"
          value={device}
          onChange={(v) => onDevice(v as PreviewDevice)}
          data={[
            { value: 'desktop', label: <Group gap={6} wrap="nowrap"><IconDeviceDesktop size={14} /><span>Desktop</span></Group> },
            { value: 'phone', label: <Group gap={6} wrap="nowrap"><IconDeviceMobile size={14} /><span>Phone</span></Group> },
          ]}
          aria-label="Preview device"
        />
      </Group>
      {error ? (
        <Center h={200}><Text size="sm" c="red">The preview could not be drawn: {error}</Text></Center>
      ) : !url ? (
        <Center h={200}><Loader size="sm" /></Center>
      ) : (
        <Box
          mx="auto"
          style={device === 'phone'
            ? { width: PHONE_WIDTH + 24, padding: 12, borderRadius: 36, background: '#0b0f17', boxShadow: '0 10px 30px rgba(0,0,0,.25)' }
            : { width: '100%' }}
        >
          <iframe
            title={device === 'phone' ? 'Phone preview' : 'Desktop preview'}
            src={url}
            sandbox="allow-scripts allow-forms"
            style={{
              display: 'block',
              width: device === 'phone' ? PHONE_WIDTH : '100%',
              height: device === 'phone' ? 760 : 'calc(100vh - 210px)',
              border: device === 'phone' ? 'none' : '1px solid var(--mantine-color-default-border)',
              borderRadius: device === 'phone' ? 26 : 8,
              background: '#fff',
            }}
          />
        </Box>
      )}
    </Box>
  );
}
