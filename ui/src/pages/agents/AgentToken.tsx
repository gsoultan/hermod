import { ActionIcon, Alert, Code, CopyButton, Group, Stack, Text, Tooltip } from '@mantine/core'
import { IconCheck, IconCopy, IconKey } from '@tabler/icons-react'

function Copy({ value, label }: { value: string; label: string }) {
  return (
    <CopyButton value={value}>
      {({ copied, copy }) => (
        <Tooltip label={copied ? 'Copied' : 'Copy'}>
          <ActionIcon variant="subtle" color={copied ? 'teal' : 'gray'} onClick={copy} aria-label={label}>
            {copied ? <IconCheck size="1rem" /> : <IconCopy size="1rem" />}
          </ActionIcon>
        </Tooltip>
      )}
    </CopyButton>
  )
}

/**
 * The commands that install the agent as a service with this token, as
 * docs/hermod-agent.md gives them for Linux, a Raspberry Pi and macOS. The
 * token goes in a file only root can read: never on the command line, where
 * the process list would show it.
 */
export function installCommands(token: string, host = window.location.hostname): string {
  return [
    'sudo install -d -m 700 /etc/hermod-agent',
    `printf '%s\\n' '${token}' | sudo tee /etc/hermod-agent/token >/dev/null && sudo chmod 600 /etc/hermod-agent/token`,
    `sudo hermod-agent -service install -server ${host}:PORT -token-file /etc/hermod-agent/token`,
    'sudo hermod-agent -service start',
  ].join('\n')
}

/** A token as it is shown: once, with how to put it on the machine. */
export function AgentToken({ token }: { token: string }) {
  const commands = installCommands(token)
  return (
    <Stack gap="md">
      <Alert color="orange" icon={<IconKey size="1rem" />} title="Copy the token now">
        It is shown only this once. Hermod keeps a hash of it, so a lost token is replaced with New token on the agent's page.
      </Alert>
      <Stack gap={4}>
        <Text size="sm" fw={600}>Token</Text>
        <Group gap="xs" wrap="nowrap">
          <Code style={{ flex: 1, overflowWrap: 'anywhere' }}>{token}</Code>
          <Copy value={token} label="Copy the token" />
        </Group>
      </Stack>
      <Stack gap={4}>
        <Group justify="space-between" wrap="nowrap">
          <Text size="sm" fw={600}>Install it on Linux, a Raspberry Pi or macOS</Text>
          <Copy value={commands} label="Copy the install commands" />
        </Group>
        <Code block style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{commands}</Code>
        <Text size="xs" c="dimmed">
          PORT is the TLS address in front of Hermod's gRPC port (50051 unless set otherwise): the agent
          connects without TLS only to localhost. Windows and the BSDs are in the hermod-agent guide.
        </Text>
      </Stack>
    </Stack>
  )
}
