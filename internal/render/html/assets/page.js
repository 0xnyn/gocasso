/*
 * The interactive page of gocasso, AGPL-3.0-only. Ported from
 * modules/templates/interactive.html of TerraVision 0.60.0 (AGPL-3.0-only),
 * with other data, keyed by the ids in gocasso's SVG.
 *
 * All text reaches the page through text nodes: no markup is made from data.
 */
(function () {
  'use strict';

  const data = JSON.parse(document.getElementById('ui-data').textContent);
  const $ = (id) => document.getElementById('ui-' + id);
  const own = (o, key) => (o && Object.prototype.hasOwnProperty.call(o, key) ? o[key] : undefined);

  // el makes an element; children are elements or text.
  function el(tag, props, ...children) {
    const e = document.createElement(tag);
    for (const [key, v] of Object.entries(props || {})) {
      if (key.startsWith('on')) e.addEventListener(key.slice(2), v);
      else if (key === 'class') e.className = v;
      else e.setAttribute(key, v);
    }
    e.append(...children);
    return e;
  }
  const svgEl = (tag) => document.createElementNS('http://www.w3.org/2000/svg', tag);

  // ---------------------------------------------------------------- the SVG

  const graph = $('graph');
  const svg = graph.querySelector('svg');
  const [, , pageW, pageH] = svg.getAttribute('viewBox').split(/\s+/).map(Number);
  svg.removeAttribute('viewBox');
  svg.removeAttribute('width');
  svg.removeAttribute('height');
  const layer = svgEl('g');
  layer.append(...Array.from(svg.childNodes).filter((n) => n.nodeName !== 'title'));
  svg.append(layer);

  // An element of the drawing, by the id of its data.
  const shape = (id) => document.getElementById(id);
  // Captions and labels are groups of their own: c1-title, e1-label.
  const itemOf = (target) => {
    const g = target.closest('.node, .cluster, .edge, .mark, .ui-mark');
    if (!g) return null;
    const id = g.dataset.item || g.id.replace(/-(title|label|mark)$/, '');
    return id !== 'cloud' && own(data.items, id) ? id : null;
  };

  // ---------------------------------------------------------- pan and zoom

  const still = window.matchMedia('(prefers-reduced-motion: reduce)');
  const zoom = d3.zoom().scaleExtent([0.02, 8]).on('zoom', (event) => {
    layer.setAttribute('transform', event.transform);
  });
  const view = d3.select(graph).call(zoom).on('dblclick.zoom', null);
  const smooth = (ms) => (still.matches ? view : view.transition().duration(ms));

  function fit(ms) {
    const w = graph.clientWidth, h = graph.clientHeight, margin = 24;
    if (!w || !h) return;
    const k = Math.min((w - 2 * margin) / pageW, (h - 2 * margin) / pageH);
    const t = d3.zoomIdentity.translate((w - pageW * k) / 2, (h - pageH * k) / 2).scale(k);
    (ms ? smooth(ms) : view).call(zoom.transform, t);
  }
  fit(0);
  $('in').addEventListener('click', () => smooth(200).call(zoom.scaleBy, 1.4));
  $('out').addEventListener('click', () => smooth(200).call(zoom.scaleBy, 1 / 1.4));
  $('fit').addEventListener('click', () => fit(400));

  // reveal moves an element into the part of the window that the panel leaves
  // free, unless it is there already.
  function reveal(id) {
    const r = shape(id).getBoundingClientRect(), box = graph.getBoundingClientRect();
    const right = Math.max(box.left + 200, box.right - $('panel').offsetWidth);
    const x = (r.left + r.right) / 2, y = (r.top + r.bottom) / 2;
    if (x > box.left && x < right && y > box.top && y < box.bottom) return;
    const k = d3.zoomTransform(graph).k;
    smooth(300).call(zoom.translateBy, ((box.left + right) / 2 - x) / k, ((box.top + box.bottom) / 2 - y) / k);
  }

  // ---------------------------------------------------- arrows that flow

  let trails = [], frame = 0, always = false, selected = null;

  function stopFlow() {
    cancelAnimationFrame(frame);
    frame = 0;
    trails.forEach((t) => t.line.remove());
    trails = [];
  }

  function startFlow(ids) {
    stopFlow();
    if (still.matches) return;
    ids.forEach((id) => {
      const g = shape(id), line = g && g.querySelector('polyline');
      const length = line ? line.getTotalLength() : 0;
      if (length < 10) return;
      // Two-way arrows flow in both directions.
      (data.items[id].both ? [1, -1] : [1]).forEach((direction) => {
        const trail = svgEl('polyline'), dash = Math.min(90, length / 4);
        trail.setAttribute('points', line.getAttribute('points'));
        trail.setAttribute('class', 'ui-trail');
        trail.setAttribute('stroke-dasharray', dash + ' ' + (length - dash));
        g.append(trail);
        trails.push({ line: trail, length, direction, at: Math.random() * length });
      });
    });
    let last = performance.now();
    const step = (now) => {
      const by = (now - last) * 0.45; // points of the drawing per millisecond
      last = now;
      trails.forEach((t) => {
        t.at = (t.at + by) % t.length;
        t.line.setAttribute('stroke-dashoffset', t.direction > 0 ? t.length - t.at : t.at);
      });
      frame = requestAnimationFrame(step);
    };
    if (trails.length) frame = requestAnimationFrame(step);
  }

  const edgeIDs = Object.keys(data.items).filter((id) => data.items[id].kind === 'edge');
  const edgesOf = (id) => (data.items[id].kind === 'edge' ? [id] : data.items[id].edges || []);
  const flow = () => (always ? startFlow(edgeIDs) : selected ? startFlow(edgesOf(selected)) : stopFlow());

  $('flow').addEventListener('click', () => {
    always = !always;
    $('flow').setAttribute('aria-pressed', always);
    flow();
  });

  function select(id) {
    document.querySelectorAll('.ui-selected, .ui-linked').forEach((e) => e.classList.remove('ui-selected', 'ui-linked'));
    selected = id;
    if (id) {
      shape(id).classList.add('ui-selected');
      edgesOf(id).forEach((e) => shape(e).classList.add('ui-linked'));
    }
    flow();
  }

  // ------------------------------------------------------------ the panel

  const panel = $('panel'), body = $('body');
  let lastFocus = null;

  // openPanel shows tabs, a list of [name, function that returns content].
  function openPanel(title, address, instance, tabs, related) {
    $('title').textContent = title;
    $('address').textContent = address;
    $('instance').textContent = instance;
    $('instance').hidden = !instance;
    const buttons = tabs.map(([name, content]) => el('button', {
      type: 'button', role: 'tab',
      onclick(event) {
        buttons.forEach((b) => b.setAttribute('aria-selected', b === event.currentTarget));
        body.replaceChildren(...content());
        body.scrollTop = 0;
      },
    }, name));
    $('tabs').replaceChildren(...buttons);
    $('tabs').hidden = tabs.length < 2;
    buttons[0].click();
    $('related').replaceChildren(...related);
    $('related').hidden = related.length === 0;
    if (panel.inert) lastFocus = document.activeElement;
    panel.inert = false;
    panel.classList.add('ui-open');
  }

  function closePanel() {
    if (!panel.inert) {
      const inside = panel.contains(document.activeElement);
      panel.classList.remove('ui-open');
      panel.inert = true;
      if (inside && lastFocus) lastFocus.focus();
    }
    select(null);
  }
  $('close').addEventListener('click', closePanel);

  const nameOf = (item) => item.label || item.name || '';

  function openItem(id) {
    const item = data.items[id], sources = item.sources || [];
    select(id);
    const tabs = [[data.planned ? 'Plan attributes' : 'Attributes', () => planTab(item)]];
    if (item.attrs && data.planned) tabs.push(['Enriched', () => attributes(item.attrs)]);
    overlayTabs(sources, tabs);
    let instance = '';
    if (item.instance) {
      instance = 'Copy ' + item.instance.number + ' of ' + item.instance.total +
        (item.instance.drawnOnly ? ' (in the diagram only)' : '');
    }
    const title = item.kind === 'edge' ? (item.name ? nameOf(item) : 'Connection') : nameOf(item) + (item.inferred ? ' (inferred)' : '');
    openPanel(title, item.name || '', instance, tabs, relatedTo(id, sources));
    reveal(id);
  }

  function planTab(item) {
    const out = [];
    if (item.kind === 'edge') {
      out.push(el('p', {}, [
        nameOf(data.items[item.from]), item.both ? ' \u2194 ' : ' \u2192 ', nameOf(data.items[item.to]),
        item.text ? ': ' + item.text : '', item.unit ? ' (declared dependency between units)' : item.dashed ? ' (permission)' : '',
        item.count > 1 ? ' (' + item.count + ' arrows)' : '',
      ].join('')));
    }
    if (item.steps) out.push(el('p', {}, 'Flow steps: ' + item.steps.join(', ')));
    if (item.inferred) out.push(el('p', {}, item.inferred + '.'));
    if (item.note) out.push(el('p', {}, item.note));
    if (item.missing) return out;
    const sources = item.sources || [];
    if (!item.inferred && !sources.length && (item.kind !== 'edge' || item.name)) {
      out.push(el('p', {}, data.planned
        ? 'This is not a resource in the Terraform code; it was added to explain the diagram.'
        : 'There are no Terraform attributes for this.'));
    }
    if (!data.planned) {
      if (item.attrs) out.push(...attributes(item.attrs));
      else if (sources.length) out.push(el('p', {}, 'The diagram was made from a graph file, which has names and arrows but no attributes.'));
      return out;
    }
    if (sources.length > 1) out.push(el('p', {}, 'Stands for ' + sources.length + ' resources.'));
    sources.forEach((address) => {
      if (sources.length > 1 || address !== item.name) out.push(el('h3', {}, address));
      out.push(...attributes(data.resources[address].attrs));
    });
    return out;
  }

  // openResource shows a resource that may not be drawn.
  function openResource(address) {
    const r = own(data.resources, address);
    if (r && r.items) {
      openItem(r.items[0]);
      return;
    }
    select(null);
    const tabs = [['Plan attributes', () => {
      if (!r) return [el('p', {}, 'This resource is not in the Terraform code of the diagram.')];
      const note = r.into ? 'Not drawn on its own; it belongs to ' + r.into + '.' : 'Not drawn in the diagram.';
      return [el('p', {}, note), ...attributes(r.attrs)];
    }]];
    overlayTabs([address], tabs);
    openPanel(address.replace(/^(module\.[^.[]+(\[[^\]]*\])?\.)+/, ''), address, '', tabs, relatedTo(null, [address]));
  }

  function overlayTabs(addresses, tabs) {
    data.overlays.forEach((o) => {
      const facts = addresses.flatMap((a) => (own(o.facts, a) || own(o.unknown, a) ? [[a, own(o.facts, a) || o.unknown[a]]] : []));
      if (!facts.length) return;
      const marks = facts.flatMap(([, rows]) => rows).filter((r) => r.severity);
      tabs.push([marks.length ? o.title + ' (' + marks.length + ')' : o.title, () => facts.flatMap(([a, rows]) =>
        (addresses.length > 1 ? [el('h3', {}, a)] : []).concat(factRows(rows)))]);
    });
  }

  function factRows(rows) {
    const plain = rows.filter((r) => !r.severity), out = rows.filter((r) => r.severity).map((r) => finding(r));
    if (plain.length) {
      const attrs = {};
      plain.forEach((r) => { attrs[r.label] = r.text !== undefined ? r.text : r.value; });
      out.push(...attributes(attrs));
    }
    return out;
  }

  function finding(row, address) {
    const e = el('div', { class: 'ui-finding ui-' + row.severity.toLowerCase() }, el('b', {}, row.severity), row.label + ' ' + (row.text || ''));
    if (/^https:\/\//.test(row.link || '')) {
      e.append(' ', el('a', { href: row.link, target: '_blank', rel: 'noopener noreferrer' }, 'details'));
    }
    if (row.where) e.append(el('div', {}, row.where));
    if (address) e.append(el('div', {}, link(address, () => openResource(address))));
    return e;
  }

  // ------------------------------------------------------------ attributes

  const COMPUTED = 'Computed (known after apply)';
  const isEmpty = (v) => v === COMPUTED || v === null || v === undefined || v === '' ||
    (typeof v === 'object' && Object.keys(v).length === 0);

  function attributes(attrs) {
    const keys = Object.keys(attrs || {}).sort();
    if (!keys.length) return [el('p', {}, 'No attributes are known.')];
    const row = (key) => {
      const v = attrs[key];
      const text = typeof v === 'object' && v !== null ? JSON.stringify(v, null, 2) : String(v);
      const cell = el('td', {}, el('pre', isEmpty(v) || v === data.placeholder ? { class: 'ui-quiet' } : {}, text === '' ? '""' : text));
      if (!isEmpty(v) && v !== data.placeholder) {
        cell.append(el('div', { class: 'ui-actions' },
          el('button', { type: 'button', 'aria-label': 'Copy ' + key, onclick: (event) => copy(text, event.currentTarget) }, 'Copy'),
          el('button', { type: 'button', 'aria-label': 'Expand ' + key, onclick: () => expand(key, text) }, 'Expand')));
      }
      return el('tr', {}, el('th', { scope: 'row' }, key), cell);
    };
    const full = keys.filter((k) => !isEmpty(attrs[k])), empty = keys.filter((k) => isEmpty(attrs[k]));
    const table = el('table', { class: 'ui-attrs' }, ...full.map(row));
    if (!empty.length) return [table];
    const rest = empty.map(row);
    const what = empty.length + ' empty or computed field' + (empty.length > 1 ? 's' : '');
    let shown = false;
    const more = el('button', {
      type: 'button', class: 'ui-more', 'aria-expanded': 'false',
      onclick() {
        shown = !shown;
        rest.forEach((r) => (shown ? table.append(r) : r.remove()));
        more.setAttribute('aria-expanded', shown);
        more.textContent = (shown ? 'Hide ' : 'Show ') + what;
      },
    }, 'Show ' + what);
    return [table, more];
  }

  function copy(text, button) {
    const before = button.textContent;
    const done = (ok) => {
      button.textContent = ok ? 'Copied' : 'Not copied';
      setTimeout(() => { button.textContent = before; }, 1500);
    };
    const fallback = () => {
      // The clipboard API may be missing in a page opened from a file.
      const area = el('textarea', { readonly: '' });
      area.value = text;
      // In the dialog, if it is open: nothing else can have the focus then.
      (button.closest('dialog') || document.body).append(area);
      area.select();
      const ok = document.execCommand('copy');
      area.remove();
      button.focus();
      done(ok);
    };
    if (navigator.clipboard) navigator.clipboard.writeText(text).then(() => done(true), fallback);
    else fallback();
  }

  const dialog = $('expand');
  function expand(key, text) {
    $('expand-title').textContent = key;
    $('expand-text').textContent = text;
    dialog.showModal();
  }
  $('expand-close').addEventListener('click', () => dialog.close());
  $('expand-copy').addEventListener('click', (event) => copy($('expand-text').textContent, event.currentTarget));
  dialog.addEventListener('click', (event) => { if (event.target === dialog) dialog.close(); });

  // ----------------------------------------------------- related resources

  const link = (text, onclick, kind) => el('button', { type: 'button', class: 'ui-link' + (kind ? ' ' + kind : ''), onclick }, text);

  // Resources of one module are related if their types start alike, such as
  // aws_route_table and aws_route_table_association, or they share a node.
  function siblings(addresses) {
    const mine = addresses.map((a) => own(data.resources, a)).filter(Boolean);
    return Object.keys(data.resources).filter((a) => {
      const r = data.resources[a];
      return !addresses.includes(a) && mine.some((m) => m.module === r.module &&
        (m.type.startsWith(r.type) || r.type.startsWith(m.type) || (m.into && m.into === r.into)));
    });
  }

  function relatedTo(id, addresses) {
    const out = [];
    const list = (title, links) => {
      if (links.length) out.push(el('h3', {}, title), ...links);
    };
    const items = (ids) => (ids || []).map((i) => link(nameOf(data.items[i]) || i, () => openItem(i), 'ui-connected'));
    if (id) {
      const item = data.items[id];
      list('Connected', items(item.kind === 'edge' ? [item.from, item.to] : item.links));
      if (item.parent && item.parent !== 'cloud') list('Inside', items([item.parent]));
      list('Contains', items(item.children));
    }
    list('Related resources', siblings(addresses).map((a) => link(a, () => openResource(a))));
    return out;
  }

  // ------------------------------------------------------------- overlays

  const RANK = { CRITICAL: 5, HIGH: 4, MEDIUM: 3, LOW: 2, UNRATED: 1 };
  const COLOR = { CRITICAL: '#a61d24', HIGH: '#d4380d', MEDIUM: '#faad14', LOW: '#52c41a', UNRATED: '#5b6b7c' };
  const INK = { MEDIUM: '#1f1f1f', LOW: '#1f1f1f' };

  function openOverlay(o) {
    select(null);
    if (o.marks) showSigns(o);
    const out = [];
    const note = (title, entries, content) => {
      if (entries.length) out.push(el('h3', {}, title + ' (' + entries.length + ')'), ...entries.map(content));
    };
    const all = Object.entries(o.facts).concat(Object.entries(o.unknown)).flatMap(([a, rows]) => rows.map((r) => [r, a]));
    const found = all.concat(o.loose.map((r) => [r, null])).filter(([r]) => r.severity);
    found.sort(([a], [b]) => (RANK[b.severity] || 0) - (RANK[a.severity] || 0));
    out.push(...found.map(([r, a]) => finding(r, a)));
    const go = (a) => link(a, () => openResource(a));
    // Overlays with marks say themselves what the diagram leaves out.
    const absent = o.notDrawn || [], known = new Set(absent.map((n) => n.address));
    if (!found.length) {
      note('In the diagram', Object.keys(o.facts).filter((a) => data.resources[a].items), go);
    }
    note('In the code, but not here', o.missing, go);
    note('Not in the code', Object.keys(o.unknown).filter((a) => !known.has(a)), go);
    if (absent.length) {
      out.push(el('h3', {}, 'Not on the diagram (' + absent.length + ')'));
      absent.forEach((n) => out.push(link(n.note ? n.address + ' (' + n.note + ')' : n.address, () => openResource(n.address))));
    }
    note('In the code, but not drawn', Object.keys(o.facts).filter((a) => !data.resources[a].items && !known.has(a)), go);
    if (!out.length) out.push(el('p', {}, 'Nothing was found.'));
    openPanel(o.title, 'From ' + o.source, '', [[o.title, () => out]], []);
  }

  const overlayButtons = data.overlays.map((o) => el('button', {
    type: 'button', class: o.alerts ? 'ui-alert' : '', onclick: () => openOverlay(o),
  }, o.alerts ? o.title + ' (' + o.alerts + ')' : o.title));
  $('overlays').append(...overlayButtons);

  // The signs of one overlay at a time, such as + for what a plan creates. The
  // places are in the data; the page only draws them.
  const signs = svgEl('g');
  layer.append(signs);
  const set = (e, attrs) => { Object.entries(attrs).forEach(([k, v]) => e.setAttribute(k, v)); return e; };

  function showSigns(o) {
    signs.replaceChildren();
    data.overlays.forEach((other, i) => {
      if (other.marks) overlayButtons[i].setAttribute('aria-pressed', other === o);
    });
    $('legend').hidden = !o;
    if (!o) return;
    Object.entries(o.marks).forEach(([id, m]) => {
      const g = svgEl('g'), title = svgEl('title'), box = svgEl('rect'), text = svgEl('text');
      g.setAttribute('class', 'ui-mark');
      g.dataset.item = id;
      title.textContent = m.title;
      set(box, { x: m.x + 1, y: m.y + 1, width: m.w - 2, height: m.h - 2, rx: m.h / 2 - 1, fill: m.fill });
      set(text, { x: m.x + m.w / 2, y: m.y + m.h / 2 + m.size * 0.3465, 'font-size': m.size, fill: m.ink });
      text.textContent = m.text;
      g.append(title, box, text);
      signs.append(g);
    });
    const count = (o.notDrawn || []).length;
    $('legend').replaceChildren(
      el('h2', {}, o.title),
      ...(o.legend || []).map((e) => {
        const key = set(svgEl('svg'), { width: 26, height: 20, viewBox: '0 0 26 20', 'aria-hidden': 'true' });
        const text = set(svgEl('text'), { x: 13, y: 15, 'text-anchor': 'middle', fill: e.ink });
        text.textContent = e.text;
        key.append(set(svgEl('rect'), { width: 26, height: 20, rx: 10, fill: e.fill }), text);
        return el('div', {}, key, e.meaning);
      }),
      ...(o.legend && o.legend.length ? [] : [el('div', {}, 'Nothing to show on the diagram.')]),
      ...(count ? [el('div', {}, count + ' more not on the diagram; see the ' + o.title + ' tab')] : []),
      el('button', { type: 'button', onclick: () => showSigns(null) }, 'Hide'));
  }
  showSigns(data.overlays.find((o) => o.marks) || null);

  // The number of findings is at the top right corner of its element, where no
  // sign is.
  const marks = svgEl('g');
  layer.append(marks);
  Object.keys(data.items).forEach((id) => {
    const badge = data.items[id].badge;
    if (!badge) return;
    const target = shape(id);
    let x, y;
    if (data.items[id].kind === 'edge') {
      const line = target.querySelector('polyline');
      ({ x, y } = line.getPointAtLength(line.getTotalLength() / 2));
    } else {
      const box = target.getBBox();
      x = box.x + box.width - 8;
      y = box.y + 8;
    }
    const mark = svgEl('g'), dot = svgEl('circle'), text = svgEl('text'), title = svgEl('title');
    mark.setAttribute('class', 'ui-mark');
    mark.dataset.item = id;
    dot.setAttribute('cx', x);
    dot.setAttribute('cy', y);
    dot.setAttribute('r', badge.count > 99 ? 34 : 26);
    dot.setAttribute('fill', COLOR[badge.severity] || COLOR.UNRATED);
    text.setAttribute('x', x);
    text.setAttribute('y', y + 10);
    text.setAttribute('fill', INK[badge.severity] || '#fff');
    text.textContent = badge.count;
    title.textContent = badge.count + ' finding' + (badge.count > 1 ? 's' : '') + ', worst ' + badge.severity;
    mark.append(title, dot, text);
    marks.append(mark);
  });

  // ------------------------------------------------------ mouse, keyboard

  edgeIDs.forEach((id) => {
    const line = shape(id).querySelector('polyline');
    if (!line) return;
    const hit = svgEl('polyline'); // a thin line is hard to click
    hit.setAttribute('points', line.getAttribute('points'));
    hit.setAttribute('class', 'ui-hit');
    line.parentNode.append(hit);
  });
  Object.keys(data.items).forEach((id) => {
    if (id === 'cloud') return;
    const g = shape(id), item = data.items[id];
    g.setAttribute('tabindex', '0');
    g.setAttribute('role', 'button');
    g.setAttribute('aria-label', item.kind === 'edge' ? 'From ' + nameOf(data.items[item.from]) + ' to ' + nameOf(data.items[item.to]) : nameOf(item));
  });
  svg.addEventListener('click', (event) => {
    const id = itemOf(event.target);
    if (id) openItem(id);
    else closePanel();
  });
  svg.addEventListener('keydown', (event) => {
    const id = event.key === 'Enter' || event.key === ' ' ? itemOf(event.target) : null;
    if (!id) return;
    event.preventDefault();
    openItem(id);
  });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !dialog.open && !event.defaultPrevented) closePanel();
  });

  // --------------------------------------------------------------- search

  const query = $('query'), results = $('results');
  const entries = Object.keys(data.items).filter((id) => data.items[id].name)
    .map((id) => {
      const item = data.items[id];
      return { text: item.name, note: nameOf(item), find: [item.name, nameOf(item), ...(item.sources || [])], open: () => openItem(id) };
    })
    .concat(Object.keys(data.resources).filter((a) => !data.resources[a].items)
      .map((a) => ({ text: a, note: 'not drawn', find: [a], open: () => openResource(a) })));
  let hits = [], at = -1;

  function closeResults() {
    results.hidden = true;
    query.setAttribute('aria-expanded', 'false');
    query.removeAttribute('aria-activedescendant');
    hits = [];
    at = -1;
  }
  function choose(hit) {
    query.value = '';
    closeResults();
    hit.open();
  }
  function mark(i) {
    at = i;
    Array.from(results.children).forEach((e, k) => e.setAttribute('aria-selected', k === i));
    if (i >= 0) {
      results.children[i].scrollIntoView({ block: 'nearest' });
      query.setAttribute('aria-activedescendant', results.children[i].id);
    }
  }
  query.addEventListener('input', () => {
    const words = query.value.toLowerCase().split(/\s+/).filter(Boolean);
    closeResults();
    if (words.join('').length < 2) return;
    hits = entries.filter((e) => {
      const text = e.find.join('\n').toLowerCase();
      return words.every((w) => text.includes(w));
    }).slice(0, 30);
    results.replaceChildren(...hits.map((hit, i) => el('div', {
      id: 'ui-hit-' + i, role: 'option', 'aria-selected': 'false', onclick: () => choose(hit),
    }, hit.text, el('small', {}, hit.note))));
    if (!hits.length) results.replaceChildren(el('div', { role: 'option', 'aria-disabled': 'true' }, 'Nothing found'));
    results.hidden = false;
    query.setAttribute('aria-expanded', 'true');
  });
  query.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') {
      event.preventDefault();
      query.value = '';
      closeResults();
    } else if (event.key === 'Enter' && hits.length) {
      choose(hits[Math.max(at, 0)]);
    } else if ((event.key === 'ArrowDown' || event.key === 'ArrowUp') && hits.length) {
      event.preventDefault();
      mark((at + (event.key === 'ArrowDown' ? 1 : hits.length - (at < 0 ? 0 : 1))) % hits.length);
    }
  });
  document.addEventListener('click', (event) => {
    if (!$('search').contains(event.target)) closeResults();
  });

  document.documentElement.dataset.ready = 'true';
}());
