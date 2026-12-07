import { TagsInput } from '@mantine/core'
import { parseDuration } from '@/utils/duration'

interface Props {
  /** The waits as the source stores them: "1s,5s,30s". */
  value: string
  onChange: (value: string) => void
}

const split = (v: string) => v.split(',').map((s) => s.trim()).filter(Boolean)

/**
 * A source's reconnect waits, one chip each, shortest first. The last wait
 * repeats for every later attempt. A chip the server could not read is named
 * in the error rather than dropped: the server skips it, so it does nothing.
 */
export function ReconnectWaitsInput({ value, onChange }: Props) {
  const waits = split(value)
  const bad = waits.filter((w) => parseDuration(w) === null)
  return (
    <TagsInput
      label="If the connection drops, retry after…"
      description="Waits between reconnection attempts, shortest first; the last one repeats. Type a wait such as 5s and press Enter. Leave empty to use the defaults."
      placeholder={waits.length ? '' : '1s, 5s, 30s, 1m'}
      value={waits}
      onChange={(next) => onChange(next.map((s) => s.trim()).filter(Boolean).join(','))}
      splitChars={[',', ' ']}
      error={bad.length ? `Not a duration: ${bad.join(', ')}. Use ms, s, m, h or d, such as 30s.` : undefined}
      clearable
    />
  )
}
