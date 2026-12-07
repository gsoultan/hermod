import { useState } from 'react'
import { Chip, Group, NumberInput, Select, Stack, Text } from '@mantine/core'
import {
  DURATION_UNITS, QUICK_DURATIONS, durationError, joinDuration, splitDuration, type DurationUnit,
} from '@/utils/duration'

interface DurationInputProps {
  label: string
  description?: string
  value: string
  onChange: (value: string) => void
  /** Days are read by the workflow, sink and source settings, not by Setup. */
  allowDays?: boolean
  /** Quick picks under the field; empty hides them. */
  quickPicks?: string[]
  disabled?: boolean
  'data-testid'?: string
}

/**
 * A duration as a number and a unit, with quick picks. A stored value the
 * fields cannot show (a typo saved before this field existed, or "1h30m") is
 * shown as text with what is wrong with it, rather than silently replaced.
 */
export function DurationInput({
  label, description, value, onChange, allowDays = true, quickPicks = QUICK_DURATIONS, disabled,
  'data-testid': testId,
}: DurationInputProps) {
  const parts = splitDuration(value, allowDays)
  // The unit picked while there is no number yet; a stored value says its own.
  const [picked, setUnit] = useState<DurationUnit>('s')
  const unit = parts?.unit ?? picked

  const error = value.trim() === '' ? null : durationError(value, allowDays)
  const units = DURATION_UNITS.filter((u) => allowDays || u.value !== 'd')
  const picks = quickPicks.filter((p) => splitDuration(p, allowDays))

  return (
    <Stack gap={6} data-testid={testId}>
      <Group gap="xs" align="flex-end" wrap="nowrap">
        <NumberInput
          label={label}
          description={description}
          value={parts?.value ?? ''}
          onChange={(v) => {
            const n = typeof v === 'number' ? v : Number(v)
            if (v === '' || Number.isNaN(n)) return
            onChange(joinDuration({ value: n, unit }))
          }}
          min={0}
          decimalScale={unit === 'ms' ? 0 : 3}
          size="xs"
          disabled={disabled}
          error={error}
          style={{ flex: 1 }}
          aria-label={`${label}, number`}
        />
        <Select
          aria-label={`${label}, unit`}
          data={units.map((u) => ({ value: u.value, label: u.label }))}
          value={unit}
          onChange={(u) => {
            if (!u) return
            setUnit(u as DurationUnit)
            if (parts) onChange(joinDuration({ value: parts.value, unit: u as DurationUnit }))
          }}
          allowDeselect={false}
          size="xs"
          w={110}
          disabled={disabled}
          mb={error ? 22 : 0}
        />
      </Group>
      {picks.length > 0 && (
        <Group gap={4}>
          {picks.map((p) => (
            <Chip
              key={p}
              size="xs"
              variant="outline"
              checked={value.trim() === p}
              onChange={() => onChange(p)}
              disabled={disabled}
            >
              {p}
            </Chip>
          ))}
        </Group>
      )}
      <Text size="xs" c="dimmed">Units: ms, seconds, minutes, hours{allowDays ? ', days' : ''}.</Text>
    </Stack>
  )
}
