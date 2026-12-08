// oteloscope UI glue. Navigation, history, forms and polling are htmx 4 (with its built-in morph swap);
// this file only adds the time brush, hover read-outs, command palette, keys and RUN/STOP.
const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => [...r.querySelectorAll(s)];
let dragging = false;
let live = localStorage.getItem('live') !== '0';

/* ---------- htmx hooks ---------- */
const go = url => { const a = $('#goto'); a.setAttribute('href', url); a.click(); };
function markNav() {
  const page = $('#view')?.dataset.page;
  const group = { trace: 'traces', metric: 'metrics' }[page] || page;
  $$('nav a').forEach(a => a.classList.toggle('active', a.dataset.page === group));
}
document.addEventListener('htmx:after:settle', markNav);
// keep URLs tidy: drop empty / default form fields before the request is built
document.addEventListener('htmx:config:request', e => {
  const body = e.detail.ctx?.request?.body;
  if (!body || typeof body.keys !== 'function') return;
  for (const k of [...body.keys()]) {
    const v = body.get(k);
    if (v === '' || (k === 'range' && v === 'all')) body.delete(k);
  }
});
// polling gate used by #view hx-trigger="every 3s [pollOk()]"
window.ledOk = () => live && !document.hidden;
window.railOk = () => window.ledOk() && (document.documentElement.classList.contains("tv") || matchMedia("(min-width:2200px)").matches);
window.pollOk = () => {
  if (tl.on) return false;
  if (!live || dragging || cf || document.hidden || !$('#pal').hidden) return false;
  if ($('#view details[open]') || ['INPUT', 'SELECT'].includes(document.activeElement?.tagName)) return false;
  return !$('#view .brush .plot:hover, #view .heat .plot:hover');
};

/* ---------- formatting ---------- */
const fmtT = (ns, long) => {
  const d = new Date(ns / 1e6);
  if (Date.now() - d > 20 * 3600e3) return d.toLocaleString([], { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
  const t = d.toLocaleTimeString([], { hour12: false });
  return long ? t : t + '.' + String(d.getMilliseconds()).padStart(3, '0');
};
const fmtD = ns => ns < 1e3 ? ns.toFixed(0) + ' ns' : ns < 1e6 ? (ns / 1e3).toFixed(1) + ' µs' : ns < 1e9 ? (ns / 1e6).toFixed(2) + ' ms' : (ns / 1e9).toFixed(2) + ' s';
const esc = s => String(s).replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
const tipEl = () => $('#tip');
const showTip = (e, html) => {
  const tip = tipEl(); tip.innerHTML = html; tip.hidden = false;
  tip.style.left = Math.min(innerWidth - tip.offsetWidth - 8, e.clientX + 14) + 'px';
  tip.style.top = Math.max(8, e.clientY - 52) + 'px';
};
const hideTip = () => { tipEl().hidden = true; };

/* ---------- time brush (timelines, metric chart, heatmap) ---------- */
function brushUrl(root, from, to) {
  const u = new URL(root.dataset.target || location.pathname, location.origin);
  if (u.pathname === location.pathname) new URLSearchParams(location.search).forEach((v, k) => u.searchParams.set(k, v));
  u.searchParams.delete('page');
  if (from == null) { u.searchParams.delete('from'); u.searchParams.delete('to'); }
  else { u.searchParams.set('from', String(from)); u.searchParams.set('to', String(to)); }
  return u.pathname + u.search;
}
document.addEventListener('click', e => {
  if (e.target.closest('[data-clear]')) {
    const u = new URL(location.href); ['from', 'to', 'page'].forEach(k => u.searchParams.delete(k)); go(u.pathname + u.search); return;
  }
  const ex = e.target.closest('[data-expand]');
  if (ex) $$('.spanrow').forEach(d => d.open = ex.dataset.expand === '1');
});
document.addEventListener('dblclick', e => {
  const plot = e.target.closest('.brush .plot');
  if (plot) go(brushUrl(plot.closest('.brush'), null));
});
document.addEventListener('pointerdown', e => {
  const plot = e.target.closest('.brush .plot');
  if (!plot || e.button) return;
  const root = plot.closest('.brush'), sel = $('.sel', plot), lab = $('.lab', sel);
  const lo = +root.dataset.lo, hi = +root.dataset.hi;
  if (!(hi > lo)) return;
  e.preventDefault();
  const rect = plot.getBoundingClientRect();
  const fx = cx => Math.min(1, Math.max(0, (cx - rect.left) / rect.width));
  const visible = !sel.hidden;
  let mode = 'new', s0 = 0, s1 = 0, cur = null, moved = false;
  if (visible) {
    s0 = parseFloat(sel.style.left) / 100; s1 = s0 + parseFloat(sel.style.width) / 100;
    if (e.target.closest('.h.l')) mode = 'l'; else if (e.target.closest('.h.r')) mode = 'r'; else if (sel.contains(e.target)) mode = 'move';
  }
  const start = fx(e.clientX);
  const draw = (a, b) => {
    if (b < a) [a, b] = [b, a];
    cur = [a, b]; sel.hidden = false;
    sel.style.left = a * 100 + '%'; sel.style.width = Math.max(0.3, (b - a) * 100) + '%';
    sel.classList.add('drag');
    lab.textContent = fmtT(lo + (hi - lo) * a, true) + ' → ' + fmtT(lo + (hi - lo) * b, true);
  };
  dragging = true; hideTip();
  plot.setPointerCapture(e.pointerId);
  const move = ev => {
    const x = fx(ev.clientX);
    if (Math.abs(ev.clientX - e.clientX) > 3) moved = true;
    if (!moved) return;
    if (mode === 'new') draw(start, x);
    else if (mode === 'l') draw(x, s1);
    else if (mode === 'r') draw(s0, x);
    else { const w = s1 - s0, n = Math.min(1 - w, Math.max(0, s0 + x - start)); draw(n, n + w); }
  };
  const up = () => {
    plot.removeEventListener('pointermove', move); plot.removeEventListener('pointerup', up); plot.removeEventListener('pointercancel', up);
    dragging = false; sel.classList.remove('drag');
    if (!moved || !cur || cur[1] - cur[0] < 0.004) { if (!visible) sel.hidden = true; return; }
    go(brushUrl(root, Math.round(lo + (hi - lo) * cur[0]), Math.round(lo + (hi - lo) * cur[1])));
  };
  plot.addEventListener('pointermove', move); plot.addEventListener('pointerup', up); plot.addEventListener('pointercancel', up);
});

/* ---------- hover read-outs ---------- */
document.addEventListener('pointermove', e => {
  if (dragging) return;
  const plot = e.target.closest('.brush .plot');
  const root = plot && plot.closest('.brush');
  const cross = $('.cross'), dot = $('.dot'), guide = $('.guide');
  if (!root || !root.classList.contains('chart')) { if (cross) cross.hidden = true; if (dot) dot.hidden = true; }
  if (root && root.classList.contains('tl')) {
    const nb = plot.querySelector('svg').viewBox.baseVal.width;
    const r = plot.getBoundingClientRect(), f = (e.clientX - r.left) / r.width, i = Math.min(nb - 1, Math.floor(f * nb));
    const lo = +root.dataset.lo, hi = +root.dataset.hi, hit = $$('rect.b', plot).find(x => +x.getAttribute('x') === i);
    const t0 = lo + (hi - lo) * i / nb, t1 = lo + (hi - lo) * (i + 1) / nb;
    const n = hit ? +hit.dataset.n : 0, er = hit ? +hit.dataset.e : 0;
    showTip(e, `<b>${n}</b> ${n === 1 ? 'event' : 'events'}${er ? ` · <span class="bad">${er} err</span>` : ''}<small>${fmtT(t0, true)} – ${fmtT(t1, true)}</small>`);
  } else if (root && root.classList.contains('heat')) {
    const c = e.target.closest('rect.cell');
    if (!c) { hideTip(); return; }
    showTip(e, `<b>${esc(c.dataset.n)}</b> obs<small>${esc(c.dataset.b)} · ${fmtT(+c.dataset.t0, true)} – ${fmtT(+c.dataset.t1, true)}</small>`);
  } else if (root && root.classList.contains('chart')) {
    if (root._src !== root.dataset.pts) { root._src = root.dataset.pts; root._pts = JSON.parse(root.dataset.pts || '[]'); }
    const pts = root._pts;
    if (!pts.length) return;
    const r = plot.getBoundingClientRect(), f = Math.min(1, Math.max(0, (e.clientX - r.left) / r.width));
    const lo = +root.dataset.lo, hi = +root.dataset.hi, vlo = +root.dataset.vlo, vhi = +root.dataset.vhi;
    const t = (lo + (hi - lo) * f) / 1e6;
    let best = pts[0];
    for (const p of pts) if (Math.abs(p[0] - t) < Math.abs(best[0] - t)) best = p;
    const x = hi > lo ? (best[0] * 1e6 - lo) / (hi - lo) : 0, y = vhi > vlo ? 100 - (8 + 84 * (best[1] - vlo) / (vhi - vlo)) : 50;
    cross.hidden = dot.hidden = false;
    cross.style.left = x * 100 + '%'; dot.style.left = x * 100 + '%'; dot.style.top = y + '%';
    showTip(e, `<b>${esc(+best[1].toPrecision(5))} ${esc(root.dataset.unit || '')}</b><small>${fmtT(best[0] * 1e6, true)}</small>`);
  } else if (e.target.closest?.('svg.patch .cable:not(.tmp)')) {
    const c = e.target.closest('.cable'), d = c.dataset;
    if (c.classList.contains('saved')) { showTip(e, `<b>${esc(d.title)}</b><small>click: open · ×: unplug</small>`); return; }
    showTip(e, `<b>${esc(d.title)}</b>${esc(d.calls)} calls${+d.err ? ` · <span class="bad">${esc(d.err)} errors</span>` : ''} · avg ${esc(d.avg)}<small>click: open a recent trace</small>`);
  } else if (guide && e.target.closest('.tracecard')) {
    const card = e.target.closest('.tracecard'), tl = $('.timeline', card);
    if (!tl) { guide.hidden = true; return; }
    const tr = tl.getBoundingClientRect(), cr = card.getBoundingClientRect();
    const f = (e.clientX - tr.left) / tr.width;
    if (f < 0 || f > 1) { guide.hidden = true; return; }
    guide.hidden = false; guide.style.left = e.clientX - cr.left + 'px';
    $('b', guide).textContent = '+' + fmtD(f * +card.dataset.dur);
  } else { hideTip(); if (guide) guide.hidden = true; }
});
document.addEventListener('pointerleave', () => hideTip(), true);

/* ---------- patchbay: cable hover/click and drag-to-route ---------- */
const NS = 'http://www.w3.org/2000/svg';
const sagCtrl = (x0, y0, x1, y1) => {
  const dx = x1 - x0, dy = y1 - y0, sag = 28 + Math.abs(dy) * 0.1 + Math.abs(dx) * 0.04;
  return [x0 + dx * 0.42, y0 + sag, x1 - dx * 0.42, y1 + sag];
};
const sagPath = (x0, y0, x1, y1) => { const [a, b, c, d] = sagCtrl(x0, y0, x1, y1); return `M${x0} ${y0} C${a} ${b} ${c} ${d} ${x1} ${y1}`; };
const bezAt = (x0, y0, x1, y1, t) => { const [a, b, c, d] = sagCtrl(x0, y0, x1, y1), u = 1 - t; return [u * u * u * x0 + 3 * u * u * t * a + 3 * u * t * t * c + t * t * t * x1, u * u * u * y0 + 3 * u * u * t * b + 3 * u * t * t * d + t * t * t * y1]; };

/* patches (service output -> screen input) are remembered per browser and drawn as cables that stay plugged */
const PATCH_KEY = 'oteloscope.patches', PLUG = 26;
const getPatches = () => { try { return JSON.parse(localStorage.getItem(PATCH_KEY) || '[]'); } catch (_) { return []; } };
const setPatches = p => { try { localStorage.setItem(PATCH_KEY, JSON.stringify(p)); } catch (_) { } };
const patchTitle = (p, out, sink) => `${p.svc} ${out?.dataset.kind?.toUpperCase() || p.kind.toUpperCase()} → ${sink?.getAttribute('aria-label')?.replace(' screen input', '') || p.sink}`;
function renderPatches() {
  const svg = $('#route'); if (!svg) return;
  const layer = $('.cables', svg), plugs = $('.plugs', svg), list = getPatches();
  const jacks = $$('a.rj', svg);
  const pairs = list.map(p => ({ p, out: $(`a.rj.out[data-svc="${CSS.escape(p.svc)}"][data-kind="${p.kind}"]`, svg), sink: $(`a.rj.in[data-path="${p.sink}"]`, svg) })).filter(x => x.out && x.sink && !x.out.classList.contains('dead'));
  // the morph swap resets classes on the jacks, so the lit state is re-applied every time
  jacks.forEach(a => a.classList.toggle('patched', pairs.some(x => x.sink === a || x.out === a)));
  const sig = JSON.stringify(pairs.map(x => [x.p, x.out.dataset.x, x.out.dataset.y, x.sink.dataset.x, x.sink.dataset.y]));
  if (layer.dataset.sig === sig && $$('.cable.saved', layer).length === pairs.length) return;
  layer.dataset.sig = sig;
  $$('.cable.saved', layer).forEach(n => n.remove());
  plugs.replaceChildren();
  for (const { p, out, sink } of pairs) {
    const x0 = +out.dataset.x, y0 = +out.dataset.y, x1 = +sink.dataset.x, y1 = +sink.dataset.y;
    const c = mkCable(layer, 'saved t-' + p.kind); c.set(sagPath(x0 + PLUG, y0, x1 - PLUG, y1));
    const title = patchTitle(p, out, sink);
    Object.assign(c.g.dataset, { svc: p.svc, kind: p.kind, sink: p.sink, title, href: cableHref(p) });
    c.g.setAttribute('tabindex', '0'); c.g.setAttribute('role', 'link'); c.g.setAttribute('aria-label', title + ' (Enter opens, Delete unplugs)');
    const [mx, my] = bezAt(x0 + PLUG, y0, x1 - PLUG, y1, 0.5);
    const u = document.createElementNS(NS, 'g'); u.setAttribute('class', 'unplug'); u.setAttribute('transform', `translate(${mx} ${my})`); u.setAttribute('role', 'button'); u.setAttribute('aria-label', 'Unplug ' + title);
    u.innerHTML = '<circle r="9"/><path d="M-3.2 -3.2L3.2 3.2M3.2 -3.2L-3.2 3.2"/>';
    c.g.append(u);
    for (const px of [x0, x1 - PLUG]) { const r = document.createElementNS(NS, 'rect'); r.setAttribute('class', 'plug'); r.setAttribute('x', px); r.setAttribute('y', (px === x0 ? y0 : y1) - 7); r.setAttribute('width', PLUG); r.setAttribute('height', 14); r.setAttribute('rx', 3); plugs.append(r); }
  }
}
const scopeUrl = list => '/scope?' + list.map(p => 'ch=' + encodeURIComponent(p.kind + ':' + p.svc)).join('&');
const cableHref = p => p.sink === '/scope' ? scopeUrl(getPatches().filter(x => x.sink === '/scope')) : p.sink + '?service=' + encodeURIComponent(p.svc);
const unplug = (svc, kind, sink) => { setPatches(getPatches().filter(p => !(p.svc === svc && p.kind === kind && p.sink === sink))); renderPatches(); };
/* the scope page is the source of truth for its channels when the URL names them; otherwise it restores the saved patches */
function syncScope() {
  const el = $('#scopesync'); if (!el) return;
  const q = new URL(location.href).searchParams;
  if (q.has('ch') || q.has('add') || q.has('clear')) {
    let list = []; try { list = JSON.parse(el.dataset.ch || '[]') || []; } catch (_) { }
    setPatches(getPatches().filter(p => p.sink !== '/scope').concat(list.map(([kind, svc]) => ({ svc, kind, sink: '/scope' }))));
  } else {
    const saved = getPatches().filter(p => p.sink === '/scope');
    if (saved.length) go(scopeUrl(saved));
  }
}
document.addEventListener('htmx:after:settle', () => { renderPatches(); syncScope(); syncTV(); setTimeout(paintSetups); });
const mkCable = (layer, cls) => {
  const g = document.createElementNS(NS, 'g'); g.setAttribute('class', 'cable ' + cls);
  const parts = ['c-shadow:10', 'c-body:7.4', 'c-core:5'].map(p => { const [c, w] = p.split(':'); const e = document.createElementNS(NS, 'path'); e.setAttribute('class', c); e.setAttribute('stroke-width', w); g.append(e); return e; });
  layer.append(g);
  return { g, set: d => parts.forEach(p => p.setAttribute('d', d)) };
};
let suppressClick = false;
document.addEventListener('click', e => {
  const un = e.target.closest('svg.route .cable.saved .unplug');
  if (un) { const c = un.closest('.cable'); unplug(c.dataset.svc, c.dataset.kind, c.dataset.sink); return; }
  const a = e.target.closest('svg.patch a');
  if (a) { e.preventDefault(); if (!suppressClick) go(a.getAttribute('href')); suppressClick = false; return; }
  const c = e.target.closest('svg.patch .cable:not(.tmp)');
  if (c) go(c.dataset.href);
});
document.addEventListener('keydown', e => {
  if (e.key === 'Enter' && e.target.matches?.('svg.patch .cable')) go(e.target.dataset.href);
  if ((e.key === 'Delete' || e.key === 'Backspace') && e.target.matches?.('svg.route .cable.saved')) { e.preventDefault(); unplug(e.target.dataset.svc, e.target.dataset.kind, e.target.dataset.sink); }
});
const isolate = e => {
  const svg = $('svg.patch.map'); if (!svg) return;
  const svc = e.target.closest?.('svg.patch.map a.node')?.dataset.svc;
  const peers = new Set(svc ? [svc] : []);
  $$('.cable', svg).forEach(c => {
    const on = !!svc && (c.dataset.from === svc || c.dataset.to === svc);
    c.classList.toggle('hl', on);
    if (on) { peers.add(c.dataset.from); peers.add(c.dataset.to); }
  });
  $$('a.node', svg).forEach(n => n.classList.toggle('dim', !!svc && !peers.has(n.dataset.svc)));
  svg.classList.toggle('focus', !!svc);
  const cab = e.target.closest?.('svg.patch.map .cable')?.dataset.i;
  $$('.pill', svg).forEach(p => p.classList.toggle('show', svc ? p.dataset.from === svc || p.dataset.to === svc : cab !== undefined && p.dataset.i === cab));
};
document.addEventListener('pointerover', isolate);
document.addEventListener('focusin', isolate);
document.addEventListener('focusout', e => { if (e.target.closest?.('svg.patch.map')) isolate({ target: document.body }); });
document.addEventListener('pointerdown', e => {
  const jack = e.target.closest('svg.patch.route a.rj.out:not(.dead)');
  if (!jack || e.button) return;
  const svg = jack.closest('svg'), layer = $('.cables', svg), kind = jack.dataset.kind, svc = jack.dataset.svc;
  const x0 = +jack.dataset.x, y0 = +jack.dataset.y;
  const toSvg = ev => { const p = svg.createSVGPoint(); p.x = ev.clientX; p.y = ev.clientY; const q = p.matrixTransform(svg.getScreenCTM().inverse()); return [q.x, q.y]; };
  const sinks = $$('a.rj.in', svg), compatible = s => s.dataset.kind === 'any' || s.dataset.kind === kind;
  let cable = null, moved = false;
  const over = ev => document.elementFromPoint(ev.clientX, ev.clientY)?.closest('a.rj.in');
  e.preventDefault(); dragging = true; hideTip();
  svg.setPointerCapture(e.pointerId);
  const move = ev => {
    if (!moved && Math.hypot(ev.clientX - e.clientX, ev.clientY - e.clientY) < 5) return;
    if (!moved) { moved = true; cable = mkCable(layer, 'tmp t-' + kind); document.body.classList.add('patching'); sinks.forEach(s => s.classList.toggle('ok', compatible(s))); }
    const [x, y] = toSvg(ev); cable.set(sagPath(x0 + PLUG, y0, x, y));
    const t = over(ev); sinks.forEach(s => s.classList.toggle('hot', s === t && compatible(s)));
  };
  const animate = (from, to, ms, done) => {
    const t0 = performance.now();
    const sx = [x0 + PLUG, y0];
    const step = now => { const k = Math.min(1, (now - t0) / ms), ease = 1 - Math.pow(1 - k, 3); cable.set(sagPath(sx[0], sx[1], from[0] + (to[0] - from[0]) * ease, from[1] + (to[1] - from[1]) * ease)); k < 1 ? requestAnimationFrame(step) : done(); };
    requestAnimationFrame(step);
  };
  const up = ev => {
    svg.removeEventListener('pointermove', move); svg.removeEventListener('pointerup', up); svg.removeEventListener('pointercancel', up);
    document.body.classList.remove('patching'); sinks.forEach(s => s.classList.remove('ok', 'hot'));
    // pointer capture redirects the click to the svg, so a plain click on a jack navigates here
    if (!moved) { dragging = false; go(jack.getAttribute('href')); return; }
    suppressClick = true; setTimeout(() => { suppressClick = false; }, 60);
    const [x, y] = toSvg(ev), t = over(ev);
    if (t && compatible(t)) {
      const target = [+t.dataset.x - PLUG, +t.dataset.y], keep = ev.shiftKey;
      const sinkPath = t.dataset.path;
      animate([x, y], target, 170, () => {
        cable.g.classList.add('plugged');
        const patch = { svc, kind, sink: t.dataset.path };
        setPatches(getPatches().filter(p => !(p.svc === svc && p.kind === kind && p.sink === patch.sink)).concat(patch));
        const url = sinkPath === '/scope' ? scopeUrl(getPatches().filter(p => p.sink === '/scope')) : sinkPath + '?service=' + encodeURIComponent(svc);
        setTimeout(() => { cable.g.remove(); renderPatches(); dragging = false; if (!keep) go(url); }, keep ? 120 : 520);
      });
    } else {
      if (t) { t.classList.add('nope'); setTimeout(() => t.classList.remove('nope'), 400); }
      cable.g.classList.add('refused');
      animate([x, y], [x0, y0], 220, () => { cable.g.remove(); dragging = false; });
    }
  };
  svg.addEventListener('pointermove', move); svg.addEventListener('pointerup', up); svg.addEventListener('pointercancel', up);
});

/* ---------- command palette (results are server-rendered HTML via htmx) ---------- */
const pal = () => $('#pal'), pq = () => $('#pal-q'), plist = () => $('#pal-list');
function setActive(i) {
  const items = $$('li:not(.none)', plist());
  if (!items.length) return;
  i = Math.max(0, Math.min(items.length - 1, i));
  items.forEach((li, j) => li.classList.toggle('active', j === i));
  items[i].scrollIntoView({ block: 'nearest' });
}
const activeIdx = () => $$('li:not(.none)', plist()).findIndex(li => li.classList.contains('active'));
function openPal() { pal().hidden = false; pq().value = ''; pq().focus(); htmx.trigger(pq(), 'openpal'); }
function closePal() { pal().hidden = true; }
document.addEventListener('htmx:after:swap', e => { if (e.detail.ctx?.sourceElement?.id === 'pal-q') setActive(0); });
document.addEventListener('keydown', e => {
  if (e.target.id !== 'pal-q') return;
  if (e.key === 'ArrowDown') { e.preventDefault(); setActive(activeIdx() + 1); }
  else if (e.key === 'ArrowUp') { e.preventDefault(); setActive(activeIdx() - 1); }
  else if (e.key === 'Enter') {
    e.preventDefault();
    const a = $('li.active a', plist());
    if (a) { closePal(); a.click(); } else if (pq().value.trim()) { closePal(); go('/search?q=' + encodeURIComponent(pq().value.trim())); }
  } else if (e.key === 'Escape') closePal();
});
document.addEventListener('click', e => {
  const a = e.target.closest('#pal-list a');
  if (a) {
    closePal();
    if (a.dataset.act) { e.preventDefault(); act(a.dataset.act); }
  } else if (e.target === pal()) closePal();
});
/* TV mode: /tv is a wall display (KPIs, service tiles, live feed); the page decides the chrome, the key only enters and leaves */
let tvTimer;
const onTV = () => $('#view')?.dataset.page === 'tv';
const syncTV = () => {
  const root = document.documentElement, on = onTV();
  root.classList.toggle('tv', on); root.classList.remove('tv-idle');
  if (!on && document.fullscreenElement) document.exitFullscreen?.().catch(() => { });
};
const toggleTV = () => {
  if (onTV()) { let back = '/'; try { back = sessionStorage.getItem('tvback') || '/'; } catch (_) { } go(back); return; }
  try { sessionStorage.setItem('tvback', location.pathname + location.search); } catch (_) { }
  document.documentElement.requestFullscreen?.().catch(() => { });
  go('/tv');
};
document.addEventListener('fullscreenchange', () => { if (!document.fullscreenElement && onTV()) toggleTV(); });
document.addEventListener('mousemove', () => {
  const root = document.documentElement;
  if (!root.classList.contains('tv')) return;
  root.classList.remove('tv-idle'); clearTimeout(tvTimer); tvTimer = setTimeout(() => root.classList.add('tv-idle'), 3000);
});
function act(name) {
  if (name === 'tv') toggleTV();
  else if (name === 'run') toggleLive();
  else if (name === 'clear') { const u = new URL(location.href); ['from', 'to', 'page'].forEach(k => u.searchParams.delete(k)); go(u.pathname + u.search); }
}
document.addEventListener('mousemove', e => {
  const li = e.target.closest('#pal-list li:not(.none)');
  if (li && !li.classList.contains('active')) $$('#pal-list li').forEach(x => x.classList.toggle('active', x === li));
});
document.addEventListener('focusin', e => { if (e.target.id === 'gq') { e.target.blur(); openPal(); } });

/* ---------- confirm dialog: replaces the native window.confirm() that hx-confirm would show ---------- */
let cf = null;
const cfEl = () => $('#confirm');
function openConfirm(opts, yes, no) {
  const root = cfEl(), box = $('#cf-box');
  $('#cf-title').textContent = opts.title;
  $('#cf-text').textContent = opts.text;
  $('.ok', root).textContent = opts.ok;
  box.classList.toggle('danger', !!opts.danger);
  cf = { yes, no, from: opts.from };
  root.hidden = false;
  $('.cancel', root).focus();
}
function closeConfirm(accepted) {
  if (!cf) return;
  const { yes, no, from } = cf; cf = null;
  cfEl().hidden = true;
  if (from?.isConnected && from.focus) try { from.focus({ preventScroll: true }); } catch (_) { }
  accepted ? yes() : no();
}
document.addEventListener('htmx:confirm', e => {
  const { ctx, issueRequest, dropRequest } = e.detail;
  e.preventDefault();
  const src = ctx.sourceElement;
  openConfirm({
    text: ctx.confirm, title: src?.dataset.confirmTitle || 'Please confirm', ok: src?.dataset.confirmOk || 'Confirm',
    danger: src?.hasAttribute('data-confirm-danger'), from: document.activeElement,
  }, issueRequest, dropRequest);
});
document.addEventListener('click', e => {
  if (!cf) return;
  const k = e.target.closest('[data-cf]');
  if (k) closeConfirm(k.dataset.cf === 'yes');
  else if (e.target === cfEl()) closeConfirm(false);
});

/* ---------- about popup (content is a server-rendered fragment loaded by htmx) ---------- */
const aboutEl = () => $('#about');
const closeAbout = () => { aboutEl().hidden = true; $('#brand')?.focus(); };
document.addEventListener('htmx:after:swap', e => {
  if (e.detail.ctx?.sourceElement?.id === 'brand') { aboutEl().hidden = false; $('.about-x', aboutEl())?.focus(); }
});
document.addEventListener('click', e => {
  if (!aboutEl().hidden && (e.target === aboutEl() || e.target.closest('[data-close]'))) closeAbout();
});

/* ---------- setups M1-M4: the current view (page, filters, time window, patched cables) on memory keys ---------- */
const SETUP_KEY = 'oteloscope.setups';
const getSetups = () => { try { return JSON.parse(localStorage.getItem(SETUP_KEY) || '{}') || {}; } catch (_) { return {}; } };
const setSetups = s => { try { localStorage.setItem(SETUP_KEY, JSON.stringify(s)); } catch (_) { } };
const storeArmed = () => !!$('#sk-store')?.checked;
const paintSetups = () => {
  const s = getSetups();
  $$('input[data-slot]').forEach(i => {
    const d = s[i.dataset.slot];
    i.checked = !!d && d.url === location.pathname + location.search; // the key of the view you are on stays down
    i.closest('label').classList.toggle('full', !!d);
    i.closest('label').title = d ? `M${i.dataset.slot}: ${d.url}\nClick to recall · STO then click to overwrite` : 'Empty setup. Press STO, then this key, to store the current view';
  });
};
const flash = el => { el?.animate([{ transform: 'translateX(0)' }, { transform: 'translateX(-3px)' }, { transform: 'translateX(3px)' }, { transform: 'translateX(0)' }], { duration: 220 }); };
let toastT;
const toast = msg => {
  let t = $('#toast'); if (!t) { t = document.createElement('div'); t.id = 'toast'; t.setAttribute('role', 'status'); document.body.appendChild(t); }
  t.textContent = msg; t.classList.add('show'); clearTimeout(toastT); toastT = setTimeout(() => t.classList.remove('show'), 2200);
};
const useSetup = (n, label) => {
  const s = getSetups(), here = location.pathname + location.search;
  if (storeArmed()) {
    s[n] = { url: here, patches: getPatches() };
    setSetups(s); $('#sk-store').checked = false; paintSetups();
    toast(`M${n} stored · ${here}`); flash(label);
  } else if (s[n]) {
    setPatches(s[n].patches || []);
    toast(`M${n} recalled · ${s[n].url}`);
    go(s[n].url);
  } else { toast(`M${n} is empty · press STO, then M${n}, to store this view`); flash(label); }
};
document.addEventListener('click', e => {
  const l = e.target.closest?.('.setbank label');
  if (!l) return;
  e.preventDefault();
  const i = $('input[data-slot]', l);
  if (i) { useSetup(i.dataset.slot, l); paintSetups(); }
  else { const c = $('#sk-store'); c.checked = !c.checked; }
});

/* ---------- keyboard ---------- */
let g = 0;
document.addEventListener('keydown', e => {
  if (cf) {
    if (e.key === 'Escape') { e.preventDefault(); closeConfirm(false); }
    else if (e.key === 'Tab') {
      const keys = $$('[data-cf]', cfEl()), i = keys.indexOf(document.activeElement);
      e.preventDefault(); keys[(i + (e.shiftKey ? -1 : 1) + keys.length) % keys.length].focus();
    }
    return;
  }
  if (e.key === 'Escape' && !aboutEl().hidden) { closeAbout(); return; }
  const dg = /^Digit([1-4])$/.exec(e.code);
  if (dg && e.altKey && !e.ctrlKey && !e.metaKey) {
    e.preventDefault();
    if (e.shiftKey && $('#sk-store')) $('#sk-store').checked = true;
    useSetup(dg[1], $(`input[data-slot="${dg[1]}"]`)?.closest('label'));
    paintSetups(); return;
  }
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); pal().hidden ? openPal() : closePal(); return; }
  if (e.metaKey || e.ctrlKey || e.altKey || !pal().hidden) return;
  const t = document.activeElement?.tagName;
  if (t === 'INPUT' || t === 'SELECT' || t === 'TEXTAREA') { if (e.key === 'Escape') document.activeElement.blur(); return; }
  if (e.key === '/') { e.preventDefault(); openPal(); return; }
  if (e.key === 'v') { toggleTV(); return; }
  if (g && Date.now() - g < 1500) {
    const to = { o: '/', t: '/traces', m: '/metrics', l: '/logs', p: '/patch', c: '/scope', s: '/search' }[e.key];
    g = 0;
    if (to) go(to);
    return;
  }
  g = e.key === 'g' ? Date.now() : 0;
});

/* ---------- control panel: auto-apply, knob stepping ---------- */
document.addEventListener('change', e => {
  const f = e.target.closest('form[data-auto]');
  if (f && e.target.matches('input[type=radio], input[type=checkbox], select')) f.requestSubmit();
});
document.addEventListener('click', e => {
  const cap = e.target.closest('.knob .cap');
  if (!cap) return;
  const radios = $$('input[type=radio]', cap.closest('.dial'));
  const i = radios.findIndex(r => r.checked);
  const next = radios[(i + (e.shiftKey ? -1 : 1) + radios.length) % radios.length];
  next.checked = true; next.dispatchEvent(new Event('change', { bubbles: true }));
});
document.addEventListener('wheel', e => {
  const dial = e.target.closest('.knob .dial');
  if (!dial) return;
  e.preventDefault();
  const radios = $$('input[type=radio]', dial);
  const i = radios.findIndex(r => r.checked);
  const j = Math.max(0, Math.min(radios.length - 1, i + (e.deltaY > 0 ? 1 : -1)));
  if (j !== i) { radios[j].checked = true; radios[j].dispatchEvent(new Event('change', { bubbles: true })); }
}, { passive: false });

/* ---------- phosphor colour (GRN / AMB / ICE), remembered per browser ---------- */
const setPhosphor = v => { document.documentElement.dataset.ph = v; try { localStorage.setItem('ph', v); } catch (_) { } };
document.addEventListener('change', e => { if (e.target.matches('input[name=ph]')) setPhosphor(e.target.value); });
const syncPhosphor = () => { const v = document.documentElement.dataset.ph || 'green'; const r = $(`input[name=ph][value=${v}]`); if (r) r.checked = true; };

/* ---------- RUN / STOP and clock ---------- */
const paintLive = () => { const b = $('#livebtn'); b.classList.toggle('stopped', !live); $('span', b).textContent = live ? 'RUN' : 'STOP'; };
const toggleLive = () => { live = !live; localStorage.setItem('live', live ? '1' : '0'); paintLive(); };
document.addEventListener('click', e => { if (e.target.closest('#livebtn')) toggleLive(); });
// seven-segment clock: same <use> markup the server renders for readouts (glyph sprite lives in the layout)
const segClock = str => {
  let x = 0, uses = '';
  for (const ch of str) {
    if (ch === ':') { uses += `<use href="#sgcol" x="${x}" width="4" height="16"/>`; x += 4; }
    else { uses += `<use href="#sg${ch.charCodeAt(0).toString(16)}" x="${x}" width="11" height="16"/>`; x += 11; }
  }
  return `<svg class="seg" viewBox="0 0 ${x} 16" role="img" aria-label="${str}">${uses}</svg>`;
};
let lastClock = '';
const tick = () => {
  const c = $('#clk'); if (!c) return;
  const t = new Date().toLocaleTimeString('en-GB', { hour12: false });
  if (t !== lastClock) { lastClock = t; c.innerHTML = segClock(t); c.setAttribute('aria-label', t); }
};
paintLive(); tick(); markNav(); syncPhosphor(); renderPatches(); syncScope(); paintSetups(); syncTV();
setInterval(tick, 1000);
