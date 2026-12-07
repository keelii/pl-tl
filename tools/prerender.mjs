#!/usr/bin/env node
/**
 * SEO 预渲染：为每种语言与每个特性主题生成静态页面
 *   language/<id>/index.html   ← language.html?lang=<id>
 *   features/<id>/index.html   ← features.html?topic=<id>
 *
 * 每页：独立 title / description / og / canonical / JSON-LD + noscript 兜底内容。
 * body 复用原页 DOM（含脚本），通过 window.PL_LANG / window.PL_TOPIC 告知应用初始状态，
 * 并以 <base href="/"> 保证相对资源与 fetch 在子路径下正常解析。
 * 同时生成 sitemap.xml。
 *
 * 用法：node tools/prerender.mjs
 */
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..');
const DATA_DIR = join(ROOT, 'data');
const SITE = 'https://pl-tl.com';

const escapeHtml = (s) =>
  String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

/* ---------- 数据 ---------- */
const index = JSON.parse(readFileSync(join(DATA_DIR, 'index.json'), 'utf8'));
const topics = JSON.parse(readFileSync(join(DATA_DIR, 'topics.json'), 'utf8')).topics;

/* ---------- 原 body 内容（原样复用，含脚本） ---------- */
function bodyOf(file) {
  return readFileSync(join(ROOT, file), 'utf8')
    .replace(/^[\s\S]*?<\/head>\s*/, '')
    .replace(/^<body>\s*/, '')
    .replace(/<\/body>[\s\S]*$/, '');
}
const langBody = bodyOf('language.html');
const topicBody = bodyOf('features.html');

/* ---------- 公共 head 片段 ---------- */
function head({ title, desc, url, jsonld, bootstrap }) {
  return `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<base href="/">
<title>${escapeHtml(title)}</title>
<meta name="description" content="${escapeHtml(desc)}">
<link rel="canonical" href="${url}">
<meta property="og:site_name" content="PL-TL">
<meta property="og:type" content="article">
<meta property="og:title" content="${escapeHtml(title)}">
<meta property="og:description" content="${escapeHtml(desc)}">
<meta property="og:url" content="${url}">
<meta name="twitter:card" content="summary">
<link rel="icon" type="image/svg+xml" href="favicon.svg">
<link rel="stylesheet" href="css/style.css">
${jsonld ? `<script type="application/ld+json">\n${JSON.stringify(jsonld)}\n</script>` : ''}
<script>${bootstrap}</script>
</head>
`;
}

/* ---------- 语言页 ---------- */
function buildLangPage(l) {
  const url = `${SITE}/language/${l.id}/`;
  const n = l.releases.length;
  const first = l.releases[0].date.slice(0, 4);
  const last = l.releases[l.releases.length - 1].date.slice(0, 4);
  const title = `${l.name} 版本发布时间线：${first}–${last} 年 ${n} 个里程碑版本 · PL-TL`;
  const desc = `${l.name} 从 ${first} 到 ${last} 共 ${n} 个里程碑版本的完整时间线，逐版本列出新特性与解释。`;
  const jsonld = {
    '@context': 'https://schema.org',
    '@type': 'SoftwareSourceCode',
    name: l.name,
    url,
    dateCreated: String(l.born),
    ...(l.ext.length ? { runtimePlatform: l.ext.map((e) => '.' + e).join(' ') } : {}),
    ...(l.people.length
      ? {
          author: l.people.map((p) => ({
            '@type': 'Person',
            name: p.name,
            ...(p.born ? { birthDate: p.born } : {}),
            ...(p.died ? { deathDate: p.died } : {}),
          })),
        }
      : {}),
  };
  const noscript = `
<noscript>
  <main class="detail">
    <h1>${escapeHtml(l.name)}</h1>
    <p>${escapeHtml(desc)}</p>
    <ul>
${l.releases.map((r) => `      <li><strong>${escapeHtml(r.version)}</strong>（${escapeHtml(r.date)}）</li>`).join('\n')}
    </ul>
    <p><a href="/">← 返回总览</a></p>
  </main>
</noscript>
`;
  return head({ title, desc, url, jsonld, bootstrap: `window.PL_LANG=${JSON.stringify(l.id)};` }) +
    '<body>\n' + langBody + '\n' + noscript + '</body>\n</html>\n';
}

/* ---------- 主题页 ---------- */
function buildTopicPage(t) {
  const url = `${SITE}/features/${t.id}/`;
  const title = `${t.name}（${t.nameEn}）跨语言对比 · PL-TL`;
  const desc = `「${t.name}」在各主流编程语言中的引入时间对比与代码示例。`;
  const noscript = `
<noscript>
  <main class="features">
    <h1>${escapeHtml(t.name)}</h1>
    <p>${escapeHtml(t.summary)}</p>
    <p><a href="/features.html">← 全部特性</a></p>
  </main>
</noscript>
`;
  return head({ title, desc, url, jsonld: null, bootstrap: `window.PL_TOPIC=${JSON.stringify(t.id)};` }) +
    '<body>\n' + topicBody + '\n' + noscript + '</body>\n</html>\n';
}

/* ---------- 生成 ---------- */
let count = 0;
for (const l of index.languages) {
  const dir = join(ROOT, 'language', l.id);
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, 'index.html'), buildLangPage(l));
  count++;
}
for (const t of topics) {
  const dir = join(ROOT, 'features', t.id);
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, 'index.html'), buildTopicPage(t));
  count++;
}

/* ---------- sitemap.xml ---------- */
const urls = [
  { loc: `${SITE}/`, priority: '1.0' },
  { loc: `${SITE}/features.html`, priority: '0.9' },
  ...index.languages.map((l) => ({ loc: `${SITE}/language/${l.id}/`, priority: '0.8' })),
  ...topics.map((t) => ({ loc: `${SITE}/features/${t.id}/`, priority: '0.7' })),
];
const sitemap = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${urls.map((u) => `  <url><loc>${u.loc}</loc><priority>${u.priority}</priority></url>`).join('\n')}
</urlset>
`;
writeFileSync(join(ROOT, 'sitemap.xml'), sitemap);

/* ---------- robots.txt ---------- */
writeFileSync(join(ROOT, 'robots.txt'), `User-agent: *
Allow: /
Sitemap: ${SITE}/sitemap.xml
`);

console.log(`预渲染 ${count} 个静态页面 + sitemap.xml（${urls.length} 个 URL）+ robots.txt`);
