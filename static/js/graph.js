/* 全量影响力图谱（/language/ 索引页）：SSR 完整渲染，本脚本只做交互增强
   ——悬停高亮邻居与相连边、其余淡出；tooltip 显示连接数；点击站内节点进语言页 */
'use strict';

(function () {

  var svg = document.getElementById('influence-graph');
  if (!svg) return;

  var edges = Array.prototype.slice.call(svg.querySelectorAll('.ia-edge'));
  var nodes = Array.prototype.slice.call(svg.querySelectorAll('.ia-node'));
  var tip = null;

  function ensureTip() {
    if (!tip) {
      tip = document.createElement('div');
      tip.className = 'graph-tip';
      document.body.appendChild(tip);
    }
    return tip;
  }

  function highlight(id) {
    svg.classList.toggle('focus', !!id);
    var rel = {};
    if (id) rel[id] = true;
    edges.forEach(function (e) {
      if (e.dataset.from === id) rel[e.dataset.to] = true;
      if (e.dataset.to === id) rel[e.dataset.from] = true;
    });
    edges.forEach(function (e) {
      e.classList.toggle('hl', !!id && (e.dataset.from === id || e.dataset.to === id));
    });
    nodes.forEach(function (n) {
      n.classList.toggle('hl', rel[n.dataset.id] === true);
    });
  }

  nodes.forEach(function (n) {
    n.addEventListener('mouseenter', function () {
      highlight(n.dataset.id);
      var inN = 0, outN = 0;
      edges.forEach(function (e) {
        if (e.dataset.to === n.dataset.id) inN++;
        if (e.dataset.from === n.dataset.id) outN++;
      });
      var name = n.querySelector('text').textContent;
      var t = ensureTip();
      t.innerHTML = n.dataset.href
        ? '<b>' + name + '</b><br>受 ' + inN + ' 门影响 · 影响 ' + outN + ' 门'
        : '<b>' + name + '</b>（站外源头）';
      t.style.display = 'block';
    });
    n.addEventListener('mousemove', function (ev) {
      if (!tip) return;
      tip.style.left = (ev.clientX + 14) + 'px';
      tip.style.top = (ev.clientY + 14) + 'px';
    });
    n.addEventListener('mouseleave', function () {
      highlight(null);
      if (tip) tip.style.display = 'none';
    });
    // 点击直达（SSR <a> 已承载无 JS 行为；此处避免与链接冲突，仅作 hover 增强）
  });

  // 触屏：无 hover，轻提示后随链接直达（SSR <a> 默认行为）
})();
