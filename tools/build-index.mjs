#!/usr/bin/env node
/**
 * 从 data/*.json（不含 index.json）生成 data/index.json
 * 总览页只需要轻量的版本列表，完整特性数据由详情页按需加载。
 *
 * 用法：node tools/build-index.mjs
 */
import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const DATA_DIR = join(dirname(fileURLToPath(import.meta.url)), '..', 'data');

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
    releases: data.releases.map((r) => ({ version: r.version, date: r.date })),
  });
}

if (errors.length) {
  console.error('发现数据问题：');
  for (const e of errors) console.error('  - ' + e);
  process.exit(1);
}

// 按诞生年份排序（最老的在最上面）
languages.sort((a, b) => a.born - b.born || a.name.localeCompare(b.name));

const index = {
  updated: new Date().toISOString().slice(0, 10),
  languages,
};

writeFileSync(join(DATA_DIR, 'index.json'), JSON.stringify(index, null, 2) + '\n');

const total = languages.reduce((n, l) => n + l.releases.length, 0);
console.log(`index.json 已生成：${languages.length} 种语言 · ${total} 个版本`);
