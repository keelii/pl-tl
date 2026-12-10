/* 特性对比页：?topic=<id> 显示单个特性的跨语言对比，否则显示特性索引 */
'use strict';

(function () {

  var indexView = document.getElementById('index-view');
  var topicView = document.getElementById('topic-view');
  var errorView = document.getElementById('feature-error');
  var cardsEl = document.getElementById('topic-cards');
  var searchEl = document.getElementById('topic-search');
  var titleEl = document.getElementById('topic-title');
  var summaryEl = document.getElementById('topic-summary');
  var countEl = document.getElementById('topic-count');
  var entriesEl = document.getElementById('topic-entries');

  var allTopics = [];
  var langData = null;
  var entryCache = {};

  /* ---------- 工具 ---------- */
  var UI = window.PL_UI || {};
  function t(key) { return UI[key] || key; }

  function esc(s) {
    return String(s).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }

  function parseYear(dateStr) {
    if (!dateStr) return 9999;
    var parts = String(dateStr).split('-');
    var y = Number(parts[0]);
    if (isNaN(y)) return 9999;
    var m = parts.length > 1 ? Number(parts[1]) : 1;
    var d = parts.length > 2 ? Number(parts[2]) : 1;
    return y + (m - 1) / 12 + (d - 1) / 365.25;
  }

  /* ---------- 数据加载 ---------- */
  // 语言数据由 SSG 注入（#pl-langs-data），替代逐文件 fetch
  function loadLanguages() {
    return new Promise(function (resolve, reject) {
      var el = document.getElementById('pl-langs-data');
      if (!el) { reject(new Error('pl-langs-data not found')); return; }
      try {
        var languages = JSON.parse(el.textContent);
        var langById = {};
        languages.forEach(function (lang) { langById[lang.id] = lang; });
        resolve({ metas: languages, langById: langById });
      } catch (e) { reject(e); }
    });
  }

  /* ---------- 匹配：一个主题 → 各语言的引入条目 ---------- */
  function buildEntries(topic) {
    if (topic.id in entryCache) return entryCache[topic.id];

    var map = {};

    // 1) 数据匹配：特性名命中别名时记录该语言最早引入的版本
    langData.metas.forEach(function (meta) {
      var lang = langData.langById[meta.id];
      if (!lang || !lang.releases) return;
      lang.releases.forEach(function (rel) {
        (rel.features || []).forEach(function (f) {
          if (!TOPICS.match(topic, f.name)) return;
          var e = {
            langId: meta.id, langName: meta.name, color: meta.color,
            version: rel.version, date: rel.date,
            featureName: f.name, description: f.description,
            lines: null, fromData: true
          };
          if (!map[meta.id] || parseYear(e.date) < parseYear(map[meta.id].date)) map[meta.id] = e;
        });
      });
    });

    // 2) 片段条目：补充无数据匹配的语言；或数据匹配较晚时以片段的引入时间为准
    Object.keys(topic.code || {}).forEach(function (langId) {
      var c = topic.code[langId];
      var meta = null;
      for (var i = 0; i < langData.metas.length; i++) {
        if (langData.metas[i].id === langId) { meta = langData.metas[i]; break; }
      }
      if (!meta) return;
      if (map[langId]) {
        if (c.date && parseYear(c.date) < parseYear(map[langId].date)) {
          map[langId] = {
            langId: langId, langName: meta.name, color: meta.color,
            version: c.since || '', date: c.date,
            featureName: null, description: null, fromData: false
          };
        }
        map[langId].lines = c.lines || null;
        map[langId].verified = c.verified || null;
      } else {
        map[langId] = {
          langId: langId, langName: meta.name, color: meta.color,
          version: c.since || '', date: c.date || '',
          featureName: null, description: null,
          lines: c.lines || null, verified: c.verified || null, fromData: false
        };
      }
    });

    var entries = Object.keys(map).map(function (k) { return map[k]; })
      .sort(function (a, b) { return parseYear(a.date) - parseYear(b.date); });
    entryCache[topic.id] = entries;
    return entries;
  }

  /* ---------- 渲染 ---------- */
  function cardHtml(topic) {
    var count = buildEntries(topic).length;
    var href = "features/" + encodeURIComponent(topic.id) + "/"
    return '<div class="topic-card" >' +
      '<h2><a href="'+ href +'">' + esc(topic.name) + '</a>' +
      (topic.nameEn && topic.nameEn !== topic.name ? '<span class="en">' + esc(topic.nameEn) + '</span>' : '') +
      '</h2>' +
      '<p>' + esc(topic.summary) + '</p>' +
      '<span class="count">' + count + ' ' + t('statsSuffix') + '</span>' +
      '</div>';
  }

  function renderIndex() {
    indexView.hidden = false;
    topicView.hidden = true;
    errorView.hidden = true;
    document.title = t('featuresTitle') + ' · PL-TL';
    var term = (searchEl.value || '').trim().toLowerCase();
    var shown = allTopics.filter(function (t) {
      if (!term) return true;
      return (t.name + ' ' + t.nameEn + ' ' + t.summary).toLowerCase().indexOf(term) >= 0;
    });
    cardsEl.innerHTML = shown.map(cardHtml).join('') ||
      '<p class="empty-note">' + esc(t('noMatchFeature')) + '</p>';
  }

  function entryHtml(e, isPinned) {
    var href = 'language/' + encodeURIComponent(e.langId) + '/' +
      (e.fromData && e.version ? '#v' + encodeURIComponent(e.version) : '');
    var version = e.version || '';
    var meta = [version, e.date].filter(Boolean).join(' · ');
    var desc = e.description ? '<p class="feature-desc">' + esc(e.description) + '</p>' : '';
    var code = (e.lines && e.lines.length)
      ? '<pre class="code"><code>' + esc(e.lines.join('\n')) + '</code></pre>'
      : '';
    var badge = isPinned ? '<span class="pin-badge">' + esc(t('currentLang')) + '</span>' : '';
    var verified = e.verified
      ? '<span class="code-verified">' + esc(t('verifiedOn')) + ' ' + esc(e.verified) + t('parenL') + esc(t('firstSupport')) + t('colon') + esc(e.version || e.since || '—') + t('parenR') + '</span>'
      : '';
    return '<li class="topic-entry' + (isPinned ? ' pinned' : '') + '" style="--lang-color:' + esc(e.color) + '">' +
      '<div class="topic-entry-head">' +
      '<span class="lang-dot"></span>' +
      '<a href="' + href + '">' + esc(e.langName) + '</a>' +
      badge +
      (meta ? '<span class="topic-version">' + esc(meta) + '</span>' : '') +
      '</div>' +
      desc + code + verified +
      '</li>';
  }

  function renderTopic(topic, sourceLang) {
    indexView.hidden = true;
    topicView.hidden = false;
    errorView.hidden = true;
    document.title = topic.name + ' · ' + t('featuresTitle') + ' · PL-TL';
    titleEl.innerHTML = esc(topic.name) +
      (topic.nameEn && topic.nameEn !== topic.name ? '<span class="en">' + esc(topic.nameEn) + '</span>' : '');
    summaryEl.textContent = topic.summary || '';
    var entries = buildEntries(topic);

    // 从语言详情页进入时，该语言的条目置顶
    var pinned = null;
    if (sourceLang) {
      for (var i = 0; i < entries.length; i++) {
        if (entries[i].langId === sourceLang) {
          pinned = entries.splice(i, 1)[0];
          break;
        }
      }
    }
    var ordered = pinned ? [pinned].concat(entries) : entries;
    countEl.textContent = ordered.length + ' ' + t('statsSuffix') + ' · ' + t('sortByIntro') +
      (pinned ? t('parenL') + pinned.langName + ' ' + t('pinnedSuffix') + t('parenR') : '');
    entriesEl.innerHTML = ordered.map(function (e) {
      return entryHtml(e, e === pinned);
    }).join('');
  }

  function fail(msg) {
    indexView.hidden = true;
    topicView.hidden = true;
    errorView.hidden = false;
    errorView.innerHTML = '<p>' + esc(msg) + '</p>' +
      '<a class="back" href="index.html">' + esc(t('backToOverview')) + '</a>';
  }

  /* ---------- 初始化 ---------- */
  function init() {
    Promise.all([TOPICS.load(), loadLanguages()])
      .then(function (results) {
        allTopics = results[0];
        langData = results[1];
        if (!allTopics.length) { fail(t('emptyTopics')); return; }

        searchEl.addEventListener('input', renderIndex);

        var params = new URLSearchParams(location.search);
        var topicId = params.get('topic') || window.PL_TOPIC;
        if (!topicId) { renderIndex(); return; }

        var topic = null;
        for (var i = 0; i < allTopics.length; i++) {
          if (allTopics[i].id === topicId) { topic = allTopics[i]; break; }
        }
        if (topic) renderTopic(topic, params.get('lang'));
        else renderIndex();   // 未知特性：回退到索引
      })
      .catch(function (err) {
        fail(t('loadFailed') + t('colon') + err.message);
      });
  }

  init();
})();
