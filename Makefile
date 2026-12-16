# 错题本构建脚本
# 前端：构建到 backend/web/dist（vite outDir）
# 后端：go:embed 嵌入 dist，交叉编译三平台

GOOS   ?= $(shell go env GOOS)
GOARCH ?= $(shell go env GOARCH)
VERSION ?= 0.1.0-dev
BIN     := cuotiben
LDFLAGS := -s -w
# Windows 可执行文件后缀
ifeq ($(GOOS),windows)
EXT := .exe
else
EXT :=
endif

.PHONY: all frontend backend build run dev clean cross build-windows build-desktop-mac build-desktop-linux cuotiben4win

all: frontend backend

## 前端构建（产物输出到 backend/web/dist）
frontend:
	cd frontend && npm install && npm run build

## 后端编译（当前平台）
backend:
	cd backend && CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o dist/$(BIN)-$(GOOS)-$(GOARCH)$(EXT) ./cmd/cuotiben

## 构建（前端+后端）
build: frontend backend

## 运行
run: backend
	./backend/dist/$(BIN)-$(GOOS)-$(GOARCH)$(EXT) serve --open --port 18080

## 前端开发模式（热更新，代理 /api 到后端 18080）
dev-frontend:
	cd frontend && npm run dev

## 后端开发模式
dev-backend:
	cd backend && go run ./cmd/cuotiben serve --debug --port 18080

## Windows 桌面版后端：交叉编译到 desktop/bin/（Electron 壳 extraResources 用）
build-windows: frontend
	VERSION=$(VERSION) bash scripts/build-desktop-server.sh windows amd64

## macOS 桌面版后端：按当前机器架构编译到 desktop/bin/（Electron 壳 extraResources 用）
build-desktop-mac: frontend
	VERSION=$(VERSION) bash scripts/build-desktop-server.sh darwin $$(go env GOARCH)

## Linux 桌面版后端：交叉编译到 desktop/bin/（Electron 壳 extraResources 用）
build-desktop-linux: frontend
	VERSION=$(VERSION) bash scripts/build-desktop-server.sh linux amd64

## Windows 发行目录：构建前端 + 交叉编译制品到 cuotiben4win/（含启动脚本 start.bat）
cuotiben4win:
	bash cuotiben4win/build.sh

## 交叉编译三平台
cross: frontend
	@mkdir -p backend/dist
	cd backend && CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o ../dist/$(BIN)-darwin-arm64      ./cmd/cuotiben
	cd backend && CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o ../dist/$(BIN)-darwin-amd64      ./cmd/cuotiben
	cd backend && CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o ../dist/$(BIN)-linux-amd64       ./cmd/cuotiben
	cd backend && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o ../dist/$(BIN)-windows-amd64.exe ./cmd/cuotiben
	@echo "交叉编译完成，产物在 dist/"

## 清理
clean:
	rm -rf backend/dist dist frontend/node_modules
	@echo "已清理构建产物（保留 web/dist 占位 index.html 以便后端独立编译）"
