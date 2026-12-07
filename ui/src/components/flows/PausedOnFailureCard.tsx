import { useState } from 'react'
import {
  Alert, Button, Code, Group, JsonInput, Modal, ScrollArea, Stack, Text, TextInput, Title,
} from '@mantine/core'
import { IconPlayerPause } from '@tabler/icons-react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { notifications } from '@mantine/notifications'
import {
  SKIP_CONFIRM_WORD, haltMessage, haltPlace, payloadError, prettyPayload, resolveHalt, type HaltAction, type WorkflowHalt,
} from '@/lib/workflowHalt'
import { when } from '@/lib/changesMissing'

interface Props {
  workflowId: string
  halt?: WorkflowHalt | null
  canOperate: boolean
  /** Names nodes and sinks by id, for the place line. */
  nameOf?: (id: string) => string | undefined
  /** Opens the AI diagnosis of the error, when the page offers one. */
  onDiagnose?: (error: string) => void
}

/**
 * Shown while a flow is paused on a message that failed for good. Nothing
 * after the message is written until someone retries it, edits and retries
 * it, or skips it into Dead Letters.
 */
export function PausedOnFailureCard({ workflowId, halt, canOperate, nameOf, onDiagnose }: Props) {
  const qc = useQueryClient()
  const [show, setShow] = useState(false)
  const [editing, setEditing] = useState(false)
  const [skipping, setSkipping] = useState(false)
  const [edited, setEdited] = useState('')
  const [typed, setTyped] = useState('')

  const answer = useMutation({
    mutationFn: (a: { action: HaltAction; payload?: string }) => resolveHalt(workflowId, halt!.id, a.action, a.payload),
    onSuccess: (_d, a) => {
      setEditing(false)
      setSkipping(false)
      notifications.show({
        color: 'green',
        message: a.action === 'skip' ? 'Skipped. The message is parked in Dead Letters.' : 'Retrying the message.',
      })
      qc.invalidateQueries({ queryKey: ['workflow', workflowId] })
    },
    onError: (e: any) => notifications.show({ color: 'red', title: 'The answer was not taken', message: e?.message }),
  })

  if (!halt) return null
  const decided = Boolean(halt.decision)
  const editError = editing ? payloadError(edited) : null

  return (
    <Alert mt="md" color="orange" variant="light" icon={<IconPlayerPause size="1rem" />} aria-labelledby="paused-title" data-testid="paused-card">
      <Stack gap="xs">
        <Title order={4} id="paused-title">Paused on a failed message</Title>
        <Text size="sm">
          {haltMessage(halt)} failed {haltPlace(halt, nameOf)} after {halt.attempts} {halt.attempts === 1 ? 'try' : 'tries'}:
        </Text>
        <Code block>{halt.error}</Code>
        <Text size="xs" c="dimmed">
          Since {when(halt.at)}. The message is held and stays on the source, so nothing after it is written and nothing is
          lost. {halt.message_id ? <>Message <Code>{halt.message_id}</Code>.</> : null}
        </Text>
        {decided ? (
          <Text size="sm">
            {halt.decision!.by || 'Someone'} chose to {halt.decision!.action}. Waiting for the worker running the flow to apply it.
          </Text>
        ) : canOperate ? (
          <Group gap="xs" wrap="wrap">
            <Button size="xs" color="orange" loading={answer.isPending && answer.variables?.action === 'retry' && !answer.variables?.payload}
              onClick={() => answer.mutate({ action: 'retry' })}>
              Retry now
            </Button>
            <Button size="xs" variant="default" disabled={!halt.editable}
              title={halt.editable ? undefined : 'This message cannot be edited: its payload was too large to keep whole, or several rows failed together.'}
              onClick={() => { setEdited(prettyPayload(halt.payload)); setEditing(true) }}>
              Edit and retry
            </Button>
            <Button size="xs" variant="default" color="red" onClick={() => { setTyped(''); setSkipping(true) }}>
              Skip it
            </Button>
            <Button size="xs" variant="subtle" onClick={() => setShow(true)}>Show message</Button>
            {onDiagnose && <Button size="xs" variant="subtle" onClick={() => onDiagnose(halt.error)}>Diagnose</Button>}
          </Group>
        ) : (
          <Text size="sm" c="dimmed">An Operator can retry the message or skip it into Dead Letters.</Text>
        )}
      </Stack>

      <Modal opened={show} onClose={() => setShow(false)} title="The failed message" size="lg">
        <ScrollArea.Autosize mah="60vh">
          <Code block>{prettyPayload(halt.payload) || '(no payload)'}</Code>
        </ScrollArea.Autosize>
        {halt.truncated && <Text size="xs" c="dimmed" mt="xs">Cut at 1 MB. The message itself is held whole.</Text>}
      </Modal>

      <Modal opened={editing} onClose={() => setEditing(false)} title="Edit and retry" size="lg">
        <Stack>
          <Text size="sm">The retry writes this payload instead. The source still holds the original.</Text>
          <JsonInput value={edited} onChange={setEdited} autosize minRows={8} maxRows={24} error={editError} aria-label="Edited payload" />
          <Group justify="flex-end">
            <Button variant="default" onClick={() => setEditing(false)}>Cancel</Button>
            <Button color="orange" disabled={!!editError} loading={answer.isPending}
              onClick={() => answer.mutate({ action: 'retry', payload: edited })}>
              Retry with this payload
            </Button>
          </Group>
        </Stack>
      </Modal>

      <Modal opened={skipping} onClose={() => setSkipping(false)} title="Skip this message?">
        <Stack>
          <Text size="sm">
            The message is parked in Dead Letters and the flow goes on with the next one. Later changes to the same record
            are then written before this one, which can leave the destination out of order. You can replay it from Dead
            Letters.
          </Text>
          <TextInput label={`Type "${SKIP_CONFIRM_WORD}" to confirm`} value={typed} onChange={(e) => setTyped(e.currentTarget.value)} data-autofocus />
          <Group justify="flex-end">
            <Button variant="default" onClick={() => setSkipping(false)}>Cancel</Button>
            <Button color="red" disabled={typed.trim().toLowerCase() !== SKIP_CONFIRM_WORD} loading={answer.isPending}
              onClick={() => answer.mutate({ action: 'skip' })}>
              Skip and park it
            </Button>
          </Group>
        </Stack>
      </Modal>
    </Alert>
  )
}
