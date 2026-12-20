# Docker 部署

[English](DOCKER.md) | 简体中文

[文档索引](README.zh-CN.md) · [项目首页](../README.zh-CN.md)

需要安装并启动支持 Linux 容器的 Docker Engine 或 Docker Desktop。以下命令在项目根目录执行。

## 使用 Compose

```sh
docker compose up -d --build
docker compose logs -f
docker compose down
```

启动后访问 `http://localhost:9815`。Docker 镜像默认关闭自动打开浏览器。Compose 挂载项目的 `config/config.yaml` 为只读配置，并创建统一的数据卷。`docker compose down` 默认保留数据卷；`docker compose down -v` 会删除卷及其中上传文件和剪贴板历史。

默认映射宿主机 9815 到容器 9815。仅修改宿主机端口可执行：

```sh
GOTHROUGH_HTTP_PORT=9000 docker compose up -d
```

`GOTHROUGH_HTTP_PORT` 只用于 Compose 端口映射，不是后端监听端口配置。若修改配置文件中的容器监听端口，也要相应修改 `compose.yaml` 的端口映射右侧。

容器服务支持局域网和公网访问。默认端口映射绑定宿主机所有网卡；公网是否可达还取决于云安全组、防火墙和路由器映射。公网部署请配置访问口令和 HTTPS，详见[局域网与公网访问](CONFIGURATION.zh-CN.md#局域网与公网访问)。若反向代理运行在宿主机上，可将端口映射改为 `127.0.0.1:9815:9815`，由代理提供公网入口；容器内仍监听 `0.0.0.0`。

## 持久化目录

容器内的结构：

```text
/app/gothrough          可执行文件，不放入数据卷
/app/config/           外部配置与可挂载的证书目录
/data/uploads          已上传文件
/data/temp_uploads     临时上传会话
/data/clipboard        剪贴板历史
/data/                 单个持久化数据卷
```

镜像内置 `GOTHROUGH_DATA_DIR=/data`，上传文件、临时文件和剪贴板历史均放入数据卷，程序会创建缺失的子目录。可执行文件保留在卷外，更新镜像即可更新程序。

镜像内置环境变量优先于 YAML 中的 `storage.data_dir`。如需更换容器数据根目录，使用 `-e GOTHROUGH_DATA_DIR=/其他路径`，并同步调整挂载点。

**必须将整个 `/data` 挂载为同一个卷。** 不要把 `uploads` 和 `temp_uploads` 分别挂载为两个卷，也不要单独将临时目录放入 tmpfs；上传完成依赖跨目录硬链接。服务启动和上传初始化会检查写入及硬链接能力，不满足要求时提前报错。服务启动仍会清理临时上传，容器重启不提供上传续传。

默认推荐 Docker 管理的 named volume。使用宿主机 bind mount 时，请先在宿主机上设置权限，确保 UID/GID `10001:10001` 能写入数据根目录并读写上述子目录。服务会独占锁定 `/data/.gothrough.lock`。第二个实例使用同一数据卷时会在清理临时上传前退出。

## 配置及环境变量

普通容器可挂载自己的配置文件：

```sh
docker run -d --name gothrough \
  --stop-timeout 40 \
  -p 9815:9815 \
  --mount type=volume,source=gothrough-data,target=/data \
  --mount type=bind,source="$(pwd)/config/config.yaml",target=/app/config/config.yaml,readonly \
  gothrough:local
```

也可使用现有环境变量覆盖镜像默认配置：

```sh
docker run -d --name gothrough \
  --stop-timeout 40 \
  -p 9000:9000 \
  -e GOTHROUGH_HOST=0.0.0.0 \
  -e GOTHROUGH_PORT=9000 \
  --mount type=volume,source=gothrough-data,target=/data \
  gothrough:local
```

同一容器名的示例是替代方案，不要同时执行。配置修改后需重启或重新创建容器。端口和 TLS 的完整规则见[配置说明](CONFIGURATION.zh-CN.md)。

### HTTPS

证书与私钥在运行时只读挂载，不加入镜像。示例使用容器内 8443 端口：

```sh
docker run -d --name gothrough \
  --stop-timeout 40 \
  -p 8443:8443 \
  -e GOTHROUGH_HOST=0.0.0.0 \
  -e GOTHROUGH_PORT=8443 \
  -e GOTHROUGH_TLS_ENABLED=true \
  -e GOTHROUGH_TLS_CERT_FILE=/app/config/certs/server.crt \
  -e GOTHROUGH_TLS_KEY_FILE=/app/config/certs/server.key \
  --mount type=bind,source="$(pwd)/config/certs",target=/app/config/certs,readonly \
  --mount type=volume,source=gothrough-data,target=/data \
  gothrough:local
```

挂载的证书和私钥需允许容器 UID 10001 读取。监听地址使用 `0.0.0.0`，不要配置为容器内 `127.0.0.1`，否则宿主机端口映射无法访问。

Windows Git Bash 可能自动转换命令中的 `/app`、`/data` 路径。如果路径被改写，可先设置 `export MSYS_NO_PATHCONV=1`，并为 bind mount 的 `source` 使用 `pwd -W` 或 `C:/...` 格式的真实 Windows 路径。Compose 命令不需要手工传递这些容器路径，Windows 优先使用 Compose。

### HTTP/3

基于上方的 HTTPS 示例，把 `-p 8443:8443` 改成 `-p 8443:8443/tcp -p 8443:8443/udp`，并加入 `-e GOTHROUGH_HTTP3_ENABLED=true`。

使用 Compose 时，在挂载的配置文件中开启 TLS 和 `server.http3.enabled`，并将证书、私钥只读挂载到配置路径。容器端口为默认的 9815 时，在服务的 `ports` 中映射两种协议。

```yaml
ports:
  - "${GOTHROUGH_HTTP_PORT:-9815}:9815/tcp"
  - "${GOTHROUGH_HTTP_PORT:-9815}:9815/udp"
```

公网 UDP 端口与容器端口不同时，在 YAML 中设置 `server.http3.advertised_port`，或向容器传入 `GOTHROUGH_HTTP3_ADVERTISED_PORT`。比如以上映射使用 `GOTHROUGH_HTTP_PORT=9443`，则公布 9443。 [HTTP/3 配置](CONFIGURATION.zh-CN.md#http3)

## 构建镜像

[Dockerfile](../Dockerfile) 使用 Node.js 26.15.1，按 [`frontend/package.json`](../frontend/package.json) 的 `packageManager` 字段安装 pnpm 12.30.1。构建时通过 `pnpm install --frozen-lockfile` 安装依赖，并用 BuildKit 缓存 pnpm 的包存储目录。

使用 BuildKit 构建，无需在宿主机安装 Go、Node.js 或先执行 `make`：

```sh
docker build -t gothrough:local .
```

镜像包含默认配置和使用 `embedweb,nomsgpack` 编译的程序，其中内嵌前端资源并移除了 Gin 中未使用的 MessagePack 支持。运行数据保存在挂载卷中，配置可通过只读挂载覆盖。

## 启动容器

```sh
docker run -d --name gothrough \
  --stop-timeout 40 \
  -p 9815:9815 \
  --mount type=volume,source=gothrough-data,target=/data \
  gothrough:local
```

访问 `http://localhost:9815`。容器以 UID/GID `10001:10001` 运行。程序退出时可获得最多 40 秒的停止宽限期，配合应用自身的 30 秒请求等待时间。

使用 `docker run` 启动时，通过 `docker logs -f --tail=100 gothrough` 查看日志。Compose 的日志命令见上文；日志格式及轮转配置见[日志说明](LOGGING.zh-CN.md)。

### 使用已发布镜像

以下命令中的 `YOUR_USERNAME` 替换为 Docker Hub 用户名；配置了自定义仓库时替换整个镜像地址。私有仓库需要先在目标机器执行 `docker login`。

镜像首次发布成功且已具备读取权限后：

```sh
docker pull YOUR_USERNAME/gothrough:latest
docker run -d --name gothrough --stop-timeout 40 \
  -p 9815:9815 \
  --mount type=volume,source=gothrough-data,target=/data \
  YOUR_USERNAME/gothrough:latest
```

## 多架构构建

Dockerfile 支持 Buildx 的目标平台参数，例如：

```sh
docker buildx build --platform linux/arm64 -t gothrough:arm64 --load .
```

构建阶段运行于构建机平台，Go 使用目标平台交叉编译；本地加载的镜像仍需对应平台的宿主机或模拟环境才能运行。

## GitHub 自动构建与发布

工作流 [`.github/workflows/ci.yml`](../.github/workflows/ci.yml) 在 PR 中构建 amd64 镜像并验证上传下载及重启持久化，但不发布。普通 main push 只运行常规 CI。只有推送 `v1.0.0` 等版本标签，且全部 CI 和容器检查通过后，才发布镜像到 Docker Hub；标签提交必须已包含在 main 历史中。

发布支持 `linux/amd64` 和 `linux/arm64`；生成版本名（例如 `v1.0.0`）和 `sha-<完整提交SHA>` 标签。只有仓库 Git 标签中版本号最高的正式版本会更新 `latest`；旧版本补发和预发布版本（例如 `v1.1.0-beta.1`）均不更新。镜像名默认为 `<Docker Hub 用户名>/<GitHub 仓库名>` 并转换为小写，也可通过 repository variable `DOCKERHUB_REPOSITORY` 指定完整的 `命名空间/镜像名`。手动运行工作流只验证，不发布。

首次发布前完成以下设置：

1. 在 Docker Hub 创建目标仓库，例如 `你的用户名/gothrough`；需要公开拉取时将其设为 Public。
2. 在 Docker Hub 创建具有目标仓库读写权限的访问令牌（Personal Access Token），不要使用账户密码。
3. 在 GitHub 仓库的 **Settings → Secrets and variables → Actions → Secrets** 添加 `DOCKERHUB_USERNAME`（Docker Hub 登录用户名）和 `DOCKERHUB_TOKEN`（访问令牌）。不要把令牌写入代码或日志。
4. 如果 Docker Hub 命名空间或仓库名与默认值不同，在同一页面的 **Variables** 添加 `DOCKERHUB_REPOSITORY`，例如 `my-org/gothrough`；登录账号及令牌必须有该仓库的推送权限。

若登录或发布失败，检查两个 secrets 是否齐全、令牌是否有效且具有写入权限，以及镜像命名空间是否属于登录账号或已授权的组织。工作流不会自动创建 GitHub Release 或部署服务器。

### 验证与标签规则

发布前验证 amd64 容器的页面访问、上传下载及重启持久化；arm64 仅构建，不另做容器功能测试。CI 检查范围见[构建与检查](DEVELOPMENT.zh-CN.md#检查与持续集成)。

版本标签格式为 `v主版本.次版本.修订版本`，可带 `-预发布标识`；不接受数字前导零、`+build` 元数据或超出 Docker 标签长度的名称。规则见 [image-tags.sh](../.github/scripts/image-tags.sh)。

### 发布一个版本

先将改动合并到 main，确认工作区干净、main 已同步且对应 CI 通过，再执行：

```sh
git switch main
git pull --ff-only origin main
git status
git log -1 --oneline
git tag -a v1.0.0 -m "Release v1.0.0"
git push origin v1.0.0
```

这会发布版本与 SHA 镜像。只有该版本是最高的有效正式 Git 标签时，才更新 `latest`，按主版本、次版本和修订版本的数值比较。例如打过 `v2.0.0` 标签后再补发 `v1.0.1`，`latest` 保持不变。预发布版本（例如 `v1.1.0-beta.1`）始终不更新 `latest`。Docker 发布任务使用同一并发组排队执行，避免不同版本同时发布。已发布标签保持不动，修复后使用新的版本号。

比较依据是 Git 标签，而非 Docker Hub 发布历史。如果最高版本标签的发布失败，补发旧版本仍不会更新 `latest`，应修复并重跑最高版本的发布任务。这些规则适用于包含新版工作流和脚本的标签；重跑旧标签仍会使用其原有发布逻辑。
