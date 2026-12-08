import { Box, Paper, Text, UnstyledButton } from '@mantine/core';
import { Link } from '@tanstack/react-router';
import {
  IconBell, IconChevronRight, IconCode, IconInfoCircle, IconLayersIntersect, IconActivityHeartbeat, IconRefresh, IconServer, IconShield, IconUser, IconUsers,
} from '@tabler/icons-react';
import { getSessionRole } from '@/auth/session';
import { SETTINGS_GROUPS, settingsRows } from '@/components/layout/nav';
import { PageHeader } from '@/components/rows';

const ICONS: Record<string, typeof IconUser> = {
  workspace: IconLayersIntersect,
  people: IconUsers,
  notifications: IconBell,
  security: IconShield,
  environments: IconServer,
  developer: IconCode,
  updates: IconRefresh,
  audit: IconActivityHeartbeat,
  account: IconUser,
  about: IconInfoCircle,
};

/**
 * Settings as the design draws it: the rows grouped under Workspace, Platform
 * and You, each with its icon and what is inside, so nobody has to open one to
 * find out. Each row is a place that used to be its own sidebar link or a tab
 * of the platform settings.
 */
export function SettingsHubPage() {
  const rows = settingsRows(getSessionRole());
  return (
    <Box maw={880} mx="auto" w="100%">
      <PageHeader title="Settings" lede="Your workspace, the people in it, and how Hermod behaves." />
      {SETTINGS_GROUPS.map((group) => {
        const inGroup = rows.filter((r) => r.group === group);
        if (inGroup.length === 0) return null;
        return (
          <section key={group}>
            <div className="hermod-section hermod-settings-group">
              <h2>{group}</h2>
            </div>
            <Paper withBorder radius={10} style={{ overflow: 'hidden' }}>
              <Box component="ul" aria-label={group} m={0} p={0} style={{ listStyle: 'none' }}>
                {inGroup.map((row) => {
                  const Icon = ICONS[row.key] ?? IconChevronRight;
                  return (
                    <li key={row.key} className="hermod-settings-row">
                      <UnstyledButton component={Link} to={row.to} search={row.search as never} className="hermod-settings-link">
                        <span className="hermod-settings-icon"><Icon size={16} aria-hidden /></span>
                        <Box style={{ minWidth: 0, flex: 1 }}>
                          <Text className="hermod-name">{row.label}</Text>
                          <Text className="hermod-sub" fz={13}>{row.detail}</Text>
                        </Box>
                        <IconChevronRight size={16} aria-hidden className="hermod-settings-chev" />
                      </UnstyledButton>
                    </li>
                  );
                })}
              </Box>
            </Paper>
          </section>
        );
      })}
    </Box>
  );
}
