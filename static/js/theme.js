/* 主题切换：跟随系统 + 手动切换（localStorage 记忆） */
(function () {
  'use strict';

  var KEY = 'pl-tl-theme';

  var saved = null;
  try { saved = localStorage.getItem(KEY); } catch (_) {}
  if (saved === 'dark' || saved === 'light') {
    document.documentElement.dataset.theme = saved;
  }

  window.addEventListener('DOMContentLoaded', function () {
    var btn = document.getElementById('theme-toggle');
    if (!btn) return;

    var icon = function () {
      var theme = document.documentElement.dataset.theme ||
        (window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
      btn.textContent = theme === 'dark' ? '☀️' : '🌙';
      var label = theme === 'dark' ? (btn.dataset.light || '切换到浅色模式') : (btn.dataset.dark || '切换到深色模式');
      btn.setAttribute('aria-label', label);
    };

    btn.addEventListener('click', function () {
      var current = document.documentElement.dataset.theme ||
        (window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
      var next = current === 'dark' ? 'light' : 'dark';
      document.documentElement.dataset.theme = next;
      try { localStorage.setItem(KEY, next); } catch (_) {}
      icon();
    });

    icon();

    // 站点语言切换：跳转到当前页面的对应 locale 版本
    var localeSel = document.getElementById('locale-switcher');
    if (localeSel) {
      localeSel.addEventListener('change', function () {
        if (localeSel.value) location.href = localeSel.value;
      });
    }
  });
})();
