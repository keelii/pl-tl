/* 主题切换：跟随系统 + 手动切换（localStorage 记忆）；
   站点语言切换（cookie 记忆，重访不再重选） */
(function () {
  'use strict';

  var KEY = 'pl-tl-theme';
  var LOCALE_KEY = 'pl-tl-locale';

  var saved = null;
  try { saved = localStorage.getItem(KEY); } catch (_) {}
  if (saved === 'dark' || saved === 'light') {
    document.documentElement.dataset.theme = saved;
  }

  function getCookie(name) {
    var m = document.cookie.match(new RegExp('(?:^|;\\s*)' + name + '=([^;]*)'));
    return m ? decodeURIComponent(m[1]) : null;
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

    // 站点语言切换：cookie 记忆一年；重访时按偏好 locale 跳到当前页的对应版本
    var localeSel = document.getElementById('locale-switcher');
    if (localeSel) {
      localeSel.addEventListener('change', function () {
        if (!localeSel.value) return;
        var opt = localeSel.selectedOptions[0];
        if (opt) {
          document.cookie = LOCALE_KEY + '=' + encodeURIComponent(opt.dataset.locale) +
            ';path=/;max-age=31536000;samesite=lax';
        }
        location.href = localeSel.value;
      });

      // 仅当进入默认语言页（无 URL 前缀）而 cookie 偏好其它语言时跳转；
      // 显式访问带前缀的 locale（如分享链接）视为明确意图，不强制跳转。
      // 默认语言 = 首页对应路径为 "/" 的那个 locale
      var pref = getCookie(LOCALE_KEY);
      var current = localeSel.selectedOptions[0].dataset.locale;
      var rootOpt = Array.prototype.find.call(localeSel.options, function (o) { return o.value === '/'; });
      var defaultLocale = rootOpt ? rootOpt.dataset.locale : current;
      if (pref && current === defaultLocale && pref !== current) {
        var target = Array.prototype.find.call(localeSel.options, function (o) {
          return o.dataset.locale === pref;
        });
        if (target && target.value && target.value !== '/') {
          location.replace(target.value + location.search + location.hash);
        }
      }
    }
  });
})();
