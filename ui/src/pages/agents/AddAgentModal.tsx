import { useState } from 'react'
import { Alert, Button, Group, Modal, Select, Stack, Text, TextInput } from '@mantine/core'
import { IconAlertCircle } from '@tabler/icons-react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useVHost } from '@/context/VHostContext'
import { agentsKey, createAgent, isAgentVHost } from '@/lib/agents'
import { AgentToken } from './AgentToken'

/**
 * Adds an agent to a vhost, then shows its token once with the commands that
 * install it. The vhost is the one selected, or asked for when every vhost is
 * shown: an agent belongs to one.
 */
export function AddAgentModal({ opened, onClose }: { opened: boolean; onClose: () => void }) {
  const queryClient = useQueryClient()
  const { selectedVHost, availableVHosts } = useVHost()
  const [chosen, setChosen] = useState<string | null>(null)
  const vhost = isAgentVHost(selectedVHost) ? selectedVHost : chosen
  const [name, setName] = useState('')
  const [nameError, setNameError] = useState<string | null>(null)
  const [vhostError, setVHostError] = useState<string | null>(null)

  const create = useMutation({
    mutationFn: () => createAgent(vhost as string, name.trim()),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: agentsKey(vhost as string) }),
  })

  const close = () => {
    setName('')
    setNameError(null)
    setVHostError(null)
    create.reset()
    onClose()
  }

  const submit = (event: React.FormEvent) => {
    event.preventDefault()
    const missing = name.trim() === ''
    setNameError(missing ? 'Give the agent a name, such as the machine it runs on.' : null)
    setVHostError(vhost ? null : 'Choose the virtual host the agent belongs to.')
    if (missing || !vhost) return
    create.mutate()
  }

  const done = create.data
  return (
    <Modal opened={opened} onClose={close} title="Add agent" centered size="lg">
      {done ? (
        <Stack gap="md">
          <Text size="sm">
            <b>{done.agent.name}</b> is added to {done.agent.vhost}. Install hermod-agent on the machine next to your
            devices with this token. Once it connects, the devices it finds are listed on its page to claim.
          </Text>
          <AgentToken token={done.token} />
          <Group justify="flex-end">
            <Button variant="default" onClick={close}>Done</Button>
            <Button component={Link} to="/agents/$agentId" params={{ agentId: done.agent.id } as any} onClick={close}>
              Open {done.agent.name}
            </Button>
          </Group>
        </Stack>
      ) : (
        <form onSubmit={submit} noValidate>
          <Stack gap="md">
            <Text size="sm" c="dimmed">
              An agent is hermod-agent on one machine: a PC, an edge server or a Raspberry Pi with devices on USB,
              serial or the local network. It reads them and sends what they say to the flows of its virtual host.
            </Text>
            {!isAgentVHost(selectedVHost) && (
              <Select
                label="Virtual host"
                description="Only flows of this virtual host read the agent's devices."
                placeholder="Select one"
                data={Array.from(new Set(['default', ...availableVHosts.filter(isAgentVHost)]))}
                value={chosen}
                onChange={(v) => { setChosen(v); setVHostError(null) }}
                allowDeselect={false}
                error={vhostError}
                required
              />
            )}
            <TextInput
              label="Name"
              description="How the agent is listed, such as the machine or the line it serves."
              placeholder="Line 1 Pi"
              required
              value={name}
              onChange={(e) => { setName(e.currentTarget.value); setNameError(null) }}
              error={nameError}
              maxLength={128}
              data-autofocus
            />
            {create.error && (
              <Alert color="red" icon={<IconAlertCircle size="1rem" />} title="The agent was not added">
                {(create.error as Error).message}
              </Alert>
            )}
            <Group justify="flex-end">
              <Button variant="default" onClick={close}>Cancel</Button>
              <Button type="submit" loading={create.isPending}>Add agent</Button>
            </Group>
          </Stack>
        </form>
      )}
    </Modal>
  )
}
