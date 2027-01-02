import { useNow } from '@/hooks/useNow'
import { useMemo, useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { apiFetch } from '@/api'
import { AgentRunDetails } from '@/components/workflow/AgentTranscript/AgentRunDetails'
import { RobotRunDetails } from '@/components/workflow/RobotRun/RobotRunDetails'
import { withoutRobotState } from '@/components/workflow/RobotRun/robotRun'
import { 
  ActionIcon, Alert, Badge, Box, Button, Checkbox, Group, Modal, Paper, Pagination, Select, Stack, Table, Text, Textarea, TextInput, Tooltip, VisuallyHidden 
} from '@mantine/core'
import { IconCheck, IconChevronsDown, IconCircleCheck, IconCircleX, IconClock, IconRefresh } from '@tabler/icons-react'
import { EmptyState, FilterBar, StatePill } from '@/components/rows'
import { TableCard } from '@/components/table/TableCard'
import { ago } from '@/pages/workflows/flowsModel'

type Approval = {
  id: string
  workflow_id: string
  node_id: string
  message_id: string
  status: 'pending' | 'approved' | 'rejected'
  created_at: string
  processed_at?: string
  processed_by?: string
  notes?: string
  form_definition?: Record<string, any>
  form_data?: Record<string, any>
  metadata?: Record<string, string>
  data?: Record<string, any>
}

export function ApprovalsPage() {
  const qc = useQueryClient()
  // Ages ("5m ago") read this clock rather than Date.now() in render.
  const now = useNow(true, 30_000)
  const [search, setSearch] = useState('')
  const [status, setStatus] = useState<string | null>('pending')
  const [workflowId, setWorkflowId] = useState<string | null>(null)
  const [page, setPage] = useState(1)
  const limit = 30

  const { data: workflows } = useQuery<any>({
    queryKey: ['workflows','all'],
    queryFn: async () => {
      const res = await apiFetch('/api/workflows?limit=1000')
      if (!res.ok) throw new Error('Failed to fetch workflows')
      return res.json()
    }
  })

  const { data: approvalsResp, isFetching, refetch } = useQuery<any>({
    queryKey: ['approvals', page, status, workflowId, search],
    queryFn: async () => {
      const params = new URLSearchParams()
      params.set('page', String(page))
      params.set('limit', String(limit))
      if (status && status !== 'all') params.set('status', status)
      if (workflowId) params.set('workflow_id', workflowId)
      if (search) params.set('search', search)
      const res = await apiFetch(`/api/approvals?${params.toString()}`)
      if (!res.ok) throw new Error('Failed to fetch approvals')
      return res.json()
    }
  })

  const approvals: Approval[] = approvalsResp?.data || []
  const total = approvalsResp?.total || 0
  const pages = Math.ceil(total / limit) || 1

  const [details, setDetails] = useState<Approval | null>(null)
  const [notes, setNotes] = useState('')
  const [formData, setFormData] = useState<Record<string, any>>({})

  // Start the review dialog clean for each approval opened, during render
  // rather than in an effect, so the previous approval's notes never flash.
  const [reviewing, setReviewing] = useState<{ id?: string; form?: Approval['form_data'] }>({})
  if (details?.id !== reviewing.id || details?.form_data !== reviewing.form) {
    setReviewing({ id: details?.id, form: details?.form_data })
    setNotes('')
    setFormData(details?.form_data || {})
  }

  // From the row there are no notes and no form; from the review dialog there may be both.
  const approveMutation = useMutation({
    mutationFn: async (vars: { id: string; inline?: boolean }) => {
      const res = await apiFetch(`/api/approvals/${vars.id}/approve`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(vars.inline ? { notes: '', form_data: {} } : { notes, form_data: formData })
      })
      if (!res.ok) throw new Error('Failed to approve')
    },
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ['approvals'] })
      setDetails(null)
    }
  })

  const rejectMutation = useMutation({
    mutationFn: async (vars: { id: string; inline?: boolean }) => {
      const res = await apiFetch(`/api/approvals/${vars.id}/reject`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(vars.inline ? { notes: '', form_data: {} } : { notes, form_data: formData })
      })
      if (!res.ok) throw new Error('Failed to reject')
    },
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ['approvals'] })
      setDetails(null)
    }
  })

  const workflowOptions = useMemo(() => {
    const arr = (workflows?.data || []).map((w: any) => ({ value: w.id, label: w.name || w.id }))
    return arr
  }, [workflows])
  const flowName = (id: string) => (workflows?.data || []).find((w: any) => w.id === id)?.name || `Flow ${id.slice(0, 8)}`
  // One with a form to fill in, or a summary written for whoever decides, is
  // opened first rather than decided from its row.
  const needsReview = (a: Approval) => Boolean(a.form_definition?.fields?.length || a.form_definition?.brief)

  // Ticked rows, for deciding several at once. Only a waiting one that needs
  // no review can be ticked.
  const [selected, setSelected] = useState<string[]>([])
  const tickable = approvals.filter((a) => a.status === 'pending' && !needsReview(a))
  const ticked = selected.filter((id) => tickable.some((a) => a.id === id))
  const allTicked = tickable.length > 0 && tickable.every((a) => ticked.includes(a.id))
  const [deciding, setDeciding] = useState(false)
  const decideTicked = async (verb: 'approve' | 'reject') => {
    setDeciding(true)
    try {
      // One at a time: each decision releases or drops a message, and a
      // failure part way should leave the rest still waiting, not half sent.
      for (const id of ticked) {
        const res = await apiFetch(`/api/approvals/${id}/${verb}`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ notes: '', form_data: {} }),
        })
        if (!res.ok) break
      }
    } finally {
      setDeciding(false)
      setSelected([])
      await qc.invalidateQueries({ queryKey: ['approvals'] })
    }
  }
  const decision = (a: Approval) => a.status === 'approved'
    ? <StatePill tone="ok" quiet>{a.processed_by ? `Approved by ${a.processed_by}` : 'Approved'}</StatePill>
    : <StatePill tone="err" quiet>{a.processed_by ? `Rejected by ${a.processed_by}` : 'Rejected'}</StatePill>

  return (
    <Box>
      <Stack gap={0}>
        <FilterBar
          search={{ value: search, onChange: (v) => { setSearch(v); setPage(1) }, placeholder: 'Search by ID, message or step' }}
          filter={{
            value: status || 'all',
            onChange: (v) => { setStatus(v); setPage(1) },
            options: [
              { value: 'pending', label: 'Waiting' },
              { value: 'approved', label: 'Approved' },
              { value: 'rejected', label: 'Rejected' },
              { value: 'all', label: 'All' },
            ],
          }}
        >
          <Select aria-label="Filter by flow" placeholder="Any flow" data={workflowOptions} value={workflowId} onChange={(v)=>{ setWorkflowId(v); setPage(1) }} searchable clearable w={220} />
          <Tooltip label="Refresh">
            <ActionIcon aria-label="Refresh approvals" variant="default" size={36} onClick={() => refetch()} loading={isFetching}><IconRefresh size="1rem" /></ActionIcon>
          </Tooltip>
        </FilterBar>

        {approvals.length === 0 ? (
          <Paper withBorder radius={12}>
            <EmptyState
              title={status === 'pending' && !search && !workflowId ? 'Nothing is waiting for approval' : 'No approvals match'}
              detail="Messages paused at an Approval step, tool calls an AI agent wants to make, and forms a browser robot wants to submit, wait here for a decision."
            />
          </Paper>
        ) : (
          <>
            {ticked.length > 0 && (
              <Group gap="xs" mb="sm" justify="flex-end">
                <Text size="sm" c="dimmed" mr="auto">{ticked.length} selected</Text>
                <Button size="xs" variant="subtle" color="gray" onClick={() => decideTicked('reject')} disabled={deciding}>Reject {ticked.length}</Button>
                <Button size="xs" variant="default" leftSection={<IconCheck size={14} />} onClick={() => decideTicked('approve')} loading={deciding}>Approve {ticked.length}</Button>
              </Group>
            )}
            <TableCard
              label="Held messages"
              minWidth={760}
              head={(
                <Table.Tr>
                  <Table.Th w={44}>
                    <Checkbox
                      size="xs"
                      aria-label="Select every message shown"
                      checked={allTicked}
                      indeterminate={!allTicked && ticked.length > 0}
                      disabled={tickable.length === 0}
                      onChange={(e) => setSelected(e.currentTarget.checked ? tickable.map((a) => a.id) : [])}
                    />
                  </Table.Th>
                  <Table.Th>Message</Table.Th>
                  <Table.Th>Flow</Table.Th>
                  <Table.Th>Step</Table.Th>
                  <Table.Th>Waiting</Table.Th>
                  <Table.Th><VisuallyHidden>Decision</VisuallyHidden></Table.Th>
                </Table.Tr>
              )}
            >
              {approvals.map((a) => (
                <Table.Tr key={a.id} className="hermod-link-row" onClick={(e) => { if (!(e.target as HTMLElement).closest('button,input,label')) setDetails(a) }}>
                  <Table.Td>
                    <Checkbox
                      size="xs"
                      aria-label={`Select ${a.message_id || a.id}`}
                      checked={ticked.includes(a.id)}
                      disabled={!tickable.includes(a)}
                      onChange={(e) => setSelected(e.currentTarget.checked ? [...selected, a.id] : selected.filter((id) => id !== a.id))}
                    />
                  </Table.Td>
                  <Table.Td className="hermod-mono" style={{ maxWidth: 260 }}>
                    <Text inherit truncate="end" title={a.message_id || a.id}>{a.message_id || a.id}</Text>
                  </Table.Td>
                  <Table.Td>{flowName(a.workflow_id)}</Table.Td>
                  <Table.Td><span className="hermod-tag" data-tone="warn">{a.node_id}</span></Table.Td>
                  <Table.Td className="hermod-sub" style={{ whiteSpace: 'nowrap' }} title={new Date(a.created_at).toLocaleString()}>
                    <Group gap={5} wrap="nowrap"><IconClock size={14} aria-hidden />{ago(new Date(a.created_at).getTime(), now)}</Group>
                  </Table.Td>
                  <Table.Td>
                    <Group gap="xs" wrap="nowrap" justify="flex-end">
                      {a.status !== 'pending' ? decision(a) : needsReview(a) ? (
                        <Button size="xs" variant="default" onClick={() => setDetails(a)}>Review</Button>
                      ) : (
                        <>
                          <Button size="xs" variant="subtle" color="gray" onClick={() => rejectMutation.mutate({ id: a.id, inline: true })}>Reject</Button>
                          <Button size="xs" variant="default" leftSection={<IconCheck size={14} />} onClick={() => approveMutation.mutate({ id: a.id, inline: true })}>Approve</Button>
                        </>
                      )}
                    </Group>
                  </Table.Td>
                </Table.Tr>
              ))}
            </TableCard>
          </>
        )}
        {pages > 1 && (
          <Group justify="center" mt="md">
            <Pagination total={pages} value={page} onChange={setPage} />
          </Group>
        )}

        <Modal opened={!!details} onClose={()=>setDetails(null)} title={<Group gap={6}><IconChevronsDown size="1rem" /><Text fw={700}>Approval Details</Text></Group>} size="lg">
          {details && (
            <Stack>
              <Group gap="sm">
                <Badge variant="light" color={details.status === 'pending' ? 'yellow' : details.status === 'approved' ? 'green' : 'red'}>
                  {details.status}
                </Badge>
                <Text size="sm" c="dimmed">Workflow: {details.workflow_id}</Text>
                <Text size="sm" c="dimmed">Node: {details.node_id}</Text>
              </Group>
              {details.form_definition?.brief && (
                <Paper withBorder p="sm" radius="md">
                  <Text size="xs" fw={800} c="dimmed" mb={4}>Summary</Text>
                  <Text size="sm" style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{details.form_definition.brief}</Text>
                </Paper>
              )}
              <AgentRunDetails data={details.data} />
              <RobotRunDetails data={details.data} />
              <Paper withBorder p="sm" radius="md">
                <Text size="xs" fw={800} c="dimmed" mb={4}>Metadata</Text>
                <pre style={{ margin: 0, maxHeight: 180, overflow: 'auto' }}>{JSON.stringify(details.metadata || {}, null, 2)}</pre>
              </Paper>
              <Paper withBorder p="sm" radius="md">
                <Text size="xs" fw={800} c="dimmed" mb={4}>Data</Text>
                <pre style={{ margin: 0, maxHeight: 240, overflow: 'auto' }}>{JSON.stringify(withoutRobotState(details.data), null, 2)}</pre>
              </Paper>

              {details.form_definition?.fields && (
                <Paper withBorder p="md" radius="md" bg="var(--mantine-color-gray-0)">
                  <Text fw={700} size="sm" mb="md">Input Required</Text>
                  <Stack gap="sm">
                    {details.form_definition.fields.map((f: any) => (
                      <Box key={f.name}>
                        {f.type === 'text' && (
                          <TextInput 
                            label={f.label || f.name} 
                            placeholder={f.placeholder} 
                            required={f.required}
                            disabled={details.status !== 'pending'}
                            value={formData[f.name] || ''}
                            onChange={(e) => setFormData(prev => ({ ...prev, [f.name]: e.currentTarget.value }))}
                          />
                        )}
                        {f.type === 'textarea' && (
                          <Textarea 
                            label={f.label || f.name} 
                            placeholder={f.placeholder} 
                            required={f.required}
                            disabled={details.status !== 'pending'}
                            value={formData[f.name] || ''}
                            onChange={(e) => setFormData(prev => ({ ...prev, [f.name]: e.currentTarget.value }))}
                            autosize minRows={2}
                          />
                        )}
                        {f.type === 'select' && (
                          <Select 
                            label={f.label || f.name} 
                            data={f.options || []}
                            required={f.required}
                            disabled={details.status !== 'pending'}
                            value={formData[f.name] || ''}
                            onChange={(val) => setFormData(prev => ({ ...prev, [f.name]: val }))}
                          />
                        )}
                      </Box>
                    ))}
                  </Stack>
                </Paper>
              )}

              {details.status === 'pending' ? (
                <>
                  <Textarea label="Notes (optional)" placeholder="Reason or instructions..." value={notes} onChange={(e)=>setNotes(e.currentTarget.value)} autosize minRows={2} />
                  <Group justify="space-between">
                    <Button leftSection={<IconCircleX size="1rem" />} color="red" variant="light" onClick={()=> rejectMutation.mutate({ id: details.id })} loading={rejectMutation.isPending}>Reject</Button>
                    <Button leftSection={<IconCircleCheck size="1rem" />} color="green" onClick={()=> approveMutation.mutate({ id: details.id })} loading={approveMutation.isPending}>Approve</Button>
                  </Group>
                </>
              ) : (
                <Alert color={details.status === 'approved' ? 'green' : 'red'} variant="light">
                  Decision by {details.processed_by || 'N/A'} at {details.processed_at ? new Date(details.processed_at).toLocaleString() : '—'}
                  {details.notes && (<><br/>Notes: {details.notes}</>)}
                </Alert>
              )}
            </Stack>
          )}
        </Modal>
      </Stack>
    </Box>
  )
}

export default ApprovalsPage
