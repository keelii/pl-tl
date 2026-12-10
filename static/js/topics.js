/* 特性主题：加载 data/topics.json 与别名匹配（features.js / detail.js 共用） */
'use strict';

var TOPICS = (function () {
  var cache = null;

  function escapeRe(s) {
    return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  }

  /* 特性名是否属于某主题：纯 ASCII 别名按词边界匹配（避免 auto 误伤 automatic），
     含中文的别名按子串匹配 */
  function match(topic, featureName) {
    var name = String(featureName).toLowerCase();
    return (topic.aliases || []).some(function (alias) {
      var a = String(alias).toLowerCase();
      if (!a) return false;
      if (/^[\x21-\x7e]+$/.test(a)) {
        return new RegExp('\\b' + escapeRe(a) + '\\b').test(name);
      }
      return name.indexOf(a) >= 0;
    });
  }

  function load() {
    if (cache) return Promise.resolve(cache);
    return new Promise(function (resolve, reject) {
      var el = document.getElementById('pl-topics-data');
      if (!el) { reject(new Error('pl-topics-data not found')); return; }
      try {
        var data = JSON.parse(el.textContent);
        cache = data.topics || [];
        resolve(cache);
      } catch (e) { reject(e); }
    });
  }

  return { load: load, match: match };
})();
