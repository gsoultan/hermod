import { useEffect, useRef } from 'react';
import { Button, Stack, Text } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import {
  RUNNING_BUILD,
  decideUpdate,
  forceIntoBuild,
  forcedFor,
  hasUnsavedWork,
  reloadIntoBuild,
  servedBuild,
  triedFor,
} from '@/lib/appUpdate';

const NOTICE_ID = 'hermod-update';

interface UpdateWatcherProps {
  /** How often an open tab checks for a new build. */
  intervalMs?: number;
  /** The build this tab runs; the one it was built as, outside tests. */
  running?: string;
  fetchImpl?: typeof fetch;
  reload?: (served: string) => unknown;
  /** Clears the service worker and its stores, then reloads. */
  force?: (served: string) => unknown;
}

/**
 * Keeps an open tab on the build the server serves. It checks when the tab
 * opens, when it comes back into view or online, and every minute, and moves
 * to a new build at once. When a reload did not move it (an old service worker
 * answering with its stored page), it clears the worker and reloads again.
 * With unsaved changes on the page it asks instead, so an update never throws
 * away someone's work; the notice's Reload clears the worker too, so one
 * click is enough.
 */
export function UpdateWatcher({
  intervalMs = 60_000,
  running = RUNNING_BUILD,
  fetchImpl,
  reload = reloadIntoBuild,
  force = forceIntoBuild,
}: UpdateWatcherProps) {
  const asked = useRef<string | null>(null);

  useEffect(() => {
    if (running === 'dev') return undefined;
    let busy = false;
    const check = async () => {
      if (busy) return;
      busy = true;
      try {
        const served = await servedBuild(fetchImpl);
        const decision = decideUpdate({
          running,
          served,
          unsaved: hasUnsavedWork(),
          triedFor: triedFor(),
          forcedFor: forcedFor(),
        });
        if (decision === 'reload' && served) await reload(served);
        if (decision === 'force' && served) await force(served);
        if (decision === 'ask' && served && asked.current !== served) {
          asked.current = served;
          notifications.show({
            id: NOTICE_ID,
            autoClose: false,
            withCloseButton: true,
            title: 'Hermod was updated',
            message: (
              <Stack gap={8} align="flex-start">
                <Text size="sm">
                  {hasUnsavedWork()
                    ? 'Save your changes, then reload to use the new version.'
                    : 'Reload to use the new version.'}
                </Text>
                <Button size="xs" onClick={() => void force(served)}>Reload</Button>
              </Stack>
            ),
          });
        }
      } finally {
        busy = false;
      }
    };
    const whenVisible = () => {
      if (document.visibilityState === 'visible') void check();
    };
    void check();
    const timer = window.setInterval(() => void check(), intervalMs);
    document.addEventListener('visibilitychange', whenVisible);
    window.addEventListener('focus', whenVisible);
    window.addEventListener('online', whenVisible);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', whenVisible);
      window.removeEventListener('focus', whenVisible);
      window.removeEventListener('online', whenVisible);
    };
  }, [running, intervalMs, fetchImpl, reload, force]);

  return null;
}
