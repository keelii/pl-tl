# PL-TL · 编程语言时间线

[pl-tl.com](https://pl-tl.com) — 展示各种编程语言的版本发布历史与特性解释。

纯静态站点，无框架、无构建依赖：HTML + CSS + 原生 JS + JSON 数据。

## 结构

```
├── index.html        总览页：横向多泳道时间线（缩放/拖拽/筛选）
├── language.html     详情页：单语言垂直时间线（?lang=<id>）
├── css/style.css     全站样式（含深色模式）
├── js/               timeline.js（总览）/ detail.js（详情）/ theme.js（主题）
├── data/             每种语言一个 JSON；index.json 由脚本生成
└── tools/            build-index.mjs（生成索引）
```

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
- `releases` 按时间从旧到新排列
- `category` 取值：系统语言 / 脚本语言 / 数据科学 / Web 开发 / 托管语言 / 函数式

## 新增语言

1. 创建 `data/<id>.json`（照抄现有文件的格式）
2. 运行 `node tools/build-index.mjs` 重新生成索引
3. 刷新页面即可

## 部署

任意静态托管（GitHub Pages、Netlify、Vercel 等）直接上传本目录即可，无需构建步骤。
