// Evaluated in a world of its own on the page: it sees the page's elements but
// not its scripts, so a page cannot change what these functions do.
(function () {
  const MAX_TEXT = 200;
  const clean = (s) => (s || '').replace(/\s+/g, ' ').trim();
  const clip = (s, n) => (s.length > n ? s.slice(0, n) + '…' : s);

  const visible = (el) => {
    if (!el.isConnected) return false;
    const r = el.getBoundingClientRect();
    if (r.width < 1 || r.height < 1) return false;
    const st = getComputedStyle(el);
    return st.visibility !== 'hidden' && st.display !== 'none' && Number(st.opacity) !== 0;
  };

  const all = (root, css) => {
    const out = [...root.querySelectorAll(css)];
    for (const el of root.querySelectorAll('*')) if (el.shadowRoot) out.push(...all(el.shadowRoot, css));
    return out;
  };

  // A selector is CSS, or XPath after "xpath/". Chrome's recorder writes both.
  const query = (selector) => {
    if (selector.startsWith('xpath/')) {
      const path = selector.slice(6);
      const found = document.evaluate(path, document, null, XPathResult.ORDERED_NODE_SNAPSHOT_TYPE, null);
      const out = [];
      for (let i = 0; i < found.snapshotLength; i++) {
        const n = found.snapshotItem(i);
        if (n instanceof Element) out.push(n);
      }
      return out;
    }
    return all(document, selector);
  };

  const shownText = (el) => clean(el.value && /^(button|submit|reset)$/.test(el.type) ? el.value : el.innerText || el.textContent);

  // The visible elements a step means: those the selector finds, narrowed to
  // the ones showing text when it gives one. An exact match wins over one
  // that merely contains it, and the innermost over what it sits in.
  const match = (selector, text) => {
    let els = query(selector).filter(visible);
    const want = clean(text).toLowerCase();
    if (!want) return els;
    els = els.filter((el) => shownText(el).toLowerCase().includes(want));
    const exact = els.filter((el) => shownText(el).toLowerCase() === want);
    if (exact.length) els = exact;
    return els.filter((el) => !els.some((other) => other !== el && el.contains(other)));
  };

  // ownText is what a label says, without what the field inside it holds.
  const ownText = (el) => {
    const copy = el.cloneNode(true);
    copy.querySelectorAll('input,select,textarea,script,style').forEach((c) => c.remove());
    return copy.textContent;
  };

  const label = (el) => {
    const by = el.getAttribute('aria-labelledby');
    const named = by && by.split(/\s+/).map((id) => document.getElementById(id)?.innerText || '').join(' ');
    const forLabel = el.labels && el.labels.length ? [...el.labels].map(ownText).join(' ') : '';
    return clip(clean(el.getAttribute('aria-label') || named || forLabel || (el.matches('input,select,textarea') ? '' : shownText(el)) ||
      el.getAttribute('placeholder') || el.getAttribute('title') || el.getAttribute('alt') || el.getAttribute('name') ||
      el.querySelector?.('img[alt]')?.alt || ''), MAX_TEXT);
  };

  const unique = (css) => { try { return document.querySelectorAll(css).length === 1; } catch { return false; } };

  const selectorOf = (el) => {
    const tag = el.tagName.toLowerCase();
    if (el.id && unique('#' + CSS.escape(el.id))) return '#' + CSS.escape(el.id);
    for (const a of ['data-testid', 'data-test', 'name', 'aria-label']) {
      const v = el.getAttribute(a);
      const css = v && `${tag}[${a}=${JSON.stringify(v)}]`;
      if (css && unique(css)) return css;
    }
    const parts = [];
    for (let n = el; n && n.nodeType === 1 && n !== document.documentElement; n = n.parentElement) {
      if (n.id && unique('#' + CSS.escape(n.id))) { parts.unshift('#' + CSS.escape(n.id)); break; }
      const same = n.parentElement ? [...n.parentElement.children].filter((c) => c.tagName === n.tagName) : [n];
      const nth = same.length > 1 ? `:nth-of-type(${same.indexOf(n) + 1})` : '';
      parts.unshift(n.tagName.toLowerCase() + nth);
    }
    return parts.join(' > ');
  };

  // at scrolls an element into view and says where to click it, or what is on
  // top of it.
  const at = (el) => {
    el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
    const r = [...el.getClientRects()].find((b) => b.width > 0 && b.height > 0) || el.getBoundingClientRect();
    const x = Math.min(Math.max(r.left + r.width / 2, 0), innerWidth - 1);
    const y = Math.min(Math.max(r.top + r.height / 2, 0), innerHeight - 1);
    let top = document.elementFromPoint(x, y);
    while (top && top.shadowRoot && top.shadowRoot.elementFromPoint(x, y) && top.shadowRoot.elementFromPoint(x, y) !== top) {
      top = top.shadowRoot.elementFromPoint(x, y);
    }
    const mine = !top || el === top || el.contains(top) || top.contains(el) || [...(el.labels || [])].some((l) => l.contains(top));
    return { x, y, covered: mine ? '' : selectorOf(top) };
  };

  const find = (selector, text) => {
    const el = match(selector, text)[0];
    if (!el) return { found: false };
    return {
      found: true, name: label(el), tag: el.tagName.toLowerCase(), type: (el.type || '').toLowerCase(),
      disabled: !!el.disabled || el.getAttribute('aria-disabled') === 'true', readOnly: !!el.readOnly,
      editable: el.isContentEditable, ...at(el),
    };
  };

  const fire = (el, ...types) => types.forEach((t) => el.dispatchEvent(new Event(t, { bubbles: true })));
  const setValue = (el, v) => {
    const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement : el instanceof HTMLSelectElement ? HTMLSelectElement : HTMLInputElement;
    Object.getOwnPropertyDescriptor(proto.prototype, 'value').set.call(el, v);
  };

  // focus readies a field for typing over what it holds. conceal draws what is
  // typed as dots, for a secret going into a field that is not a password's.
  const focus = (selector, text, conceal) => {
    const el = match(selector, text)[0];
    if (!el) return false;
    if (conceal) el.style.setProperty('-webkit-text-security', 'disc', 'important');
    el.focus();
    if (el.select) el.select();
    else getSelection().selectAllChildren(el);
    return true;
  };

  // put sets a field that is not typed into: a date, a colour, a slider.
  const put = (selector, text, value) => {
    const el = match(selector, text)[0];
    if (!el) return 'gone';
    setValue(el, value);
    if (el.value !== value) return 'refused';
    fire(el, 'input', 'change');
    return '';
  };

  const leave = (selector, text) => { match(selector, text)[0]?.blur(); return true; };

  const choose = (selector, text, want) => {
    const el = match(selector, text)[0];
    if (!(el instanceof HTMLSelectElement)) return { error: el ? 'not a list' : 'gone' };
    const w = clean(want);
    const opts = [...el.options].filter((o) => !o.disabled);
    const o = opts.find((x) => x.value === want) || opts.find((x) => clean(x.text) === w) ||
      opts.find((x) => clean(x.text).toLowerCase() === w.toLowerCase());
    if (!o) return { error: 'no option', options: opts.slice(0, 20).map((x) => clip(clean(x.text), 60)) };
    setValue(el, o.value);
    fire(el, 'input', 'change');
    return {};
  };

  const read = (selector, text, attribute) => {
    const el = match(selector, text)[0];
    if (!el) return null;
    if (attribute) return el.getAttribute(attribute) ?? '';
    if (el.matches('input,textarea,select') && el.type !== 'password') {
      if (el.type === 'checkbox' || el.type === 'radio') return String(el.checked);
      return el instanceof HTMLSelectElement ? clean(el.selectedOptions[0]?.text) : el.value;
    }
    return (el.innerText || el.textContent || '').trim();
  };

  const table = (selector, text, limit) => {
    let el = match(selector, text)[0];
    if (el && el.tagName !== 'TABLE') el = el.querySelector('table') || el.closest('table');
    if (!el) return null;
    const cells = (row) => [...row.cells].map((c) => clean(c.innerText));
    const rows = [...el.rows].filter(visible);
    const headRow = el.tHead?.rows[el.tHead.rows.length - 1] || (rows[0] && [...rows[0].cells].every((c) => c.tagName === 'TH') ? rows[0] : null);
    const seen = {};
    const head = headRow ? cells(headRow).map((h, i) => {
      const name = h || 'column_' + (i + 1);
      seen[name] = (seen[name] || 0) + 1;
      return seen[name] > 1 ? name + '_' + seen[name] : name;
    }) : [];
    const body = rows.filter((r) => r !== headRow && r.parentElement !== el.tHead && r.parentElement !== el.tFoot);
    return {
      total: body.length,
      rows: body.slice(0, limit).map((r) => Object.fromEntries(cells(r).map((v, i) => [head[i] || 'column_' + (i + 1), v]))),
    };
  };

  const CONTROLS = 'a[href],button,input,select,textarea,summary,[role=button],[role=link],[role=tab],[role=menuitem],[role=checkbox],[role=radio],[role=switch],[role=option],[role=combobox],[contenteditable=""],[contenteditable=true],[onclick]';

  // outline is the page as a model reads it: what can be used, then what it says.
  const outline = (maxControls, maxText) => {
    const controls = [];
    let more = 0;
    for (const el of document.querySelectorAll(CONTROLS)) {
      if (el.type === 'hidden' || !visible(el)) continue;
      if (controls.length >= maxControls) { more++; continue; }
      const c = { selector: selectorOf(el), kind: el.getAttribute('role') || ({ A: 'link', TEXTAREA: 'text', SELECT: 'list' })[el.tagName] || (el.tagName === 'INPUT' ? el.type : el.tagName.toLowerCase()), name: label(el) };
      if (el.disabled) c.disabled = true;
      if (el.type === 'checkbox' || el.type === 'radio') c.checked = el.checked;
      else if (el instanceof HTMLSelectElement) {
        c.value = clean(el.selectedOptions[0]?.text);
        c.options = [...el.options].slice(0, 30).map((o) => clip(clean(o.text), 60));
      } else if (el.type === 'password') c.value = el.value ? '(filled in)' : '';
      else if (el.matches('input,textarea') && el.value) c.value = clip(el.value, MAX_TEXT);
      controls.push(c);
    }
    return { url: location.href, title: document.title, controls, more, text: clip((document.body?.innerText || '').replace(/[ \t]+/g, ' ').replace(/\n\s*\n+/g, '\n').trim(), maxText) };
  };

  const shows = (text) => clean(document.body?.innerText).toLowerCase().includes(clean(text).toLowerCase());
  const where = () => ({ url: location.href, title: document.title });

  return { find, focus, put, leave, choose, read, table, outline, shows, where };
})()
