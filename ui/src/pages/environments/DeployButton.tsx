import { Button, Tooltip } from '@mantine/core'
import { IconRocket } from '@tabler/icons-react'
import { useLinks, useReady, useSent, type Link, type Promotion, type ReadyWorkflow } from '@/lib/environments'

export interface PromoteTarget {
  /** The link this workflow's vhost promotes through, or none. */
  link?: Link
  /** Set when it changed since it last went there. */
  ready?: ReadyWorkflow
  /** The newest time it was sent there, as that instance last reported it. */
  last?: Promotion
}

/**
 * Where a workflow in vhost promotes to: the link for that vhost, else an
 * older link that serves every vhost, and whether it changed since it last
 * went there.
 */
export function usePromoteTarget(workflowId: string, vhost: string | undefined, enabled: boolean): PromoteTarget {
  const { data: links } = useLinks(enabled)
  const { data: lanes } = useReady(enabled)
  const v = vhost || 'default'
  const link = (links ?? []).find((l) => l.vhost === v) ?? (links ?? []).find((l) => l.vhost === '')
  const lane = (lanes ?? []).find((l) => l.link_id === link?.id)
  const ready = (lane?.workflows ?? []).find((w) => w.id === workflowId)
  // The sent log comes newest first.
  const { data: sent } = useSent(enabled && !!link)
  const last = (sent ?? []).find((p) => p.peer_id === link?.id && p.workflow_id === workflowId)
  return { link, ready, last }
}

interface DeployStatus {
  /** The few words on the button, or none when there is nothing to say. */
  tag?: string
  tone?: 'warn' | 'err'
  /** The whole sentence, shown when the button is pointed at. */
  sentence: string
}

/** Where this flow stands in the next environment, short and long. */
export function deployStatus(here: string, link: Link, target: PromoteTarget): DeployStatus {
  const { ready, last } = target
  const from = `${here} (here)${ready ? ` · v${ready.version}` : ''} → ${link.name}`
  if (!ready && (last?.status === 'pending' || last?.status === 'deploying')) {
    return { tag: 'waiting', sentence: `${from}: v${last.from_version} waits for approval there` }
  }
  if (!ready && last?.status === 'rolled_back') {
    return { tag: 'undone', tone: 'warn', sentence: `${from}: v${last.from_version} was undone there` }
  }
  if (!ready) return { sentence: `${from}: up to date` }
  if (ready.last_sent_version > 0) {
    const behind = ready.version - ready.last_sent_version
    return {
      tag: `${behind} behind`,
      tone: 'warn',
      sentence: `${from}: last sent v${ready.last_sent_version}, ${behind} ${behind === 1 ? 'version' : 'versions'} to deploy`,
    }
  }
  return { tag: 'new', sentence: `${from}: not there yet` }
}

/**
 * The flow page's Deploy button. It carries where the flow stands in the next
 * environment as a short tag, and the whole sentence when pointed at, so the
 * page needs no box of its own for it.
 */
export function DeployButton({ here, target, onClick }: { here: string; target: PromoteTarget; onClick: () => void }) {
  const { link } = target
  const status = link ? deployStatus(here, link, target) : undefined
  const button = (
    <Button
      variant="light"
      leftSection={<IconRocket size="1rem" />}
      rightSection={status?.tag ? <span className="hermod-tag hermod-deploy-tag" data-tone={status.tone}>{status.tag}</span> : undefined}
      onClick={onClick}
      aria-label={link ? `Deploy to ${link.name}` : 'Deploy'}
    >
      Deploy
    </Button>
  )
  if (!status) return button
  return <Tooltip label={status.sentence} withArrow position="bottom-end">{button}</Tooltip>
}
