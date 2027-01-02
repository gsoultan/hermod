import { useContext } from 'react'
import { Alert, Anchor, Select, Stack, Text } from '@mantine/core'
import { IconAlertTriangle } from '@tabler/icons-react'
import { AIConnectionsContext, placeLabel, residencyLabel } from '@/lib/aiConnections'
import { providerLabel } from '../ai/aiProviders'

interface SavedConnectionFieldProps {
  label: string
  /** The saved connection's name, or '' when the provider is set up in place. */
  value: string
  onChange: (name: string) => void
  /** What the empty choice says. */
  ownLabel: string
}

/**
 * Picks one of the vhost's saved AI connections by name. With none saved there
 * is nothing to pick, so it says where to save one instead.
 */
export function SavedConnectionField({ label, value, onChange, ownLabel }: SavedConnectionFieldProps) {
  const report = useContext(AIConnectionsContext)
  const page = (
    <Anchor href="/connections?tab=ai" target="_blank" size="xs" inherit>
      AI connections
    </Anchor>
  )
  if (!value && !report?.connections.length) {
    return report ? (
      <Text size="xs" c="dimmed">
        To use one provider in many steps, save it once under {page} and choose it here.
      </Text>
    ) : null
  }

  const entry = report?.connections.find((c) => c.name === value)
  const data = (report?.connections ?? []).map((c) => ({
    value: c.name,
    label: `${c.name} · ${providerLabel(c.provider)}${c.allowed ? '' : ' (not allowed here)'}`,
  }))
  // A name this vhost does not hold stays visible, or it could not be seen or replaced.
  if (value && !entry) data.unshift({ value, label: value })

  return (
    <Stack gap="xs">
      <Select
        label={label}
        placeholder={ownLabel}
        data={data}
        value={value || null}
        onChange={(v) => onChange(v ?? '')}
        clearable
        searchable
        description={<>Saved under {page}, with its address and key. Clear it to set up a provider here.</>}
      />
      {report && value && !entry && (
        <Alert color="red" variant="light" icon={<IconAlertTriangle size="1rem" />} title="No such connection">
          <Text size="sm">
            {report.vhost} has no AI connection named {value}, so every message would fail here. Save one with that name
            or choose another.
          </Text>
        </Alert>
      )}
      {report && entry && !entry.allowed && (
        <Alert color="red" variant="light" icon={<IconAlertTriangle size="1rem" />} title="Not allowed in this virtual host">
          <Text size="sm">
            {report.vhost} may use {residencyLabel(report.residency)}. Where this connection handles data:{' '}
            {placeLabel(entry.place).toLowerCase()}.
          </Text>
        </Alert>
      )}
    </Stack>
  )
}
