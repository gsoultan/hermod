// Hermod form embed: shows a Hermod form on another website, in a frame.
//
//   <div data-hermod-form="contact-us"></div>
//   <script src="https://hermod.example.com/forms/_hermod/embed.js" async></script>
//
// The form runs in the frame, on Hermod's origin, so nothing on this page can
// read or change what a visitor types. This script only sizes the frame and
// passes on that the form was sent; it trusts a message only from Hermod's
// origin and from the frame it made, and builds every element without markup.
(function () {
  'use strict';
  var self = document.currentScript ||
    document.querySelector('script[src$="/forms/_hermod/embed.js"]');
  if (!self || !self.src) return;
  var origin = new URL(self.src, window.location.href).origin;

  // A form's slug: path segments of letters, digits, "-" and "_".
  var slugPattern = /^[A-Za-z0-9_-]+(?:\/[A-Za-z0-9_-]+)*$/;

  function safeURL(raw) {
    try {
      var u = new URL(raw, origin);
      return u.protocol === 'https:' || u.protocol === 'http:' ? u.href : '';
    } catch (e) {
      return '';
    }
  }

  function makeFrame(slug, title) {
    var frame = document.createElement('iframe');
    frame.src = origin + '/forms/' + slug + '?embed=1';
    frame.title = title;
    frame.loading = 'lazy';
    // The form may send itself and open a link in a new tab; it may not move
    // this page, which only this script does, after checking the address.
    frame.setAttribute('sandbox', 'allow-forms allow-scripts allow-same-origin allow-popups allow-popups-to-escape-sandbox');
    frame.style.width = '100%';
    frame.style.minHeight = '200px';
    frame.style.height = '520px';
    frame.style.border = '0';
    frame.style.display = 'block';
    return frame;
  }

  function listen(frame, box, slug) {
    window.addEventListener('message', function (e) {
      if (e.origin !== origin || e.source !== frame.contentWindow) return;
      var d = e.data;
      if (!d || typeof d !== 'object') return;
      if (d.type === 'hermod-resize') {
        var h = Number(d.height);
        if (isFinite(h)) frame.style.height = Math.min(Math.max(h, 200), 20000) + 'px';
      } else if (d.type === 'hermod-submitted') {
        box.dispatchEvent(new CustomEvent('hermod:submitted', { bubbles: true, detail: { form: slug } }));
        var to = typeof d.redirect === 'string' ? safeURL(d.redirect) : '';
        if (to && d.target === 'page') window.location.assign(to);
      }
    });
  }

  function inline(box, slug, title) {
    var frame = makeFrame(slug, title);
    box.appendChild(frame);
    listen(frame, box, slug);
  }

  // A button that opens the form over the page, and closes it again.
  function button(box, slug, title) {
    var open = document.createElement('button');
    open.type = 'button';
    open.textContent = box.getAttribute('data-hermod-button') || title;
    open.className = 'hermod-form-button';
    box.appendChild(open);

    var frame = null;
    var shade = document.createElement('div');
    shade.setAttribute('role', 'dialog');
    shade.setAttribute('aria-modal', 'true');
    shade.setAttribute('aria-label', title);
    shade.hidden = true;
    shade.style.cssText = 'position:fixed;inset:0;z-index:2147483000;background:rgba(0,0,0,.5);display:flex;align-items:flex-start;justify-content:center;overflow:auto;padding:4vh 12px';
    var panel = document.createElement('div');
    panel.style.cssText = 'position:relative;width:100%;max-width:720px;background:#fff;border-radius:12px;overflow:hidden';
    var close = document.createElement('button');
    close.type = 'button';
    close.textContent = '\u00d7';
    close.setAttribute('aria-label', 'Close');
    close.style.cssText = 'position:absolute;top:6px;right:8px;z-index:1;border:0;background:transparent;font-size:26px;line-height:1;cursor:pointer;color:#555';
    panel.appendChild(close);
    shade.appendChild(panel);

    function hide() {
      shade.hidden = true;
      document.removeEventListener('keydown', onKey);
      open.focus();
    }
    function onKey(e) { if (e.key === 'Escape') hide(); }
    open.addEventListener('click', function () {
      if (!frame) {
        frame = makeFrame(slug, title);
        frame.loading = 'eager';
        panel.appendChild(frame);
        listen(frame, box, slug);
        document.body.appendChild(shade);
      }
      shade.hidden = false;
      shade.style.display = 'flex';
      document.addEventListener('keydown', onKey);
      close.focus();
    });
    close.addEventListener('click', hide);
    shade.addEventListener('click', function (e) { if (e.target === shade) hide(); });
    var observer = new MutationObserver(function () { if (shade.hidden) shade.style.display = 'none'; });
    observer.observe(shade, { attributes: true, attributeFilter: ['hidden'] });
  }

  function init() {
    var boxes = document.querySelectorAll('[data-hermod-form]');
    for (var i = 0; i < boxes.length; i++) {
      var box = boxes[i];
      if (box.getAttribute('data-hermod-ready')) continue;
      var slug = box.getAttribute('data-hermod-form') || '';
      if (!slugPattern.test(slug)) continue;
      box.setAttribute('data-hermod-ready', '1');
      var title = box.getAttribute('data-hermod-title') || 'Form';
      if (box.getAttribute('data-hermod-mode') === 'button') button(box, slug, title);
      else inline(box, slug, title);
    }
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
})();
