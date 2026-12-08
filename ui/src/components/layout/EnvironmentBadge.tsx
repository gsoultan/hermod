import { Badge, Text, Tooltip } from '@mantine/core'
import { Link } from '@tanstack/react-router'
import { getSessionRole } from '@/auth/session'
import { roleColor, roleLabel, useInstance } from '@/lib/environments'

/**
 * Which environment this is, always in view, so nobody edits production
 * thinking it is staging. Nothing shows until an administrator sets a role.
 */
export function EnvironmentBadge() {
  const { data } = useInstance()
  const role = data?.role
  if (!role) return null
  const badge = (
    <Badge color={roleColor[role]} variant={role === 'production' ? 'filled' : 'light'} size="lg" radius="sm">
      {data.name || roleLabel[role]}
    </Badge>
  )
  return (
    <Tooltip label={`This is the ${roleLabel[role].toLowerCase()} instance`}>
      {getSessionRole() === 'Administrator'
        ? <Link to="/environments" search={{ tab: 'setup' } as any} style={{ textDecoration: 'none' }}>{badge}</Link>
        : badge}
    </Tooltip>
  )
}

/**
 * The line under "Hermod" in the sidebar: a dot in the environment's colour
 * and its name, as the design draws it. With no environment set it says the
 * release instead, so the line is never empty.
 */
export function EnvironmentLine({ fallback }: { fallback?: string }) {
  const { data } = useInstance()
  const role = data?.role
  if (!role) return fallback ? <Text size="xs" c="dimmed" lh={1.3} truncate="end">{fallback}</Text> : null
  const line = (
    <Text size="xs" c="dimmed" lh={1.3} truncate="end" className="hermod-env-line">
      <i aria-hidden style={{ background: `var(--mantine-color-${roleColor[role]}-6)` }} />
      {data.name || roleLabel[role]}
    </Text>
  )
  // An administrator can change it from here, as from the old header badge.
  return (
    <Tooltip label={`This is the ${roleLabel[role].toLowerCase()} instance`} position="right" withArrow>
      {getSessionRole() === 'Administrator'
        ? <Link to="/environments" search={{ tab: 'setup' } as any} style={{ textDecoration: 'none', display: 'block' }}>{line}</Link>
        : line}
    </Tooltip>
  )
}
