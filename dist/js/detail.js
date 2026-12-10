/* 语言详情页增强脚本（SSG 已服务端渲染全部内容）
   职责：语言切换器、特性模块 chips、特性对比链接、锚点定位高亮 */
'use strict';

(function () {

  var switcherEl = document.getElementById('lang-switcher');
  var lang = window.PL_LANG;
  var UI = window.PL_UI || {};
  var t = function (key) {
    var cur = UI, parts = key.split('.');
    for (var i = 0; i < parts.length; i++) {
      if (!cur || cur[parts[i]] === undefined) return key;
      cur = cur[parts[i]];
    }
    return typeof cur === 'string' ? cur : key;
  };
  var esc = function (s) {
    return String(s).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  };

  /* ---------- 语言切换器 ---------- */
  function populateSwitcher() {
    var list = window.PL_LANG_LIST || [];
    for (var i = 0; i < list.length; i++) {
      var opt = document.createElement('option');
      opt.value = list[i].id;
      opt.textContent = list[i].name;
      if (list[i].id === lang) opt.selected = true;
      switcherEl.appendChild(opt);
    }
    switcherEl.addEventListener('change', function () {
      // 语言页位于 /{locale}/language/{id}/，同级切换用 ../
      location.href = '../' + encodeURIComponent(switcherEl.value) + '/';
    });
  }

  /* ---------- 当前语言数据（#pl-language-data） ---------- */
  function getLangData() {
    var el = document.getElementById('pl-language-data');
    if (!el) return null;
    try { return JSON.parse(el.textContent); } catch (_) { return null; }
  }

  /* ---------- 特性模块：命中主题 chips ---------- */
  function renderTopicNavChips(topics) {
    var nav = document.getElementById('topic-nav');
    if (!nav) return;
    var langData = getLangData();

    var matched = topics.filter(function (topic) {
      if (topic.code && langData && topic.code[langData.id]) return true;
      if (!langData || !langData.releases) return false;
      return langData.releases.some(function (rel) {
        return (rel.features || []).some(function (f) {
          return TOPICS.match(topic, f.name);
        });
      });
    });
    if (!matched.length) return;
    nav.style.setProperty('--lang-color', (langData && langData.color) || '');
    nav.innerHTML = '<h2 class="topic-nav-title">' + esc(t('features')) + '</h2>' +
      matched.map(function (topic) {
        // 语言页位于 /{locale}/language/{id}/，特性页在 /{locale}/features/
        return '<a class="topic-chip" href="../../features/' + encodeURIComponent(topic.id) +
          '/?lang=' + encodeURIComponent(lang) +
          '" title="' + esc(topic.summary || '') + '">' + esc(topic.name) + '</a>';
      }).join('');
    nav.hidden = false;
  }

  /* ---------- 特性条目的「特性对比」链接 ---------- */
  function linkFeatureItems(topics) {
    var lis = document.querySelectorAll('.feature-list li');
    for (var i = 0; i < lis.length; i++) {
      var li = lis[i];
      var strong = li.querySelector('strong');
      if (!strong) continue;
      for (var j = 0; j < topics.length; j++) {
        if (TOPICS.match(topics[j], strong.textContent)) {
          var a = document.createElement('a');
          a.className = 'topic-link';
          a.href = '../../features/' + encodeURIComponent(topics[j].id) + '/?lang=' + encodeURIComponent(lang);
          a.textContent = '↗ ' + t('viewDetails');
          li.appendChild(a);
          break;
        }
      }
    }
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

  /* ---------- 初始化 ---------- */
  populateSwitcher();
  TOPICS.load().then(function (topics) {
    renderTopicNavChips(topics);
    linkFeatureItems(topics);
  }).catch(function () {});
  afterPaint(scrollToAnchor);
})();
