# bet-server

[![Go Version](https://img.shields.io/badge/go-1.21+-00ADD8.svg?style=for-the-badge&logo=go)](https://golang.org/)
[![License](https://img.shields.io/badge/license-MIT-green.svg?style=for-the-badge)](https://opensource.org/licenses/MIT)
[![Go Report Card](https://goreportcard.com/badge/github.com/hashrace/bet-server?style=for-the-badge)](https://goreportcard.com/report/github.com/hashrace/bet-server)
[![Build Status](https://img.shields.io/github/actions/workflow/status/hashrace/bet-server/go.yml?branch=main&style=for-the-badge&logo=githubactions)](https://github.com/hashrace/bet-server/actions)

一个为预测市场打造的高性能、多租户、生产级的交易 API 中心。

`bet-server` 是一个基于 Go 和 Gin 框架构建的高性能、可扩展的预测市场 API 交易中心。它旨在作为上游服务，为多个接入商（租户）提供稳定、安全、实时的订单撮合、资金结算与内容管理等一站式解决方案。

---

## ✨ 核心特性

* 🚀 **高性能内存撮合引擎**:
    * 内置事件驱动的内存撮合引擎，采用跳表（Skip List）作为订单簿的核心数据结构，确保高效的价格排序和订单操作。
    * 支持 GTC（Good Till Canceled）等多种订单类型，并为限价单和市价单提供统一的处理流程。

* 🏢 **安全的多租户架构**:
    * 专为多接入商（Partner）设计，提供基于 `partner_api_keys` 的安全认证与数据隔离。
    * 实现了接入商级别的统一钱包系统，并支持通过 `partner_configs` 表实现手续费率等独立配置。

* 🔐 **S2S 安全接口 (S2S Secure API)**:
    * 提供专为服务器间通信设计的 ` /api/partner/*` 接口，用于安全地执行认证和交易操作。
    * 所有 S2S 通信均采用 `ApiKey` + `ApiSecret` 的认证模式，并使用 AES-GCM 对核心业务数据进行加密传输，有效防止中间人攻击和数据篡改。

* 🏦 **原子化账变与结算服务**:
    * 提供统一、安全的账变服务，所有资金操作均为数据库事务内的原子操作。
    * 采用数据库悲观锁 (`SELECT ... FOR UPDATE`) 机制，彻底杜绝高并发下的资金安全问题。
    * **结算自动清盘**：在话题结算时，系统会自动撤销所有未成交的挂单，并将冻结的资产（资金或持仓）返还给用户，确保结算的准确性。
    * `transactions` 表记录每一笔资金流水的完整快照，提供完整的审计追踪能力。

* 🤖 **自动化运维与风控 (Automated Operations & Risk Control)**:
    * **话题生命周期全自动化**：内置强大的定时任务调度器，可从模板库自动创建、关闭和结算话题，无需人工干预。
    * **僵尸订单自动巡检**：定时任务会自动检测并重新处理因意外情况卡在“处理中”状态的订单，保证订单的最终一致性。
    * **内置金融级对账服务**：提供独立的对账服务，可在每日定时或话题结算后即时触发，确保系统长周期运行的资金安全。
        * **份额守恒检查**：校验已结算话题的正反双方总股数是否相等。
        * **手续费守恒检查**：校验根据成交记录计算的理论手续费总额是否与账本记录的实际手续费总额一致。

* 🔭 **生产级的可观测性 (Observability)**:
    * 内置基于 [Zap](https://github.com/uber-go/zap) 的高性能结构化日志系统。
    * 通过 Gin 中间件自动为每一条请求注入唯一的 `TraceID`，并贯穿整个调用链路，包括所有 GORM 生成的 SQL 日志。
    * 内置慢查询监控，自动记录执行超时的 SQL 语句。

* 🛡️ **企业级安全中间件**:
    * 完备的 JWT 认证（用于C2S接口）与 S2S 加密认证。
    * 基于令牌桶算法的 IP 速率限制，有效防止暴力请求。
    * 内置 Panic 恢复机制，捕获未知异常并记录详细的堆栈信息。

* 🔧 **现代化工程实践**:
    * 采用清晰、可扩展的分层架构（Handler / Service / DAO）。
    * 全面使用 [Google Wire](https://github.com/google/wire) 进行依赖注入，实现模块间的松耦合和高度可测试性。
    * 遵循 Go Standard Project Layout 规范，项目结构清晰。

---

## 🏗️ 架构简介

`bet-server` 当前采用**模块化的单体架构 (Modular Monolith)**。整个应用是一个独立的服务，但内部代码按业务领域和技术分层高度解耦。

**核心请求流程**:
`HTTP Request` -> `Gin Engine` -> `Middleware (认证/日志/安全)` -> `Handler (请求处理)` -> `Service (业务逻辑)` -> `DAO (数据访问) / Engine (撮合)`

这种架构兼具开发效率和可扩展性。项目内部的 `trader`、`service`、`dao` 等包都遵循高内聚、低耦合的原则，为未来将特定模块（如撮合引擎）平滑地演进为独立的微服务打下了坚实的基础。

---

## 📂 项目结构
/bet-server
├── cmd/                # 项目的可执行文件入口
│   ├── api/            # API 网关服务的 main.go
│   └── robot/          # 独立交易机器人程序的 main.go
├── configs/            # 配置文件目录 (包含 API 和机器人配置)
├── docs/               # API 文档 (由 Swag 生成)
├── internal/           # 项目内部私有代码
│   ├── bootstrap/      # 应用启动、依赖注入 (Wire)
│   ├── handler/        # Gin 的控制器层
│   ├── middleware/     # Gin 的中间件
│   ├── router/         # Gin 的路由注册
│   ├── service/        # 业务服务层 (按职责垂直划分)
│   │   ├── core/       # 1. 核心领域服务 (核心业务逻辑, 如订单执行、账变)
│   │   ├── s2s/        # 2. S2S 接口服务 (处理服务器间通信, 如伙伴认证、下单)
│   │   ├── query/      # 3. C2S 查询服务 (处理客户端只读查询, 如话题列表、K线)
│   │   ├── queue/      # 4. 队列服务 (负责定义队列和"入队" Enqueue)
│   │   ├── processor/  # 5. 处理器服务 (负责"出队" Dequeue 和消费)
│   │   ├── task/       # 6. 定时任务服务 (Cron Jobs, 如话题结算、对账)
│   │   ├── cmdutil/    # 7. 命令行工具服务 (供 main.go 的子命令使用, 如数据恢复)
│   │   └── provider.go # 聚合所有 service 子包的 Provider
│   ├── dao/            # 数据访问层
│   ├── model/          # 数据库模型与数据结构
│   ├── task/           # 后台定时任务调度与注册
│   ├── robot/          # 交易机器人核心逻辑 (客户端, 策略, 管理器)
│   └── trader/         # 交易撮合引擎核心包
├── pkg/                # 项目外部也可引用的共享库
├── go.mod              # Go 模块依赖管理
└── go.sum
---


## 🚀 快速开始

### 环境要求
* Go >= 1.21
* MySQL >= 8.0
* Redis

### 安装与运行

1.  **克隆项目**
    ```bash
    git clone <your-project-repository-url>
    cd bet-server
    ```

2.  **配置环境**
    * 复制配置文件模板：`cp configs/config-linux-dev.yaml.example configs/config-linux-dev.yaml`
    * 修改 `configs/config-linux-dev.yaml`，填入您本地的 MySQL 和 Redis 连接信息。

3.  **初始化数据库**
    * 在您的 MySQL 中手动创建一个数据库：`CREATE DATABASE bet CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;`
    * 将项目根目录下的数据库结构文件 (`bet.sql`) 导入到您创建的 `bet` 数据库中。
    * 执行我们之前生成的 `transaction_types` 数据填充 SQL，初始化账变类型。

4.  **安装依赖**
    ```bash
    go mod tidy
    ```

5.  **生成依赖注入代码**
    ```bash
    wire .
    ```

6.  **生成 API 文档**
    ```bash
    swag init
    ```

7.  **启动服务**

    **方式一：直接运行（推荐用于开发）**
    ```bash
    # 使用默认配置文件
    go run ./cmd/api/main.go

    # 使用指定配置文件
    go run ./cmd/api/main.go -c ./configs/config-linux-dev.yaml
    
    # 启动交易机器人
    go run ./cmd/robot -c ./configs/bots.yaml
    ```

    **方式二：构建后运行（推荐用于生产）**
    ```bash
    # 构建应用
    go build -o ./bin/bet-server ./cmd/api/main.go

    # 使用默认配置文件启动
    ./bin/bet-server

    # 使用指定配置文件启动
    ./bin/bet-server -c ./configs/config-linux-dev.yaml
    ./bin/bet-server --config ./configs/config.yaml

    # 查看帮助信息
    ./bin/bet-server --help
    ```

### 命令行参数

`bet-server` 支持以下命令行参数：

| 参数 | 简写 | 默认值 | 说明 |
|------|------|--------|------|
| `--config` | `-c` | `./configs/config-linux-dev.yaml` | 指定配置文件路径 |
| `--help` | `-h` | - | 显示帮助信息 |

### 配置文件

应用支持通过 `-c` 或 `--config` 参数指定配置文件路径。配置文件采用 YAML 格式，包含以下主要配置项：

* `config-xxx.yaml`: API 主服务配置，包含数据库、Redis、JWT等。
* `bots.yaml`: 交易机器人配置，包含 API 地址、机器人 S2S 凭证和各自的交易策略参数。
- **ServiceSettings**: 服务相关配置（监听地址、环境、JWT密钥等）
- **DBSettings**: 数据库连接配置
- **RDBSettings**: Redis 连接配置

示例配置文件结构：
```yaml
ServiceSettings:
  ListenAddress: "0.0.0.0:3002"
  Environment: "debug"
  JwtSignKey: "your-jwt-secret"

DBSettings:
  Driver: "mysql"
  DataSource: "user:password@tcp(localhost:3306)/bet?charset=utf8mb4&parseTime=True&loc=Local"

RDBSettings:
  DataSource: "127.0.0.1:6379"
  Password: ""
  DB: 0
```

---

## 🐳 Docker 部署

### 构建镜像
```bash
docker build -t bet-server:latest .
```

### 运行容器
```bash
# 使用默认配置文件
docker run -p 3002:3002 bet-server:latest

# 使用自定义配置文件
docker run -p 3002:3002 -v /path/to/your/config.yaml:/app/configs/config.yaml bet-server:latest -c /app/configs/config.yaml
```

### Docker Compose（可选）
```yaml
version: '3.8'
services:
  bet-server:
    build: .
    ports:
      - "3002:3002"
    volumes:
      - ./configs:/app/configs
    command: ["-c", "/app/configs/config.yaml"]
    depends_on:
      - mysql
      - redis

  mysql:
    image: mysql:8.0
    environment:
      MYSQL_ROOT_PASSWORD: rootpassword
      MYSQL_DATABASE: bet
    ports:
      - "3306:3306"

  redis:
    image: redis:7-alpine
    ports:
      - "6379:6379"
```


---

## 🛠️ 开发工具

### Makefile 命令

项目提供了便捷的 Makefile 命令：

```bash
# 查看所有可用命令
make help

# 构建应用
make build

# 运行应用（构建后运行）
make run

# 生成 Swagger 文档
make swagger

# 清理构建文件
make clean

# 运行测试
make test

# 构建 Docker 镜像
make docker-build
```

### 代码生成

```bash
# 生成依赖注入代码
wire .

# 生成 API 文档
swag init -g cmd/api/main.go -o docs --parseInternal
```

---

## 📞 监控与日志

服务启动后，您可以通过以下方式访问：

- **API 服务**: `http://localhost:3002`
- **Swagger 文档**: `http://localhost:3002/swagger/index.html`
- **健康检查**: `http://localhost:3002/health`

### 日志文件

应用会在 `./logs/` 目录下生成以下日志文件：
- `info.log`: 信息级别日志
- `error.log`: 错误级别日志

日志文件支持按天轮转，默认保留 7 天。
