import { useMemo, useState } from 'react'
import { Alert, Button, Code, Group, Modal, Select, Stack, Text, TextInput } from '@mantine/core'
import { IconAlertCircle, IconCheck } from '@tabler/icons-react'
import { useMutation } from '@tanstack/react-query'
import { placeholders, runAgentCommand, type AgentDevice } from '@/lib/agents'

/**
 * Sends one of a device's saved commands now, the way the Agent device sink
 * does for a message: the placeholders are typed in, and the reply is shown.
 * The agent must be connected; a command that may have reached the device is
 * not sent twice.
 */
export function RunCommandModal({ agentId, device, onClose }: { agentId: string; device: AgentDevice; onClose: () => void }) {
  const commands = device.commands ?? []
  const [name, setName] = useState<string | null>(commands[0]?.name ?? null)
  const [fields, setFields] = useState<Record<string, string>>({})
  const command = commands.find((c) => c.name === name)
  const needs = useMemo(() => placeholders(command?.payload ?? ''), [command])

  const run = useMutation({
    mutationFn: () => runAgentCommand(agentId, device.device_id, name as string, Object.fromEntries(needs.map((k) => [k, fields[k] ?? '']))),
  })

  const title = `Run a command on ${device.name || device.device_id}`
  return (
    <Modal opened onClose={onClose} title={title} centered>
      <form onSubmit={(e) => { e.preventDefault(); if (name) run.mutate() }} noValidate>
        <Stack gap="md">
          <Select
            label="Command"
            data={commands.map((c) => c.name)}
            value={name}
            onChange={(v) => { setName(v); run.reset() }}
            allowDeselect={false}
          />
          {command && <Code block>{command.payload}</Code>}
          {needs.map((k) => (
            <TextInput key={k} label={k} description={`Fills {{${k}}}.`} value={fields[k] ?? ''} onChange={(e) => setFields({ ...fields, [k]: e.currentTarget.value })} />
          ))}
          {run.data && (
            <Alert color="green" icon={<IconCheck size="1rem" />} title={run.data.replied ? 'The device replied' : 'Written'}>
              {run.data.replied ? (
                <Stack gap={4}>
                  {run.data.reply !== undefined && <Code block>{run.data.reply}</Code>}
                  <Text size="xs" c="dimmed">Hex: {run.data.reply_hex || '(empty)'}</Text>
                </Stack>
              ) : 'The command was written to the device.'}
            </Alert>
          )}
          {run.error && (
            <Alert color="red" icon={<IconAlertCircle size="1rem" />} title="The command did not run">
              {(run.error as Error).message}
            </Alert>
          )}
          <Group justify="flex-end">
            <Button variant="default" onClick={onClose}>Close</Button>
            <Button type="submit" loading={run.isPending} disabled={!name}>Run</Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  )
}
