/*
 * Loaded into Hermod's service worker (workbox importScripts), ahead of the
 * generated code.
 *
 * Up to v1.30.4 the worker precached the whole UI, page included, and
 * answered page loads from that copy. After the server was upgraded, a browser
 * kept showing the build it had cached (the old Flows table with its Route
 * column, under a sidebar that already read the new version, which comes from
 * the server), and builds older than v1.30.3 have no code that moves a tab
 * onto a new build. The page cannot fix itself, so this worker does: when it
 * replaces one whose precache holds the page, it reloads every open Hermod
 * tab, once. Workbox then drops the old precached files on activation. A first
 * visit, or an update between two workers that never precached the page,
 * reloads nothing; from then on the page's own update check
 * (src/lib/appUpdate.ts) moves open tabs onto a new build.
 */
(function () {
  var PRECACHE = /^workbox-precache/;
  var replacesOldShell = false;

  function holdsPage(name) {
    return caches.open(name)
      .then(function (cache) { return cache.keys(); })
      .then(function (requests) {
        return requests.some(function (request) { return /\/index\.html(\?|$)/.test(request.url); });
      });
  }

  self.addEventListener('install', function (event) {
    event.waitUntil(
      caches.keys()
        .then(function (names) { return Promise.all(names.filter(function (n) { return PRECACHE.test(n); }).map(holdsPage)); })
        .then(function (found) { replacesOldShell = found.some(Boolean); })
        .catch(function () { replacesOldShell = false; }),
    );
  });

  self.addEventListener('activate', function (event) {
    if (!replacesOldShell) return;
    replacesOldShell = false;
    // Only a tab this worker controls can be navigated, so claim them first.
    // The reloads are not awaited: a page load waits for this worker to
    // finish activating, so waiting here for one would wait forever.
    event.waitUntil(
      self.clients.claim()
        .then(function () { return self.clients.matchAll({ type: 'window', includeUncontrolled: true }); })
        .then(function (tabs) {
          tabs.forEach(function (tab) {
            Promise.resolve(tab.navigate(tab.url)).catch(function () { return undefined; });
          });
        }),
    );
  });
})();
