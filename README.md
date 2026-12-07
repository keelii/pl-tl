# PL-TL · 编程语言时间线

[pl-tl.com](https://pl-tl.com) — 展示各种编程语言的版本发布历史与特性解释。

纯静态站点，无框架、无构建依赖：HTML + CSS + 原生 JS + JSON 数据。

## 结构

```
├── index.html        总览页：横向多泳道时间线（缩放/拖拽/筛选/按扩展名搜索）
├── language.html     详情页：单语言垂直时间线（?lang=<id>）
├── features.html     特性页：特性索引 + 单特性跨语言对比（?topic=<id>，含代码片段）
├── language/<id>/    预渲染静态语言页（SEO：独立 title/description/canonical/JSON-LD）
├── features/<id>/    预渲染静态特性页
├── sitemap.xml       由 tools/prerender.mjs 生成
├── robots.txt
├── css/style.css     全站样式（含深色模式）
├── js/               timeline.js / detail.js / features.js / topics.js（特性匹配）/ theme.js
├── data/             每种语言一个 JSON；index.json 由脚本生成；topics.json 为特性主题
└── tools/            build-index.mjs（生成索引+校验）/ prerender.mjs（SEO 预渲染+sitemap）
```

## SEO

- `tools/prerender.mjs` 为 24 种语言、18 个特性主题生成静态路径页（`/language/python/`、`/features/closure/`），每页独立 title / description / OG / canonical / JSON-LD（语言页含 SoftwareSourceCode + 作者），带 noscript 兜底；同时生成 sitemap.xml 与 robots.txt
- 全站 `<base href="/">` 统一资源解析；查询参数版（`language.html?lang=`）保留兼容
- 预渲染页通过 `window.PL_LANG` / `window.PL_TOPIC` 告知应用初始状态，JS 加载后接管渲染
- 新增/修改数据后：`node tools/build-index.mjs && node tools/prerender.mjs`

## 本地预览

fetch 需要真实 URL，直接双击 HTML 文件无法加载数据，请起一个静态服务：

```sh
python3 -m http.server 8080
# 打开 http://localhost:8080
```

## 数据格式

每种语言一个文件 `data/<id>.json`：

```json
{
  "id": "python",
  "name": "Python",
  "color": "#3776ab",
  "category": "脚本语言",
  "creator": "Guido van Rossum",
  "born": 1991,
  "website": "https://www.python.org",
  "description": "2~3 句中文介绍",
  "releases": [
    {
      "version": "3.13",
      "date": "2024-10-07",
      "summary": "一句话概括",
      "features": [
        { "name": "中文名 (English Term)", "description": "1~3 句中文解释" }
      ]
    }
  ]
}
```

- `date` 精确到日 `YYYY-MM-DD`，不确定就只写 `YYYY-MM`
- `releases` 按时间从旧到新排列（构建时校验）
- `categories` 为语言特性标签数组（多选），如 `["动态类型", "解释型", "脚本语言"]`；筛选标签收敛为 8 个通用维度：静态类型 / 动态类型 / 编译型 / 解释型 / 脚本语言 / 系统语言 / 函数式 / 面向对象——更细粒度的语言特征（惰性求值、Actor 模型、多重派发、数组编程、可嵌入、单线程等）放在特性主题 `data/topics.json` 中
- `ext` 为文件扩展名数组（如 `["py"]`），总览页搜索按扩展名精确匹配
- `people` 可选：创始人纪念点（`born`/`died`，仅收录有据可查的日期；无公开资料的创始人不写），总览页泳道下方以 ◇ 诞生 / ◆ 逝世 标记
- `origins` 可选：首发之前的起源事件（`{date, text}`），仅收录当事人自述或有官方记录可考的故事，如 Python 的圣诞假期项目；总览页泳道上方以 ✦ 标记，详情页展示「起源」卡片

## 特性主题

`data/topics.json` 定义特性对比页的主题（如闭包、泛型、async/await）：

- `aliases`：别名列表，用于在各语言数据的特性名中匹配；纯英文别名按词边界匹配
- `code`：各语言的代码片段与引入版本，`since` + `date` 用于无数据匹配的语言或更正数据匹配的时间

## 新增语言

1. 创建 `data/<id>.json`（照抄现有文件的格式，含 `ext` 字段）
2. 运行 `node tools/build-index.mjs` 重新生成索引
3. 刷新页面即可

## 部署

任意静态托管（GitHub Pages、Netlify、Vercel 等）直接上传本目录即可，无需构建步骤。
