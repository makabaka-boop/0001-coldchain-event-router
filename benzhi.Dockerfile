# 官方 Go 镜像，保留完整 Go 工具链供评测时编译和测试
FROM golang:1.22

WORKDIR /app

# 先下载模块依赖，确保容器启动后可离线编译和测试
COPY go.mod go.sum ./
RUN go mod download

# 复制源码并预编译全部 Go 包
COPY . .
RUN go build ./...

# 服务默认使用 /data/router.db，预先创建数据目录便于容器内启动
RUN mkdir -p /data

# 评测容器启动后进入交互式 shell
CMD ["bash"]
