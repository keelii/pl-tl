/* 总览页：横向多泳道时间线
   - 数据源 data/index.json（由 tools/build-index.mjs 生成）
   - 交互：滚轮缩放（以光标为中心）、拖拽平移、圆点悬停提示、点击进入详情 */
'use strict';

(function () {

  /* ---------- 常量 ---------- */
  var SVGNS = 'http://www.w3.org/2000/svg';

  var LABEL_W = 132;                                  // 左侧语言名区宽度
  var PAD = { top: 34, right: 36, bottom: 22, left: 18 };
  var LANE_H = 46;                                    // 单条泳道高度
  var DOT_R = 5.5;                                    // 版本圆点半径
  var PEOPLE_DY = 11.5;                               // 创始人纪念点在泳道线下方的偏移
  var MIN_SPAN = 0.6;                                 // 最小可视跨度（年，约 7 个月）
  var RANGE_PAD = 3;                                  // 数据范围外的缓冲（年）
  var CLICK_SLOP = 5;                                 // 拖拽多少像素内仍算点击
  var CAN_HOVER = window.matchMedia('(hover: hover)').matches;   // 桌面有 hover，触屏没有

  /* ---------- DOM ---------- */
  var svg = document.getElementById('timeline');
  var wrap = document.getElementById('timeline-wrap');
  var tooltip = document.getElementById('tooltip');
  var chipsEl = document.getElementById('chips');
  var searchEl = document.getElementById('search');
  var statLangsEl = document.getElementById('stat-langs');
  var statRelEl = document.getElementById('stat-releases');

  // UI 文案由 SSG 以 data-* 属性注入（wrap 上），语言数据由 #pl-data 注入
  var UI = wrap.dataset;

  // 筛选 chips：由 SSG 渲染（顺序与文案随 locale 固定），此处只维护 active 态
  var activeCategory = (function () {
    var el = chipsEl.querySelector('.chip.active');
    return el ? el.textContent : '';
  })();

  /* ---------- 状态 ---------- */
  var langs = [];                 // 全部语言
  var visible = [];               // 过滤后的语言
  var view = null;                // 当前可视范围 { start, end }（十进制年）
  var range = { min: Infinity, max: -Infinity };        // 可视边界：版本 + 创始人生卒点（允许平移缩放到）
  var releaseRange = { min: Infinity, max: -Infinity }; // 仅版本发布：默认视图聚焦于此
  var searchTerm = '';
  var drag = null;                // 拖拽状态
  var dragMovedPx = 0;
  var resizeTimer = 0;

  /* ---------- 工具 ---------- */
  function el(name, attrs, parent) {
    var node = document.createElementNS(SVGNS, name);
    for (var k in attrs) node.setAttribute(k, attrs[k]);
    if (parent) parent.appendChild(node);
    return node;
  }

  function parseYear(dateStr) {
    var parts = dateStr.split('-');
    var y = Number(parts[0]);
    var m = parts.length > 1 ? Number(parts[1]) : 1;
    var d = parts.length > 2 ? Number(parts[2]) : 1;
    return y + (m - 1) / 12 + (d - 1) / 365.25;
  }

  function esc(s) {
    return String(s).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }

  function plotW() {
    return Math.max(wrap.clientWidth - LABEL_W - PAD.left - PAD.right, 50);
  }

  /* ---------- 坐标换算 ---------- */
  function yearToX(year, W) {
    return LABEL_W + PAD.left + (year - view.start) / (view.end - view.start) * plotW();
  }
  function xToYear(x) {
    return view.start + (x - LABEL_W - PAD.left) / plotW() * (view.end - view.start);
  }

  /* ---------- 刻度 ---------- */
  function computeTicks() {
    var span = view.end - view.start;
    var step, mode;
    if (span > 1.4)       { step = 1;       mode = 'year'; }     // 按年刻度（标签放不下时自动隔年显示）
    else if (span > 0.7)  { step = 0.25;    mode = 'quarter'; }
    else                 { step = 1 / 12; mode = 'month'; }

    var ticks = [];
    var first = Math.ceil(view.start / step - 1e-9);
    var last = Math.floor(view.end / step + 1e-9);
    for (var i = first; i <= last; i++) {
      var t = i * step;
      var y = Math.floor(t + 1e-9);
      var label;
      if (mode === 'year') {
        label = String(y);
      } else {
        var m = Math.round((t - y) * 12) + 1;
        label = (mode === 'half' && m === 1) ? String(y) : y + '-' + String(m).padStart(2, '0');
      }
      ticks.push({ t: t, label: label });
    }
    return ticks;
  }

  /* ---------- 渲染 ---------- */
  function render() {
    var W = Math.max(wrap.clientWidth, 320);
    var H = PAD.top + visible.length * LANE_H + PAD.bottom;
    if (!visible.length) H = Math.max(H, 140);   // 空状态预留显示空间
    // 清除 SSG 首屏的 viewBox/自适应样式：JS 按实际像素接管坐标系统
    svg.removeAttribute('viewBox');
    svg.removeAttribute('preserveAspectRatio');
    svg.removeAttribute('style');
    svg.setAttribute('width', W);
    svg.setAttribute('height', H);
    svg.replaceChildren();

    var plotLeft = LABEL_W + PAD.left;
    var plotRight = W - PAD.right;

    // 时间轴刻度与网格：按年画线，标签在放不下时自动稀疏
    var lastLabelX = -Infinity;
    computeTicks().forEach(function (tick) {
      var x = yearToX(tick.t, W);
      if (x < plotLeft - 0.5 || x > plotRight + 0.5) return;
      el('line', { x1: x, y1: PAD.top - 10, x2: x, y2: H - PAD.bottom, class: 'grid' }, svg);
      // 标签避让：整 10 年优先保留，其余年份与前一标签距离不足则省略
      var isDecade = tick.t % 10 === 0;
      if (!isDecade && x - lastLabelX < 32) return;
      if (isDecade && x - lastLabelX < 26) return;
      lastLabelX = x;
      var label = el('text', { x: x, y: 19, class: 'axis-label', 'text-anchor': 'middle' }, svg);
      label.textContent = tick.label;
    });

    // 泳道
    visible.forEach(function (lang, i) {
      var cy = PAD.top + i * LANE_H + LANE_H / 2;
      var g = el('g', { class: 'lane' }, svg);

      if (i > 0) {
        el('line', { x1: LABEL_W, y1: cy - LANE_H / 2, x2: plotRight, y2: cy - LANE_H / 2, class: 'lane-sep' }, g);
      }

      // 基线（虚线）
      el('line', { x1: plotLeft, y1: cy, x2: plotRight, y2: cy, class: 'lane-base' }, g);

      // 左侧语言名（真实 <a> 链接，利于 SEO 与无障碍）
      var anchor = el('a', { href: 'language/' + encodeURIComponent(lang.id) + '/' }, g);
      var labelG = el('g', { class: 'lane-label' }, anchor);
      el('circle', { cx: 16, cy: cy, r: 5, fill: lang.color }, labelG);
      var text = el('text', { x: 30, y: cy + 4 }, labelG);
      text.textContent = lang.name;
      labelG.addEventListener('click', function (e) {
        e.preventDefault();   // 拖拽后的误触不跳转，正常点击由 <a> 处理
        if (dragMovedPx < CLICK_SLOP) go(lang.id, null);
      });

      // 版本圆点 + 版本号标签（与相邻标签重叠时自动省略）
      var lastLabelRight = plotLeft - 4;
      lang.releases.forEach(function (rel) {
        var x = yearToX(parseYear(rel.date), W);
        if (x < plotLeft - DOT_R || x > plotRight + DOT_R) return;
        var dot = el('circle', { cx: x, cy: cy, r: DOT_R, fill: lang.color, class: 'dot', tabindex: 0 }, g);
        dot.addEventListener('pointerenter', function (ev) { showTip(lang, rel, ev.target); });
        dot.addEventListener('pointerleave', function () { if (!tooltip.contains(document.activeElement)) hideTip(); });
        // 桌面：hover 已可预览 tooltip，点击直达详情；触屏：点击先展示 tooltip，链接再跳转
        dot.addEventListener('click', function () {
          if (dragMovedPx >= CLICK_SLOP) return;
          if (CAN_HOVER) go(lang.id, rel.version);
          else showTip(lang, rel, dot);
        });
        dot.addEventListener('keydown', function (e) {
          if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); go(lang.id, rel.version); }
        });

        // 版本号 + 特性关键词：估算文字宽度，仅在放得下时显示（tag 用淡色小字）
        var tagText = rel.tag || '';
        var half = (rel.version.length * 5.6 + (tagText ? (tagText.length * 6 + 6) : 0)) / 2 + DOT_R;
        if (x - half > lastLabelRight + 4 && x + half < plotRight - 4) {
          lastLabelRight = x + half;
          var vt = el('text', { x: x, y: cy - DOT_R - 3.5, class: 'version-label', 'text-anchor': 'middle' }, g);
          var tspan = el('tspan', {}, vt);
          tspan.textContent = rel.version;
          if (tagText) {
            var tt2 = el('tspan', { class: 'version-tag', dx: 4 }, vt);
            tt2.textContent = tagText;
          }
        }
      });

      // 创始人纪念点：诞生 ◇ / 逝世 †（泳道线下方，与版本圆点错开）
      (lang.people || []).forEach(function (person) {
        drawPersonMark(lang, person, 'born', person.born, cy + PEOPLE_DY, W, g);
        drawPersonMark(lang, person, 'died', person.died, cy + PEOPLE_DY, W, g);
      });

      // 起源事件 ✦：首发之前的故事（置于泳道线上方，与版本圆点错开）
      (lang.origins || []).forEach(function (o) {
        drawOriginMark(lang, o, cy - PEOPLE_DY, W, g);
      });
    });

    if (!visible.length) {
      var empty = el('text', { x: W / 2, y: Math.max(H / 2, 60), class: 'empty', 'text-anchor': 'middle' }, svg);
      empty.textContent = UI.uiNomatch;
    }
  }

  function go(langId, version) {
    var url = 'language/' + encodeURIComponent(langId) + '/';
    if (version) url += '#v' + encodeURIComponent(version);
    location.href = url;
  }

  /* ---------- Tooltip ---------- */
  var activeLink = null;   // 当前 tooltip 内的跳转链接（点它才跳转）

  function positionTip(node) {
    var rect = node.getBoundingClientRect();
    var wrapRect = wrap.getBoundingClientRect();
    var tw = tooltip.offsetWidth;
    var th = tooltip.offsetHeight;
    var x = rect.left - wrapRect.left + rect.width / 2 - tw / 2;
    x = Math.max(8, Math.min(x, wrapRect.width - tw - 8));
    var y = rect.top - wrapRect.top - th - 10;
    if (y < 4) y = rect.bottom - wrapRect.top + 10;
    tooltip.style.transform = 'translate(' + x + 'px,' + y + 'px)';
  }

  function showTip(lang, rel, node) {
    activeLink = 'language/' + encodeURIComponent(lang.id) +
      '/#v' + encodeURIComponent(rel.version);
    tooltip.innerHTML =
      '<strong>' + esc(lang.name) + ' ' + esc(rel.version) + '</strong>' +
      '<span class="tooltip-date">' + esc(rel.date) + (rel.tag ? ' · ' + esc(rel.tag) : '') + '</span>' +
      (activeLink ? '<a class="tooltip-link" href="' + esc(activeLink) + '">' + esc(UI.uiView) + '</a>' : '');
    tooltip.classList.add('show');
    positionTip(node);
  }

  function showPersonTip(lang, person, kind, node) {
    var detail;
    if (kind === 'born') {
      detail = UI.uiBorn + ' ' + person.born;
    } else {
      detail = UI.uiDied + ' ' + person.died;
      if (person.born) {
        var age = Number(String(person.died).slice(0, 4)) - Number(String(person.born).slice(0, 4));
        if (!isNaN(age) && age >= 0) detail += ' · ' + UI.uiAge + ' ' + age;
      }
    }
    activeLink = null;
    tooltip.innerHTML =
      '<strong>' + esc(person.name) + '</strong>' +
      '<span class="tooltip-date">' + esc(lang.name) + ' ' + esc(UI.uiCreator) + ' · ' + detail + '</span>';
    tooltip.classList.add('show');
    positionTip(node);
  }

  function hideTip() {
    tooltip.classList.remove('show');
    activeLink = null;
  }

  /* ---------- 起源事件点 ✦ ---------- */
  function drawOriginMark(lang, origin, y, W, parent) {
    var x = yearToX(parseYear(origin.date), W);
    if (x < LABEL_W + PAD.left - 8 || x > W - PAD.right + 8) return;
    // 小星形：五角外接/内接圆交替的十个顶点
    var r1 = 5.2, r2 = 2.2, pts = [];
    for (var i = 0; i < 10; i++) {
      var r = i % 2 === 0 ? r1 : r2;
      var a = -Math.PI / 2 + i * Math.PI / 5;
      pts.push((x + r * Math.cos(a)).toFixed(2) + ',' + (y + r * Math.sin(a)).toFixed(2));
    }
    var node = el('path', {
      d: 'M ' + pts.join(' L ') + ' Z',
      class: 'person-mark origin-mark',
      fill: lang.color,
      stroke: 'var(--card)',
      'stroke-width': 1,
    }, parent);
    node.addEventListener('pointerenter', function (ev) {
      tooltip.innerHTML =
        '<strong>' + esc(lang.name) + ' · ' + esc(UI.uiOrigin) + ' ✦</strong>' +
        '<span class="tooltip-date">' + esc(origin.date) + '</span>' +
        '<span class="tooltip-story">' + esc(origin.text) + '</span>';
      activeLink = null;
      tooltip.classList.add('show');
      positionTip(ev.target);
    });
    node.addEventListener('pointerleave', function () { if (!tooltip.contains(document.activeElement)) hideTip(); });
    node.addEventListener('click', function () {
      if (dragMovedPx >= CLICK_SLOP) return;
      tooltip.innerHTML =
        '<strong>' + esc(lang.name) + ' · ' + esc(UI.uiOrigin) + ' ✦</strong>' +
        '<span class="tooltip-date">' + esc(origin.date) + '</span>' +
        '<span class="tooltip-story">' + esc(origin.text) + '</span>';
      activeLink = null;
      tooltip.classList.add('show');
      positionTip(node);
    });
  }

  /* ---------- 创始人纪念点 ---------- */
  function drawPersonMark(lang, person, kind, dateStr, y, W, parent) {
    if (!dateStr) return;
    var x = yearToX(parseYear(dateStr), W);
    if (x < LABEL_W + PAD.left - 8 || x > W - PAD.right + 8) return;
    var node;
    var s = 4.6;   // 菱形：诞生空心 ◇，逝世实心 ◆
    node = el('path', {
      d: 'M ' + x + ' ' + (y - s) + ' L ' + (x + s) + ' ' + y +
         ' L ' + x + ' ' + (y + s) + ' L ' + (x - s) + ' ' + y + ' Z',
      class: 'person-mark' + (kind === 'died' ? ' person-died' : ''),
      fill: kind === 'died' ? lang.color : 'var(--card)',
      stroke: lang.color,
      'stroke-width': 1.8,
    }, parent);
    node.addEventListener('pointerenter', function (ev) { showPersonTip(lang, person, kind, ev.target); });
    node.addEventListener('pointerleave', function () { if (!tooltip.contains(document.activeElement)) hideTip(); });
    node.addEventListener('click', function () {
      if (dragMovedPx < CLICK_SLOP) showPersonTip(lang, person, kind, node);
    });
  }

  /* ---------- 缩放与平移 ---------- */
  function clampView() {
    var lo = range.min - RANGE_PAD;
    var hi = range.max + RANGE_PAD;
    if (view.start < lo) { view.end += lo - view.start; view.start = lo; }
    if (view.end > hi) { view.start -= view.end - hi; view.end = hi; }
    if (view.start < lo) view.start = lo;
    if (view.end - view.start < MIN_SPAN) view.end = view.start + MIN_SPAN;
  }

  function maxSpan() {
    return (range.max + RANGE_PAD) - (range.min - RANGE_PAD);
  }

  function zoomAt(year, factor) {
    var span = Math.min(Math.max((view.end - view.start) * factor, MIN_SPAN), maxSpan());
    var ratio = (year - view.start) / (view.end - view.start);
    view.start = year - ratio * span;
    view.end = view.start + span;
    clampView();
    render();
  }

  wrap.addEventListener('wheel', function (e) {
    // 仅按住 Meta（⌘/Win）时缩放；普通滚轮放行给页面滚动
    if (!e.metaKey) return;
    e.preventDefault();
    var delta = e.deltaY * (e.deltaMode === 1 ? 33 : 1);
    zoomAt(xToYear(e.clientX - svg.getBoundingClientRect().left), Math.pow(1.0016, delta));
  }, { passive: false });

  document.getElementById('zoom-in').addEventListener('click', function () {
    zoomAt((view.start + view.end) / 2, 1 / 1.4);
  });
  document.getElementById('zoom-out').addEventListener('click', function () {
    zoomAt((view.start + view.end) / 2, 1.4);
  });
  document.getElementById('zoom-reset').addEventListener('click', fitAll);

  function fitAll() {
    // 默认视图聚焦版本发布时间线；创始人生卒点通过缩小/平移可见
    var pad = Math.max((releaseRange.max - releaseRange.min) * 0.02, 0.5);
    view = { start: releaseRange.min - pad, end: releaseRange.max + pad };
    render();
  }

  // 拖拽平移（窗口级监听，保证拖出画布仍然有效；不影响圆点的 click）
  svg.addEventListener('pointerdown', function (e) {
    if (e.button !== 0) return;
    e.preventDefault();
    drag = { x: e.clientX, start: view.start, end: view.end };
    dragMovedPx = 0;
    svg.classList.add('dragging');
    window.addEventListener('pointermove', onDragMove);
    window.addEventListener('pointerup', onDragEnd);
    window.addEventListener('pointercancel', onDragEnd);
  });

  function onDragMove(e) {
    if (!drag) return;
    var dx = e.clientX - drag.x;
    dragMovedPx = Math.max(dragMovedPx, Math.abs(dx));
    if (dragMovedPx >= CLICK_SLOP) hideTip();
    var span = drag.end - drag.start;
    var dYears = -dx / plotW() * span;
    view.start = drag.start + dYears;
    view.end = drag.end + dYears;
    clampView();
    render();
  }

  function onDragEnd() {
    drag = null;
    svg.classList.remove('dragging');
    window.removeEventListener('pointermove', onDragMove);
    window.removeEventListener('pointerup', onDragEnd);
    window.removeEventListener('pointercancel', onDragEnd);
  }

  /* ---------- 筛选 ---------- */
  var allChip = chipsEl.querySelector('.chip');   // 第一个 chip 即「全部」

  function applyFilter() {
    var term = searchTerm.toLowerCase();
    var extTerm = term.charAt(0) === '.' ? term.slice(1) : term;   // 支持 ".py" 写法
    visible = langs.filter(function (l) {
      if (activeCategory !== allChip.textContent && (l.categories || []).indexOf(activeCategory) < 0) return false;
      if (!term) return true;
      if (l.name.toLowerCase().indexOf(term) >= 0) return true;
      if (l.id.indexOf(term) >= 0) return true;
      return (l.ext || []).indexOf(extTerm) >= 0;   // 按扩展名精确匹配（py / rs / m）
    });
    var count = visible.reduce(function (n, l) { return n + l.releases.length; }, 0);
    // 统计行文案为 SSG 输出，JS 只更新数字
    statLangsEl.textContent = visible.length;
    statRelEl.textContent = count;
    render();
  }

  // chips 由 SSG 渲染；点击切换 active 态并重新筛选
  chipsEl.addEventListener('click', function (e) {
    var chip = e.target.closest('.chip');
    if (!chip) return;
    chipsEl.querySelectorAll('.chip').forEach(function (c) { c.classList.remove('active'); });
    chip.classList.add('active');
    activeCategory = chip.textContent;
    applyFilter();
  });

  searchEl.addEventListener('input', function () {
    searchTerm = searchEl.value.trim();
    applyFilter();
  });

  /* 点空白处 / 拖拽时关闭 tooltip（tooltip 内部点击不冒泡到这） */
  document.addEventListener('click', function (e) {
    if (!tooltip.contains(e.target)) hideTip();
  });

  /* ---------- 初始化 ---------- */
  function computeRange() {
    langs.forEach(function (l) {
      l.releases.forEach(function (r) {
        var y = parseYear(r.date);
        if (y < range.min) range.min = y;
        if (y > range.max) range.max = y;
        if (y < releaseRange.min) releaseRange.min = y;
        if (y > releaseRange.max) releaseRange.max = y;
      });
      (l.people || []).forEach(function (p) {   // 创始人生卒点仅扩大可视边界，不影响默认视图
        if (p.born) {
          var b = parseYear(p.born);
          if (b < range.min) range.min = b;
          if (b > range.max) range.max = b;
        }
        if (p.died) {
          var d = parseYear(p.died);
          if (d < range.min) range.min = d;
          if (d > range.max) range.max = d;
        }
      });
      (l.origins || []).forEach(function (o) {   // 起源事件同理：可缩小/平移看到，不撑大默认视图
        var y = parseYear(o.date);
        if (y < range.min) range.min = y;
        if (y > range.max) range.max = y;
      });
    });
  }

  window.addEventListener('resize', function () {
    clearTimeout(resizeTimer);
    resizeTimer = setTimeout(render, 80);
  });

  function fail(msg) {
    wrap.innerHTML = '<div class="error"><p>' + esc(msg) + '</p>' +
      '<p>' + UI.uiServerHint + '</p></div>';
  }

  // 语言数据由 SSG 渲染进 SVG（泳道 g.lane 的 data-*，圆点/纪念点各自携带），
  // 此处一次性提取到内存——之后 render() 会重建 SVG 内容，DOM 即唯一数据源
  function extractLangs() {
    var out = [];
    svg.querySelectorAll('g.lane').forEach(function (lane) {
      var d = lane.dataset;
      var lang = {
        id: d.id, name: d.name, color: d.color,
        categories: (d.categories || '').split(',').filter(Boolean),
        ext: (d.ext || '').split(',').filter(Boolean),
        releases: [], people: [], origins: []
      };
      lane.querySelectorAll('circle.dot').forEach(function (dot) {
        lang.releases.push({ version: dot.dataset.version, date: dot.dataset.date, tag: dot.dataset.tag || '' });
      });
      var seen = {};
      lane.querySelectorAll('.person-mark[data-pname]').forEach(function (m) {
        var p = m.dataset;
        if (seen[p.pname]) return;   // 诞生/逝世两个标记共享同一个人
        seen[p.pname] = true;
        lang.people.push({ name: p.pname, born: p.pborn, died: p.pdied });
      });
      lane.querySelectorAll('.origin-mark[data-odate]').forEach(function (m) {
        lang.origins.push({ date: m.dataset.odate, text: m.dataset.otext });
      });
      out.push(lang);
    });
    return out;
  }

  (function () {
    langs = extractLangs();
    if (!langs.length) { fail(UI.uiNodata); return; }
    computeRange();
    fitAll();
    applyFilter();
  })();

})();
