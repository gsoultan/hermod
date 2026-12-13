import type { ReactNode } from 'react';
import { Autocomplete, type ComboboxParsedItem, type OptionsFilter } from '@mantine/core';

interface Props {
  label: string;
  /** The choices offered. Matching is case-insensitive on the server. */
  options: string[];
  value: string | undefined;
  onChange: (value: string) => void;
  placeholder?: string;
  description?: ReactNode;
}

/**
 * A fixed choice that can also be a variable: pick one of the options, or type
 * a template such as `{{.platform}}` and let each row choose. The sink checks a
 * fixed choice when it is saved and a variable one per message.
 */
export function PanmailChoice({ label, options, value, onChange, placeholder, description }: Props) {
  // A picked option is a value, not a search: show every option so the field
  // still reads as a picker after a choice is made.
  const filter: OptionsFilter = (input) => {
    const search = input.search.trim().toLowerCase();
    if (!search || options.some((o) => o.toLowerCase() === search)) return input.options;
    return input.options.filter((o: ComboboxParsedItem) => 'label' in o && o.label.toLowerCase().includes(search));
  };
  return (
    <Autocomplete
      label={label}
      description={description}
      placeholder={placeholder}
      data={options}
      value={value || ''}
      onChange={onChange}
      filter={filter}
      comboboxProps={{ withinPortal: true }}
    />
  );
}
