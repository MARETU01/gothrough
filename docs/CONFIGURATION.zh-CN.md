# 服务与数据目录配置

[English](CONFIGURATION.md) | 简体中文

[文档索引](README.zh-CN.md) · [项目首页](../README.zh-CN.md)

示例在仓库根目录执行。请修改当前部署实际加载的配置：

| 启动方式 | 默认配置 |
| --- | --- |
| 源码开发 / Compose | `config/config.yaml` |
| 默认本地构建的可执行文件 | `release/config/config.yaml` |
| 显式指定 | `-config` 或 `GOTHROUGH_CONFIG` 指向的文件 |

## 局域网与公网访问

GoThrough 支持局域网和公网部署，没有按客户端来源限制为局域网。默认 `server.host: "0.0.0.0"`、`server.port: 9815`，监听所有 IPv4 网卡；`0.0.0.0` 是监听地址，访问时应使用服务器实际 IP 或域名。

| 场景 | 访问条件 |
| --- | --- |
| 本机 | 访问 `http://localhost:9815` |
| 局域网 | 使用服务器局域网 IP，并放通系统防火墙端口 |
| 公网云服务器 | 使用公网 IP 或域名，并放通云安全组、系统防火墙及实际对外端口 |
| 家庭网络 | 有可用公网入口时配置路由器端口转发；处于运营商 NAT 等无法直接入站的网络时，可使用内网穿透或隧道 |

公网部署请开启[访问口令](#访问口令)，并通过程序自带 TLS 或反向代理提供 HTTPS。反向代理部署时保留原始 `Host`，将网页与 `/api` 放在同一域名下；若代理运行在同一宿主机，可将后端绑定到 `127.0.0.1`，仅对外开放代理入口。监听地址和端口配置本身不会建立路由器映射或自动开放公网访问。

端口映射与数据卷设置见 [Docker 部署](DOCKER.zh-CN.md)。

## 启动时打开浏览器

内嵌前端的版本在 Windows、macOS 和有桌面会话的 Linux 上启动时，会用默认浏览器打开网页。地址使用实际监听端口和配置的 HTTP 或 HTTPS 协议，监听所有网卡时使用 `localhost`。Docker 默认关闭这项功能，无图形会话的 Linux 会跳过这一步。

在实际加载的 YAML 配置中将 `server.open_browser` 设为 `false` 可关闭此功能，也可用 `GOTHROUGH_OPEN_BROWSER=false` 覆盖配置。单次启动可传入 `-open=false` 关闭，或传入 `-open` 启用。显式传入的命令行参数优先于环境变量和 YAML。

## 访问口令

默认关闭访问保护。设置环境变量 `GOTHROUGH_ACCESS_PASSWORD`，或在配置文件中添加：

```yaml
auth:
  password: "替换为你自己的长口令"
```

非空口令须为 8–256 字节；空字符串关闭验证。环境变量优先于配置文件。不要将真实口令提交到仓库。Compose 会传入宿主机的 `GOTHROUGH_ACCESS_PASSWORD`（也可在不提交的 `.env` 中设置）；未设置时使用 YAML 配置。

开启后，文件、上传、磁盘信息和剪贴板 API 都需解锁，包括直接下载和图片链接。浏览器通过 HttpOnly、SameSite=Strict Cookie 保存随机会话，12 小时过期；“锁定退出”立即撤销当前会话，服务重启或更换口令并重启后撤销全部会话。口令不保存到浏览器存储，也不放入链接。登录按来源 IP 分别限速：最多突发 10 次，每 3 秒补充一次。限流最多保存 4096 个来源，需要腾出容量时会清理闲置超过 2 分钟的记录；最多同时解析 32 个登录请求。

另一个 HttpOnly、SameSite=Strict 的上传归属 Cookie 在登录后保留 37 小时，普通登录过期后重新解锁可沿用此浏览器的未完成上传。仅持归属 Cookie 时可通过同源退出接口锁定该浏览器。退出成功会清除两个 Cookie，并调度该浏览器的未完成上传清理。

默认忽略转发头。反向代理部署时，在 `auth.trusted_proxies` 中填写代理实际使用的 IP 或 CIDR，例如本机代理可用 `trusted_proxies: ["127.0.0.1", "::1"]`。只有可信代理提供的 `X-Forwarded-For` 或 `X-Real-IP` 才参与来源限流；未配置时，代理后的用户共用代理 IP 的额度。代理必须覆盖或正确追加客户端 IP 头。

通过 HTTPS 保护传输中的口令和 Cookie。服务直接启用 TLS 时会为两个 Cookie 添加 Secure 标记。反向代理应保留原始 `Host`，并在 HTTPS 入口为两个 Cookie 添加 Secure 标记。开发代理已经保留 Host。

这是共用口令，解锁后所有访问者权限相同，不区分文件归属。刷新页面可保留有效会话；重新启动服务后需再次解锁。

## 配置文件

模板依次排列监听地址与 HTTPS（`server`）、访问保护（`auth`）、数据目录（`storage`）、剪贴板功能（`clipboard`）和日志（`logging`），将部署时常用的设置放在前面。YAML 字段顺序不影响加载结果或覆盖优先级。

常用配置字段示例：

```yaml
server:
  host: "0.0.0.0"
  port: 9815
  tls:
    enabled: false
    cert_file: "certs/server.crt"
    key_file: "certs/server.key"
storage:
  data_dir: "../data"
```

相对证书路径以配置文件所在目录为基准，示例对应 `config/certs/server.crt` 与 `config/certs/server.key`。证书、私钥不嵌入程序，`config/certs/` 不纳入 Git。将 `server.port` 设置为所需端口，例如 8443。HTTP 或 HTTPS 使用该 TCP 端口，可选的 [HTTP/3](#http3) 使用同号 UDP 端口。

配置文件选择顺序：`-config 指定路径` → `GOTHROUGH_CONFIG` → 可执行文件旁的 `config/config.yaml` → 工作目录下的 `config/config.yaml`。没有默认配置文件时使用内置 HTTP `0.0.0.0:9815`，也支持纯环境变量启动；显式指定的文件缺失或格式错误则启动失败。未知 YAML 字段会报错，避免拼写错误被忽略。

字段优先级：**环境变量 > YAML 配置 > 内置默认值**。TLS 开关通过 `server.tls.enabled` 或 `GOTHROUGH_TLS_ENABLED` 设置。环境变量中的空字符串也视为明确覆盖，空端口或无效布尔值会报错。

日志通过 `logging` 配置，支持级别、文本 / JSON 格式、成功访问日志开关和可选滚动文件；详细参数及环境变量见[日志说明](LOGGING.zh-CN.md)。日志文件相对路径以数据根目录为基准。

## 数据目录

`storage.data_dir` 指定数据根目录，包含 `uploads/`、`temp_uploads/`、`clipboard/` 和 `.gothrough.lock`。相对路径以配置文件所在目录为基准。未加载配置文件时，环境变量中的相对路径以工作目录为基准。默认配置使用 `"../data"`，开发时写入项目的 `data/`，本地构建的程序写入 `release/data/`，解压发布包后则写入可执行文件旁的 `data/`。

如果配置文件和环境变量均未指定数据目录，使用可执行文件所在目录。使用 `go run` 时，请通过配置或环境变量指定数据目录，避免写入临时可执行文件目录。空字符串和纯空白的数据目录会被拒绝。

可通过 `GOTHROUGH_DATA_DIR` 覆盖数据目录，例如 `GOTHROUGH_DATA_DIR="D:/GoThroughData" go run ./cmd`。要迁移已有数据，请先停止服务再移动数据。进程需要能在数据根目录创建并锁定 `.gothrough.lock`。第二个实例使用同一目录时会在清理临时上传前退出。锁文件可在关停后留在磁盘上，进程关闭文件时会释放操作系统锁。运行期间请保留该文件。

`uploads/` 和 `temp_uploads/` 应为数据根目录下的实际目录。启动时拒绝这两个位置上的符号链接、Windows junction 及其他 Windows 重解析点。Linux 上的 `temp_uploads/` 及其子目录须位于数据根目录的同一挂载上。被拒绝的链接或挂载目标会保留，旧版本创建的临时上传目录仍会清理。

`clipboard/` 也应为同一数据根目录下的实际目录。无法打开时，剪贴板接口返回 `503 CLIPBOARD_UNAVAILABLE`，文件共享仍可使用。

## 环境变量

| 环境变量 | 用途 |
| --- | --- |
| `GOTHROUGH_CONFIG` | 指定配置文件路径，低于 `-config` |
| `GOTHROUGH_DATA_DIR` | 数据根目录，覆盖 `storage.data_dir`；不能为空 |
| `GOTHROUGH_HOST` | 监听 IP 或主机名，不含协议和端口；IPv6 不加方括号 |
| `GOTHROUGH_PORT` | 监听端口，范围 1～65535 |
| `GOTHROUGH_OPEN_BROWSER` | 启动时打开内嵌网页，默认 `true`（Docker 默认 `false`） |
| `GOTHROUGH_TLS_ENABLED` | TLS 开关，建议填写 `true` / `false` |
| `GOTHROUGH_TLS_CERT_FILE` | PEM 证书链文件路径 |
| `GOTHROUGH_TLS_KEY_FILE` | PEM 私钥文件路径 |
| `GOTHROUGH_HTTP3_ENABLED` | HTTP/3 开关，默认 `false`，启用时要求开启 TLS |
| `GOTHROUGH_HTTP3_HOST` | UDP 监听 IP 或主机名，覆盖 `server.http3.host`，空值继承 TCP 实际监听地址 |
| `GOTHROUGH_HTTP3_ADVERTISED_PORT` | 向浏览器公布的公网 UDP 端口，默认 `0` 表示使用监听端口，自定义值范围为 1～65535 |

文件和环境变量提供的相对证书路径使用同一规则；未加载配置文件时相对于工作目录解析。环境变量指进程环境，后端不会自动读取 `.env`。

## 启动示例

Git Bash 使用示例：

```sh
# 用环境变量覆盖端口，保留配置文件其他设置
GOTHROUGH_PORT=9000 go run ./cmd

# 指定其他配置文件
./release/gothrough.exe -config ./config/config.yaml

# 覆盖为 HTTPS，使用绝对路径明确定位证书
GOTHROUGH_PORT=8443 GOTHROUGH_TLS_ENABLED=true \
GOTHROUGH_TLS_CERT_FILE="C:/certs/server.crt" \
GOTHROUGH_TLS_KEY_FILE="C:/certs/server.key" ./release/gothrough.exe
```

服务先校验端口、监听地址及启用 TLS 时的证书和私钥，再绑定所需端口并准备存储。配置校验或端口绑定失败时，上传目录保持原样。修改配置或环境变量后需要重启进程。

## HTTP/3

开启 `server.tls.enabled` 并配置证书和私钥，然后设置 `server.http3.enabled: true` 或 `GOTHROUGH_HTTP3_ENABLED=true`。TCP 上的 HTTPS 与 UDP 上的 HTTP/3 共用证书和 `server.port`。通过证书覆盖的 HTTPS 地址访问，并在防火墙、路由器或云安全组放通实际对外的 TCP 和 UDP 端口。如果桌面启动时打开 `localhost`，而证书覆盖的是域名，可将 `server.open_browser` 设为 `false`，自行打开对应域名。

`server.http3.host` 默认为空字符串，继承 TCP 实际监听地址，包括 TCP 主机名解析后选中的 IP。需要单独绑定 UDP 时，将 `server.http3.host` 或 `GOTHROUGH_HTTP3_HOST` 设为 IP 或主机名，省略协议、端口和 IPv6 方括号。显式指定 `0.0.0.0` 监听所有 IPv4 接口，指定 `::` 监听所有 IPv6 接口。两个监听器仍共用 `server.port`。

GoThrough 通过 TCP 上的 HTTPS 响应发送 `Alt-Svc`，沿用原始请求的主机名或 IP。显式配置 UDP 监听地址时，只有 UDP 监听范围覆盖 TCP 连接的本地 IP，才会公告 HTTP/3。如果通过 IP 访问，UDP 监听范围还须覆盖请求中的 IP。UDP 不通时，浏览器仍可通过 TCP 使用 HTTPS。

如果公网 UDP 端口与监听端口不同，将 `server.http3.advertised_port` 设为公网 UDP 端口。此设置只影响对外公告的端口。传输时可在浏览器开发者工具的 Network 面板确认请求的协议列显示 `h3`。 [Docker 端口映射](DOCKER.zh-CN.md#http3)

## 图片剪贴板

```yaml
clipboard:
  image:
    enabled: true
    max_size_mb: 10
    max_pixels: 20000000
    max_total_size_mb: 200
```

`max_size_mb` 同时限制上传图片和规范化 PNG 的字节数（1–50 MiB）；`max_pixels` 限制宽 × 高（1–40000000）；`max_total_size_mb` 限制历史中图片的总大小（不得小于单张上限，最大 10240 MiB）。超过总容量时拒绝新图片，不自动清空历史。降低限制不删除已有记录。图片解码最多同时执行一次，繁忙时返回 429。`enabled: false` 仅禁止新增图片，不影响已有图片和文本功能。

| 环境变量 | 对应配置 |
| --- | --- |
| `GOTHROUGH_CLIPBOARD_IMAGE_ENABLED` | `clipboard.image.enabled` |
| `GOTHROUGH_CLIPBOARD_IMAGE_MAX_SIZE_MB` | `clipboard.image.max_size_mb` |
| `GOTHROUGH_CLIPBOARD_IMAGE_MAX_PIXELS` | `clipboard.image.max_pixels` |
| `GOTHROUGH_CLIPBOARD_IMAGE_MAX_TOTAL_SIZE_MB` | `clipboard.image.max_total_size_mb` |

前端从接口读取实际限制，配置修改后重启生效。

## 剪贴板数据

文本和图片元数据保存在数据根目录的 `clipboard/history.json`，图片位于 `clipboard/images/`；它们与上传文件分开存储，不出现在文件列表中。备份、恢复或迁移时，请停止服务并处理整个 `clipboard/` 目录。一个数据根目录只供一个服务进程使用。

服务启动时检查历史和图片是否有效。剪贴板存储无法打开或校验失败时，剪贴板接口返回 `503 CLIPBOARD_UNAVAILABLE`，文件传输仍可使用。应用保留历史和图片并记录 `clipboard.unavailable`。请检查日志、停服恢复完整的剪贴板备份，再重启服务。历史成功加载后才会清理无引用的程序图片文件。

图片统一转为 PNG，不保留原图元数据（包括 JPEG EXIF 方向）；删除、清空和超出最近 100 条的自动淘汰会同时清理对应图片。

## 前端开发代理

Vite 开发代理独立于后端配置。如果后端改到 9000 端口，可启动：

```sh
GOTHROUGH_DEV_API_TARGET=http://127.0.0.1:9000 npm --prefix frontend run dev
```

该变量也可写入 `frontend/.env.local`（需重启 Vite）。嵌入版前端使用同源 `/api`，不需要额外配置代理；证书和后端环境变量不会发送到浏览器。
