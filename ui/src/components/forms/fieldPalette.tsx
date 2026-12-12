import type { ReactNode } from 'react';
import {
  IconAlignLeft, IconArrowAutofitWidth, IconCalendar, IconCalculator, IconCheckbox, IconCircleDot, IconEyeOff, IconFile,
  IconHash, IconHeading, IconLayoutRows, IconLetterT, IconLink, IconList, IconListCheck, IconMail, IconPhone, IconPhoto,
  IconSeparator, IconSignature, IconStar, IconTable, IconTextCaption,
} from '@tabler/icons-react';
import type { FormFieldItem, FormFieldType } from './FormLayoutBuilder';

export interface PaletteItem {
  key: string;
  type: FormFieldType;
  label: string;
  icon: ReactNode;
  /** What a new field of this kind starts with, beyond its type. */
  defaults?: Partial<FormFieldItem>;
}

export interface PaletteGroup {
  title: string;
  items: PaletteItem[];
}

const i = (C: typeof IconLetterT) => <C size="1rem" stroke={1.6} />;

export const PALETTE: PaletteGroup[] = [
  {
    title: 'Text',
    items: [
      { key: 'text', type: 'text', label: 'Short text', icon: i(IconLetterT) },
      { key: 'textarea', type: 'textarea', label: 'Long text', icon: i(IconAlignLeft), defaults: { rows: 4 } },
      { key: 'email', type: 'email', label: 'Email', icon: i(IconMail) },
      { key: 'phone', type: 'phone', label: 'Phone', icon: i(IconPhone) },
      { key: 'url', type: 'url', label: 'Website', icon: i(IconLink) },
    ],
  },
  {
    title: 'Numbers and dates',
    items: [
      { key: 'number', type: 'number', label: 'Number', icon: i(IconHash) },
      { key: 'date', type: 'date', label: 'Date', icon: i(IconCalendar) },
      { key: 'datetime', type: 'datetime', label: 'Date and time', icon: i(IconCalendar) },
      { key: 'date_range', type: 'date_range', label: 'Date range', icon: i(IconCalendar) },
      { key: 'scale', type: 'scale', label: 'Linear scale', icon: i(IconArrowAutofitWidth), defaults: { min: 1, max: 10, step: 1 } },
      { key: 'rating', type: 'rating', label: 'Rating', icon: i(IconStar), defaults: { max: 5 } },
    ],
  },
  {
    title: 'Choices',
    items: [
      { key: 'dropdown', type: 'one', label: 'Dropdown', icon: i(IconList), defaults: { render: 'select', options: ['Option 1', 'Option 2'] } },
      { key: 'radio', type: 'one', label: 'Single choice', icon: i(IconCircleDot), defaults: { render: 'radio', options: ['Option 1', 'Option 2'] } },
      { key: 'checkboxes', type: 'multiple', label: 'Checkboxes', icon: i(IconListCheck), defaults: { render: 'checkbox', options: ['Option 1', 'Option 2'] } },
      { key: 'consent', type: 'consent', label: 'Consent checkbox', icon: i(IconCheckbox), defaults: { label: 'I agree to the terms', required: true } },
    ],
  },
  {
    title: 'Uploads',
    items: [
      { key: 'image', type: 'image', label: 'Image upload', icon: i(IconPhoto) },
      { key: 'file', type: 'file', label: 'File upload', icon: i(IconFile) },
      { key: 'signature', type: 'signature', label: 'Signature', icon: i(IconSignature) },
    ],
  },
  {
    title: 'Layout',
    items: [
      { key: 'heading', type: 'heading', label: 'Section heading', icon: i(IconHeading) },
      { key: 'text_block', type: 'text_block', label: 'Paragraph', icon: i(IconTextCaption) },
      { key: 'divider', type: 'divider', label: 'Separator', icon: i(IconSeparator) },
      { key: 'page_break', type: 'page_break', label: 'New page', icon: i(IconLayoutRows) },
    ],
  },
  {
    title: 'Advanced',
    items: [
      {
        key: 'group', type: 'table', label: 'Repeating group', icon: i(IconTable),
        defaults: { add_label: 'Add another', max_rows: 20, table: { columns: [{ key: 'item', label: 'Item', type: 'text' }, { key: 'qty', label: 'Qty', type: 'number' }] } },
      },
      { key: 'calculated', type: 'calculated', label: 'Calculated', icon: i(IconCalculator), defaults: { formula: '', decimals: 2 } },
      { key: 'hidden', type: 'hidden', label: 'Hidden value', icon: i(IconEyeOff), defaults: { value: '' } },
    ],
  },
];

export const ALL_ITEMS = PALETTE.flatMap((g) => g.items);

/** The palette entry a saved field came from, for its icon and name. */
export function paletteItemFor(f: Pick<FormFieldItem, 'type' | 'render'>): PaletteItem | undefined {
  return ALL_ITEMS.find((p) => p.type === f.type && (p.defaults?.render === undefined || p.defaults.render === f.render))
    ?? ALL_ITEMS.find((p) => p.type === f.type);
}

export const LAYOUT_TYPES: FormFieldType[] = ['heading', 'text_block', 'divider', 'page_break'];
export const isLayoutType = (t: FormFieldType) => LAYOUT_TYPES.includes(t);
