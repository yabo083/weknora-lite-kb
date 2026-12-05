# WeKnora Lite KB（知识库引擎）部署说明

本包是 WeKnora 的 **KB-only** 发行版：只提供「知识库 + 文档检索」，不包含聊天、智能体、
IM、Embed、MCP、沙盒等能力，单进程零依赖，不需要 Docker / PostgreSQL / Redis。

## 包内容

```
weknora-lite-kb/
├── weknora-lite            # 后端二进制（内含 sqlite + anydoc 文档解析）
├── web/                    # 前端静态资源（构建时 base=/kb-proxy/）
├── config/                 # config.yaml 与内置提示词/模型预设
├── migrations/sqlite/      # SQLite 迁移，必须与二进制一起保留
├── .env.lite.example       # 配置模板
└── README.md               # 本文件
```

包内不含数据目录、源码与 `node_modules`；首次启动后在包根目录下生成 `./data/`。

## 零 Docker 启动

```bash
sha256sum -c weknora-lite-kb-linux-amd64.tar.gz.sha256
tar xzf weknora-lite-kb-linux-amd64.tar.gz
cd weknora-lite-kb

cp .env.lite.example .env.lite
chmod 600 .env.lite            # 内含 token，务必收紧权限
# 按下面「环境变量」一节编辑 .env.lite

./weknora-lite
```

**必须在包根目录启动**：`migrations/sqlite` 与 `config/` 都按相对路径查找。
需要从别处启动时，用 `ENV_FILE` 指定配置文件、`WEKNORA_WEB_DIR` 指定前端目录，
并在启动前 `cd` 到包根目录（或用服务管理器的 `WorkingDirectory`）。

默认监听 `127.0.0.1:8080`（`SERVER_HOST` / `SERVER_PORT` 可改）。健康检查：
`curl http://127.0.0.1:8080/health`。

## 环境变量

| 变量 | 必填值 / 说明 |
| --- | --- |
| `DB_DRIVER` | `sqlite`，使用本地 SQLite 数据库 |
| `DB_PATH` | 默认 `./data/weknora.db` |
| `RETRIEVE_DRIVER` | `sqlite`，FTS5 + sqlite-vec 本地检索 |
| `STORAGE_TYPE` | `local`，文件存本地磁盘 |
| `LOCAL_STORAGE_BASE_DIR` | 默认 `./data/files` |
| `STREAM_MANAGER_TYPE` | `memory`，不依赖 Redis |
| `WEKNORA_KB_ONLY` | `true`，关闭聊天/智能体/IM/MCP/沙盒等能力与路由 |
| `WEKNORA_LITE_SETUP_TOKEN` | 初始化令牌，见下节；未设置则无法自动初始化管理员 |
| `SERVER_HOST` | `127.0.0.1`，只监听本机；设为 `0.0.0.0` 才会对外暴露 |
| `SERVER_PORT` | HTTP 端口，默认 `8080` |
| `WEKNORA_PDF_OCR_MAX_PAGES` | 扫描 PDF 单次 OCR 页数上限，默认 40；`0` 关闭 OCR |
| `WEKNORA_PDF_OCR_LANG` | Tesseract 语言包，默认 `chi_sim`；可设 `chi_sim+eng` 等 |
| `WEKNORA_TESSDATA_DIR` | 自定义 tessdata 目录（需含 `chi_sim`/`eng` 语言包）；默认依次查找 `<可执行文件目录>/tessdata`、`./tessdata`、系统目录 |

首次启动建议同时设置 `JWT_SECRET` 与 `SYSTEM_AES_KEY`（`openssl rand -hex 16`），
否则每次重启会让已有会话/加密凭据失效。

## 支持的格式

进程内解析，无需 DocReader、Python、Docker：

- 文本类：`md` / `markdown` / `txt` / `csv` / `tsv` / `json` / `jsonl` / `ndjson` / `log`；
- 网页类：`html` / `htm` / `mhtml` / `mht`，以及直接提交 URL（SSRF 防护后抓取转 Markdown）；
- 代码与配置：`go/js/mjs/cjs/ts/tsx/jsx/py/java/c/cpp/rs/cs/php/rb/kt/swift/scala/sh/bash/zsh/sql/xml/toml/yaml/yml/ini/conf/css/scss/less/vue/svelte/lua/r/dart/ex/erl/hs/clj` 等；
- 思维导图：`xmind`（`content.json` 与旧版 `content.xml`）；
- Office/电子书：`docx/doc/wps/xlsx/xls/et/pptx/ppt/dps/epub/odt/ods/odp/rtf`（Rust anydoc，CGO 静态链接）；
- PDF：Poppler 工具链提取文本与内嵌图，按字体大小还原标题层级，扫描页自动 OCR；
- 图片：`jpg/jpeg/png/gif/bmp/tiff/webp`，无 VLM 时用本机 Tesseract 兜底并把文字写入 Markdown。

PDF 与图片 OCR 依赖宿主机可选的 `poppler-utils` 与 `tesseract-ocr` 可执行文件。
发行包已内置 tessdata_best 语言包（包内 `tessdata/`，与 `weknora-lite` 同级），
无需再安装语言包或设置环境变量；缺失可执行文件时 PDF 仍回退到 anydoc 文本层。
`GET /health` 的 `ocr` 字段报告 `ready`、`tessdataDir`、`tesseractFound` 与
`pdftoppmFound`，托管安装器可据此提示补装依赖。

## 初始化令牌（`WEKNORA_LITE_SETUP_TOKEN`）

Lite 版首次需要调用 `POST /api/v1/auth/auto-setup`（请求头
`X-WeKnora-Desktop-Token: <token>`）创建默认管理员与空间。令牌规则：

- 只通过**进程环境变量**或权限为 `600` 的环境文件（如 `.env.lite`）传递；
- 不要写进仓库、镜像、命令行参数、启动脚本或日志；
- 生成方式：`openssl rand -hex 32`；
- 泄露后立即更换并重启进程（令牌只在启动时读取一次）。

## 通过反向代理访问

前端产物以 `/kb-proxy/` 为 base 构建，页面与 API 请求都带该前缀。经网关提供页面时，
把 `/kb-proxy/` 映射到本服务根路径并**去掉前缀**（nginx 示例：
`location /kb-proxy/ { proxy_pass http://127.0.0.1:8080/; }`），这样
`/kb-proxy/assets/*` → `/assets/*`、`/kb-proxy/api/v1/*` → `/api/v1/*`。

不要直接用 `http://127.0.0.1:8080/` 打开页面：后端只按根路径提供静态文件，
不支持 `/kb-proxy/` 前缀，浏览器请求 `/kb-proxy/assets/*` 会拿到 SPA 回退的 HTML。
直接访问仅适用于 `/health` 与 `/api/v1/*`。

## 常用操作

- 升级：停止进程 → 用新包覆盖 `weknora-lite` / `web/` / `config/` / `migrations/` → 启动；
  `data/` 与 `.env.lite` 保留，迁移在启动时自动执行。
- 备份：停进程后整体复制 `data/` 目录（SQLite 库与文件）。
- 进程管理：用 systemd 时 `WorkingDirectory` 指向包根目录，`EnvironmentFile` 指向
  `600` 权限的 env 文件，`ExecStart` 指向包内 `weknora-lite`。
