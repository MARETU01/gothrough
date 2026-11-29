# GoThrough Documentation

English | [简体中文](README.zh-CN.md)

[Project README](../README.md)

These guides describe the source in this checkout. If you are running a published version, check the guides at its Git tag for version-specific behavior.

## Use and Deploy

| Task | Guide |
| --- | --- |
| Download GoThrough and try it on your computer or phone | [Quick start](../README.md#quick-start) |
| Configure network access, passwords, TLS, browser startup, or storage | [Configuration](CONFIGURATION.md) |
| Deploy with Docker or Compose and persist your data | [Docker deployment](DOCKER.md) |
| Use file transfers, previews, text and spreadsheet editing, or the shared clipboard | [Using the web interface](TRANSFER.md#using-the-ui) |
| Configure logs or troubleshoot a request | [Logging](LOGGING.md) |

## Develop

| Task | Guide |
| --- | --- |
| Set up a checkout, build the executable, or run tests | [Development guide](DEVELOPMENT.md) |
| Run the React frontend locally or change translations | [Frontend development](../frontend/README.md) |
| Understand service boundaries, storage, and shared state | [Architecture](ARCHITECTURE.md) |
| Look up request formats, status codes, and transfer limits | [Upload and file APIs](TRANSFER.md#upload-and-file-apis) · [Clipboard API](TRANSFER.md#clipboard-api) · [Limits and errors](TRANSFER.md#limits-and-errors) |
| Find repository development conventions and checks by area | [AGENTS.md](../AGENTS.md#read-and-verify-by-task) |

## Release and Maintain

| Task | Guide |
| --- | --- |
| Check what runs in local verification and CI | [Checks and continuous integration](DEVELOPMENT.md#checks-and-continuous-integration) |
| Tag a release and verify its archives, checksums, and GitHub draft | [GitHub releases](DEVELOPMENT.md#github-releases) |
| Verify and publish versioned Docker images | [Automated builds and publishing on GitHub](DOCKER.md#automated-builds-and-publishing-on-github) |
| Keep the English and Simplified Chinese guides in sync | [Documentation conventions](../AGENTS.md#documentation-and-scope) |
