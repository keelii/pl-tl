/* 详情页：单语言垂直时间线（?lang=<id>，可带 #v<version> 锚点） */
'use strict';

(function () {

  var headerEl = document.getElementById('lang-header');
  var releasesEl = document.getElementById('releases');
  var switcherEl = document.getElementById('lang-switcher');

  /* ---------- 工具 ---------- */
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

  function fetchJSON(url) {
    return fetch(url).then(function (res) {
      if (!res.ok) throw new Error('HTTP ' + res.status);
      return res.json();
    });
  }

  /* ---------- 渲染 ---------- */
  function renderHeader(lang) {
    headerEl.style.setProperty('--lang-color', lang.color);
    var meta = [];
    if (lang.creator) meta.push('<span>创造者：' + esc(lang.creator) + '</span>');
    if (lang.born) meta.push('<span>诞生：' + esc(String(lang.born)) + '</span>');
    if (lang.website) {
      meta.push('<a href="' + esc(lang.website) + '" target="_blank" rel="noopener">官网 ↗</a>');
    }
    headerEl.innerHTML =
      '<h1 class="name"><span class="lang-dot"></span>' + esc(lang.name) + '</h1>' +
      (meta.length ? '<div class="lang-meta">' + meta.join('') + '</div>' : '') +
      (lang.description ? '<p class="lang-desc">' + esc(lang.description) + '</p>' : '');
  }

  function renderReleases(lang) {
    var rels = lang.releases.slice().sort(function (a, b) {
      return parseYear(b.date) - parseYear(a.date);   // 新版本在前
    });

    var frag = document.createDocumentFragment();
    rels.forEach(function (rel) {
      var art = document.createElement('article');
      art.className = 'release';
      art.id = 'v' + rel.version;
      art.style.setProperty('--lang-color', lang.color);

      var features = (rel.features || []).map(function (f) {
        return '<li><strong>' + esc(f.name) + '</strong><p>' + esc(f.description) + '</p></li>';
      }).join('');

      art.innerHTML =
        '<span class="release-dot"></span>' +
        '<div class="release-card">' +
        '  <header><h2>' + esc(rel.version) + '</h2><time>' + esc(rel.date) + '</time></header>' +
        (rel.summary ? '<p class="summary">' + esc(rel.summary) + '</p>' : '') +
        (features ? '<ul class="features">' + features + '</ul>' : '') +
        '</div>';
      frag.appendChild(art);
    });
    releasesEl.appendChild(frag);
  }

  function populateSwitcher(index, currentId) {
    if (!index || !index.languages) return;
    index.languages.forEach(function (l) {
      var opt = document.createElement('option');
      opt.value = l.id;
      opt.textContent = l.name;
      if (l.id === currentId) opt.selected = true;
      switcherEl.appendChild(opt);
    });
    switcherEl.addEventListener('change', function () {
      location.href = 'language.html?lang=' + encodeURIComponent(switcherEl.value);
    });
  }

  function scrollToAnchor() {
    if (!location.hash) return;
    var id = decodeURIComponent(location.hash.slice(1));
    var target = document.getElementById(id);
    if (!target) return;
    target.scrollIntoView({ block: 'center' });
    target.classList.add('flash');
  }

  // rAF 在不可见/后台的 WebView 中可能被暂停，加超时兜底
  function afterPaint(fn) {
    var done = false;
    var run = function () {
      if (done) return;
      done = true;
      fn();
    };
    requestAnimationFrame(run);
    setTimeout(run, 200);
  }

  function showError(langId, message) {
    document.title = '未找到 · PL-TL';
    releasesEl.innerHTML =
      '<div class="error"><p>' + esc(message) + '</p>' +
      '<p>未找到语言 <code>' + esc(langId) + '</code> 的数据文件。</p>' +
      '<a class="back" href="index.html">← 返回总览</a></div>';
  }

  /* ---------- 初始化 ---------- */
  function init() {
    var params = new URLSearchParams(location.search);
    var langId = params.get('lang') || 'python';

    var indexPromise = fetchJSON('data/index.json').catch(function () { return null; });

    fetchJSON('data/' + encodeURIComponent(langId) + '.json')
      .then(function (lang) {
        document.title = lang.name + ' 版本时间线 · PL-TL';
        renderHeader(lang);
        renderReleases(lang);
        indexPromise.then(function (index) { populateSwitcher(index, lang.id); });
        // 等布局稳定后再定位锚点（rAF 被暂停时由超时兜底）
        afterPaint(scrollToAnchor);
      })
      .catch(function () {
        showError(langId, '数据加载失败。');
      });
  }

  init();

})();
