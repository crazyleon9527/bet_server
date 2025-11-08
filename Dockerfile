# =========================================================================
# 第一阶段：构建阶段 (Builder)
# 使用官方 Go 镜像进行编译
# =========================================================================
FROM golang:1.24 AS builder

# 设置 Go 模块代理 (可选, 加速国内下载)
# ENV GOPROXY=https://goproxy.cn,direct
ENV GO111MODULE=on

# 设置容器内的工作目录
WORKDIR /app

# 优先复制并下载依赖，利用 Docker 缓存
COPY go.mod go.sum ./
RUN go mod download

# 复制所有项目文件
COPY . .

# =========================================================================
# 构建 Git 提交信息注入规则
# 获取 Git 提交信息并注入到构建的二进制文件中
# =========================================================================
# 获取 Git 提交信息并直接构建
RUN GIT_COMMIT=$(git describe --always --match=NeVeRmAtCh --dirty 2>/dev/null || git rev-parse --short HEAD 2>/dev/null || echo "unknown") && \
    CGO_ENABLED=0 GOOS=linux go build -ldflags "-w -s -X=github.com/hashrace/bet-server/pkg/build.CurrentCommit=+git.$(echo $GIT_COMMIT | tr '-' '.')" -o bet-server ./cmd/api

# =========================================================================
# 第二阶段：运行阶段 (Runner)
# 使用极简的 Alpine 镜像来运行程序，确保最终镜像体积最小
# =========================================================================
FROM alpine:latest

# 安装基础依赖 (CA 证书和时区数据)
RUN apk --no-cache add tzdata ca-certificates

# 设置工作目录
WORKDIR /app

# =========================================================================
#  复制编译好的 API 网关程序
# =========================================================================
# 从第一阶段 (builder) 复制编译好的 bet-server 二进制文件
COPY --from=builder /app/bet-server .

# 复制项目运行所需的配置文件和静态资源
# 假设API 网关也需要configs目录
COPY configs/ /app/configs/

# 赋予二进制文件执行权限
RUN chmod +x /app/bet-server

# =========================================================================
#  暴露你指定的 3002 端口 !!!
# =========================================================================
EXPOSE 3002

# =========================================================================
#  !!! 确认你的应用启动命令 !!!
# =========================================================================
# 设置容器的入口点
ENTRYPOINT ["/app/bet-server"]

# 设置默认的启动参数，使用 -c 参数指定配置文件路径
CMD ["-c", "/app/configs/config-linux-dev.yaml"]
