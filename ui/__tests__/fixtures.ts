/**
 * The Playwright `test` every spec uses, extended so an uncaught exception in
 * the page fails the test that caused it.
 *
 * Only 14 of the specs listened for 'pageerror', so a page that threw while a
 * test clicked through it passed in the rest, as long as the assertion it
 * checked still held. Import `test` and `expect` from here, not from
 * '@playwright/test'.
 */
import { test as base, type Page } from '@playwright/test';

export * from '@playwright/test';

export const test = base.extend<{ failOnPageError: void }>({
  failOnPageError: [
    async ({ context }, use) => {
      const errors: string[] = [];
      const watch = (page: Page) =>
        page.on('pageerror', (err) => errors.push(`${page.url()}: ${err.stack ?? err.message}`));
      context.pages().forEach(watch);
      context.on('page', watch);
      await use();
      if (errors.length > 0) {
        throw new Error(`the page threw an uncaught exception:\n${errors.join('\n---\n')}`);
      }
    },
    { auto: true },
  ],
});
