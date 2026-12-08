import { Box, Center, Loader, ScrollArea, Stack, Tabs } from '@mantine/core';
import { PageHeader } from '@/components/rows';
import { Suspense, type ReactNode } from 'react';
import type { HubTab } from './nav';

interface HubPageProps {
  title: string;
  lede?: string;
  tabs: HubTab[];
  value: string;
  onChange: (tab: string) => void;
  /** The one button for the open tab, such as Add source, on the right of the title. */
  actions?: ReactNode;
  children: ReactNode;
}

/**
 * One of the places in the sidebar, shown as a title and a row of underlined
 * tabs, as the design draws them. A tab with a count shows it beside its name,
 * and its name says it too. Each tab hosts a
 * page that used to be its own sidebar entry; the page itself is unchanged, so
 * nothing it could do is lost, only where it is reached from.
 */
export function HubPage({ title, lede, tabs, value, onChange, actions, children }: HubPageProps) {
  const current = tabs.some((t) => t.value === value) ? value : tabs[0]?.value;
  return (
    <Stack gap={0} maw={1120} mx="auto" w="100%">
      <PageHeader title={title} lede={lede} actions={actions} />
      <Tabs value={current} onChange={(t) => t && onChange(t)} keepMounted={false} variant="unstyled" className="hermod-tabs">
        <ScrollArea type="never" scrollbars="x">
          <Tabs.List style={{ flexWrap: 'nowrap' }}>
            {tabs.map((t) => (
              <Tabs.Tab
                key={t.value}
                value={t.value}
                aria-label={t.count ? `${t.label}, ${t.count} waiting` : undefined}
                rightSection={t.count ? <span className="hermod-tab-count" data-tone="err" aria-hidden>{t.count}</span> : undefined}
              >
                {t.label}
              </Tabs.Tab>
            ))}
          </Tabs.List>
        </ScrollArea>
        <Box pt={20}>
          <Suspense fallback={<Center h={200}><Loader /></Center>}>
            {children}
          </Suspense>
        </Box>
      </Tabs>
    </Stack>
  );
}
