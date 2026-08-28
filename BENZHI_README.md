这是一个使用 Go 实现的冷链遥测事件路由 API 服务，可根据版本化规则处理温度、湿度和设备离线事件并持久化路由结果。

## 构建镜像

默认构建 `linux/amd64` 镜像：

```bash
chmod +x build_benzhi_docker.sh
./build_benzhi_docker.sh coldchain-event-router
```

指定目标架构：

```bash
./build_benzhi_docker.sh coldchain-event-router linux/arm64
./build_benzhi_docker.sh coldchain-event-router linux/amd64
```

## 运行

评测镜像默认进入 Bash：

```bash
docker run --rm -it coldchain-event-router:latest
```

进入容器后启动服务：

```bash
go run ./cmd/router
```

如需从宿主机访问服务，可直接启动并映射端口，同时挂载数据卷：

```bash
docker run --rm -it -p 8080:8080 -v router-data:/data coldchain-event-router:latest \
  bash -lc 'go run ./cmd/router'
```

服务监听 `0.0.0.0:8080`，数据库默认写入 `/data/router.db`。

## 编译与测试

在项目根目录或评测容器的 `/app` 目录执行：

```bash
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
```

完整冒烟测试：

```bash
make RunSmoke
```
