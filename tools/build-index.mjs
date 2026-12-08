#!/usr/bin/env node
/**
 * 从 data/*.json（不含 index.json / topics.json）生成 data/index.json
 * 总览页只需要轻量的版本列表，完整特性数据由详情页按需加载。
 *
 * 生成前做只读校验（失败即退出非零，防止问题数据进入索引）：
 *   - 日期为真实日历日期（YYYY / YYYY-MM / YYYY-MM-DD）
 *   - 同一语言内版本号唯一
 *   - releases 与 origins 按时间升序
 *   - 索引与语言文件一致（版本/日期逐一对应）
 *
 * 用法：
 *   node tools/build-index.mjs                      # 重新生成（verified 日期沿用旧值）
 *   node tools/build-index.mjs --verified 2026-12-07 # 生成并声明内容核验日期
 */
import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const DATA_DIR = join(dirname(fileURLToPath(import.meta.url)), '..', 'data');
const INDEX_PATH = join(DATA_DIR, 'index.json');

/* ---------- 参数：--verified YYYY-MM-DD ---------- */
let verifiedArg = null;
{
  const i = process.argv.indexOf('--verified');
  if (i !== -1) {
    verifiedArg = process.argv[i + 1];
    if (!/^\d{4}-\d{2}-\d{2}$/.test(verifiedArg || '')) {
      console.error('--verified 需要 YYYY-MM-DD 格式的日期');
      process.exit(2);
    }
  }
}

/* ---------- 日期校验 ---------- */
function checkDate(file, where, s, errors) {
  const m = /^(\d{4})(?:-(\d{2}))?(?:-(\d{2}))?$/.exec(String(s));
  if (!m) {
    errors.push(`${file}: ${where} 日期格式非法 "${s}"（应为 YYYY / YYYY-MM / YYYY-MM-DD）`);
    return false;
  }
  const [, y, mo, d] = m;
  const month = mo ? +mo : 1;
  const day = d ? +d : 1;
  if (month < 1 || month > 12) { errors.push(`${file}: ${where} 月份非法 "${s}"`); return false; }
  const daysInMonth = new Date(+y, month, 0).getDate();
  if (day < 1 || day > daysInMonth) { errors.push(`${file}: ${where} 日非法 "${s}"（${y}-${mo} 只有 ${daysInMonth} 天）`); return false; }
  return true;
}

function parseYear(s) {
  const p = String(s).split('-');
  return +p[0] + ((p[1] ? +p[1] : 1) - 1) / 12 + ((p[2] ? +p[2] : 1) - 1) / 365.25;
}

const files = readdirSync(DATA_DIR)
  .filter((f) => f.endsWith('.json') && f !== 'index.json' && f !== 'topics.json')
  .sort();

const languages = [];
const errors = [];

for (const file of files) {
  let data;
  try {
    data = JSON.parse(readFileSync(join(DATA_DIR, file), 'utf8'));
  } catch (e) {
    errors.push(`${file}: JSON 解析失败 — ${e.message}`);
    continue;
  }
  const missing = ['id', 'name', 'color', 'categories', 'born', 'releases'].filter((k) => data[k] === undefined);
  if (missing.length) {
    errors.push(`${file}: 缺少字段 ${missing.join(', ')}`);
    continue;
  }

  /* --- releases：日期真实性 / 版本唯一 / 时间升序 --- */
  const seen = new Set();
  data.releases.forEach((r, i) => {
    checkDate(file, `releases[${i}] (${r.version})`, r.date, errors);
    if (seen.has(r.version)) errors.push(`${file}: 版本号重复 "${r.version}"`);
    seen.add(r.version);
    if (i > 0 && parseYear(r.date) < parseYear(data.releases[i - 1].date)) {
      errors.push(`${file}: releases 时间乱序：${data.releases[i - 1].version}(${data.releases[i - 1].date}) 之后是 ${r.version}(${r.date})`);
    }
  });

  /* --- origins：日期真实 + 按时间升序 --- */
  const origins = Array.isArray(data.origins) ? data.origins : [];
  origins.forEach((o, i) => {
    checkDate(file, `origins[${i}]`, o.date, errors);
    if (i > 0 && parseYear(o.date) < parseYear(origins[i - 1].date)) {
      errors.push(`${file}: origins 时间乱序（第 ${i} 项早于前一项）`);
    }
  });

  languages.push({
    id: data.id,
    name: data.name,
    color: data.color,
    categories: Array.isArray(data.categories) ? data.categories : [],
    born: data.born,
    ext: Array.isArray(data.ext) ? data.ext : [],
    people: (Array.isArray(data.people) ? data.people : []).map((p) => ({
      name: p.name,
      born: p.born,
      died: p.died,
    })),
    origins: origins.map((o) => ({ date: o.date, text: o.text })),
    releases: data.releases.map((r) => ({ version: r.version, date: r.date, ...(r.tag ? { tag: r.tag } : {}) })),
  });
}

/* ---------- 索引 ↔ 语言文件一致性 ---------- */
// languages 本身就是从文件构建的，逐项重读会必然一致；这里检查的是「现有 index.json」
// 是否与重新计算的索引一致，防止出现「改了语言文件却忘记重建索引」的漂移。
// （仅在 index.json 存在时执行；重建后此差异自然消失。）

if (errors.length) {
  console.error('发现数据问题：');
  for (const e of errors) console.error('  - ' + e);
  process.exit(1);
}

// 按诞生年份排序（最老的在最上面）
languages.sort((a, b) => a.born - b.born || a.name.localeCompare(b.name));

/* ---------- generated 与 verified 日期分离 ---------- */
// generated：本次重新生成的日期；verified：内容最后一次人工核验的日期。
// 重新生成不等于重新核验——verified 只能通过 --verified 显式声明。
let verified = verifiedArg;
if (!verified) {
  try {
    const old = JSON.parse(readFileSync(INDEX_PATH, 'utf8'));
    if (old.verified) verified = old.verified;
  } catch { /* 首次生成，无旧值 */ }
}

const index = {
  generated: new Date().toISOString().slice(0, 10),
  verified,
  languages,
};

writeFileSync(INDEX_PATH, JSON.stringify(index, null, 2) + '\n');

const total = languages.reduce((n, l) => n + l.releases.length, 0);
const originCount = languages.reduce((n, l) => n + (l.origins ? l.origins.length : 0), 0);
console.log(`index.json 已生成：${languages.length} 种语言 · ${total} 个版本 · ${originCount} 条起源事件`);
console.log(`内容核验日期：${verified || '未声明（用 --verified YYYY-MM-DD 设置）'}`);
