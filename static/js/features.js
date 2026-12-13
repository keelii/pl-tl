/* 特性对比页：内容已 SSG 渲染，本脚本只做交互增强
   - 索引页：搜索框实时过滤卡片（支持 ?q= 预填、?topic= 旧链接跳转）
   - 主题页：?lang= 来源语言条目置顶（文案由 SSG 以 data-* 注入）；搜索输入跳回索引页继续过滤 */
'use strict';

(function () {

  var cardsEl = document.getElementById('topic-cards');
  var searchEl = document.getElementById('topic-search');

  /* ---------- 索引页：过滤卡片 ---------- */
  if (cardsEl) {
    var params = new URLSearchParams(location.search);

    // 旧链接 /features/?topic=closure → 跳转主题页
    var topicId = params.get('topic');
    if (topicId && /^[a-z0-9-]+$/.test(topicId)) {
      location.replace(topicId);
      return;
    }

    var emptyEl = document.getElementById('feature-empty');
    var cards = Array.prototype.slice.call(cardsEl.querySelectorAll('.topic-card'));
    var groups = Array.prototype.slice.call(cardsEl.querySelectorAll('.topic-group'));

    function filter() {
      var term = (searchEl.value || '').trim().toLowerCase();
      var shown = 0;
      cards.forEach(function (card) {
        var hit = !term || card.textContent.toLowerCase().indexOf(term) >= 0;
        card.hidden = !hit;
        if (hit) shown++;
      });
      // 分组视图：组内无可见卡片时整组隐藏
      groups.forEach(function (group) {
        group.hidden = !group.querySelector('.topic-card:not([hidden])');
      });
      if (emptyEl) emptyEl.hidden = shown > 0;
    }

    if (params.get('q')) searchEl.value = params.get('q');
    searchEl.addEventListener('input', filter);
    filter();
    return;
  }

  /* ---------- 主题页：?lang= 置顶 ---------- */
  var entriesEl = document.getElementById('topic-entries');
  var countEl = document.getElementById('topic-count');
  if (!entriesEl) return;

  var lang = new URLSearchParams(location.search).get('lang');
  if (lang) {
    var pinned = entriesEl.querySelector('.topic-entry[data-lang-id="' + CSS.escape(lang) + '"]');
    if (pinned) {
      var D = entriesEl.dataset;
      pinned.classList.add('pinned');
      var head = pinned.querySelector('.topic-entry-head');
      if (head && !head.querySelector('.pin-badge')) {
        var badge = document.createElement('span');
        badge.className = 'pin-badge';
        badge.textContent = D.currentLang;
        head.appendChild(badge);
      }
      entriesEl.insertBefore(pinned, entriesEl.firstChild);
      if (countEl) {
        countEl.textContent = countEl.textContent +
          (D.parenL || '(') + pinned.querySelector('.topic-entry-head a').textContent + ' ' + (D.pinned || '') + (D.parenR || ')');
      }
    }
  }

  /* 搜索输入 → 跳回索引页继续过滤 */
  if (searchEl) {
    searchEl.addEventListener('input', function () {
      var term = (searchEl.value || '').trim();
      if (term) location.href = './?q=' + encodeURIComponent(term);
    });
  }
})();

