import { Alert, Code, Group, Paper, Select, Stack, Switch, Text, TextInput } from '@mantine/core'
import { IconInfoCircle, IconShieldCheck } from '@tabler/icons-react'
import { FormRow } from '@/components/common/FormRow'
import { localZone, timeZones } from '@/lib/agents'

interface ZKTecoADMSSourceConfigProps {
  config: Record<string, any>
  updateConfig: (key: string, value: any) => void
}

/** Where a clock pushes: this Hermod's host and port, as the browser reached it. */
function serverAddress(): { host: string; port: string } {
  const { hostname, port, protocol } = window.location
  return { host: hostname, port: port || (protocol === 'https:' ? '443' : '80') }
}

/**
 * The ZKTeco ADMS source: clocks set to push to this Hermod (ADMS, also called
 * Cloud Server or PUSH) are accepted by serial number. Keys match the
 * factory's case "zkteco_adms": serials, time_zone, names, allow_from.
 */
export function ZKTecoADMSSourceConfig({ config, updateConfig }: ZKTecoADMSSourceConfigProps) {
  const { host, port } = serverAddress()
  const zone = config.time_zone ?? ''
  return (
    <Stack gap="md">
      <Paper withBorder radius="md" p="md">
        <Group gap="xs" wrap="nowrap" align="flex-start">
          <IconInfoCircle size="1.1rem" style={{ flex: 'none', marginTop: 2 }} aria-hidden />
          <Stack gap={4}>
            <Text size="sm" fw={600}>On each clock</Text>
            <Text size="sm">
              Menu, Comm., Cloud Server Setting: set Server address to <Code>{host}</Code> and Server port to <Code>{port}</Code>,
              and turn Enable domain name and HTTPS off unless this Hermod is served that way. The clock then sends each
              punch to <Code>/iclock/cdata</Code>.
            </Text>
          </Stack>
        </Group>
      </Paper>
      <FormRow cols={2}>
        <TextInput
          label="Serial numbers"
          description="The clocks to accept, separated by commas. On the clock: Menu, System Info, Device Info."
          placeholder="CN8R2134500127, CN8R2134500128"
          value={config.serials ?? ''}
          onChange={(e) => updateConfig('serials', e.currentTarget.value)}
          required
        />
        <Select
          label="Device time zone"
          description="The clocks store times without a zone."
          data={timeZones(zone || localZone())}
          value={zone || 'UTC'}
          onChange={(v) => updateConfig('time_zone', v === 'UTC' ? '' : v ?? '')}
          searchable
          allowDeselect={false}
        />
      </FormRow>
      <FormRow cols={2}>
        <TextInput
          label="Allowed networks"
          description="CIDR ranges the clocks send from, separated by commas. Empty accepts any address."
          placeholder="192.168.10.0/24"
          value={config.allow_from ?? ''}
          onChange={(e) => updateConfig('allow_from', e.currentTarget.value)}
        />
        <Switch
          mt="lg"
          label="Put names on punches"
          description="From the user records the clock sends. Passwords and card numbers are dropped."
          checked={config.names === 'true'}
          onChange={(e) => updateConfig('names', e.currentTarget.checked ? 'true' : '')}
        />
      </FormRow>
      <Alert color="teal" variant="light" icon={<IconShieldCheck size="1rem" />} title="No biometric data is accepted">
        Hermod asks the clocks for attendance and user changes only. Fingerprint and face templates, photos, passwords and
        card numbers are dropped on arrival, and Hermod never sends a clock a command.
      </Alert>
      <Text size="xs" c="dimmed">
        Each message is one punch: type, device_sn, user_id, name, time (in the zone above), state, verify and their codes.
        The message id is the serial number, user ID and time. A clock not listed here is refused and keeps its punches.
      </Text>
    </Stack>
  )
}
