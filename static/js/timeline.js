/* 时间线页：横向多泳道语言版本时间线
   - 数据源 data/index.json（由 tools/build-index.mjs 生成）
   - 交互：滚轮缩放（以光标为中心）、拖拽平移、圆点悬停提示、点击进入详情 */
'use strict';

(function () {

  /* ---------- 常量 ---------- */
  var SVGNS = 'http://www.w3.org/2000/svg';

  var LABEL_W = 132;                                  // 左侧语言名区宽度
  var PAD = { top: 34, right: 36, bottom: 22, left: 18 };
  var LANE_H = 58;                                    // 单条泳道高度（须与 Go 场景 tlLaneH 一致，避免 JS 接管时跳动；58 容纳两档事件标记+标签）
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
  var statEvEl = document.getElementById('stat-events');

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
  var drag = null;                // 单指拖拽状态
  var dragMovedPx = 0;
  var yPan = 0;                   // 纵向平移量（画布内容相对顶部的偏移，px）
  var pointers = {};              // 活动触点（pointerId → 坐标），双指缩放判定用
  var pinch = null;               // 双指缩放状态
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

  // 事件标题宽度估算（CJK 全角≈字号 9.5，其余≈0.6 倍），标签避让用（与 timelineScene 同规则）
  function evTextWidth(s) {
    var w = 0;
    for (var i = 0; i < s.length; i++) {
      w += s.charCodeAt(i) > 0x2E7F ? 9.5 : 5.6;
    }
    return w;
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
  // 纵向平移约束：内容矮于画布时禁平移（顶对齐），否则限制在 [0, contentH - H]
  function clampY(v) {
    var contentH = PAD.top + visible.length * LANE_H + PAD.bottom;
    return Math.min(Math.max(v, 0), Math.max(0, contentH - canvasH()));
  }
  function canvasH() {
    return Math.max(wrap.clientHeight, 200);
  }

  function render() {
    var W = Math.max(wrap.clientWidth, 320);
    var H = canvasH();   // 画布模式：SVG 高 = 容器高（外层无滚动条），内容超出靠拖拽平移
    var contentH = PAD.top + visible.length * LANE_H + PAD.bottom;
    yPan = clampY(yPan);
    // 清除 SSG 首屏的 viewBox/自适应样式：JS 按实际像素接管坐标系统
    svg.removeAttribute('viewBox');
    svg.removeAttribute('preserveAspectRatio');
    svg.removeAttribute('style');
    svg.setAttribute('width', W);
    svg.setAttribute('height', H);
    svg.replaceChildren();

    var plotLeft = LABEL_W + PAD.left;
    var plotRight = W - PAD.right;

    // 时间轴刻度与网格：按年画线，标签在放不下时自动稀疏（y 跟随纵向平移）
    var lastLabelX = -Infinity;
    computeTicks().forEach(function (tick) {
      var x = yearToX(tick.t, W);
      if (x < plotLeft - 0.5 || x > plotRight + 0.5) return;
      el('line', { x1: x, y1: PAD.top - 10 - yPan, x2: x, y2: contentH - PAD.bottom - yPan, class: 'grid' }, svg);
      // 标签避让：整 10 年优先保留，其余年份与前一标签距离不足则省略
      var isDecade = tick.t % 10 === 0;
      if (!isDecade && x - lastLabelX < 32) return;
      if (isDecade && x - lastLabelX < 26) return;
      lastLabelX = x;
      var label = el('text', { x: x, y: 19 - yPan, class: 'axis-label', 'text-anchor': 'middle' }, svg);
      label.textContent = tick.label;
    });

    // 泳道
    visible.forEach(function (lang, i) {
      var cy = PAD.top + i * LANE_H + LANE_H / 2 - yPan;
      var g = el('g', { class: 'lane' }, svg);

      if (i > 0) {
        el('line', { x1: LABEL_W, y1: cy - LANE_H / 2, x2: plotRight, y2: cy - LANE_H / 2, class: 'lane-sep' }, g);
      }

      // 基线（虚线）
      el('line', { x1: plotLeft, y1: cy, x2: plotRight, y2: cy, class: 'lane-base' }, g);

      // 左侧语言名（真实 <a> 链接，利于 SEO 与无障碍）
      var anchor = el('a', { href: 'language/' + encodeURIComponent(lang.id) }, g);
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
        // （stopPropagation：阻止冒泡到 document 的「点空白关闭」——否则 tooltip 同一帧内被关掉，触屏永远点不到链接）
        dot.addEventListener('click', function (e) {
          if (dragMovedPx >= CLICK_SLOP) return;
          if (CAN_HOVER) go(lang.id, 'v' + rel.version);
          else { e.stopPropagation(); showTip(lang, rel, dot); }
        });
        dot.addEventListener('keydown', function (e) {
          if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); go(lang.id, 'v' + rel.version); }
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

      // 历史事件 ▲ / 标志性软件 ■：影响语言发展史的关键节点（置于泳道线下方，与版本标签错开、与创始人 ◇ 异形共层）；
      // 档位错开（与 Go 场景同规则）：标记宽 12px，找第一个距上次 ≥10px 的档（允许轻微贴边），
      // 最多两档——第三档会侵入下条泳道，宁可贴回第二档；标题短标签与相邻标签/下一事件避让，放不下时省略
      var evY = cy + PEOPLE_DY;
      var evs = (lang.events || []).map(function (e) {
        return { e: e, x: yearToX(parseYear(e.date), W) };
      });
      var lastEvLabelRight = LABEL_W + PAD.left - 4;
      var evLastX = [-Infinity, -Infinity];
      evs.forEach(function (en, i) {
        var slot = 0;
        while (slot < 2 && en.x - evLastX[slot] < 10) slot++;
        if (slot > 1) slot = 1;
        evLastX[slot] = en.x;
        var near = i > 0 && en.x - evs[i - 1].x < 16;
        var showLabel = false;
        if (!near && en.e.title) {
          var half = evTextWidth(en.e.title) / 2 + 6;
          var nextX = i + 1 < evs.length ? evs[i + 1].x : Infinity;
          if (en.x - half > lastEvLabelRight + 4 && en.x + half < W - PAD.right - 4 && nextX - en.x > half + 8) {
            showLabel = true;
            lastEvLabelRight = en.x + half;
          }
        }
        drawEventMark(lang, en.e, evY + slot * 12, W, g, showLabel);
      });
    });

    if (!visible.length) {
      var empty = el('text', { x: W / 2, y: Math.max(H / 2, 60), class: 'empty', 'text-anchor': 'middle' }, svg);
      empty.textContent = UI.uiNomatch;
    }
  }

  function go(langId, anchor) {
    // anchor 为完整锚点串（版本 'v1.0' / 事件 'e2017-05-17'），空则跳详情页顶部
    var url = 'language/' + encodeURIComponent(langId);
    if (anchor) url += '#' + encodeURIComponent(anchor);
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
    node.addEventListener('click', function (e) {
      if (dragMovedPx >= CLICK_SLOP) return;
      e.stopPropagation();   // 阻止冒泡到 document 的「点空白关闭」，触屏上 tooltip 需驻留
      tooltip.innerHTML =
        '<strong>' + esc(lang.name) + ' · ' + esc(UI.uiOrigin) + ' ✦</strong>' +
        '<span class="tooltip-date">' + esc(origin.date) + '</span>' +
        '<span class="tooltip-story">' + esc(origin.text) + '</span>';
      activeLink = null;
      tooltip.classList.add('show');
      positionTip(node);
    });
  }

  /* ---------- 历史事件点 ▲ ---------- */
  function drawEventMark(lang, ev, y, W, parent, showLabel) {
    var x = yearToX(parseYear(ev.date), W);
    if (x < LABEL_W + PAD.left - 8 || x > W - PAD.right + 8) return;
    var soft = ev.type === 'software';
    var s = soft ? 4.9 : 5.5;   // 标志性软件 ■ / 历史事件 ▲：与版本圆点（r5.5）等面积/等宽，视觉等大（与 Go 场景同步）
    var d = soft
      ? 'M ' + (x - s) + ' ' + (y - s) + ' L ' + (x + s) + ' ' + (y - s) + ' L ' + (x + s) + ' ' + (y + s) + ' L ' + (x - s) + ' ' + (y + s) + ' Z'
      : 'M ' + x + ' ' + (y - s) + ' L ' + (x + s) + ' ' + (y + s * 0.8) + ' L ' + (x - s) + ' ' + (y + s * 0.8) + ' Z';
    var node = el('path', {
      d: d,
      class: 'person-mark event-mark' + (soft ? ' software-mark' : ''),
      fill: 'var(--card)',
      stroke: lang.color,
      'stroke-width': 1.8,
      tabindex: 0,
    }, parent);
    // 标题短标签（简单介绍）：标记下方，与图标错开一档文字高度
    if (showLabel) {
      var base = soft ? s : s * 0.8;   // 标记底边（方块全高 / 三角 0.8 倍）
      var lb = el('text', { x: x, y: y + base + 7.5, class: 'event-label', 'text-anchor': 'middle' }, parent);
      lb.textContent = ev.title;
    }
    var link = 'language/' + encodeURIComponent(lang.id) + '/#e' + encodeURIComponent(ev.date);
    function fillTip() {
      tooltip.innerHTML =
        '<strong>' + esc(lang.name) + ' · ' + esc(ev.title) + (soft ? ' ■</strong>' : ' ▲</strong>') +
        '<span class="tooltip-date">' + esc(ev.date) + '</span>' +
        '<span class="tooltip-story">' + esc(ev.text) + '</span>' +
        '<a class="tooltip-link" href="' + esc(link) + '">' + esc(UI.uiView) + '</a>';
    }
    node.addEventListener('pointerenter', function (e) {
      fillTip();
      activeLink = link;
      tooltip.classList.add('show');
      positionTip(e.target);
    });
    node.addEventListener('pointerleave', function () { if (!tooltip.contains(document.activeElement)) hideTip(); });
    // 桌面：hover 已可预览 tooltip，点击直达详情锚点；触屏：点击先展示 tooltip，链接再跳转
    node.addEventListener('click', function (e) {
      if (dragMovedPx >= CLICK_SLOP) return;
      if (CAN_HOVER) { go(lang.id, 'e' + ev.date); return; }
      e.stopPropagation();   // 阻止冒泡到 document 的「点空白关闭」，触屏上 tooltip 需驻留
      fillTip();
      activeLink = link;
      tooltip.classList.add('show');
      positionTip(node);
    });
    node.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); go(lang.id, 'e' + ev.date); }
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
    node.addEventListener('click', function (e) {
      if (dragMovedPx >= CLICK_SLOP) return;
      e.stopPropagation();   // 阻止冒泡到 document 的「点空白关闭」，触屏上 tooltip 需驻留
      showPersonTip(lang, person, kind, node);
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
    e.preventDefault();
    var mult = e.deltaMode === 1 ? 33 : 1;
    // 横向滚轮（shift+wheel / 触控板横滑）→ 时间窗横向平移
    if (e.deltaX && !e.metaKey && !e.ctrlKey) {
      var span = view.end - view.start;
      var dYears = e.deltaX * mult / plotW() * span;
      view.start += dYears;
      view.end += dYears;
      clampView();
      render();
      return;
    }
    // 滚轮直接缩放（画布模式页面无滚动条，无需修饰键）；触控板捏合（ctrl+wheel）同路径
    var delta = e.deltaY * mult;
    if (delta) zoomAt(xToYear(e.clientX - svg.getBoundingClientRect().left), Math.pow(1.0016, delta));
  }, { passive: false });

  function fitAll() {
    // 默认视图聚焦版本发布时间线；创始人生卒点通过缩小/平移可见
    var pad = Math.max((releaseRange.max - releaseRange.min) * 0.02, 0.5);
    view = { start: releaseRange.min - pad, end: releaseRange.max + pad };
    yPan = 0;
    render();
  }

  /* ---------- 画布交互：拖拽平移（双轴） + 双指缩放 ----------
     单指/鼠标左键拖动 = 平移（x 平移时间窗，y 平移泳道）；
     双指 = 缩放（围绕双指中点）兼纵向平移。监听挂 window 级保证拖出画布仍有效；
     点击与拖拽靠 dragMovedPx < CLICK_SLOP 区分，不影响圆点/语言名的 click。
     双指入局要求两指间距 ≥ MIN_PINCH_DIST：先后落指或掌缘误触（间距过近）不判为
     pinch——否则 d0 极小，双指分开时缩放倍率暴涨，单指拖动会被误体验成突然 zoom。 */
  var MIN_PINCH_DIST = 24;
  svg.addEventListener('pointerdown', function (e) {
    if (e.button !== 0) return;
    e.preventDefault();
    pointers[e.pointerId] = { x: e.clientX, y: e.clientY };
    var ids = Object.keys(pointers);
    if (ids.length === 2 && !pinch) {
      var a = pointers[ids[0]], b = pointers[ids[1]];
      var d0 = Math.hypot(a.x - b.x, a.y - b.y);
      if (d0 >= MIN_PINCH_DIST) {
        // 进入双指缩放：取消拖拽，本次手势内禁止点击（抬指后 dragMovedPx 复位）
        drag = null;
        dragMovedPx = CLICK_SLOP * 10;
        pinch = {
          d0: d0,
          midX0: (a.x + b.x) / 2, midY0: (a.y + b.y) / 2,
          start: view.start, end: view.end, yPan: yPan
        };
        svg.classList.add('dragging');
      } else {
        // 间距过近（先后落指/掌缘）：不算 pinch，也不继续拖拽——本次手势静默，
        // 待其中一指抬起后由剩余手指重新接管拖动
        drag = null;
        dragMovedPx = CLICK_SLOP * 10;
      }
      return;
    }
    if (ids.length > 2) return;
    drag = { x: e.clientX, y: e.clientY, start: view.start, end: view.end, yPan: yPan };
    dragMovedPx = 0;
    svg.classList.add('dragging');
  });

  window.addEventListener('pointermove', function (e) {
    if (pointers[e.pointerId]) pointers[e.pointerId] = { x: e.clientX, y: e.clientY };

    if (pinch) {
      var ids = Object.keys(pointers);
      if (ids.length < 2) return;
      var a = pointers[ids[0]], b = pointers[ids[1]];
      var d = Math.max(Math.hypot(a.x - b.x, a.y - b.y), 1);
      var factor = pinch.d0 / d;   // 张开（d>d0）→ factor<1 → 时间窗变窄 = 放大
      var span = Math.min(Math.max((pinch.end - pinch.start) * factor, MIN_SPAN), maxSpan());
      // 锚点：手势开始时双指中点对应的世界年份，跟随当前中点
      var rect = svg.getBoundingClientRect();
      var plotLeft = LABEL_W + PAD.left;
      var ax0 = (pinch.midX0 - rect.left - plotLeft) / plotW();
      var anchor = pinch.start + ax0 * (pinch.end - pinch.start);
      var ax1 = ((a.x + b.x) / 2 - rect.left - plotLeft) / plotW();
      view.start = anchor - ax1 * span;
      view.end = view.start + span;
      // 双指中点纵向移动 → 平移（1:1，不随缩放系数放大）
      yPan = clampY(pinch.yPan - ((a.y + b.y) / 2 - pinch.midY0));
      clampView();
      render();
      return;
    }

    if (!drag) return;
    var dx = e.clientX - drag.x;
    var dy = e.clientY - drag.y;
    dragMovedPx = Math.max(dragMovedPx, Math.abs(dx), Math.abs(dy));
    if (dragMovedPx >= CLICK_SLOP) hideTip();
    var span = drag.end - drag.start;
    var dYears = -dx / plotW() * span;
    view.start = drag.start + dYears;
    view.end = drag.end + dYears;
    clampView();
    yPan = clampY(drag.yPan - dy);
    render();
  });

  function onPointerEnd(e) {
    delete pointers[e.pointerId];
    var ids = Object.keys(pointers);
    if (ids.length < 2) pinch = null;
    if (ids.length === 1) {
      // 双指中抬掉一指：剩余手指接管拖拽（从中点续起），单指 pan 无缝衔接
      var p = pointers[ids[0]];
      drag = { x: p.x, y: p.y, start: view.start, end: view.end, yPan: yPan };
      return;
    }
    if (ids.length === 0) {
      drag = null;
      svg.classList.remove('dragging');
    }
  }
  window.addEventListener('pointerup', onPointerEnd);
  window.addEventListener('pointercancel', onPointerEnd);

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
    var evCount = visible.reduce(function (n, l) { return n + (l.events || []).length; }, 0);
    // 统计行文案为 SSG 输出，JS 只更新数字
    statLangsEl.textContent = visible.length;
    statRelEl.textContent = count;
    if (statEvEl) statEvEl.textContent = evCount;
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
      (l.events || []).forEach(function (e) {    // 历史事件同理
        var y = parseYear(e.date);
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
    wrap.innerHTML = '<div class="error"><p>' + esc(msg) + '</p></div>';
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
        releases: [], people: [], origins: [], events: []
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
      lane.querySelectorAll('.event-mark[data-edate]').forEach(function (m) {
        lang.events.push({ date: m.dataset.edate, title: m.dataset.etitle, text: m.dataset.etext, type: m.dataset.etype });
      });
      out.push(lang);
    });
    return out;
  }

  (function () {
    langs = extractLangs();
    if (!langs.length) { fail(UI.uiNodata); return; }
    // 画布模式：JS 就绪后接管布局（无外层滚动条），失败/无 JS 时页面保持自然高度可滚动
    document.body.classList.add('timeline-canvas');
    computeRange();
    fitAll();
    applyFilter();
  })();

})();
