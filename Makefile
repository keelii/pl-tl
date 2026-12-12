# PL-TL 构建入口
#
#   make            构建 binary 并生成 dist/
#   make binary     只编译 cmd/pl-tl/pl-tl
#   make site       构建 dist/（先重编 binary，杜绝陈旧二进制构建出旧页面）
#   make serve      动态预览（实时渲染，无需先 build；ADDR=127.0.0.1:8080 可覆盖）
#   make deploy     本地构建并部署到 Cloudflare Workers（等价于 CI，需 wrangler 登录）
#   make test       运行 Go 测试
#   make clean      删除编译产物（cmd/pl-tl/pl-tl 与 dist/——均为本地构建，不入库）

BINARY := cmd/pl-tl/pl-tl
ADDR   ?= 127.0.0.1:8080

.PHONY: all binary site serve deploy test clean

all: binary site

binary:
	go -C cmd/pl-tl build -trimpath .

site: binary
	$(BINARY) build --root .

serve: binary site
	$(BINARY) serve --root . --addr $(ADDR)

deploy: site
	npx --yes wrangler deploy

test:
	go -C cmd/pl-tl test ./...

clean:
	rm -f $(BINARY)
	rm -rf dist
