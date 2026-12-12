/* 语言详情页：TIOBE 排名图交互（SVG 已由 SSG 渲染，本脚本只做增强）
   - 悬停十字线 + tooltip（月份、排名、评分）：桌面 pointermove 悬停
   - 触屏：点按图表显示（松手不消失），点图表外关闭
   数据由 SSG 以 data-* 注入 svg（data-series / data-geo），与几何公式同源于 tiobeScene */
'use strict';

(function () {

  var SVGNS = 'http://www.w3.org/2000/svg';

  var svg = document.querySelector('.rank-chart');
  if (!svg) return;
  var card = svg.closest('.rank-card');
  if (!card) return;

  var VBW = svg.viewBox.baseVal.width;
  var series = JSON.parse(svg.dataset.series || '[]');
  var geo = JSON.parse(svg.dataset.geo || '{}');
  if (!series.length || !geo.s) return;

  /* ---------- 坐标（与 Go tiobeScene 同一公式） ---------- */

  function monthIdx(s) {
    var p = s.split('-');
    return Number(p[0]) * 12 + Number(p[1]) - 1;
  }
  function xAt(i) { return geo.l + (i - geo.s) / (geo.e - geo.s) * (geo.r - geo.l); }
  function yAt(r) { return geo.t + (r - 1) / (geo.a - 1) * (geo.b - geo.t); }

  // 预计算各点 x（viewBox 单位），最近点按 x 查找
  var points = series.map(function (p) {
    return { x: xAt(monthIdx(p[0])), rank: p[1], rating: p[2], label: p[0] };
  });

  function toViewX(evt) {
    var r = svg.getBoundingClientRect();
    return (evt.clientX - r.left) / r.width * VBW;
  }
  function nearest(vx) {
    var best = points[0];
    for (var i = 1; i < points.length; i++) {
      if (Math.abs(points[i].x - vx) < Math.abs(best.x - vx)) best = points[i];
    }
    return best;
  }

  /* ---------- 十字线与 tooltip ---------- */

  var line = document.createElementNS(SVGNS, 'line');
  line.setAttribute('class', 'rank-xh');
  var dot = document.createElementNS(SVGNS, 'circle');
  dot.setAttribute('class', 'rank-xh-dot');
  dot.setAttribute('r', '3.5');
  svg.appendChild(line);
  svg.appendChild(dot);

  var tip = document.createElement('div');
  tip.className = 'rank-tip';
  card.appendChild(tip);

  function show(p, evt) {
    line.setAttribute('x1', p.x); line.setAttribute('y1', geo.t);
    line.setAttribute('x2', p.x); line.setAttribute('y2', geo.b);
    dot.setAttribute('cx', p.x); dot.setAttribute('cy', yAt(p.rank));
    tip.innerHTML = '<span class="rank-tip-month">' + p.label + '</span>#' + p.rank + ' · ' + p.rating + '%';
    tip.classList.add('show');
    // 定位：随指针，右缘翻转（相对卡片，.rank-card 为包含块）
    var cardR = card.getBoundingClientRect();
    var left = evt.clientX - cardR.left + 14;
    var top = evt.clientY - cardR.top - 12;
    if (left + 160 > cardR.width) left -= 190;
    tip.style.left = left + 'px';
    tip.style.top = top + 'px';
  }
  function hide() {
    line.style.display = 'none';
    dot.style.display = 'none';
    tip.classList.remove('show');
  }

  /* ---------- 事件 ---------- */

  var sticky = false; // 触屏点按后保持显示

  svg.addEventListener('pointermove', function (e) {
    if (e.pointerType === 'touch' && !sticky) return;
    show(nearest(toViewX(e)), e);
  });
  svg.addEventListener('pointerleave', function () {
    if (!sticky) hide();
  });
  svg.addEventListener('pointerdown', function (e) {
    if (e.pointerType !== 'touch') return;
    sticky = true;
    line.style.display = '';
    dot.style.display = '';
    show(nearest(toViewX(e)), e);
  });
  // 触屏：点图表外任意处关闭
  document.addEventListener('pointerdown', function (e) {
    if (sticky && !svg.contains(e.target)) {
      sticky = false;
      hide();
    }
  });
})();
