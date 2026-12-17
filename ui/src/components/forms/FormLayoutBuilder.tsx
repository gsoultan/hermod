import { useMemo, useState } from 'react';
import { FormRow } from '@/components/common/FormRow';
import {
  ActionIcon, Badge, Box, Button, Checkbox, Code, Divider, Grid, Group, Modal, MultiSelect, NumberInput, Paper,
  ScrollArea, SegmentedControl, Select, Stack, Tabs, TagsInput, Text, TextInput, Textarea, ThemeIcon, Title, Tooltip,
  UnstyledButton,
} from '@mantine/core';
import {
  DndContext, closestCenter, KeyboardSensor, PointerSensor, useSensor, useSensors, type DragEndEvent, type DragStartEvent,
  DragOverlay,
} from '@dnd-kit/core';
import { arrayMove, SortableContext, sortableKeyboardCoordinates, verticalListSortingStrategy, useSortable } from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import { notifications } from '@mantine/notifications';
import {
  IconAdjustments, IconCopy, IconDeviceDesktop, IconDeviceFloppy, IconDeviceMobile, IconEye, IconGripVertical, IconListCheck,
  IconPalette, IconPencil, IconPlus, IconSearch, IconSettings, IconTrash, IconFileDescription,
} from '@tabler/icons-react';
import { PALETTE, paletteItemFor, isLayoutType, type PaletteItem } from './fieldPalette';
import { FormStyleEditor } from './FormStyleEditor';
import { FormPagePreview, PHONE_WIDTH, type PreviewDevice } from './FormPagePreview';
import { DEFAULT_STYLE, type FormStyle } from './formStyle';
import { OptionsSourceEditor, type OptionConnection } from './OptionsSourceEditor';
import { isLoaded, loadedSummary, type OptionsSource } from './optionsSource';

// --- Types ---

export type FormFieldType =
  | 'text' | 'textarea' | 'email' | 'phone' | 'url'
  | 'number' | 'date' | 'datetime' | 'date_range' | 'scale' | 'rating'
  | 'one' | 'multiple' | 'consent'
  | 'image' | 'file' | 'signature'
  | 'table' | 'calculated' | 'hidden'
  | 'heading' | 'text_block' | 'divider' | 'page_break';

export interface FormFieldItem {
  id: string;
  type: FormFieldType;
  name?: string;
  label?: string;
  required?: boolean;
  options?: string[];
  /** Load the options from an API or a database instead; the server does the loading. */
  options_source?: OptionsSource;
  placeholder?: string;
  help?: string;
  number_kind?: 'integer' | 'float';
  /** How a choice draws: a dropdown or radios (one), a list or checkboxes (multiple). */
  render?: 'select' | 'radio' | 'checkbox';
  verify_email?: boolean;
  reject_if_invalid?: boolean;
  min?: number;
  max?: number;
  step?: number;
  start_label?: string;
  end_label?: string;
  // Text length limits, checked again by the server (textarea and text)
  min_length?: number;
  max_length?: number;
  rows?: number;
  // Uploads (image and file), checked again by the server by the file's contents
  accept?: string[];
  max_size_mb?: number;
  max_files?: number;
  section?: string;
  width?: 'auto' | 'half' | 'full';
  // Advanced layout (overrides width when set)
  colSpan?: number; // 1..12
  // Conditional visibility, applied by the page and again by the server
  dependsOn?: string; // name of the field this depends on
  operator?: 'eq' | 'ne' | 'gt' | 'lt' | 'includes' | 'set' | 'unset';
  /** The rule's comparison value; for a hidden field, the value it sends. */
  value?: string | number | boolean;
  // Repeating group (type === 'table')
  table?: {
    bordered?: boolean;
    columns: Array<{
      key: string;
      label: string;
      type?: 'text' | 'number' | 'date' | 'datetime' | 'timestamp' | 'select' | 'one' | 'multiple';
      options?: string[]; // for select/one/multiple
    }>;
  };
  max_rows?: number;
  add_label?: string;
  // Calculated field, worked out by the server from the answers
  formula?: string;
  decimals?: number;
  content?: string;
  level?: 1 | 2 | 3;
}

interface FormLayoutBuilderProps {
  opened: boolean;
  onClose: () => void;
  onApply: (fields: FormFieldItem[], title?: string, description?: string, style?: FormStyle) => void;
  initialFields?: FormFieldItem[];
  initialTitle?: string;
  initialDescription?: string;
  initialStyle?: FormStyle;
  submitLabel?: string;
  /** The form's vhost: whose secrets and connections loaded options use. */
  vhost?: string;
  /** Saved connections a choice field may load its options from. */
  connections?: OptionConnection[];
}

/** The file types an upload field may take; the server refuses SVG and HTML whatever is listed. */
export const UPLOAD_TYPES = [
  { value: 'image/png', label: 'PNG image' },
  { value: 'image/jpeg', label: 'JPEG image' },
  { value: 'image/gif', label: 'GIF image' },
  { value: 'image/webp', label: 'WebP image' },
  { value: 'application/pdf', label: 'PDF' },
  { value: 'text/plain', label: 'Plain text' },
  { value: 'text/csv', label: 'CSV' },
  { value: 'application/zip', label: 'ZIP, DOCX, XLSX' },
];
const IMAGE_TYPES = ['image/png', 'image/jpeg', 'image/gif', 'image/webp'];
const FILE_TYPES = ['application/pdf', ...IMAGE_TYPES, 'text/plain', 'text/csv', 'application/zip'];
export const defaultAccept = (type: FormFieldType) => (type === 'image' ? IMAGE_TYPES : FILE_TYPES);

const newId = () => Math.random().toString(36).substring(2, 11);

const RULE_OPERATORS = [
  { value: 'eq', label: 'is' },
  { value: 'ne', label: 'is not' },
  { value: 'includes', label: 'includes' },
  { value: 'gt', label: 'is more than' },
  { value: 'lt', label: 'is less than' },
  { value: 'set', label: 'has an answer' },
  { value: 'unset', label: 'is empty' },
];

// --- Canvas item ---

/** What a field looks like on the canvas: its label and a stand-in for its input. */
function FieldSketch({ field, style }: { field: FormFieldItem; style: FormStyle }) {
  const box = (text: string, h = 34) => (
    <Box h={h} px={10} style={{ display: 'flex', alignItems: h > 34 ? 'flex-start' : 'center', paddingTop: h > 34 ? 8 : 0, border: '1px solid var(--mantine-color-default-border)', borderRadius: style.corners === 'pill' ? 999 : style.corners === 'square' ? 2 : 8, color: 'var(--mantine-color-dimmed)', fontSize: 13 }}>
      {text}
    </Box>
  );
  const label = (
    <Text size="sm" fw={600} mb={4} tt={style.label_case === 'upper' ? 'uppercase' : undefined}>
      {field.label || field.name}{field.required && <Text span c="red"> *</Text>}
    </Text>
  );
  switch (field.type) {
    case 'heading':
      return <Title order={(field.level ?? 2) + 1 as 2 | 3 | 4}>{field.content || 'Heading'}</Title>;
    case 'text_block':
      return <Text size="sm" c="dimmed" style={{ whiteSpace: 'pre-line' }}>{field.content || 'Paragraph'}</Text>;
    case 'divider':
      return <Divider my={4} />;
    case 'page_break':
      return <Divider label="New page" labelPosition="center" variant="dashed" />;
    case 'hidden':
      return <Text size="xs" c="dimmed">Hidden value <Code>{field.name}</Code> = {String(field.value ?? '')}</Text>;
    case 'consent':
      return <Group gap={8}><Checkbox readOnly checked={false} aria-hidden tabIndex={-1} /><Text size="sm">{field.label}{field.required && <Text span c="red"> *</Text>}</Text></Group>;
    case 'rating':
      return <>{label}<Text c={style.accent} size="xl" style={{ letterSpacing: 4 }}>{'★'.repeat(field.max ?? 5)}</Text></>;
    case 'one':
    case 'multiple':
      if (isLoaded(field.options_source)) {
        return <>{label}{box(loadedSummary(field.options_source))}</>;
      }
      if (field.render === 'radio' || field.render === 'checkbox') {
        return <>{label}<Stack gap={2}>{(field.options ?? []).slice(0, 4).map((o) => <Text key={o} size="sm">{field.render === 'radio' ? '○' : '☐'} {o}</Text>)}</Stack></>;
      }
      return <>{label}{box(field.type === 'multiple' ? 'Choose any' : 'Choose one…')}</>;
    case 'textarea':
      return <>{label}{box(field.placeholder || '', 64)}</>;
    case 'image':
    case 'file':
      return <>{label}{box(field.type === 'image' ? 'Drop images here or browse' : 'Drop files here or browse', 48)}</>;
    case 'signature':
      return <>{label}{box('Sign here', 64)}</>;
    case 'table':
      return <>{label}<Group gap={6}>{(field.table?.columns ?? []).map((c) => <Box key={c.key} flex={1}>{box(c.label || c.key)}</Box>)}</Group><Text size="xs" c={style.accent} mt={4}>+ {field.add_label || 'Add another'}</Text></>;
    case 'calculated':
      return <>{label}<Text fw={700} c={style.accent}>= {field.formula || 'formula'}</Text></>;
    case 'scale':
      return <>{label}{box(`${field.min ?? 1} … ${field.max ?? 10}`)}</>;
    default:
      return <>{label}{box(field.placeholder || '')}</>;
  }
}

function SortableFieldItem({ field, style, onRemove, onEdit, isActive, isOverlay = false, phone }: {
  field: FormFieldItem; style: FormStyle; onRemove?: () => void; onEdit?: () => void; isActive?: boolean; isOverlay?: boolean; phone?: boolean;
}) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({ id: field.id, disabled: isOverlay });
  const span = phone ? 12 : field.colSpan ?? (field.width === 'half' ? 6 : 12);
  const name = paletteItemFor(field)?.label ?? field.type;
  return (
    <Box
      ref={setNodeRef}
      style={{ transform: CSS.Transform.toString(transform), transition, opacity: isDragging && !isOverlay ? 0.3 : 1, gridColumn: `span ${span}` }}
      onClick={onEdit}
      data-testid={`canvas-${field.id}`}
    >
      <Box
        p="sm"
        style={{
          position: 'relative',
          cursor: 'pointer',
          borderRadius: 8,
          outline: isActive ? `2px solid ${style.accent}` : '1px dashed transparent',
          background: isActive ? 'var(--mantine-color-default-hover)' : undefined,
        }}
        className="hf-canvas-item"
      >
        <Group gap={4} wrap="nowrap" align="flex-start">
          <Box {...attributes} {...listeners} aria-label={`Move ${field.label || name}`} style={{ cursor: 'grab', paddingTop: 2 }} onClick={(e) => e.stopPropagation()}>
            <IconGripVertical size="1rem" color="var(--mantine-color-dimmed)" />
          </Box>
          <Box flex={1} miw={0}>
            <FieldSketch field={field} style={style} />
            {field.dependsOn && (
              <Text size="xs" c="dimmed" mt={4}>
                Shown when <Code>{field.dependsOn}</Code> {RULE_OPERATORS.find((o) => o.value === (field.operator ?? 'eq'))?.label}
                {!['set', 'unset'].includes(field.operator ?? 'eq') && <> “{String(field.value ?? '')}”</>}
              </Text>
            )}
          </Box>
          {!isOverlay && (
            <Group gap={2} wrap="nowrap" style={{ position: 'absolute', top: 6, right: 6 }}>
              <Badge size="xs" variant="light" color="gray">{name}</Badge>
              <Tooltip label="Remove">
                <ActionIcon aria-label="Remove Field" variant="subtle" size="sm" color="red" onClick={(e) => { e.stopPropagation(); onRemove?.(); }}>
                  <IconTrash size="0.9rem" />
                </ActionIcon>
              </Tooltip>
            </Group>
          )}
        </Group>
      </Box>
    </Box>
  );
}

// --- Main Builder ---

export function FormLayoutBuilder({
  opened,
  onClose,
  onApply,
  initialFields = [],
  initialTitle = 'Untitled Form',
  initialDescription = 'Form description and instructions go here...',
  initialStyle = DEFAULT_STYLE,
  submitLabel,
  vhost,
  connections,
}: FormLayoutBuilderProps) {
  const [fields, setFields] = useState<FormFieldItem[]>(initialFields);
  const [formTitle, setFormTitle] = useState(initialTitle);
  const [formDescription, setFormDescription] = useState(initialDescription);
  const [style, setStyle] = useState<FormStyle>(initialStyle);
  const [selectedFieldId, setSelectedFieldId] = useState<string | null>(null);
  const [activeId, setActiveId] = useState<string | null>(null);
  const [mode, setMode] = useState<'build' | 'preview'>('build');
  const [device, setDevice] = useState<PreviewDevice>('desktop');
  const [tab, setTab] = useState<string | null>('field');
  const [search, setSearch] = useState('');

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 5 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  );

  const handleDragEnd = (event: DragEndEvent) => {
    const { active, over } = event;
    setActiveId(null);
    if (over && active.id !== over.id) {
      setFields((items) => arrayMove(items, items.findIndex((i) => i.id === active.id), items.findIndex((i) => i.id === over.id)));
    }
  };

  const addField = (p: PaletteItem) => {
    const id = newId();
    const layout = isLayoutType(p.type);
    const field: FormFieldItem = {
      id,
      type: p.type,
      name: layout ? undefined : `field_${id}`,
      label: layout ? undefined : `New ${p.label}`,
      required: false,
      width: 'full',
      level: p.type === 'heading' ? 2 : undefined,
      content: p.type === 'text_block' ? 'Enter text here...' : p.type === 'heading' ? 'Heading' : undefined,
      ...(JSON.parse(JSON.stringify(p.defaults ?? {})) as Partial<FormFieldItem>),
    };
    setFields((fs) => [...fs, field]);
    setSelectedFieldId(id);
    setTab('field');
  };

  const updateField = (id: string, updates: Partial<FormFieldItem>) => {
    setFields((fs) => fs.map((f) => (f.id === id ? { ...f, ...updates } : f)));
  };

  const removeField = (id: string) => {
    setFields((fs) => fs.filter((f) => f.id !== id));
    if (selectedFieldId === id) setSelectedFieldId(null);
  };

  const selectedField = useMemo(() => fields.find((f) => f.id === selectedFieldId), [fields, selectedFieldId]);
  const activeField = useMemo(() => fields.find((f) => f.id === activeId), [fields, activeId]);
  const answerFields = fields.filter((f) => !isLayoutType(f.type) && f.name);
  const numberFields = fields.filter((f) => ['number', 'scale', 'rating', 'calculated'].includes(f.type) && f.name);
  const groups = fields.filter((f) => f.type === 'table' && f.name);

  const q = search.trim().toLowerCase();
  const palette = PALETTE
    .map((g) => ({ ...g, items: g.items.filter((p) => !q || p.label.toLowerCase().includes(q)) }))
    .filter((g) => g.items.length > 0);

  const phone = device === 'phone';
  const draft = { fields, form_title: formTitle, form_description: formDescription, form_style: style, submit_label: submitLabel, vhost: vhost ?? '' };

  const fieldTab = selectedField && (
    <Stack gap="md">
      <Group justify="space-between">
        <Text fw={700} size="sm">{paletteItemFor(selectedField)?.label ?? selectedField.type}</Text>
        <Badge variant="light" size="sm">{selectedField.type}</Badge>
      </Group>

      {!isLayoutType(selectedField.type) && (
        <>
          <TextInput
            label={selectedField.type === 'consent' ? 'Statement' : 'Field Label'}
            description={selectedField.type === 'consent' ? 'What the person agrees to by ticking the box' : 'The name shown to the user'}
            value={selectedField.label || ''}
            onChange={(e) => updateField(selectedField.id, { label: e.target.value })}
          />
          <TextInput
            label="Internal Name (ID)"
            description="Key name in the submitted data"
            value={selectedField.name || ''}
            onChange={(e) => updateField(selectedField.id, { name: e.target.value })}
          />
          {['text', 'textarea', 'email', 'phone', 'url', 'number'].includes(selectedField.type) && (
            <TextInput
              label="Placeholder"
              placeholder="e.g. Enter your name"
              value={selectedField.placeholder || ''}
              onChange={(e) => updateField(selectedField.id, { placeholder: e.target.value })}
            />
          )}
          {selectedField.type !== 'hidden' && (
            <Textarea
              label="Help Text"
              description="Additional instructions for the user"
              value={selectedField.help || ''}
              onChange={(e) => updateField(selectedField.id, { help: e.target.value })}
              rows={2}
            />
          )}
          {!['hidden', 'calculated'].includes(selectedField.type) && (
            <Checkbox
              label="Required Field"
              description={selectedField.type === 'consent' ? 'The box must be ticked to send the form' : 'User must fill this field before submitting'}
              checked={!!selectedField.required}
              onChange={(e) => updateField(selectedField.id, { required: e.currentTarget.checked })}
            />
          )}
        </>
      )}

      {selectedField.type === 'heading' && (
        <>
          <TextInput label="Heading Text" value={selectedField.content || ''} onChange={(e) => updateField(selectedField.id, { content: e.target.value })} />
          <Select
            label="Heading Level"
            data={[{ value: '1', label: 'Large' }, { value: '2', label: 'Medium' }, { value: '3', label: 'Small' }]}
            value={String(selectedField.level || 2)}
            onChange={(val) => updateField(selectedField.id, { level: (val ? Number(val) : 2) as 1 | 2 | 3 })}
          />
        </>
      )}

      {selectedField.type === 'text_block' && (
        <Textarea label="Paragraph Content" value={selectedField.content || ''} onChange={(e) => updateField(selectedField.id, { content: e.target.value })} rows={6} />
      )}

      {selectedField.type === 'hidden' && (
        <TextInput
          label="Value"
          description="Sent with every submission; the person never sees it"
          value={String(selectedField.value ?? '')}
          onChange={(e) => updateField(selectedField.id, { value: e.target.value })}
        />
      )}

      {(selectedField.type === 'one' || selectedField.type === 'multiple') && (
        <>
          <OptionsSourceEditor
            key={selectedField.id}
            options={selectedField.options || []}
            source={selectedField.options_source}
            onChange={(patch) => updateField(selectedField.id, patch)}
            vhost={vhost}
            connections={connections}
          />
          <Select
            label="Display Mode"
            allowDeselect={false}
            data={selectedField.type === 'one'
              ? [{ value: 'select', label: 'Dropdown list' }, { value: 'radio', label: 'Radio buttons' }]
              : [{ value: 'select', label: 'List' }, { value: 'checkbox', label: 'Checkboxes' }]}
            value={selectedField.render || 'select'}
            onChange={(val) => updateField(selectedField.id, { render: (val as FormFieldItem['render']) || 'select' })}
          />
        </>
      )}

      {selectedField.type === 'rating' && (
        <NumberInput label="Stars" min={2} max={10} value={selectedField.max ?? 5} onChange={(val) => updateField(selectedField.id, { max: Number(val) || 5 })} />
      )}

      {selectedField.type === 'calculated' && (
        <Stack gap="xs">
          <Textarea
            label="Formula"
            description="Use field names, numbers, + - * / and brackets. sum(group.column) adds up a repeating group's column. The server works this out when the form is sent."
            placeholder={groups[0] ? `sum(${groups[0].name}.qty * ${groups[0].name}.price)` : 'price * quantity'}
            value={selectedField.formula || ''}
            onChange={(e) => updateField(selectedField.id, { formula: e.target.value })}
            autosize
            minRows={2}
            styles={{ input: { fontFamily: 'var(--mantine-font-family-monospace)' } }}
          />
          {numberFields.length > 0 && (
            <Group gap={4}>
              <Text size="xs" c="dimmed">Insert:</Text>
              {numberFields.filter((f) => f.id !== selectedField.id).map((f) => (
                <Badge key={f.id} size="xs" variant="outline" style={{ cursor: 'pointer', textTransform: 'none' }}
                  onClick={() => updateField(selectedField.id, { formula: `${selectedField.formula ?? ''}${selectedField.formula ? ' ' : ''}${f.name}` })}>
                  {f.name}
                </Badge>
              ))}
            </Group>
          )}
          <NumberInput label="Decimal places" min={0} max={10} value={selectedField.decimals ?? 2} onChange={(val) => updateField(selectedField.id, { decimals: val === '' ? undefined : Number(val) })} />
        </Stack>
      )}

      {selectedField.type === 'table' && (
        <Stack gap="sm">
          <Group justify="space-between">
            <Text fw={600} size="sm">Columns</Text>
            <Button size="compact-xs" variant="light" onClick={() => {
              const cols = selectedField.table?.columns || [];
              updateField(selectedField.id, { table: { bordered: selectedField.table?.bordered, columns: [...cols, { key: `col_${newId().slice(0, 5)}`, label: 'Column', type: 'text' }] } });
            }}>Add Column</Button>
          </Group>
          <Stack gap={6}>
            {(selectedField.table?.columns || []).map((c, idx) => {
              const setCol = (patch: Partial<typeof c>) => {
                const cols = [...(selectedField.table?.columns || [])];
                cols[idx] = { ...cols[idx], ...patch };
                updateField(selectedField.id, { table: { bordered: selectedField.table?.bordered, columns: cols } });
              };
              return (
                <Paper key={idx} withBorder p="xs" radius="sm">
                  <Group align="flex-end" gap="xs" wrap="nowrap">
                    <TextInput size="xs" label="Label" value={c.label} onChange={(e) => setCol({ label: e.target.value })} />
                    <TextInput size="xs" label="Key" value={c.key} onChange={(e) => setCol({ key: e.target.value })} />
                    <ActionIcon aria-label="Remove column" color="red" variant="light" onClick={() => {
                      const cols = (selectedField.table?.columns || []).filter((_, i) => i !== idx);
                      updateField(selectedField.id, { table: { bordered: selectedField.table?.bordered, columns: cols } });
                    }}>
                      <IconTrash size="1rem" />
                    </ActionIcon>
                  </Group>
                  <Select size="xs" mt={4} label="Type" allowDeselect={false}
                    data={[{ value: 'text', label: 'Text' }, { value: 'number', label: 'Number' }, { value: 'date', label: 'Date' }, { value: 'datetime', label: 'Date and time' }, { value: 'one', label: 'Choose one' }, { value: 'multiple', label: 'Choose any' }]}
                    value={c.type === 'select' ? 'one' : c.type === 'timestamp' ? 'datetime' : c.type || 'text'}
                    onChange={(val) => setCol({ type: (val as typeof c.type) || 'text' })} />
                  {(c.type === 'select' || c.type === 'one' || c.type === 'multiple') && (
                    <TagsInput size="xs" mt={4} label="Options" placeholder="Add option and press Enter" value={c.options || []} onChange={(val) => setCol({ options: val })} />
                  )}
                </Paper>
              );
            })}
          </Stack>
          <FormRow>
            <TextInput label="Add button" value={selectedField.add_label ?? ''} placeholder="Add another" onChange={(e) => updateField(selectedField.id, { add_label: e.target.value })} />
            <NumberInput label="Most rows" min={1} max={500} value={selectedField.max_rows ?? 20} onChange={(val) => updateField(selectedField.id, { max_rows: val === '' ? undefined : Number(val) })} />
          </FormRow>
        </Stack>
      )}

      {(selectedField.type === 'image' || selectedField.type === 'file') && (
        <Stack gap="xs">
          <MultiSelect
            label="Accepted file types"
            description="Checked from each file's contents, not its name."
            data={selectedField.type === 'image' ? UPLOAD_TYPES.filter((t) => t.value.startsWith('image/')) : UPLOAD_TYPES}
            value={selectedField.accept ?? defaultAccept(selectedField.type)}
            onChange={(val) => updateField(selectedField.id, { accept: val })}
          />
          <FormRow>
            <NumberInput label="Max size per file (MB)" min={1} max={50} value={selectedField.max_size_mb ?? 5}
              onChange={(val) => updateField(selectedField.id, { max_size_mb: val === '' ? undefined : Number(val) })} />
            <NumberInput label="Max files" min={1} max={20} value={selectedField.max_files ?? 1}
              onChange={(val) => updateField(selectedField.id, { max_files: val === '' ? undefined : Number(val) })} />
          </FormRow>
          <Text size="xs" c="dimmed">SVG and HTML files are always refused, because they can carry scripts. Keep the form's largest submission above these limits.</Text>
        </Stack>
      )}

      {(selectedField.type === 'text' || selectedField.type === 'textarea') && (
        <FormRow>
          <NumberInput label="Min length" min={0} value={selectedField.min_length ?? ''}
            onChange={(val) => updateField(selectedField.id, { min_length: val === '' ? undefined : Number(val) })} />
          <NumberInput label="Max length" description="Characters" min={1} value={selectedField.max_length ?? ''}
            onChange={(val) => updateField(selectedField.id, { max_length: val === '' ? undefined : Number(val) })} />
        </FormRow>
      )}

      {selectedField.type === 'email' && (
        <Checkbox
          label="Strict Email Verification"
          description="Check that the email's domain takes mail"
          checked={!!selectedField.verify_email}
          onChange={(e) => updateField(selectedField.id, { verify_email: e.currentTarget.checked })}
        />
      )}

      {selectedField.type === 'scale' && (
        <FormRow>
          <NumberInput label="Min Value" value={selectedField.min} onChange={(val) => updateField(selectedField.id, { min: Number(val) })} />
          <NumberInput label="Max Value" value={selectedField.max} onChange={(val) => updateField(selectedField.id, { max: Number(val) })} />
          <NumberInput label="Step" value={selectedField.step} onChange={(val) => updateField(selectedField.id, { step: Number(val) })} />
        </FormRow>
      )}

      {selectedField.type === 'number' && (
        <Select
          label="Allow Values"
          allowDeselect={false}
          data={[{ value: 'integer', label: 'Whole numbers only' }, { value: 'float', label: 'Decimals allowed' }]}
          value={selectedField.number_kind || 'float'}
          onChange={(val) => updateField(selectedField.id, { number_kind: (val as FormFieldItem['number_kind']) || 'float' })}
        />
      )}

      {selectedField.type === 'date_range' && (
        <FormRow>
          <TextInput label="Start Input Label" value={selectedField.start_label || ''} onChange={(e) => updateField(selectedField.id, { start_label: e.target.value })} />
          <TextInput label="End Input Label" value={selectedField.end_label || ''} onChange={(e) => updateField(selectedField.id, { end_label: e.target.value })} />
        </FormRow>
      )}

      {!['page_break', 'hidden'].includes(selectedField.type) && (
        <>
          <Divider label="Layout" labelPosition="left" />
          <Select
            label="Column Width"
            description="Two half-width fields share a row; on a phone every field takes the full row"
            allowDeselect={false}
            data={[{ value: 'full', label: 'Full row' }, { value: 'half', label: 'Half row' }]}
            value={selectedField.width === 'half' ? 'half' : 'full'}
            onChange={(val) => updateField(selectedField.id, { width: (val as FormFieldItem['width']) || 'full', colSpan: undefined })}
          />
        </>
      )}
    </Stack>
  );

  const rulesTab = selectedField && (
    isLayoutType(selectedField.type) || selectedField.type === 'hidden' ? (
      <Text size="sm" c="dimmed">Rules show or hide fields that ask something. Pick a question on the canvas to give it a rule.</Text>
    ) : (
      <Stack gap="md">
        <Text fw={700} size="sm">Show this field when</Text>
        <Select
          label="Question"
          placeholder="Always show"
          data={answerFields.filter((f) => f.id !== selectedField.id).map((f) => ({ value: f.name!, label: f.label || f.name! }))}
          value={selectedField.dependsOn ?? null}
          onChange={(val) => updateField(selectedField.id, { dependsOn: val || undefined })}
          clearable
        />
        {selectedField.dependsOn && (
          <>
            <Select
              label="Condition"
              allowDeselect={false}
              data={RULE_OPERATORS}
              value={selectedField.operator || 'eq'}
              onChange={(val) => updateField(selectedField.id, { operator: (val as FormFieldItem['operator']) || 'eq' })}
            />
            {!['set', 'unset'].includes(selectedField.operator ?? 'eq') && (() => {
              const source = fields.find((f) => f.name === selectedField.dependsOn);
              return source?.options?.length ? (
                <Select label="Value" data={source.options} value={selectedField.value == null ? null : String(selectedField.value)}
                  onChange={(val) => updateField(selectedField.id, { value: val ?? '' })} />
              ) : (
                <TextInput label="Value" placeholder="value" value={String(selectedField.value ?? '')}
                  onChange={(e) => updateField(selectedField.id, { value: e.target.value })} />
              );
            })()}
            <Text size="xs" c="dimmed">The server applies the same rule: a hidden field is never required, and anything sent for it is dropped.</Text>
          </>
        )}
      </Stack>
    )
  );

  const pickHint = (
    <Stack align="center" justify="center" h={300} gap="sm" p="xl">
      <ThemeIcon size={40} radius="xl" variant="light" color="gray"><IconSettings size="1.2rem" /></ThemeIcon>
      <Text size="sm" fw={600} c="dimmed">No field selected</Text>
      <Text size="xs" c="dimmed" ta="center">Click a field on the canvas to edit it. Style and Form apply to the whole form.</Text>
    </Stack>
  );

  return (
    <Modal
      opened={opened}
      onClose={onClose}
      title={<Group gap="xs"><IconPencil size="1.1rem" /><Text fw={700}>Form builder</Text><Text c="dimmed" size="sm">{formTitle}</Text></Group>}
      fullScreen
      padding={0}
      styles={{
        header: { borderBottom: '1px solid var(--mantine-color-default-border)', margin: 0, padding: '10px 20px' },
        body: { padding: 0 },
      }}
    >
      <Stack h="calc(100vh - 54px)" gap={0}>
        <Group h={52} px="md" justify="space-between" style={{ borderBottom: '1px solid var(--mantine-color-default-border)' }} wrap="nowrap">
          <SegmentedControl
            size="xs"
            value={mode}
            onChange={(v) => setMode(v as 'build' | 'preview')}
            aria-label="Builder mode"
            data={[
              { value: 'build', label: <Group gap={6} wrap="nowrap"><IconPencil size={14} /><span>Build</span></Group> },
              { value: 'preview', label: <Group gap={6} wrap="nowrap"><IconEye size={14} /><span>Preview</span></Group> },
            ]}
          />
          <SegmentedControl
            size="xs"
            value={device}
            onChange={(v) => setDevice(v as PreviewDevice)}
            aria-label="Device"
            data={[
              { value: 'desktop', label: <Group gap={6} wrap="nowrap"><IconDeviceDesktop size={14} /><span>Desktop</span></Group> },
              { value: 'phone', label: <Group gap={6} wrap="nowrap"><IconDeviceMobile size={14} /><span>Phone</span></Group> },
            ]}
          />
          <Group gap="xs" wrap="nowrap">
            <Button
              leftSection={<IconCopy size="1rem" />}
              variant="subtle"
              size="xs"
              color="gray"
              onClick={() => {
                navigator.clipboard.writeText(JSON.stringify({ fields, form_style: style }, null, 2));
                notifications.show({ title: 'Copied', message: 'Form JSON copied to clipboard', color: 'blue' });
              }}
            >
              Export JSON
            </Button>
            <Button variant="subtle" color="gray" onClick={onClose} size="xs">Cancel</Button>
            <Button leftSection={<IconDeviceFloppy size="1rem" />} onClick={() => onApply(fields, formTitle, formDescription, style)} size="xs">Save form</Button>
          </Group>
        </Group>

        <Grid flex={1} m={0} gap={0} styles={{ inner: { height: '100%' } }}>
          <Grid.Col span={2} style={{ borderRight: '1px solid var(--mantine-color-default-border)' }}>
            <ScrollArea h="calc(100vh - 106px)" p="sm">
              <TextInput
                size="xs"
                placeholder="Search fields"
                aria-label="Search fields"
                leftSection={<IconSearch size={14} />}
                value={search}
                onChange={(e) => setSearch(e.currentTarget.value)}
                mb="sm"
              />
              <Stack gap="md">
                {palette.map((g) => (
                  <Box key={g.title}>
                    <Text fw={700} size="xs" c="dimmed" mb={4} tt="uppercase" style={{ letterSpacing: '0.05em' }}>{g.title}</Text>
                    <Stack gap={2}>
                      {g.items.map((p) => (
                        <UnstyledButton
                          key={p.key}
                          aria-label={p.label}
                          onClick={() => addField(p)}
                          px={8}
                          py={6}
                          style={{ borderRadius: 6 }}
                          className="hf-palette-item"
                        >
                          <Group gap={8} wrap="nowrap">
                            <ThemeIcon size="sm" variant="light" color="gray">{p.icon}</ThemeIcon>
                            <Text size="sm">{p.label}</Text>
                          </Group>
                        </UnstyledButton>
                      ))}
                    </Stack>
                  </Box>
                ))}
                {palette.length === 0 && <Text size="xs" c="dimmed">No field matches “{search}”.</Text>}
              </Stack>
            </ScrollArea>
          </Grid.Col>

          <Grid.Col span={7} bg="var(--mantine-color-default-hover)">
            <ScrollArea h="calc(100vh - 106px)" p="lg">
              {mode === 'preview' ? (
                <FormPagePreview draft={draft} device={device} />
              ) : (
                <Box maw={phone ? PHONE_WIDTH : style.width === 'wide' ? 880 : style.width === 'narrow' ? 520 : 680} mx="auto">
                  <Paper shadow="sm" radius="md" withBorder mih={500} style={{ overflow: 'hidden' }}>
                    {style.header === 'band' && <Box h={6} bg={style.accent} />}
                    <Box
                      p="lg"
                      ta={style.align === 'center' ? 'center' : undefined}
                      style={{ cursor: 'pointer', borderBottom: '1px solid var(--mantine-color-default-border)' }}
                      onClick={() => { setSelectedFieldId(null); setTab('form'); }}
                    >
                      {style.logo && <img src={style.logo} alt="" style={{ maxHeight: 48, marginBottom: 8 }} />}
                      <Title order={3} fw={style.title_weight === 'regular' ? 400 : 700}>{formTitle}</Title>
                      <Text size="sm" c="dimmed" style={{ whiteSpace: 'pre-line' }}>{formDescription}</Text>
                    </Box>
                    <Box p="md">
                      <DndContext
                        sensors={sensors}
                        collisionDetection={closestCenter}
                        onDragStart={(e: DragStartEvent) => setActiveId(String(e.active.id))}
                        onDragEnd={handleDragEnd}
                      >
                        <SortableContext items={fields.map((f) => f.id)} strategy={verticalListSortingStrategy}>
                          {fields.length === 0 ? (
                            <Stack align="center" justify="center" h={260} gap="sm" style={{ border: '2px dashed var(--mantine-color-default-border)', borderRadius: 12 }}>
                              <ThemeIcon size={52} radius={52} variant="light" color="gray"><IconPlus size="1.6rem" /></ThemeIcon>
                              <Text fw={600} c="dimmed">Your form is empty</Text>
                              <Text size="xs" c="dimmed">Pick a field on the left to add it here</Text>
                            </Stack>
                          ) : (
                            <Box style={{ display: 'grid', gridTemplateColumns: 'repeat(12, minmax(0, 1fr))', columnGap: 12, rowGap: 4 }}>
                              {fields.map((field) => (
                                <SortableFieldItem
                                  key={field.id}
                                  field={field}
                                  style={style}
                                  phone={phone}
                                  onRemove={() => removeField(field.id)}
                                  onEdit={() => { setSelectedFieldId(field.id); if (tab === 'style' || tab === 'form') setTab('field'); }}
                                  isActive={selectedFieldId === field.id}
                                />
                              ))}
                            </Box>
                          )}
                        </SortableContext>
                        <DragOverlay>
                          {activeField ? <SortableFieldItem field={activeField} style={style} isActive isOverlay /> : null}
                        </DragOverlay>
                      </DndContext>
                      <Button fullWidth mt="md" radius={style.corners === 'pill' ? 'xl' : style.corners === 'square' ? 2 : 'md'} color={style.accent} style={{ color: style.button_text }} tabIndex={-1}>
                        {submitLabel || 'Submit'}
                      </Button>
                    </Box>
                  </Paper>
                  <Text ta="center" size="xs" c="dimmed" mt="sm">Drag fields to reorder them. Preview shows the published page.</Text>
                </Box>
              )}
            </ScrollArea>
          </Grid.Col>

          <Grid.Col span={3} style={{ borderLeft: '1px solid var(--mantine-color-default-border)' }}>
            <Tabs value={tab} onChange={setTab} h="100%">
              <Tabs.List grow>
                <Tabs.Tab value="field" leftSection={<IconAdjustments size="0.9rem" />}>Field</Tabs.Tab>
                <Tabs.Tab value="rules" leftSection={<IconListCheck size="0.9rem" />}>Rules</Tabs.Tab>
                <Tabs.Tab value="style" leftSection={<IconPalette size="0.9rem" />}>Style</Tabs.Tab>
                <Tabs.Tab value="form" leftSection={<IconFileDescription size="0.9rem" />}>Form</Tabs.Tab>
              </Tabs.List>
              <ScrollArea h="calc(100vh - 148px)">
                <Tabs.Panel value="field" p="md">{fieldTab || pickHint}</Tabs.Panel>
                <Tabs.Panel value="rules" p="md">{rulesTab || pickHint}</Tabs.Panel>
                <Tabs.Panel value="style" p="md"><FormStyleEditor style={style} onChange={setStyle} /></Tabs.Panel>
                <Tabs.Panel value="form" p="md">
                  <Stack gap="md">
                    <TextInput label="Form Title" value={formTitle} onChange={(e) => setFormTitle(e.target.value)} />
                    <Textarea label="Form Description" value={formDescription} onChange={(e) => setFormDescription(e.target.value)} rows={4} />
                    <Text size="xs" c="dimmed">The submit button's text, the thank-you message and spam protection are set with the source, under “Sending and security”.</Text>
                  </Stack>
                </Tabs.Panel>
              </ScrollArea>
            </Tabs>
          </Grid.Col>
        </Grid>
      </Stack>
    </Modal>
  );
}
