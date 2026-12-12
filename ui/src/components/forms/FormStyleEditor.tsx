import { Alert, Box, Button, ColorInput, ColorSwatch, FileInput, Group, Image, Paper, SegmentedControl, Select, SimpleGrid, Stack, Text, UnstyledButton } from '@mantine/core';
import { IconAlertTriangle, IconCheck, IconPhoto } from '@tabler/icons-react';
import { useState, type ReactNode } from 'react';
import { ACCENTS, LOGO_TYPES, MAX_LOGO_BYTES, MIN_CONTRAST, THEME_COLOURS, contrastPairs, isHexColour, withTheme, type FormStyle } from './formStyle';

const THEMES: { value: FormStyle['theme']; label: string }[] = [
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
  { value: 'auto', label: 'Follow visitor' },
  { value: 'minimal', label: 'Minimal' },
];

function ThemeCard({ value, label, active, onPick }: { value: FormStyle['theme']; label: string; active: boolean; onPick: () => void }) {
  const t = value === 'auto' ? THEME_COLOURS.light : THEME_COLOURS[value];
  const lower = value === 'auto' ? THEME_COLOURS.dark : t;
  return (
    <UnstyledButton onClick={onPick} aria-pressed={active} aria-label={`${label} theme`}>
      <Paper withBorder p={8} radius="md" style={{ borderColor: active ? 'var(--mantine-color-blue-filled)' : undefined, borderWidth: active ? 2 : 1 }}>
        <Box h={44} style={{ borderRadius: 6, overflow: 'hidden', border: '1px solid var(--mantine-color-default-border)' }}>
          <Box h={22} bg={t.card} p={6}><Box h={4} w="45%" bg={t.accent} style={{ borderRadius: 2 }} /></Box>
          <Box h={22} bg={lower.page} p={6}><Box h={4} w="80%" bg={lower.text} style={{ borderRadius: 2, opacity: 0.4 }} /></Box>
        </Box>
        <Text size="xs" fw={600} mt={6}>{label}</Text>
      </Paper>
    </UnstyledButton>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Stack gap="xs">
      <Text size="xs" fw={700} c="dimmed" tt="uppercase" style={{ letterSpacing: '0.05em' }}>{title}</Text>
      {children}
    </Stack>
  );
}

function Choice<T extends string>({ label, value, data, onChange }: { label: string; value: T; data: { value: T; label: string }[]; onChange: (v: T) => void }) {
  return (
    <Stack gap={4}>
      <Text size="sm" fw={500} id={`style-${label}`}>{label}</Text>
      <SegmentedControl size="xs" fullWidth aria-labelledby={`style-${label}`} value={value} data={data} onChange={(v) => onChange(v as T)} />
    </Stack>
  );
}

/** A colour box that lets a person type a colour through, keeping only a whole #rrggbb. */
function ColourField({ label, value, onChange }: { label: string; value: string; onChange: (v: string) => void }) {
  const [draft, setDraft] = useState(value);
  const [seen, setSeen] = useState(value);
  if (value !== seen) {
    // A theme or swatch changed the colour from outside this box.
    setSeen(value);
    setDraft(value);
  }
  return (
    <ColorInput
      size="xs"
      label={label}
      format="hex"
      value={draft}
      error={draft && !isHexColour(draft) ? 'Use #rrggbb' : undefined}
      onChange={(v) => {
        setDraft(v);
        if (isHexColour(v)) onChange(v.toLowerCase());
      }}
    />
  );
}

const readAsDataURL = (file: File) => new Promise<string>((resolve, reject) => {
  const r = new FileReader();
  r.onload = () => resolve(String(r.result));
  r.onerror = () => reject(r.error);
  r.readAsDataURL(file);
});

/** The builder's Style tab: themes, colours, text and layout. */
export function FormStyleEditor({ style, onChange }: { style: FormStyle; onChange: (s: FormStyle) => void }) {
  const set = <K extends keyof FormStyle>(k: K, v: FormStyle[K]) => onChange({ ...style, [k]: v });
  const [logoError, setLogoError] = useState<string | null>(null);
  const low = contrastPairs(style).filter((p) => p.ratio < MIN_CONTRAST);
  const colour = (k: 'text' | 'page' | 'field' | 'button_text', label: string) => (
    <ColourField label={label} value={style[k]} onChange={(v) => set(k, v)} />
  );

  return (
    <Stack gap="lg">
      <Section title="Start from a theme">
        <SimpleGrid cols={2} spacing="xs">
          {THEMES.map((t) => (
            <ThemeCard key={t.value} {...t} active={style.theme === t.value} onPick={() => onChange(withTheme(style, t.value))} />
          ))}
        </SimpleGrid>
        {style.theme === 'auto' && <Text size="xs" c="dimmed">Colours below are the light look; visitors whose device is set to dark get the dark theme.</Text>}
      </Section>

      <Section title="Colours">
        <Text size="sm" fw={500}>Accent</Text>
        <Group gap={8}>
          {ACCENTS.map((c) => (
            <ColorSwatch
              key={c}
              component="button"
              type="button"
              color={c}
              size={26}
              aria-label={`Accent ${c}`}
              aria-pressed={style.accent === c}
              onClick={() => set('accent', c)}
              style={{ cursor: 'pointer', outline: style.accent === c ? '2px solid var(--mantine-color-text)' : undefined, outlineOffset: 2 }}
            >
              {style.accent === c && <IconCheck size={14} color="#fff" />}
            </ColorSwatch>
          ))}
        </Group>
        <ColourField label="Custom accent" value={style.accent} onChange={(v) => set('accent', v)} />
        <SimpleGrid cols={2} spacing="xs">
          {colour('text', 'Text')}
          {colour('page', 'Page')}
          {colour('field', 'Fields')}
          {colour('button_text', 'Button text')}
        </SimpleGrid>
        {low.length > 0 ? (
          <Alert color="orange" variant="light" icon={<IconAlertTriangle size={16} />} p="xs">
            <Text size="xs">
              {low.map((p) => `${p.what} is ${p.ratio.toFixed(1)}:1`).join('; ')}. Text needs at least {MIN_CONTRAST}:1 against its background to be easy to read.
            </Text>
          </Alert>
        ) : (
          <Text size="xs" c="dimmed">Every colour pair reads at {MIN_CONTRAST}:1 or better.</Text>
        )}
      </Section>

      <Section title="Text">
        <Select
          size="xs"
          label="Font"
          value={style.font}
          allowDeselect={false}
          data={[
            { value: 'system', label: 'System' },
            { value: 'inter', label: 'Inter (when installed)' },
            { value: 'serif', label: 'Serif' },
            { value: 'rounded', label: 'Rounded' },
            { value: 'mono', label: 'Monospace' },
          ]}
          onChange={(v) => v && set('font', v as FormStyle['font'])}
        />
        <Choice label="Size" value={style.size} data={[{ value: 's', label: 'S' }, { value: 'm', label: 'M' }, { value: 'l', label: 'L' }]} onChange={(v) => set('size', v)} />
        <SimpleGrid cols={2} spacing="xs">
          <Choice label="Title weight" value={style.title_weight} data={[{ value: 'regular', label: 'Regular' }, { value: 'bold', label: 'Bold' }]} onChange={(v) => set('title_weight', v)} />
          <Choice label="Labels" value={style.label_case} data={[{ value: 'normal', label: 'Aa' }, { value: 'upper', label: 'AA' }]} onChange={(v) => set('label_case', v)} />
        </SimpleGrid>
      </Section>

      <Section title="Layout">
        <Choice label="Label position" value={style.label_position} data={[{ value: 'top', label: 'Above' }, { value: 'left', label: 'Beside' }]} onChange={(v) => set('label_position', v)} />
        <Choice label="Form width" value={style.width} data={[{ value: 'narrow', label: 'Narrow' }, { value: 'normal', label: 'Normal' }, { value: 'wide', label: 'Wide' }]} onChange={(v) => set('width', v)} />
        <Choice label="Corners" value={style.corners} data={[{ value: 'square', label: 'Square' }, { value: 'rounded', label: 'Rounded' }, { value: 'pill', label: 'Pill' }]} onChange={(v) => set('corners', v)} />
        <Choice label="Spacing" value={style.spacing} data={[{ value: 'compact', label: 'Compact' }, { value: 'normal', label: 'Normal' }, { value: 'relaxed', label: 'Relaxed' }]} onChange={(v) => set('spacing', v)} />
        <Choice label="Header" value={style.header} data={[{ value: 'band', label: 'Colour band' }, { value: 'plain', label: 'Plain' }, { value: 'none', label: 'Hidden' }]} onChange={(v) => set('header', v)} />
        <Choice label="Title alignment" value={style.align} data={[{ value: 'left', label: 'Left' }, { value: 'center', label: 'Centre' }]} onChange={(v) => set('align', v)} />
      </Section>

      <Section title="Logo">
        {style.logo ? (
          <Group justify="space-between">
            <Image src={style.logo} alt="Form logo" h={40} w="auto" fit="contain" />
            <Button size="compact-xs" variant="subtle" color="red" onClick={() => set('logo', undefined)}>Remove logo</Button>
          </Group>
        ) : (
          <FileInput
            size="xs"
            label="Upload a logo"
            description="PNG, JPEG, WebP or GIF, up to 200 KB. SVG is refused because it can carry script."
            accept={LOGO_TYPES.join(',')}
            leftSection={<IconPhoto size={14} />}
            error={logoError}
            onChange={async (file) => {
              setLogoError(null);
              if (!file) return;
              if (!LOGO_TYPES.includes(file.type)) return setLogoError('Use a PNG, JPEG, WebP or GIF image.');
              if (file.size > MAX_LOGO_BYTES) return setLogoError('Use an image of 200 KB or less.');
              set('logo', await readAsDataURL(file));
            }}
          />
        )}
      </Section>
    </Stack>
  );
}
