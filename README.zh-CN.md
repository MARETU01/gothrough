# GoThrough

[![CI](https://img.shields.io/github/actions/workflow/status/MARETU01/gothrough/ci.yml?branch=main&logo=github&style=flat-square)](https://github.com/MARETU01/gothrough/actions/workflows/ci.yml)
[![GitHub tag](https://img.shields.io/github/v/tag/MARETU01/gothrough?logo=github&style=flat-square)](https://github.com/MARETU01/gothrough/tags)
[![Docker Pulls](https://img.shields.io/docker/pulls/maretu01/gothrough?logo=docker&style=flat-square)](https://hub.docker.com/r/maretu01/gothrough)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg?style=flat-square)](LICENSE)

**手机和电脑打开浏览器，就能互传文件、链接和截图。**

GoThrough 是一个可自托管的文件传输工具和共享剪贴板。把它运行在自己的电脑、NAS 或服务器上，再用不同设备的浏览器打开同一个地址。

[下载 Windows、macOS 或 Linux 版](https://github.com/MARETU01/gothrough/releases/latest) · [用 Docker 启动](#用-docker-启动) · [English](README.md)

<img src="docs/readme-files.zh-CN.png" alt="GoThrough 文件列表界面，显示示例文件、搜索栏和下载操作" width="680">

## 快速开始

### 下载后直接运行

1. 从[最新版本](https://github.com/MARETU01/gothrough/releases/latest)下载适合你系统的压缩包。
2. 解压并保留可执行文件旁的 `config/` 目录。在解压目录中，Windows PowerShell 运行 `.\gothrough.exe`，macOS 或 Linux 运行 `./gothrough`。网页界面已包含在可执行文件中。
3. 程序启动后会用默认浏览器打开网页。也可在运行程序的电脑上手动访问 <http://localhost:9815>。 [浏览器启动设置](docs/CONFIGURATION.zh-CN.md#启动时打开浏览器)

### 用 Docker 启动

启动 Docker 后，用已发布的镜像运行 GoThrough。

```sh
docker run -d --name gothrough --stop-timeout 40 -p 9815:9815 --mount type=volume,source=gothrough-data,target=/data maretu01/gothrough:latest
```

启动后打开 <http://localhost:9815>。上传文件和剪贴板历史保存在 `gothrough-data` 卷中。Compose、端口和 HTTPS 的配置见 [Docker 部署指南](docs/DOCKER.zh-CN.md)。Windows 下请在 PowerShell 中执行这条命令。

### 用手机试一次

把手机和运行 GoThrough 的电脑接入同一个 Wi-Fi 或局域网，在手机上打开 `http://<电脑的局域网 IP>:9815`。用手机上传一张照片，再到电脑的**文件列表**下载。想把链接发回手机时，在电脑的**剪贴板**中粘贴链接并发布，手机打开**剪贴板**即可看到。

通过公网访问时，请设置访问口令并使用 HTTPS。 [网络与访问配置](docs/CONFIGURATION.zh-CN.md#局域网与公网访问)

## 能做什么

- **传大文件和文件夹。** 支持并发分块上传、多文件排队，在同一会话中可暂停、恢复、取消或重试。上传文件夹时保留目录结构，在 GoThrough 里切换页面时上传会继续。
- **查找、预览和下载文件。** 在资源管理器浏览文件夹，在标签里打开多个文件，也可把所选内容打包成 ZIP。支持预览图片、PDF 和浏览器支持的音视频，以及编辑 UTF-8 文本和基础 Excel 单元格。 [预览和编辑范围](docs/TRANSFER.zh-CN.md#文件预览)
- **共享文字和截图。** 在剪贴板中发布链接、文字和图片，服务重启后仍保留历史。一键复制需要 HTTPS 或 `localhost`，以及浏览器授权。 [剪贴板说明](docs/TRANSFER.zh-CN.md#剪贴板接口)
- **在手机、平板和电脑上使用。** 网页布局适应不同屏幕，界面可切换简体中文和英文。

## 部署前须知

- 可配置全站访问口令，但不提供独立用户和文件归属隔离；解锁后均可查看、上传和删除共享内容。配置方法见[访问口令](docs/CONFIGURATION.zh-CN.md#访问口令)。
- 不支持浏览器刷新或服务重启后的断点续传；服务启动会清理临时上传。
- 临时上传与已上传文件必须位于同一个支持硬链接的文件系统；Docker 需将整个 `/data` 挂载为同一个卷。
- 空文件夹不会保存；支持在文件列表中将文件夹及其子目录下载为 ZIP。同路径文件冲突时自动改名，不覆盖已有文件。

## 文档

按任务查找指南，包括配置部署、从源码构建和发布版本。 [文档索引](docs/README.zh-CN.md)

## 许可证

[MIT](LICENSE)
