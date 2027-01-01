import { ActionIcon, Badge, Box, Checkbox, Group, Select, Stack, Text } from '@mantine/core'
import { IconArrowDown, IconArrowUp, IconHandStop, IconTrash } from '@tabler/icons-react'
import { FormRow } from '@/components/common/FormRow'
import { TextInput } from '@/components/shared/ReferenceInputs'
import { TemplateField } from '@/components/shared/TemplateField'
import {
  canSubmit, ROBOT_ACTIONS, ROBOT_KEYS, ROBOT_LIMITS, stepErrors, typesPassword, usesElement,
  type RobotAction, type RobotStep,
} from './robotSteps'

interface RobotStepCardProps {
  index: number
  count: number
  step: RobotStep
  /** What the card calls its steps: "Step", or "Sign-in step" in goal mode. */
  noun: string
  /** Sign-in steps run before the model starts and never submit. */
  withSubmit: boolean
  approve: boolean
  fieldPaths?: string[]
  onChange: (step: RobotStep) => void
  onMove: (by: -1 | 1) => void
  onRemove: () => void
}

/** One step of a browser robot: what it does, on which element, with what. */
export function RobotStepCard({
  index, count, step, noun, withSubmit, approve, fieldPaths = [], onChange, onMove, onRemove,
}: RobotStepCardProps) {
  const set = (patch: Partial<RobotStep>) => onChange({ ...step, ...patch })
  const label = `${noun} ${index + 1}`
  const low = label.toLowerCase()
  const errors = stepErrors(step)
  const reads = step.action === 'read' || step.action === 'read_table'

  // Each action keeps only what it uses; the element survives a change of mind.
  const chooseAction = (action: RobotAction) => {
    if (action === step.action) return
    const { selector, text } = step
    onChange({ action, ...(usesElement(action) ? { ...(selector ? { selector } : {}), ...(text ? { text } : {}) } : {}) })
  }

  return (
    <Box
      component="fieldset"
      aria-label={label}
      p="sm"
      m={0}
      style={{
        minWidth: 0,
        border: `1px solid ${step.submit && !approve ? 'var(--mantine-color-red-outline)' : 'var(--mantine-color-default-border)'}`,
        borderRadius: 'var(--mantine-radius-sm)',
      }}
    >
      <Stack gap="sm">
        <Group justify="space-between" wrap="nowrap">
          <Group gap="xs">
            <Text size="sm" fw={600}>{label}</Text>
            {step.submit && (
              <Badge size="xs" variant="light" color={approve ? 'yellow' : 'red'} leftSection={approve && <IconHandStop size="0.7rem" />}>
                {approve ? 'Needs approval' : 'Submits'}
              </Badge>
            )}
          </Group>
          <Group gap={4} wrap="nowrap">
            <ActionIcon aria-label={`Move ${low} up`} color="gray" variant="subtle" disabled={index === 0} onClick={() => onMove(-1)}>
              <IconArrowUp size="1rem" />
            </ActionIcon>
            <ActionIcon aria-label={`Move ${low} down`} color="gray" variant="subtle" disabled={index === count - 1} onClick={() => onMove(1)}>
              <IconArrowDown size="1rem" />
            </ActionIcon>
            <ActionIcon aria-label={`Remove ${low}`} color="red" variant="subtle" onClick={onRemove}>
              <IconTrash size="1rem" />
            </ActionIcon>
          </Group>
        </Group>

        <FormRow>
          <Select
            label="Action"
            data={ROBOT_ACTIONS}
            value={step.action || null}
            onChange={(v) => v && chooseAction(v as RobotAction)}
            allowDeselect={false}
            required
          />
          {step.action === 'press' && (
            <Select
              label="Key"
              data={ROBOT_KEYS}
              value={step.key || null}
              onChange={(v) => set({ key: v ?? '' })}
              required
              error={errors.key}
            />
          )}
          {usesElement(step.action) && (
            <TextInput
              label="Element"
              placeholder="e.g. #email or button[type=submit]"
              value={step.selector ?? ''}
              onChange={(e) => set({ selector: e.currentTarget.value })}
              required={step.action !== 'wait'}
              error={errors.selector}
              description="A CSS selector, or XPath after xpath/."
              references={false}
            />
          )}
        </FormRow>

        {step.action === 'goto' && (
          <TemplateField
            label="Address"
            placeholder="https://shop.example.com/orders/{{.order_id}}"
            value={step.url ?? ''}
            onChange={(url) => set({ url })}
            availableFields={fieldPaths}
            functions="token"
            required
            mono
            error={errors.url}
            description="It must be on one of the allowed websites."
          />
        )}
        {(step.action === 'fill' || step.action === 'select') && (
          <TemplateField
            label={step.action === 'fill' ? 'Value' : 'Option'}
            placeholder={typesPassword(step) ? '{{secret.NAME}}' : '{{.customer.email}}'}
            value={step.value ?? ''}
            onChange={(value) => set({ value })}
            availableFields={fieldPaths}
            functions="token"
            masked={typesPassword(step)}
            required={step.action === 'select'}
            error={errors.value}
            description={step.action === 'fill'
              ? 'Text, record fields, or a secret. Secrets show as dots in pictures and run history.'
              : 'The option\'s text, as the list shows it.'}
          />
        )}
        {reads && (
          <FormRow>
            <TextInput
              label="Save in field"
              placeholder="e.g. order_number"
              value={step.as ?? ''}
              onChange={(e) => set({ as: e.currentTarget.value })}
              required
              error={errors.as}
              description={step.action === 'read_table' ? 'Receives a list with one item for each row.' : 'Receives the text the element shows.'}
              references={false}
            />
            {step.action === 'read' && (
              <TextInput
                label="Attribute"
                placeholder="e.g. href"
                value={step.attribute ?? ''}
                onChange={(e) => set({ attribute: e.currentTarget.value })}
                description="Optional. Read this attribute, not the text."
                references={false}
              />
            )}
          </FormRow>
        )}
        {usesElement(step.action) && (
          <FormRow>
            <TemplateField
              label={step.action === 'wait' ? 'Text to wait for' : 'Showing the text'}
              placeholder={step.action === 'wait' ? 'e.g. Order saved' : 'e.g. Save'}
              value={step.text ?? ''}
              onChange={(text) => set({ text })}
              availableFields={fieldPaths}
              functions="token"
              description={step.action === 'wait' ? 'Text anywhere on the page, or in the element.' : 'Optional. Picks one of several matching elements.'}
            />
            <TextInput
              label="Wait up to"
              placeholder={ROBOT_LIMITS.wait.default}
              value={step.timeout ?? ''}
              onChange={(e) => set({ timeout: e.currentTarget.value })}
              description={`How long it may take to appear. At most ${ROBOT_LIMITS.wait.cap}.`}
              references={false}
            />
          </FormRow>
        )}
        {withSubmit && canSubmit(step.action) && (
          <Checkbox
            label="This step submits"
            description={approve
              ? 'It sends, buys or changes something. A person approves it first.'
              : 'It sends, buys or changes something. Approval is off, so nobody checks it first.'}
            checked={step.submit === true}
            onChange={(e) => set({ submit: e.currentTarget.checked })}
          />
        )}
      </Stack>
    </Box>
  )
}
