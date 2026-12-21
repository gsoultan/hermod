// Hermod public form: shows and hides fields by their rules, steps through
// pages, counts characters, and tells an embedding page its height. The form
// works without it: every field shows and the server checks every rule.
(function () {
  'use strict';
  // The page an embedded post is answered with: tell the website around the
  // frame that the form was sent, and where to go next. Nothing a visitor
  // typed is in the message, so it may go to whichever page framed this one.
  // The page's own height. documentElement.scrollHeight is never less than
  // the frame, so a frame sized too tall for the form could never shrink.
  function contentHeight() {
    var b = document.body, cs = window.getComputedStyle(b);
    return Math.ceil(b.getBoundingClientRect().height + parseFloat(cs.marginTop) + parseFloat(cs.marginBottom));
  }

  var done = document.querySelector('[data-hermod-done]');
  if (done) {
    var to = '';
    try {
      var u = new URL(done.getAttribute('data-redirect') || '', window.location.href);
      if (done.getAttribute('data-redirect') && (u.protocol === 'https:' || u.protocol === 'http:')) to = u.href;
    } catch (e) { to = ''; }
    var target = done.getAttribute('data-target') === 'frame' ? 'frame' : 'page';
    if (window.parent !== window) {
      window.parent.postMessage({ type: 'hermod-resize', height: contentHeight() }, '*');
      window.parent.postMessage({ type: 'hermod-submitted', redirect: to, target: target }, '*');
    }
    if (to && (target === 'frame' || window.parent === window)) window.location.assign(to);
    return;
  }

  var form = document.querySelector('form[data-hermod]');
  if (!form) return;

  function values() {
    var out = {};
    var data = new FormData(form);
    data.forEach(function (v, k) {
      if (typeof v !== 'string' || v === '') return;
      (out[k] = out[k] || []).push(v);
    });
    return out;
  }

  function shown(rule, vals) {
    var got = vals[rule.field] || [];
    var has = got.length > 0;
    var one = got.length === 1 ? got[0] : got.join(',');
    switch (rule.op) {
      case 'set': return has;
      case 'unset': return !has;
      case 'eq': return has && one === rule.value;
      case 'ne': return !has || one !== rule.value;
      case 'includes': return has && got.indexOf(rule.value) >= 0;
      case 'gt': case 'lt':
        var a = parseFloat(one), b = parseFloat(rule.value);
        if (!has || isNaN(a) || isNaN(b)) return false;
        return rule.op === 'gt' ? a > b : a < b;
    }
    return true;
  }

  var ruled = Array.prototype.slice.call(form.querySelectorAll('[data-if]')).map(function (el) {
    var rule = {};
    try { rule = JSON.parse(el.getAttribute('data-if')); } catch (e) { rule = {}; }
    return { el: el, rule: rule };
  });

  function setHidden(el, hide) {
    el.hidden = hide;
    el.querySelectorAll('input,select,textarea').forEach(function (i) { i.disabled = hide; });
  }

  // A field hidden by its rule is disabled, so the browser neither checks it
  // nor sends it; that can hide a field whose rule looked at it, so repeat.
  function applyRules() {
    ruled.forEach(function (r) { setHidden(r.el, false); });
    for (var round = 0; round <= ruled.length; round++) {
      var vals = values(), changed = false;
      ruled.forEach(function (r) {
        if (!r.el.hidden && !shown(r.rule, vals)) { setHidden(r.el, true); changed = true; }
      });
      if (!changed) break;
    }
    showPage(page);
  }

  // Pages
  var pages = Array.prototype.slice.call(form.querySelectorAll('.hf-page'));
  var page = 0;
  var actions = form.querySelector('.hf-actions');
  var submit = actions && actions.querySelector('button[type=submit]');
  var back, next, step;
  if (pages.length > 1 && actions) {
    back = document.createElement('button');
    back.type = 'button'; back.className = 'hf-back'; back.textContent = 'Back';
    next = document.createElement('button');
    next.type = 'button'; next.className = 'hf-next'; next.textContent = 'Next';
    step = document.createElement('div');
    step.className = 'hf-step';
    actions.insertBefore(back, submit);
    actions.insertBefore(next, submit);
    form.insertBefore(step, form.querySelector('.hf-page'));
    back.addEventListener('click', function () { move(-1); });
    next.addEventListener('click', function () { if (pageValid(page)) move(1); });
  }

  function hasQuestions(i) {
    return Array.prototype.some.call(pages[i].querySelectorAll('.field'), function (f) { return !f.hidden; });
  }

  function move(dir) {
    var i = page + dir;
    while (i > 0 && i < pages.length - 1 && !hasQuestions(i)) i += dir;
    showPage(Math.max(0, Math.min(pages.length - 1, i)));
    form.scrollIntoView({ block: 'start' });
  }

  function pageValid(i) {
    var ok = true;
    var scope = pages.length ? pages[i] : form;
    scope.querySelectorAll('input,select,textarea').forEach(function (el) {
      if (ok && !el.disabled && !el.checkValidity()) { el.reportValidity(); ok = false; }
    });
    scope.querySelectorAll('input[data-signature][required]').forEach(function (el) {
      if (ok && !el.disabled && !el.value) {
        var box = el.closest('.hf-sig');
        box.classList.add('hf-invalid');
        box.scrollIntoView({ block: 'center' });
        ok = false;
      }
    });
    return ok;
  }

  function showPage(i) {
    page = i;
    if (pages.length < 2 || !next) { resize(); return; }
    pages.forEach(function (p, n) { p.hidden = n !== i; });
    back.hidden = i === 0;
    next.hidden = i === pages.length - 1;
    submit.hidden = i !== pages.length - 1;
    step.textContent = 'Step ' + (i + 1) + ' of ' + pages.length;
    resize();
  }

  // A page that is not showing still holds required fields the browser
  // cannot point at, so a press of Enter checks the pages in turn.
  // A builder preview is not a form anyone can send.
  if (form.querySelector('[data-preview]')) {
    form.addEventListener('submit', function (e) {
      e.preventDefault();
      var note = form.querySelector('.hf-preview-note');
      if (!note) {
        note = document.createElement('p');
        note.className = 'hf-preview-note';
        actions.insertAdjacentElement('afterend', note);
      }
      note.textContent = pageValid(page) ? 'Preview only: the published form sends from here.' : '';
    });
  }

  form.addEventListener('submit', function (e) {
    if (e.defaultPrevented) return;
    if (!pages.length && !pageValid(0)) { e.preventDefault(); return; }
    for (var i = 0; i < pages.length; i++) {
      if (!pageValid(i)) { showPage(i); pageValid(i); e.preventDefault(); return; }
    }
  });

  // Character counters
  form.querySelectorAll('textarea[maxlength]').forEach(function (t) {
    var c = document.createElement('div');
    c.className = 'hf-count';
    t.insertAdjacentElement('afterend', c);
    var draw = function () { c.textContent = t.value.length + ' / ' + t.maxLength; };
    t.addEventListener('input', draw);
    draw();
  });


  // Repeating groups: the page draws one row; more are copies of it, each
  // named items.N.column with N counting from 0.
  form.querySelectorAll('.hf-group').forEach(function (g) {
    var name = g.getAttribute('data-group');
    var max = parseInt(g.getAttribute('data-max'), 10) || 50;
    var blank = g.querySelector('.hf-row').cloneNode(true);
    var add = g.parentNode.querySelector('.hf-add');
    function renumber() {
      var rows = g.querySelectorAll('.hf-row');
      rows.forEach(function (row, i) {
        row.querySelectorAll('[name]').forEach(function (el) {
          var col = el.getAttribute('name').slice(name.length + 1).replace(/^\d+\./, '');
          el.setAttribute('name', name + '.' + i + '.' + col);
        });
        row.querySelector('.hf-remove').hidden = rows.length < 2;
      });
      if (add) add.hidden = rows.length >= max;
      recalc();
      resize();
    }
    if (add) add.addEventListener('click', function () {
      var row = blank.cloneNode(true);
      g.appendChild(row);
      renumber();
      var first = row.querySelector('input,select');
      if (first) first.focus();
    });
    g.addEventListener('click', function (e) {
      if (e.target.classList && e.target.classList.contains('hf-remove')) {
        e.target.closest('.hf-row').remove();
        renumber();
      }
    });
    renumber();
  });

  // Calculated fields: the same formula the server works out, shown live.
  function tokens(s) {
    var re = /\s*([0-9.]+(?:[eE][+-]?\d+)?|[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)?|[-+*/(),])/y, out = [], m;
    while (re.lastIndex < s.length) {
      m = re.exec(s);
      if (!m) { if (/^\s*$/.test(s.slice(re.lastIndex))) break; return null; }
      out.push(m[1]);
    }
    return out;
  }
  function num(v) { var f = parseFloat(v); return isNaN(f) ? 0 : f; }
  function fieldValue(n) {
    var el = form.querySelector('[name="' + n.replace(/"/g, '') + '"]:not(:disabled)');
    if (!el) return 0;
    if (el.type === 'radio' || el.type === 'checkbox') {
      var on = form.querySelector('[name="' + n.replace(/"/g, '') + '"]:checked:not(:disabled)');
      return on ? num(on.value) : 0;
    }
    return num(el.value);
  }
  function evaluate(formula) {
    var t = tokens(formula || ''), i = 0;
    if (!t) return null;
    function peek() { return t[i]; }
    function expr(row) {
      var v = term(row);
      while (v !== null && (peek() === '+' || peek() === '-')) {
        var op = t[i++], r = term(row);
        if (r === null) return null;
        v = op === '+' ? v + r : v - r;
      }
      return v;
    }
    function term(row) {
      var v = factor(row);
      while (v !== null && (peek() === '*' || peek() === '/')) {
        var op = t[i++], r = factor(row);
        if (r === null || (op === '/' && r === 0)) return null;
        v = op === '*' ? v * r : v / r;
      }
      return v;
    }
    function factor(row) {
      var tok = t[i++];
      if (tok === undefined) return null;
      if (tok === '-') { var f = factor(row); return f === null ? null : -f; }
      if (tok === '(') { var e = expr(row); if (t[i++] !== ')') return null; return e; }
      if (tok === 'sum' && peek() === '(') {
        i++;
        var start = i, group = null;
        for (var j = i; j < t.length && t[j] !== ')'; j++) if (t[j].indexOf('.') > 0) group = t[j].split('.')[0];
        if (!group) return null;
        var rows = form.querySelectorAll('[data-group="' + group + '"] .hf-row'), total = 0, end = i;
        if (!rows.length) { expr({ group: group, index: -1 }); end = i; }
        for (var k = 0; k < rows.length; k++) {
          i = start;
          var v = expr({ group: group, index: k });
          if (v === null) return null;
          total += v; end = i;
        }
        i = end;
        if (t[i++] !== ')') return null;
        return total;
      }
      if (/^[0-9.]/.test(tok)) { var n = parseFloat(tok); return isNaN(n) ? null : n; }
      var dot = tok.indexOf('.');
      if (dot < 0) return fieldValue(tok);
      if (!row || tok.slice(0, dot) !== row.group) return null;
      return row.index < 0 ? 0 : fieldValue(row.group + '.' + row.index + '.' + tok.slice(dot + 1));
    }
    var v = expr(null);
    return i === t.length && v !== null && isFinite(v) ? v : null;
  }
  function recalc() {
    form.querySelectorAll('.hf-calc').forEach(function (o) {
      var v = evaluate(o.getAttribute('data-formula'));
      var d = parseInt(o.getAttribute('data-decimals'), 10);
      o.textContent = v === null ? '—' : v.toLocaleString(undefined, { maximumFractionDigits: isNaN(d) ? 2 : d });
    });
  }

  // Signature pads: the drawing is posted as a PNG data URL.
  form.querySelectorAll('.hf-sig').forEach(function (box) {
    var pad = box.querySelector('canvas'), input = box.querySelector('input[data-signature]');
    var ctx = pad.getContext('2d'), drawing = false, inked = false;
    ctx.lineWidth = 2.5; ctx.lineCap = 'round'; ctx.lineJoin = 'round';
    ctx.strokeStyle = getComputedStyle(form).color || '#111';
    function at(e) {
      var r = pad.getBoundingClientRect();
      return { x: (e.clientX - r.left) * pad.width / r.width, y: (e.clientY - r.top) * pad.height / r.height };
    }
    pad.addEventListener('pointerdown', function (e) {
      drawing = true; pad.setPointerCapture(e.pointerId);
      var p = at(e); ctx.beginPath(); ctx.moveTo(p.x, p.y);
    });
    pad.addEventListener('pointermove', function (e) {
      if (!drawing) return;
      var p = at(e); ctx.lineTo(p.x, p.y); ctx.stroke(); inked = true;
    });
    function finish() {
      if (!drawing) return;
      drawing = false;
      if (inked) { input.value = pad.toDataURL('image/png'); box.classList.remove('hf-invalid'); }
    }
    pad.addEventListener('pointerup', finish);
    pad.addEventListener('pointercancel', finish);
    box.querySelector('.hf-clear').addEventListener('click', function () {
      ctx.clearRect(0, 0, pad.width, pad.height); input.value = ''; inked = false;
    });
  });

  function resize() {
    if (window.parent !== window) {
      window.parent.postMessage({ type: 'hermod-resize', height: contentHeight() }, '*');
    }
  }

  form.addEventListener('input', function () { applyRules(); recalc(); });
  form.addEventListener('change', function () { applyRules(); recalc(); });
  window.addEventListener('resize', resize);
  if (window.ResizeObserver) new ResizeObserver(resize).observe(document.body);
  applyRules();
  recalc();
  resize();
})();
