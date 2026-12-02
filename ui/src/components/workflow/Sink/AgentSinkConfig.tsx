import { Alert, Anchor, Code, Select, Stack, Text } from '@mantine/core'
import { IconCpu, IconInfoCircle } from '@tabler/icons-react'
import { FormRow } from '@/components/common/FormRow'
import { isAgentVHost, placeholders } from '@/lib/agents'
import { agentOption, useVHostAgents } from '@/lib/useVHostAgents'

interface AgentSinkConfigProps {
  vhost?: string
  config: Record<string, any>
  updateConfig: (key: string, value: any) => void
}

/**
 * The Agent device sink: one command saved on a device of a hermod-agent,
 * sent once per message. Keys match the factory's case "agent" (agent_id,
 * device_id, command). Only devices that allow commands are offered; the
 * agent refuses the rest whatever is sent.
 */
export function AgentSinkConfig({ vhost, config, updateConfig }: AgentSinkConfigProps) {
  const { agents, isLoading } = useVHostAgents(vhost)
  if (!isAgentVHost(vhost)) {
    return (
      <Alert color="blue" icon={<IconInfoCircle size="1rem" />} title="Choose the virtual host first">
        An agent belongs to one virtual host, and only flows of that virtual host send its devices commands.
      </Alert>
    )
  }
  const chosen = agents.find((v) => v.agent.id === config.agent_id)
  const devices = (chosen?.agent.devices ?? []).filter((d) => d.allow_commands && (d.commands?.length ?? 0) > 0)
  const device = devices.find((d) => d.device_id === config.device_id)
  const command = device?.commands?.find((c) => c.name === config.command)
  const fields = placeholders(command?.payload ?? '')
  return (
    <Stack gap="md">
      <Select
        label="Agent"
        description={<>The hermod-agent the device is on. Agents are added under <Anchor href="/connections?tab=agents" inherit>Connections, Agents</Anchor>.</>}
        placeholder={isLoading ? 'Loading agents…' : agents.length ? 'Select an agent' : `No agents in ${vhost} yet`}
        data={agents.map(agentOption)}
        value={config.agent_id || null}
        onChange={(v) => { updateConfig('agent_id', v ?? ''); updateConfig('device_id', ''); updateConfig('command', '') }}
        leftSection={<IconCpu size="1rem" />}
        searchable
        required
      />
      <FormRow cols={2}>
        <Select
          label="Device"
          description="Devices with commands allowed on the agent's page."
          placeholder={chosen ? (devices.length ? 'Select a device' : 'No device of this agent takes commands') : 'Select an agent first'}
          data={devices.map((d) => ({ value: d.device_id, label: d.name ? `${d.name} (${d.device_id})` : d.device_id }))}
          value={config.device_id || null}
          onChange={(v) => { updateConfig('device_id', v ?? ''); updateConfig('command', '') }}
          disabled={!chosen}
          required
        />
        <Select
          label="Command"
          description="A command saved on the device."
          placeholder={device ? 'Select a command' : 'Select a device first'}
          data={(device?.commands ?? []).map((c) => c.name)}
          value={config.command || null}
          onChange={(v) => updateConfig('command', v ?? '')}
          disabled={!device}
          required
        />
      </FormRow>
      {command && (
        <Stack gap={4}>
          <Code block>{command.payload}</Code>
          <Text size="xs" c="dimmed">
            {fields.length
              ? <>Fills {fields.map((f) => `{{${f}}}`).join(', ')} from each message. A value with a line ending is refused.</>
              : 'Sends the same bytes for every message.'}
          </Text>
        </Stack>
      )}
      <Text size="xs" c="dimmed">
        A command for an agent that is not connected fails at once and is not kept, and a command that may already have
        reached the device goes to the dead-letter sink instead of being sent twice. Put an Approval node before this
        sink to have a person approve each command.
      </Text>
    </Stack>
  )
}
