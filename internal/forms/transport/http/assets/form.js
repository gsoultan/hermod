// Hermod public form: shows and hides fields by their rules, steps through
// pages, counts characters, and tells an embedding page its height. The form
// works without it: every field shows and the server checks every rule.
(function () {
  'use strict';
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
    pages[i].querySelectorAll('input,select,textarea').forEach(function (el) {
      if (ok && !el.disabled && !el.checkValidity()) { el.reportValidity(); ok = false; }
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
  form.addEventListener('submit', function (e) {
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

  function resize() {
    if (window.parent !== window) {
      window.parent.postMessage({ type: 'hermod-resize', height: document.documentElement.scrollHeight }, '*');
    }
  }

  form.addEventListener('input', applyRules);
  form.addEventListener('change', applyRules);
  window.addEventListener('resize', resize);
  applyRules();
})();
