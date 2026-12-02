import { Alert, Anchor, MultiSelect, Select, Stack, Text } from '@mantine/core'
import { IconCpu, IconInfoCircle } from '@tabler/icons-react'
import { FormRow } from '@/components/common/FormRow'
import { isAgentVHost } from '@/lib/agents'
import { agentOption, useVHostAgents } from '@/lib/useVHostAgents'

interface AgentSourceConfigProps {
  vhost?: string
  config: Record<string, any>
  updateConfig: (key: string, value: any) => void
}

/**
 * The Agent source: the devices of a hermod-agent of the flow's vhost. Keys
 * match the factory's case "agent" (agent_id, devices, format); an empty
 * device list reads every device the agent has claimed.
 */
export function AgentSourceConfig({ vhost, config, updateConfig }: AgentSourceConfigProps) {
  const { agents, isLoading } = useVHostAgents(vhost)
  if (!isAgentVHost(vhost)) {
    return (
      <Alert color="blue" icon={<IconInfoCircle size="1rem" />} title="Choose the virtual host first">
        An agent belongs to one virtual host, and only flows of that virtual host read its devices.
      </Alert>
    )
  }
  const chosen = agents.find((v) => v.agent.id === config.agent_id)
  const devices = (chosen?.agent.devices ?? []).map((d) => ({ value: d.device_id, label: d.name ? `${d.name} (${d.device_id})` : d.device_id }))
  const selected = String(config.devices ?? '').split(',').map((s) => s.trim()).filter(Boolean)
  return (
    <Stack gap="md">
      <FormRow cols={2}>
        <Select
          label="Agent"
          description={<>The hermod-agent to read. Agents are added under <Anchor href="/connections?tab=agents" inherit>Connections, Agents</Anchor>.</>}
          placeholder={isLoading ? 'Loading agents…' : agents.length ? 'Select an agent' : `No agents in ${vhost} yet`}
          data={agents.map(agentOption)}
          value={config.agent_id || null}
          onChange={(v) => updateConfig('agent_id', v ?? '')}
          leftSection={<IconCpu size="1rem" />}
          searchable
          required
        />
        <Select
          label="Format"
          description="How a record's bytes appear in the message."
          data={[
            { value: 'text', label: 'Text (hex when not UTF-8)' },
            { value: 'json', label: 'JSON (parsed into data)' },
            { value: 'hex', label: 'Hex' },
            { value: 'base64', label: 'Base64' },
          ]}
          value={config.format || 'text'}
          onChange={(v) => updateConfig('format', v ?? 'text')}
          allowDeselect={false}
        />
      </FormRow>
      <MultiSelect
        label="Devices"
        description="Leave empty to read every device claimed on the agent."
        placeholder={chosen ? (devices.length ? 'Every device' : 'The agent has no claimed devices yet') : 'Select an agent first'}
        data={devices}
        value={selected}
        onChange={(v) => updateConfig('devices', v.join(','))}
        disabled={!chosen}
        searchable
      />
      <Text size="xs" c="dimmed">
        Each message carries agent_id, device_id, device (its name), seq, received_at, port and the record under text,
        data, hex or base64. A record stays on the agent's disk until every flow reading it has finished with it.
      </Text>
    </Stack>
  )
}
