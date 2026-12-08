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
    if (lang.creator) {
      var span = '';
      if (lang.people && lang.people.length) {   // 创始人生卒年（有据可查时）
        var p = lang.people[0];
        var b = p.born ? String(p.born).slice(0, 4) : '';
        var d = p.died ? String(p.died).slice(0, 4) : '';
        if (b) span = '（' + b + (d ? '–' + d : '–') + '）';
      }
      meta.push('<span>创造者：' + esc(lang.creator) + span + '</span>');
    }
    if (lang.born) meta.push('<span>诞生：' + esc(String(lang.born)) + '</span>');
    if (lang.ext && lang.ext.length) {
      meta.push('<span>扩展名：' + lang.ext.map(function (e) { return '.' + esc(e); }).join(' ') + '</span>');
    }
    if (lang.website) {
      meta.push('<a href="' + esc(lang.website) + '" target="_blank" rel="noopener">官网 ↗</a>');
    }
    headerEl.innerHTML =
      '<h1 class="name"><span class="lang-dot"></span>' + esc(lang.name) + '</h1>' +
      (meta.length ? '<div class="lang-meta">' + meta.join('') + '</div>' : '') +
      (lang.description ? '<p class="lang-desc">' + esc(lang.description) + '</p>' : '') +
      (lang.governance ? '<p class="lang-governance">' + esc(lang.governance) + '</p>' : '');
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
        '  <header><h2>' + esc(rel.version) + '</h2>' +
        (rel.tag ? '<span class="release-tag">' + esc(rel.tag) + '</span>' : '') +
        '<time>' + esc(rel.date) + '</time></header>' +
        (rel.summary ? '<p class="summary">' + esc(rel.summary) + '</p>' : '') +
        (features ? '<ul class="feature-list">' + features + '</ul>' : '') +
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
      location.href = 'language/' + encodeURIComponent(switcherEl.value) + '/';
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

  /* 特性模块：汇总本语言命中的特性主题，链到特性对比页 */
  function renderTopicNav(lang, topics) {
    var nav = document.getElementById('topic-nav');
    if (!nav) return;
    var matched = topics.filter(function (t) {
      if (t.code && t.code[lang.id]) return true;   // 该语言有代码片段
      if (!lang.releases) return false;
      for (var i = 0; i < lang.releases.length; i++) {
        var fs = lang.releases[i].features || [];
        for (var j = 0; j < fs.length; j++) {
          if (TOPICS.match(t, fs[j].name)) return true;   // 特性名命中主题
        }
      }
      return false;
    });
    if (!matched.length) return;
    nav.style.setProperty('--lang-color', lang.color);
    nav.innerHTML = '<h2 class="topic-nav-title">特性</h2>' +
      matched.map(function (t) {
        return '<a class="topic-chip" href="features/' + encodeURIComponent(t.id) +
          '/?lang=' + encodeURIComponent(lang.id) +
          '" title="' + esc(t.summary) + '">' + esc(t.name) + '</a>';
      }).join('');
    nav.hidden = false;
  }

  /* 起源卡片：首发之前的故事 */
  function renderOrigins(lang) {
    if (!lang.origins || !lang.origins.length) return;
    var html = lang.origins.map(function (o) {
      return '<p class="origin-item"><span class="origin-date">' + esc(o.date) + '</span>' +
        esc(o.text) + '</p>';
    }).join('');
    var div = document.createElement('div');
    div.className = 'origin-card';
    div.style.setProperty('--lang-color', lang.color);
    div.innerHTML = '<h2 class="topic-nav-title">起源 ✦</h2>' + html;
    var nav = document.getElementById('topic-nav');
    // 插在特性模块之前；若无特性模块则直接放 releases 前
    var anchor = nav && !nav.hidden ? nav : releasesEl;
    anchor.parentNode.insertBefore(div, anchor);
  }

  /* 给命中主题的特性加「特性对比」链接 */
  function linkTopics(lang) {
    return TOPICS.load().then(function (topics) {
      if (!topics.length) return;
      renderTopicNav(lang, topics);
      var lis = releasesEl.querySelectorAll('.feature-list li');
      for (var i = 0; i < lis.length; i++) {
        var li = lis[i];
        var strong = li.querySelector('strong');
        if (!strong) continue;
        var name = strong.textContent;
        for (var j = 0; j < topics.length; j++) {
          if (TOPICS.match(topics[j], name)) {
            var a = document.createElement('a');
            a.className = 'topic-link';
            a.href = 'features/' + encodeURIComponent(topics[j].id) +
              '/?lang=' + encodeURIComponent(lang.id);
            a.textContent = '↗ 特性对比';
            li.appendChild(a);
            break;
          }
        }
      }
    }).catch(function () {});
  }

  /* ---------- 初始化 ---------- */
  function init() {
    var params = new URLSearchParams(location.search);
    var langId = params.get('lang') || window.PL_LANG || 'python';

    var indexPromise = fetchJSON('data/index.json').catch(function () { return null; });

    fetchJSON('data/' + encodeURIComponent(langId) + '.json')
      .then(function (lang) {
        document.title = lang.name + ' 版本时间线 · PL-TL';
        renderHeader(lang);
        renderOrigins(lang);
        renderReleases(lang);
        indexPromise.then(function (index) { populateSwitcher(index, lang.id); });
        linkTopics(lang);
        // 等布局稳定后再定位锚点（rAF 被暂停时由超时兜底）
        afterPaint(scrollToAnchor);
      })
      .catch(function () {
        showError(langId, '数据加载失败。');
      });
  }

  init();

})();
