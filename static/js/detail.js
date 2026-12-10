/* 语言详情页交互增强（内容已 SSG 渲染）
   职责：语言切换器跳转、锚点定位高亮 */
'use strict';

(function () {

  var switcherEl = document.getElementById('lang-switcher');

  /* ---------- 语言切换器 ---------- */
  if (switcherEl) {
    switcherEl.addEventListener('change', function () {
      // 语言页位于 /{locale}/language/{id}/，同级切换用 ../
      location.href = '../' + encodeURIComponent(switcherEl.value) + '/';
    });
  }

  /* ---------- 锚点定位高亮 ---------- */
  function scrollToAnchor() {
    if (!location.hash) return;
    var id = decodeURIComponent(location.hash.slice(1));
    var target = document.getElementById(id);
    if (!target) return;
    target.scrollIntoView({ block: 'center' });
    target.classList.add('flash');
  }
  function afterPaint(fn) {
    var done = false;
    var run = function () { if (done) return; done = true; fn(); };
    requestAnimationFrame(run);
    setTimeout(run, 200);
  }
  afterPaint(scrollToAnchor);
})();
