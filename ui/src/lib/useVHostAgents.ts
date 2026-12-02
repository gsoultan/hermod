import { useQuery } from '@tanstack/react-query'
import { agentsKey, isAgentVHost, listAgents, type AgentView } from './agents'

/**
 * The agents of a vhost, for the pickers of the Agent source and the Agent
 * device sink. A Viewer, a vhost with none and a storage backend without
 * agents all give an empty list: there is nothing to pick.
 */
export function useVHostAgents(vhost: string | undefined): { agents: AgentView[]; isLoading: boolean } {
  const { data, isLoading } = useQuery({
    queryKey: agentsKey(vhost ?? ''),
    queryFn: ({ signal }) => listAgents(vhost as string, signal),
    enabled: isAgentVHost(vhost),
    retry: false,
    staleTime: 15_000,
  })
  return { agents: data ?? [], isLoading: isAgentVHost(vhost) && isLoading }
}

/** "Line 1 Pi (connected)" for a picker. */
export function agentOption(v: AgentView): { value: string; label: string } {
  return { value: v.agent.id, label: `${v.agent.name}${v.live.connected ? ' (connected)' : ''}` }
}
