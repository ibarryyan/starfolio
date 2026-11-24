SHELL := /bin/bash
GO ?= go
BINARY := bin/starfolio

.DEFAULT_GOAL := help
.PHONY: help env web build run dev-backend dev-frontend test clean docker docker-down

help: ## 显示可用命令
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'

env: ## 从 .env.example 生成本地 .env（已存在则跳过）
	@test -f .env || cp .env.example .env && echo ".env ready"

web: ## 安装依赖并构建前端到 web/dist
	cd web && npm ci --no-audit --no-fund && npm run build

build: web ## 构建前端 + 后端二进制
	@mkdir -p bin
	CGO_ENABLED=0 $(GO) build -o $(BINARY) ./cmd/starfolio
	@echo "built: $(BINARY)"

run: env ## 直接运行服务（需先构建前端）
	CGO_ENABLED=0 $(GO) run ./cmd/starfolio

dev-backend: env ## 开发模式：只启动后端 :8080
	CGO_ENABLED=0 $(GO) run ./cmd/starfolio

dev-frontend: ## 开发模式：启动 Vite :5173（/api 代理到 :8080）
	cd web && npm run dev

test: web ## 编译检查 + 前端构建校验（自动安装依赖）
	CGO_ENABLED=0 $(GO) vet ./...
	CGO_ENABLED=0 $(GO) build ./...

clean: ## 清理构建产物与依赖，回到纯源码状态
	rm -rf bin web/dist web/node_modules

docker: env ## Docker Compose 构建并启动
	docker compose up -d --build

docker-down: ## 停止 Docker Compose
	docker compose down
