# Makefile for Bet Server - 构建和文档管理

# 变量定义
CMD_DIR := cmd
DOCS_DIR := docs
SWAG := swag
BINARY_NAME := bet-server
BUILD_DIR := bin
GO_VERSION := 1.24

# 颜色输出
RED := \033[0;31m
GREEN := \033[0;32m
YELLOW := \033[0;33m
BLUE := \033[0;34m
NC := \033[0m # No Color

.PHONY: help
help: ## 显示帮助信息
	@echo "$(BLUE)Bet Server - Makefile工具$(NC)"
	@echo ""
	@echo "$(YELLOW)可用命令:$(NC)"
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z_-]+:.*?## / {printf "  $(GREEN)%-15s$(NC) %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: all
all: build ## 默认目标：构建应用程序

.PHONY: build
build: ## 构建应用程序
	@echo "$(BLUE)开始构建应用程序...$(NC)"
	@mkdir -p $(BUILD_DIR)
	@GIT_COMMIT=$$(git describe --always --match=NeVeRmAtCh --dirty 2>/dev/null || git rev-parse --short HEAD 2>/dev/null || echo "unknown"); \
	CGO_ENABLED=0 go build -ldflags "-w -s -X=github.com/hashrace/bet-server/pkg/build.CurrentCommit=+git.$$(echo $$GIT_COMMIT | tr '-' '.')" -o $(BUILD_DIR)/$(BINARY_NAME) ./$(CMD_DIR)/api; \
	echo "$(GREEN)构建完成: $(BUILD_DIR)/$(BINARY_NAME)$(NC)"

.PHONY: clean
clean: ## 清理构建文件
	@echo "$(BLUE)清理构建文件...$(NC)"
	rm -rf $(BUILD_DIR)
	@echo "$(GREEN)构建文件已清理$(NC)"

.PHONY: run
run: build ## 构建并运行本地版本
	@echo "$(BLUE)运行应用程序...$(NC)"
	@./$(BUILD_DIR)/$(BINARY_NAME) --config ./configs/config-local.yaml

.PHONY: go-run
go-run: ## 使用 go run 直接运行程序（开发模式）
	@echo "$(BLUE)使用 go run 运行应用程序...$(NC)"
	@go run ./$(CMD_DIR)/api --config ./configs/config-local.yaml

.PHONY: swagger
swagger: ## 生成 Swagger 文档
	@echo "$(BLUE)生成 Swagger 文档...$(NC)"
	@if command -v $(SWAG) > /dev/null; then \
		$(SWAG) init -g $(CMD_DIR)/api/main.go -o $(DOCS_DIR) --parseInternal; \
		echo "$(GREEN)Swagger 文档已生成: $(DOCS_DIR)/$(NC)"; \
	else \
		echo "$(RED)swag 未安装，请先安装: go install github.com/swaggo/swag/cmd/swag@latest$(NC)"; \
	fi

.PHONY: clean-swagger
clean-swagger: ## 清理 Swagger 文档
	@echo "$(BLUE)清理 Swagger 文档...$(NC)"
	rm -rf $(DOCS_DIR)/docs.go $(DOCS_DIR)/swagger.json $(DOCS_DIR)/swagger.yaml
	@echo "$(GREEN)Swagger 文档已清理$(NC)"

.PHONY: deps
deps: ## 下载依赖
	@echo "$(BLUE)下载 Go 模块依赖...$(NC)"
	@go mod download
	@go mod tidy
	@echo "$(GREEN)依赖下载完成$(NC)"

.PHONY: test
test: ## 运行测试
	@echo "$(BLUE)运行测试...$(NC)"
	@go test -v ./...

.PHONY: docker-build
docker-build: ## 构建 Docker 镜像
	@echo "$(BLUE)构建 Docker 镜像...$(NC)"
	@docker build -t bet-server:latest .
	@echo "$(GREEN)Docker 镜像构建完成: bet-server:latest$(NC)"

# 默认目标
.DEFAULT_GOAL := all
