import type { CSSVariablesResolver } from '@mantine/core'

// Lines between regions are drawn one step lighter than Mantine's default, so
// the header, sidebar and page are separated without boxing anything in.
// --hermod-shell-line, which draws those shell edges, sits one step softer
// still than --hermod-line, so the sidebar's edge does not read as a hard rule.
export const cssVariablesResolver: CSSVariablesResolver = () => ({
  variables: {},
  light: {
    '--mantine-color-body': '#FFFFFF',
    '--mantine-color-text': '#1B1D22',
    '--mantine-color-default-border': '#E2E4E8',
    '--hermod-sidebar': '#FAFAFB',
    '--hermod-line': '#ECEDF0',
    '--hermod-shell-line': '#F1F2F5',
    '--hermod-surface': '#FFFFFF',
    '--hermod-subtle': '#F6F7F9',
    '--hermod-hover': '#F1F2F5',
    '--hermod-line2': '#E2E4E8',
  },
  dark: {
    '--mantine-color-body': '#0E0F11',
    '--mantine-color-text': '#E7E8EA',
    '--mantine-color-default-border': '#2A2C31',
    '--hermod-sidebar': '#0B0C0E',
    '--hermod-line': '#1F2125',
    '--hermod-shell-line': '#17181C',
    '--hermod-surface': '#141518',
    '--hermod-subtle': '#17181C',
    '--hermod-hover': '#1C1D21',
    '--hermod-line2': '#2A2C31',
  },
})
