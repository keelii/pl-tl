# PL-TL · 编程语言时间线

[pl-tl.com](https://pl-tl.com) — 展示各种编程语言的版本发布历史与特性解释。

基于 Go 自研静态站点生成器（SSG）+ MiniJinja-Go 模板：构建零 Node.js 依赖，产物为纯静态 HTML/CSS/JS，可部署到任意静态托管。

## 快速开始

```sh
# 构建 binary 并生成 dist/（需要 Go 1.27+）
make

# 只编译 cmd/pl-tl/pl-tl
make binary

# 只构建静态页面（先重编 binary，确保用的是最新源码）
make site

# 本地预览（默认 127.0.0.1:8080，可用 ADDR 覆盖）
make serve
make serve ADDR=127.0.0.1:8911
```

等价的原始命令：`cd cmd/pl-tl && go run . build --root ../..`。

构建产物输出到项目根目录 `dist/`（已入库作为部署源；改动数据/模板后需重新构建提交）。资源 URL 带内容哈希版本号（`?v=…`），文件不变 URL 不变、文件变 URL 必变，部署后浏览器不会使用缓存的旧 JS/CSS。

## 目录结构

```
├── cmd/pl-tl/          # Go SSG 生成器（独立 Go Module）
│   ├── main.go         # CLI：build / serve / version / help
│   ├── config/         # 站点配置（site.json）
│   ├── content/        # data/{locale}/ JSON 加载（map[string]any，零业务模型）
│   ├── i18n/           # locale 发现与 URL 前缀规则（默认 zh-CN 无前缀，en-US → /en-US/）
│   ├── generator/      # pages/ 扫描 + URL 映射 + 页面上下文 + 原子输出
│   ├── template/      # MiniJinja-Go 封装（t()/asset_url()/自动转义）
│   ├── seo/           # canonical/hreflang/sitemap/robots
│   └── server/         # 静态预览服务
├── data/              # 数据 ↔ 页面对应：data/{locale}/{dir}/{id}.json ↔ /{dir}/{id}/
│   ├── zh-CN/          # 中文内容（language/*.json + features/*.json + index.json）
│   └── en-US/          # 英文（同构）
├── pages/              # 模板文件名即路由：index.html → /dir/（尾斜杠），[x].html → /dir/{id}（无斜杠）
│   └── [locale]/       # 全 locale 共享模板（每 locale 渲染一份）
│       ├── index.html  # → / 与 /en-US/
│       ├── language/   # index.html → /language/；[filename].html → /language/python 等 24 页
│       └── features/   # index.html → /features/；[filename].html → /features/closure 等 18 页
├── templates/          # layouts/base.html + partials
├── static/             # css / js / images（原样复制到 dist）
├── site.json           # baseURL / defaultLocale / locales
└── dist/               # 构建产物（入库，作为部署源）
```

## 架构要点

- **pages/ 即路由**：零路由注册表；文件名即路由（`index.html` → 目录尾斜杠地址，`[任意名].html` 占位符 → 数据文件名展开）；`[locale]` 目录全 locale 共享；URL 语义：尾斜杠 = 目录，无尾斜杠 = 文件
- **每个 locale 完整数据**：`data/{locale}/` 独立维护，不做运行时合并与回退
- **SSG 服务端渲染**：语言详情页等内容为构建期完整 HTML；JS 只负责交互增强（时间轴缩放拖拽、筛选、tooltip）
- **数据注入替代 fetch**：页面数据经 `<script type="application/json">` 注入（如 `#pl-data`），JS 岛零网络请求
- **原子化输出**：临时目录构建成功后才替换 `dist`，失败保留旧产物
- **构建确定性**：相同输入产生相同输出（排序遍历、固定缩进）

## 数据格式

每种语言一个 JSON（`data/{locale}/language/{id}.json`，文件名即路由 id）：

```json
{
  "id": "python",
  "name": "Python",
  "color": "#3776ab",
  "categories": ["动态类型", "解释型", "脚本语言"],
  "creator": "Guido van Rossum",
  "born": 1991,
  "ext": ["py"],
  "website": "https://www.python.org",
  "description": "2~3 句介绍",
  "governance": "治理机制与发布节奏说明",
  "people": [{ "name": "Guido van Rossum", "born": "1956-01-31" }],
  "origins": [{ "date": "1989-12", "text": "起源故事" }],
  "releases": [
    {
      "version": "3.14",
      "date": "2025-10-07",
      "tag": "自由线程",
      "summary": "一句话概括",
      "features": [
        { "name": "中文名 (English Term)", "description": "1~3 句解释" }
      ]
    }
  ]
}
```

每个特性主题一个 JSON（`data/{locale}/features/{id}.json`）：跨语言特性对比（闭包、泛型、async/await 等 18 个主题），每语言含代码片段。

UI 文案 `data/{locale}/index.json`：站点标题与界面字典（对应首页模板）。

**对应关系一览**：

| 数据 | 模板 | URL |
|---|---|---|
| `data/{locale}/index.json` | `pages/[locale]/index.html` | `/` |
| `data/{locale}/language/*.json` | `pages/[locale]/language/[filename].html` | `/language/{id}` |
| `data/{locale}/features/*.json` | `pages/[locale]/features/[filename].html` | `/features/{id}` |

## 新增语言

1. 在对应目录创建一个 JSON 文件（照抄现有格式）：`data/zh-CN/language/{id}.json` 或 `data/zh-CN/features/{id}.json`
2. `make` 重建——路由、列表页、sitemap 由文件名自动展开

## 部署

任意静态托管（GitHub Pages / Netlify / Vercel / CDN）直接上传 `dist/`，无需构建环境。
