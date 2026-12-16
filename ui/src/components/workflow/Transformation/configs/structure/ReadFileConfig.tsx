import { FormRow } from '@/components/common/FormRow'
import { Alert, Autocomplete, Badge, Button, Card, Group, Input, ScrollArea, SegmentedControl, Select, Stack, Switch, Table, Text } from '@mantine/core'
import { IconArrowsMaximize, IconInfoCircle } from '@tabler/icons-react'
import type { Edge, Node } from '@xyflow/react'
import { TextInput } from '@/components/shared/ReferenceInputs'
import { useWorkflowStore } from '@/pages/workflows/WorkflowEditor/store/useWorkflowStore'

interface ReadFileConfigProps {
  config: any
  updateNodeConfig: (id: string, config: any) => void
  nodeId: string
  fieldPaths?: string[]
  incomingPayload?: unknown
}

const FORMATS = [
  { group: 'Detect', items: [{ value: 'auto', label: 'Detect automatically' }] },
  {
    group: 'Tables',
    items: [
      { value: 'xlsx', label: 'Excel (.xlsx)' },
      { value: 'ods', label: 'OpenDocument sheet (.ods)' },
      { value: 'csv', label: 'CSV (.csv)' },
      { value: 'tsv', label: 'TSV (.tsv, .tab)' },
    ],
  },
  {
    group: 'Data',
    items: [
      { value: 'json', label: 'JSON (.json)' },
      { value: 'ndjson', label: 'JSON lines (.ndjson, .jsonl)' },
      { value: 'xml', label: 'XML (.xml)' },
    ],
  },
  {
    group: 'Text',
    items: [
      { value: 'text', label: 'Plain text (.txt, .log)' },
      { value: 'docx', label: 'Word document text (.docx)' },
    ],
  },
]

const TABLE_FORMATS = ['auto', 'xlsx', 'ods', 'csv', 'tsv']
const SHEET_FORMATS = ['auto', 'xlsx', 'ods']
const DELIMITED = ['auto', 'csv']

const isOn = (v: unknown) => v !== false && v !== 'false'
const digits = (s: string) => s.replace(/\D/g, '')

function isUploadObject(v: unknown): boolean {
  return !!v && typeof v === 'object' && !Array.isArray(v) && typeof (v as any).data === 'string' && 'name' in (v as any)
}

/**
 * The paths in a record that hold uploads the way the form source delivers
 * them: a list of {name, type, size, sha256, data}, or one such object.
 */
export function uploadFieldPaths(payload: unknown, prefix = '', depth = 0): string[] {
  if (!payload || typeof payload !== 'object' || Array.isArray(payload) || depth > 3) return []
  const out: string[] = []
  for (const [k, v] of Object.entries(payload as Record<string, unknown>)) {
    const path = prefix ? `${prefix}.${k}` : k
    if (isUploadObject(v) || (Array.isArray(v) && v.length > 0 && isUploadObject(v[0]))) out.push(path)
    else out.push(...uploadFieldPaths(v, path, depth + 1))
  }
  return out
}

/**
 * Puts an Explode node, merging each row into the record, between a node and
 * whatever it feeds. The nodes to its right move over to make room, or the
 * new node would cover the next one. Pure, so the editor store and the tests
 * share it.
 */
export function insertExplodeAfter(nodes: Node[], edges: Edge[], nodeId: string, arrayPath: string) {
  const from = nodes.find((n) => n.id === nodeId)
  const id = `node_${Date.now()}`
  const node: Node = {
    id,
    type: 'explode',
    position: from ? { x: from.position.x + 280, y: from.position.y } : { x: 100, y: 100 },
    data: { label: 'Explode', ref_id: 'new', type: 'explode', arrayPath, mode: 'merge' },
  }
  const moved = edges.map((e) => (e.source === nodeId ? { ...e, id: `${e.id}_x`, source: id, sourceHandle: null } : e))
  const link: Edge = { id: `edge_${Date.now()}`, source: nodeId, target: id, type: 'live' }
  const shifted = from
    ? nodes.map((n) => (n.position.x > from.position.x ? { ...n, position: { ...n.position, x: n.position.x + 280 } } : n))
    : nodes
  return { node, nodes: [...shifted, node], edges: [...moved, link] }
}

/**
 * read_file (pkg/comm/transformer/structure/read_file.go): read an uploaded
 * file into rows or text. Saves field, files, format, sheet, headerRow,
 * delimiter, typedCells, skipEmptyRows, targetField, dropContents, maxSizeMB
 * and maxRows.
 */
export function ReadFileConfig({ config, updateNodeConfig, nodeId, fieldPaths = [], incomingPayload }: ReadFileConfigProps) {
  const set = (patch: Record<string, unknown>) => updateNodeConfig(nodeId, patch)
  const format: string = config.format || 'auto'
  const target: string = config.targetField || 'rows'
  const uploads = uploadFieldPaths(incomingPayload)
  const others = fieldPaths.filter((p) => !uploads.includes(p))
  const fieldData = [
    ...(uploads.length ? [{ group: 'File uploads', items: uploads }] : []),
    ...(others.length ? [{ group: 'Other fields', items: others }] : []),
  ]
  const field: string = config.field ?? ''
  const isUpload = uploads.includes(field)

  return (
    <Stack gap="sm">
      <Autocomplete
        label="File field"
        placeholder="e.g. after.attachment"
        description="The form's upload field. The step decodes the file itself; no base64 step needed."
        data={fieldData}
        value={field}
        onChange={(v) => set({ field: v })}
        rightSection={isUpload ? <Badge size="xs" variant="light">File upload</Badge> : undefined}
        rightSectionWidth={isUpload ? 90 : undefined}
        required
      />
      <FormRow>
        <Input.Wrapper label="Which files" description="When the field holds more than one">
          <SegmentedControl
            fullWidth
            mt={4}
            value={config.files === 'all' ? 'all' : 'first'}
            onChange={(v) => set({ files: v })}
            data={[
              { value: 'first', label: 'First file' },
              { value: 'all', label: 'Every file' },
            ]}
          />
        </Input.Wrapper>
        <Select
          label="Format"
          description="From the file's name and contents"
          data={FORMATS}
          value={format}
          allowDeselect={false}
          onChange={(v) => set({ format: v || 'auto' })}
        />
      </FormRow>

      {TABLE_FORMATS.includes(format) && (
        <Card withBorder radius="md" padding="sm">
          <Group gap="xs" mb="xs">
            <Text fw={600} size="sm">Tables</Text>
            <Badge variant="default" size="sm">Excel, OpenDocument, CSV, TSV</Badge>
          </Group>
          <Stack gap="sm">
            <FormRow cols={3}>
              {SHEET_FORMATS.includes(format) && (
                <TextInput
                  label="Sheet"
                  placeholder="the first"
                  description="Name; empty is the first"
                  value={config.sheet ?? ''}
                  onChange={(e) => set({ sheet: e.currentTarget.value })}
                />
              )}
              <TextInput
                label="Header row"
                placeholder="1"
                description="0 when there is none"
                inputMode="numeric"
                value={config.headerRow ?? ''}
                onChange={(e) => set({ headerRow: digits(e.currentTarget.value) })}
              />
              {DELIMITED.includes(format) && (
                <TextInput
                  label="CSV delimiter"
                  placeholder=","
                  description='Detected when empty; "tab" for a tab'
                  value={config.delimiter ?? ''}
                  onChange={(e) => set({ delimiter: e.currentTarget.value })}
                />
              )}
            </FormRow>
            <FormRow>
              <Switch
                label="Keep cell types"
                description="Numbers stay numbers, dates become ISO 8601, TRUE/FALSE booleans. Off: everything is text."
                checked={isOn(config.typedCells)}
                onChange={(e) => set({ typedCells: e.currentTarget.checked })}
              />
              <Switch
                label="Skip empty rows"
                description="Rows with no value in any column are left out."
                checked={isOn(config.skipEmptyRows)}
                onChange={(e) => set({ skipEmptyRows: e.currentTarget.checked })}
              />
            </FormRow>
          </Stack>
        </Card>
      )}

      <FormRow>
        <TextInput
          label="Target field"
          placeholder="rows"
          description="Where the rows go"
          value={config.targetField ?? ''}
          onChange={(e) => set({ targetField: e.currentTarget.value })}
        />
        <Switch
          mt="lg"
          label="Drop the file's contents"
          description="Removes the base64 once read, so the record stays small. Name, type and size stay."
          checked={isOn(config.dropContents)}
          onChange={(e) => set({ dropContents: e.currentTarget.checked })}
        />
      </FormRow>
      <FormRow>
        <TextInput
          label="Largest file"
          placeholder="10"
          description="MB, at most 64. Bigger fails the record."
          inputMode="decimal"
          value={config.maxSizeMB ?? ''}
          onChange={(e) => set({ maxSizeMB: e.currentTarget.value.replace(/[^\d.]/g, '') })}
        />
        <TextInput
          label="Most rows"
          placeholder="10000"
          description="Per file, at most 100,000"
          inputMode="numeric"
          value={config.maxRows ?? ''}
          onChange={(e) => set({ maxRows: digits(e.currentTarget.value) })}
        />
      </FormRow>

      <RowsPreview nodeId={nodeId} target={target} />
      <ExplodeHint nodeId={nodeId} target={target} />
      <Text size="xs" c="dimmed">
        A file that does not read fails the record; the node's On Error setting decides what follows. PDF and old .xls files are not read.
      </Text>
    </Stack>
  )
}

/** The first rows of the last preview, as a table, when they are objects. */
function RowsPreview({ nodeId, target }: { nodeId: string; target: string }) {
  const preview = useWorkflowStore((s) => s.nodePreviews[nodeId])
  // A preview answers with the message as the editor shows it: the record's
  // fields at the top, or under after for a change event such as a form's.
  const rows: unknown = preview?.[target] ?? preview?.after?.[target]
  if (!Array.isArray(rows) || rows.length === 0 || !rows.every((r) => r && typeof r === 'object' && !Array.isArray(r))) return null
  const columns = [...new Set(rows.slice(0, 50).flatMap((r) => Object.keys(r as object)))].slice(0, 12)
  return (
    <Card withBorder radius="md" padding="sm">
      <Group gap="xs" mb="xs">
        <Text fw={600} size="sm">Rows</Text>
        <Badge color="green" variant="light" size="sm">Read</Badge>
        <Text size="xs" c="dimmed">{rows.length} rows · {columns.length} columns</Text>
      </Group>
      <ScrollArea type="auto">
        <Table striped withRowBorders fz="xs" style={{ whiteSpace: 'nowrap' }}>
          <Table.Thead>
            <Table.Tr>{columns.map((c) => <Table.Th key={c}>{c}</Table.Th>)}</Table.Tr>
          </Table.Thead>
          <Table.Tbody>
            {rows.slice(0, 5).map((r: any, i) => (
              <Table.Tr key={i}>{columns.map((c) => <Table.Td key={c}>{r[c] == null ? '' : String(r[c])}</Table.Td>)}</Table.Tr>
            ))}
          </Table.Tbody>
        </Table>
      </ScrollArea>
      {rows.length > 5 && <Text size="xs" c="dimmed" mt={4}>{rows.length - 5} more rows in {target}</Text>}
    </Card>
  )
}

/** Points at Explode, and adds one, unless this node already feeds one. */
function ExplodeHint({ nodeId, target }: { nodeId: string; target: string }) {
  const feedsExplode = useWorkflowStore((s) =>
    s.edges.some((e) => e.source === nodeId && s.nodes.find((n) => n.id === e.target)?.type === 'explode'),
  )
  if (feedsExplode) return null
  const add = () => {
    const { nodes, edges, setNodes, setEdges } = useWorkflowStore.getState()
    const out = insertExplodeAfter(nodes, edges, nodeId, target)
    setNodes(out.nodes)
    setEdges(out.edges)
  }
  return (
    <Alert color="blue" variant="light" icon={<IconInfoCircle size="1rem" />}>
      <Group justify="space-between" gap="xs" wrap="wrap">
        <Text size="sm">
          The rows arrive as one list in <b>{target}</b>. Add Explode after this step to send one record per row.
        </Text>
        <Button size="xs" variant="light" leftSection={<IconArrowsMaximize size="0.9rem" />} onClick={add}>
          Add Explode after
        </Button>
      </Group>
    </Alert>
  )
}
