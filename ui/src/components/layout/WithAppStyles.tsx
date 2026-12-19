import { use, type ReactNode } from 'react';
import { loadAppStyles } from '@/lib/appStyles';

/**
 * Renders its children once Mantine's whole stylesheet has loaded, suspending
 * until then. For what renders outside a route's beforeLoad, which waits for
 * it otherwise: the root error page.
 */
export function WithAppStyles({ children }: { children: ReactNode }) {
  use(loadAppStyles());
  return children;
}
