/**
 * How a public form looks. Saved on the form source as form_style and drawn
 * by the server, which keeps only the values listed here.
 */
export interface FormStyle {
  theme: 'light' | 'dark' | 'auto' | 'minimal';
  accent: string;
  text: string;
  page: string;
  field: string;
  button_text: string;
  font: 'system' | 'inter' | 'serif' | 'mono' | 'rounded';
  size: 's' | 'm' | 'l';
  title_weight: 'regular' | 'bold';
  label_case: 'normal' | 'upper';
  label_position: 'top' | 'left';
  width: 'narrow' | 'normal' | 'wide';
  corners: 'square' | 'rounded' | 'pill';
  spacing: 'compact' | 'normal' | 'relaxed';
  header: 'band' | 'plain' | 'none';
  align: 'left' | 'center';
  logo?: string;
}

type ThemeColours = Pick<FormStyle, 'accent' | 'text' | 'page' | 'field' | 'button_text'> & { card: string };

/** The colours each theme starts from; the same table the server holds. */
export const THEME_COLOURS: Record<Exclude<FormStyle['theme'], 'auto'>, ThemeColours> = {
  light: { accent: '#2563eb', text: '#111827', page: '#f6f7f9', field: '#ffffff', button_text: '#ffffff', card: '#ffffff' },
  dark: { accent: '#60a5fa', text: '#f9fafb', page: '#0b0f17', field: '#1f2937', button_text: '#0b0f17', card: '#111827' },
  minimal: { accent: '#111827', text: '#111827', page: '#ffffff', field: '#ffffff', button_text: '#ffffff', card: '#ffffff' },
};

export const ACCENTS = ['#2563eb', '#7c3aed', '#0d9488', '#16a34a', '#ea580c', '#e11d48', '#111827'];

export const DEFAULT_STYLE: FormStyle = {
  theme: 'light',
  accent: '#2563eb',
  text: '#111827',
  page: '#f6f7f9',
  field: '#ffffff',
  button_text: '#ffffff',
  font: 'system',
  size: 'm',
  title_weight: 'bold',
  label_case: 'normal',
  label_position: 'top',
  width: 'normal',
  corners: 'rounded',
  spacing: 'normal',
  header: 'band',
  align: 'left',
};

/** A theme's colours, replacing whatever colours the style had. */
export function withTheme(style: FormStyle, theme: FormStyle['theme']): FormStyle {
  const { card: _card, ...colours } = THEME_COLOURS[theme === 'auto' ? 'light' : theme];
  void _card;
  return { ...style, theme, ...colours };
}

/** The saved form_style, as text or an object, over the defaults. */
export function formStyleFromConfig(value: unknown): FormStyle {
  let raw: unknown = value;
  if (typeof value === 'string') {
    try {
      raw = value ? JSON.parse(value) : {};
    } catch {
      raw = {};
    }
  }
  return raw && typeof raw === 'object' && !Array.isArray(raw) ? { ...DEFAULT_STYLE, ...(raw as Partial<FormStyle>) } : { ...DEFAULT_STYLE };
}

const HEX = /^#[0-9a-f]{6}$/i;
export const isHexColour = (v: string) => HEX.test(v);

function luminance(hex: string): number {
  const c = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255);
  const [r, g, b] = c.map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** WCAG contrast ratio between two #rrggbb colours, from 1 to 21. */
export function contrastRatio(a: string, b: string): number {
  if (!isHexColour(a) || !isHexColour(b)) return 21;
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

/** The colour pairs a person reads, each with its ratio. */
export function contrastPairs(s: FormStyle) {
  const card = s.theme === 'auto' ? THEME_COLOURS.light.card : THEME_COLOURS[s.theme].card;
  return [
    { what: 'Text on the form', ratio: contrastRatio(s.text, card) },
    { what: 'Text in fields', ratio: contrastRatio(s.text, s.field) },
    { what: 'Button text', ratio: contrastRatio(s.button_text, s.accent) },
  ];
}

/** WCAG AA asks 4.5:1 for body text. */
export const MIN_CONTRAST = 4.5;

/** A logo goes inline in the page, so it must be a small raster image. */
export const MAX_LOGO_BYTES = 200 * 1024;
export const LOGO_TYPES = ['image/png', 'image/jpeg', 'image/webp', 'image/gif'];
