import { UpdateWatcher } from '@/components/layout/UpdateWatcher'
import { recoverFromStaleChunk } from '@/lib/appUpdate'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { MantineProvider, createTheme, type CSSVariablesResolver } from '@mantine/core'
import { Notifications } from '@mantine/notifications'
import '@mantine/notifications/styles.css'
import './index.css'
import App from './App.tsx'
import { ConfirmProvider } from './components/common/ConfirmProvider'

// The palette is quiet on purpose: neutral greys carry the page and one
// indigo carries action and selection, so colour that does appear (a failing
// step, a held message) is read as meaning rather than decoration.
const theme = createTheme({
  primaryColor: 'indigo',
  primaryShade: { light: 6, dark: 5 },
  defaultRadius: 'md',
  radius: { xs: '4px', sm: '6px', md: '8px', lg: '10px', xl: '14px' },
  fontSizes: { xs: '12px', sm: '13px', md: '14px', lg: '16px', xl: '18px' },
  colors: {
    // Tailwind's indigo, so a Tailwind class and a Mantine colour agree.
    indigo: ['#EEF2FF', '#E0E7FF', '#C7D2FE', '#A5B4FC', '#818CF8', '#6366F1', '#4F46E5', '#4338CA', '#3730A3', '#312E81'],
    // A neutral grey with no blue cast: [0]-[3] are surfaces and lines, [6] is
    // dimmed text, [9] is body text.
    gray: ['#F6F7F9', '#F1F2F5', '#ECEDF0', '#E2E4E8', '#C9CCD2', '#8D929C', '#5F6470', '#3F434C', '#2A2D33', '#1B1D22'],
    dark: [
      '#E7E8EA', // [0] text
      '#C9CBCF', // [1]
      '#A1A5AD', // [2] dimmed text
      '#6E727B', // [3] faint text
      '#2A2C31', // [4] input borders
      '#1F2125', // [5] lines
      '#141518', // [6] surfaces: cards, menus
      '#0E0F11', // [7] page background
      '#0B0C0E', // [8] sidebar
      '#08090A', // [9]
    ],
  },
  // The system UI stack, deliberately.
  //
  // This said "Inter, system-ui, …" but no Inter was ever loaded — no
  // @font-face, no <link>, no .woff2 in the repo — so every user has always
  // been reading the fallback. Naming the fallback is the honest version, and
  // it is also the fastest: zero bytes on the critical path and no swap-in
  // reflow. On macOS this resolves to SF Pro and on Windows to Segoe UI
  // Variable, both of which are good UI faces.
  //
  // To actually adopt Inter: self-host the variable .woff2 under public/fonts,
  // declare @font-face with `font-display: swap` and a `size-adjust` tuned
  // against this stack's metrics, preload it in index.html, and put it back at
  // the front of both stacks here. Do not reach for a CDN <link> — it costs a
  // third-party connection before first paint.
  fontFamily:
    'system-ui, -apple-system, "Segoe UI Variable Text", "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif',
  fontFamilyMonospace:
    'ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, "Liberation Mono", monospace',
  headings: {
    fontFamily:
      'system-ui, -apple-system, "Segoe UI Variable Display", "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif',
    fontWeight: '600',
  },
  components: {
    Button: {
      defaultProps: {
        radius: 'md',
      },
    },
    NavLink: {
      styles: {
        // Flat properties only. Mantine's `styles` become inline styles, so a
        // nested selector like '&[data-active]' is not a CSS rule — React
        // rejects it as an unknown style property and silently drops it, which
        // is why active nav items rendered at weight 400 instead of 600. The
        // active weight lives in index.css, where the selector works.
        root: {
          borderRadius: 'var(--mantine-radius-md)',
          marginBottom: 'var(--mantine-spacing-xs)',
        },
      },
    },
    Card: {
      defaultProps: {
        radius: 'lg',
        withBorder: true,
      },
    },
    Paper: {
      defaultProps: {
        radius: 'lg',
      },
    },
    Badge: {
      styles: {
        // Mantine truncates a Badge's label to its container, so a badge in a
        // narrow table cell rendered as "ACT…" or "3 NO…" — the shortest,
        // most-scanned labels in the app, unreadable. A badge is a small fixed
        // token: size it to its text and let the column give way instead.
        root: { flexShrink: 0, maxWidth: 'none' },
        // Mantine's xs badge label lands at 9-10px, below a comfortable
        // reading floor. Nudge the label up without changing badge geometry.
        label: {
          fontSize: 'calc(var(--mantine-font-size-xs) * 0.95)',
          overflow: 'visible',
          textOverflow: 'clip',
        },
      },
    },
  },
});

// Lines between regions are drawn one step lighter than Mantine's default, so
// the header, sidebar and page are separated without boxing anything in.
const cssVariablesResolver: CSSVariablesResolver = () => ({
  variables: {},
  light: {
    '--mantine-color-body': '#FFFFFF',
    '--mantine-color-text': '#1B1D22',
    '--mantine-color-default-border': '#E2E4E8',
    '--hermod-sidebar': '#FAFAFB',
    '--hermod-line': '#ECEDF0',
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
    '--hermod-surface': '#141518',
    '--hermod-subtle': '#17181C',
    '--hermod-hover': '#1C1D21',
    '--hermod-line2': '#2A2C31',
  },
})

// The pre-hydration shell in index.html lives inside #root. createRoot clears
// its container on first mount, but removing it explicitly does not depend on
// that staying true, and it keeps the spinner out of the tree if the app throws
// before rendering.
document.getElementById('app-shell-fallback')?.remove()

// A page whose code fails to load, after an update deleted the old build's
// files, reloads into the new build instead of breaking.
window.addEventListener('vite:preloadError', (event) => {
  recoverFromStaleChunk(event, sessionStorage, () => window.location.reload())
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <MantineProvider theme={theme} defaultColorScheme="dark" cssVariablesResolver={cssVariablesResolver}>
      <Notifications position="bottom-right" zIndex={2000} />
      <UpdateWatcher />
      <ConfirmProvider>
        <App />
      </ConfirmProvider>
    </MantineProvider>
  </StrictMode>,
)
