# GoThrough

[![CI](https://img.shields.io/github/actions/workflow/status/MARETU01/gothrough/ci.yml?branch=main&logo=github&style=flat-square)](https://github.com/MARETU01/gothrough/actions/workflows/ci.yml)
[![GitHub tag](https://img.shields.io/github/v/tag/MARETU01/gothrough?logo=github&style=flat-square)](https://github.com/MARETU01/gothrough/tags)
[![Docker Pulls](https://img.shields.io/docker/pulls/maretu01/gothrough?logo=docker&style=flat-square)](https://hub.docker.com/r/maretu01/gothrough)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg?style=flat-square)](LICENSE)

**Send files, links, and screenshots between your phone and computer.**

GoThrough is a self-hosted file transfer tool and shared clipboard. Run it on your computer, NAS, or server, then open the same address in a browser on each device.

[Download for Windows, macOS, or Linux](https://github.com/MARETU01/gothrough/releases/latest) · [Run with Docker](#run-with-docker) · [简体中文](README.zh-CN.md)

<img src="doc/readme-files.en.png" alt="The GoThrough file browser showing sample files, search, and download actions" width="680">

## Quick start

### Download a release

1. Download the archive for your system from the [latest release](https://github.com/MARETU01/gothrough/releases/latest).
2. Extract it and keep the `config/` folder next to the executable. From the extracted directory, run `.\gothrough.exe` in Windows PowerShell or `./gothrough` on macOS or Linux. The executable includes the web interface.
3. GoThrough opens the web interface in your default browser on startup. You can also open <http://localhost:9815> on the host computer. [Browser launch settings](doc/configuration.md#opening-the-browser-on-startup)

### Run with Docker

With Docker running, start GoThrough from the published image.

```sh
docker run -d --name gothrough --stop-timeout 40 -p 9815:9815 --mount type=volume,source=gothrough-data,target=/data maretu01/gothrough:latest
```

Open <http://localhost:9815>. The `gothrough-data` volume stores uploaded files and clipboard history. See the [Docker guide](doc/docker.md) for Compose, configuration, and HTTPS. On Windows, run the command in PowerShell.

### Try it from your phone

On the same Wi-Fi or LAN, open `http://<host-IP>:9815` on your phone. Upload a photo, then open **Files** on your computer to download it. To send a link back, paste it into **Clipboard** on the computer and publish it. It will appear on your phone’s **Clipboard** page.

For access over the internet, set an access password and serve GoThrough over HTTPS. [Network and access configuration](doc/configuration.md#lan-and-internet-access)

## What you can do

- **Transfer large files and folders.** Upload in concurrent chunks, queue multiple files, and pause, resume, cancel, or retry in the same session. Folder uploads keep their structure, and transfers continue as you switch pages within GoThrough.
- **Find, preview, and download files.** Search and sort your files, download a selection as a ZIP, preview images, PDF, and supported media, or edit UTF-8 text and basic Excel cell values. [Supported formats and editing limits](doc/transfer.md#file-preview)
- **Share text and screenshots.** Publish links, notes, and images to the shared clipboard. Clipboard history survives restarts. One-click copying requires HTTPS or `localhost` and browser permission. [Clipboard guide](doc/transfer.md#clipboard-api)
- **Use a browser in English or Simplified Chinese.** The layout adapts to phones, tablets, and desktop screens.

## Before you deploy

- An optional site-wide password protects access, without separate accounts or per-user file isolation. Unlocked visitors can view, upload, and delete shared content. See [access password](doc/configuration.md#access-password).
- Uploads cannot resume after a browser refresh or server restart. Startup clears temporary uploads.
- Temporary uploads and published files must share a filesystem with hard-link support. In Docker, mount all of `/data` as a single volume.
- Empty folders are not preserved on upload. Download folders and their subfolders as ZIP archives from the file list. Conflicting file paths are renamed without overwriting existing files.

## Documentation

| Guide | Contents |
| --- | --- |
| [Configuration](doc/configuration.md) | Configuration files, environment variables, data directories, and backups |
| [Docker Deployment](doc/docker.md) | Image builds and publishing, Compose, persistence, and HTTPS |
| [Logging](doc/logging.md) | Log configuration, request correlation, and troubleshooting |
| [Build and Checks](doc/build.md) | Build from source, development requirements, tests, and CI |
| [Architecture](doc/architecture.md) | Directory responsibilities, dependencies, and state ownership |
| [Frontend Development](frontend/README.md) | Local development, code entry points, and internationalization |
| [Transfer and APIs](doc/transfer.md) | Upload and clipboard APIs, protocols, and resource limits |

## License

[MIT](LICENSE)
