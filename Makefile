# PL-TL 构建入口
#
#   make            构建 binary 并生成 dist/
#   make binary     只编译 cmd/pl-tl/pl-tl
#   make site       构建 dist/（先重编 binary，杜绝陈旧二进制构建出旧页面）
#   make serve      本地预览（ADDR=127.0.0.1:8080 可覆盖，如 make serve ADDR=:8911）
#   make test       运行 Go 测试
#   make clean      删除编译产物（cmd/pl-tl/pl-tl；dist/ 已入库作为部署源，不清理）

BINARY := cmd/pl-tl/pl-tl
ADDR   ?= 127.0.0.1:8080

.PHONY: all binary site serve test clean

all: binary site

binary:
	go -C cmd/pl-tl build -trimpath .

site: binary
	$(BINARY) build --root .

serve: binary site
	$(BINARY) serve --root . --addr $(ADDR)

test:
	go -C cmd/pl-tl test ./...

clean:
	rm -f $(BINARY)
