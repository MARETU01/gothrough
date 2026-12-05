# Server and Data Directory Configuration

English | [简体中文](CONFIGURATION.zh-CN.md)

[Documentation index](README.md) · [Project README](../README.md)

Run examples from the repository root. Edit the configuration used by your deployment:

| Startup method | Default configuration |
| --- | --- |
| Source development / Compose | `config/config.yaml` |
| Default locally built executable | `release/config/config.yaml` |
| Explicit selection | The path passed to `-config` or `GOTHROUGH_CONFIG` |

## LAN and Internet Access

GoThrough supports both LAN and public internet deployments, without restricting clients to a local network. The defaults, `server.host: "0.0.0.0"` and `server.port: 9815`, listen on all IPv4 interfaces. `0.0.0.0` is a bind address; use the server's actual IP or domain when connecting.

| Scenario | Access requirements |
| --- | --- |
| Same machine | Open `http://localhost:9815` |
| LAN | Use the server's LAN IP and allow the port through its firewall |
| Public cloud server | Use its public IP or domain and allow the external port through cloud security groups and the system firewall |
| Home network | Configure router port forwarding when a public endpoint is available; use a tunnel when carrier-grade NAT or other network restrictions prevent inbound connections |

For public deployments, enable an [access password](#access-password) and provide HTTPS through the built-in TLS support or a reverse proxy. Reverse proxies must preserve the original Host and serve the frontend and `/api` under the same domain. If the proxy runs on the same host, the backend can bind to `127.0.0.1`, exposing only the proxy endpoint. Listener settings do not configure router mappings or automatically make the server publicly reachable.

Docker port mapping and volume setup are covered in [Docker deployment](DOCKER.md).

## Opening the Browser on Startup

Builds with an embedded frontend open the web interface in the default browser on Windows, macOS, and Linux desktop sessions. The URL uses the actual listening port and the configured HTTP or HTTPS scheme. Wildcard listen addresses open `localhost`. Docker defaults to browser launch disabled. Linux sessions without a display skip browser launch.

Set `server.open_browser: false` in the active YAML file to disable it, or set `GOTHROUGH_OPEN_BROWSER=false` to override the file. Pass `-open=false` to disable it for one run or `-open` to enable it. An explicit command-line flag takes precedence over the environment and YAML.

## Access Password

Access protection is off by default. Set `GOTHROUGH_ACCESS_PASSWORD` or add:

```yaml
auth:
  password: "replace-with-your-own-long-password"
```

A nonempty password must contain 8–256 bytes. An empty value disables protection. Environment variables override YAML. Never commit real passwords. Compose forwards the host's `GOTHROUGH_ACCESS_PASSWORD` (also configurable in an uncommitted `.env`); if unset, YAML applies.

When enabled, every file, upload, disk information and clipboard API requires a session, including direct downloads and image links. A random session is stored in an HttpOnly, SameSite=Strict cookie and expires after 12 hours. Signing out revokes that session immediately. Restarting the service, including after a password change, revokes all sessions. Passwords are never stored in browser storage or links. Login limits apply separately to each source IP: a burst of 10 attempts, refilling one attempt every 3 seconds. Limiter storage is bounded to 4096 sources; idle records expire after 2 minutes when capacity is needed. At most 32 login requests are parsed simultaneously.

A separate HttpOnly, SameSite=Strict upload-owner cookie lasts for 37 hours after login. This allows an ordinary login expiry and subsequent unlock to retain the browser's unfinished uploads. The owner cookie alone can only sign out that browser through the same-origin endpoint. A successful logout clears both cookies and schedules cleanup of that browser's unfinished uploads.

Forwarding headers are ignored by default. Behind a reverse proxy, set `auth.trusted_proxies` to the proxy's actual IP addresses or CIDRs, for example `trusted_proxies: ["127.0.0.1", "::1"]` for a local proxy. Only trusted proxies may supply `X-Forwarded-For` or `X-Real-IP` for source limits. Without this configuration, users behind a proxy share its IP budget. The proxy must overwrite or correctly append client IP headers.

Use HTTPS to protect passwords and cookies in transit. Direct TLS sets Secure on both cookies. Reverse proxies must preserve the original Host and add Secure to both cookies at the HTTPS edge. The development proxy preserves Host.

All unlocked visitors share the same permissions and content. Valid sessions survive page refreshes, but require unlocking again after a service restart.

## Configuration File

The template groups settings in this order: listener and HTTPS (`server`), access protection (`auth`), data directory (`storage`), clipboard features (`clipboard`), then logging (`logging`). This puts common deployment settings first; YAML key order does not affect loading or override precedence.

Common configuration fields:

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

Relative certificate paths are resolved from the directory containing the configuration file. In this example, they refer to `config/certs/server.crt` and `config/certs/server.key`. Certificates and private keys are not embedded in the executable, and `config/certs/` is excluded from Git. Set `server.port` to the desired port, such as 8443. The TCP listener uses that port for HTTP or HTTPS, and optional [HTTP/3](#http3) listens on the same UDP port.

Configuration files are selected in this order: the path passed to `-config` → `GOTHROUGH_CONFIG` → `config/config.yaml` beside the executable → `config/config.yaml` under the working directory. If no default configuration file exists, the server uses its built-in HTTP default of `0.0.0.0:9815`. It can also start using environment variables alone. A missing or malformed explicitly selected file causes startup to fail. Unknown YAML fields are rejected so that typos are not silently ignored.

Field precedence is **environment variables > YAML configuration > built-in defaults**. Set TLS through `server.tls.enabled` or `GOTHROUGH_TLS_ENABLED`. An empty environment variable still counts as an explicit override; an empty port or an invalid boolean causes an error.

The `logging` section controls log levels, text or JSON format, successful-request access logs, and optional rotating files. See the [logging guide](LOGGING.md) for settings and environment variables. Relative log file paths are resolved from the data root.

## Data Directory

`storage.data_dir` specifies the data root, containing `uploads/`, `temp_uploads/`, `clipboard/`, and `.gothrough.lock`. Relative paths are resolved from the configuration file's directory. When no configuration file is loaded, relative paths supplied through environment variables are resolved from the working directory. The default configuration uses `"../data"`, placing development data in the project's `data/` directory, local build data in `release/data/`, and packaged application data in `data/` beside the executable.

If neither the configuration file nor the environment specifies a data directory, the executable's directory is used. When using `go run`, set a data directory through configuration or the environment to avoid writing beside the temporary executable. Empty or whitespace-only data directory values are rejected.

Override the directory with `GOTHROUGH_DATA_DIR`, for example `GOTHROUGH_DATA_DIR="D:/GoThroughData" go run ./cmd` in Git Bash. To migrate existing data, stop the server and move the data to the new directory. The process must be able to create and lock `.gothrough.lock` in the data root. A second instance using the same data root fails before cleaning temporary uploads. The lock file may remain on disk after shutdown. Its OS lock is released when the process closes the file. Keep the file in place while the service runs.

Keep `uploads/` and `temp_uploads/` as real directories under the configured data root. Startup rejects symbolic links, Windows junctions, and other Windows reparse points at those locations. On Linux, `temp_uploads/` and its descendants must stay on the data root's mount. A rejected link or mount target remains untouched. Startup still cleans abandoned temporary upload directories, including ones created by earlier versions.

Keep `clipboard/` as a real directory under the same data root. If it cannot be opened there, clipboard endpoints return `503 CLIPBOARD_UNAVAILABLE` while file sharing stays available.

## Environment Variables

| Variable | Purpose |
| --- | --- |
| `GOTHROUGH_CONFIG` | Configuration file path; overridden by `-config` |
| `GOTHROUGH_DATA_DIR` | Data root; overrides `storage.data_dir` and must not be empty |
| `GOTHROUGH_HOST` | Listening IP address or hostname, without a scheme or port; IPv6 addresses must not include brackets |
| `GOTHROUGH_PORT` | Listening port, from 1 to 65535 |
| `GOTHROUGH_OPEN_BROWSER` | Open the embedded web interface at startup. Defaults to `true` (`false` in Docker) |
| `GOTHROUGH_TLS_ENABLED` | Enable or disable TLS; use `true` or `false` |
| `GOTHROUGH_TLS_CERT_FILE` | Path to the PEM certificate chain file |
| `GOTHROUGH_TLS_KEY_FILE` | Path to the PEM private key file |
| `GOTHROUGH_HTTP3_ENABLED` | Enable HTTP/3. Defaults to `false` and requires TLS when enabled |
| `GOTHROUGH_HTTP3_HOST` | UDP listen IP or hostname. Overrides `server.http3.host`. An empty value inherits the actual TCP listen address |
| `GOTHROUGH_HTTP3_ADVERTISED_PORT` | Public UDP port advertised to browsers. Defaults to `0`, which uses the listening port. A custom port must be 1–65535 |

Relative certificate paths follow the same rules whether supplied through YAML or environment variables. When no configuration file is loaded, they are resolved from the working directory. These variables refer to the process environment; the backend does not automatically load `.env` files.

## Startup Examples

Examples for Git Bash:

```sh
# Override the port while keeping the other configuration settings.
GOTHROUGH_PORT=9000 go run ./cmd

# Select a different configuration file.
./release/gothrough.exe -config ./config/config.yaml

# Enable HTTPS with absolute certificate paths.
GOTHROUGH_PORT=8443 GOTHROUGH_TLS_ENABLED=true \
GOTHROUGH_TLS_CERT_FILE="C:/certs/server.crt" \
GOTHROUGH_TLS_KEY_FILE="C:/certs/server.key" ./release/gothrough.exe
```

Before preparing storage, the server validates the port, listening address, and any enabled TLS certificate and private key, then binds the required ports. Configuration and port binding failures leave the upload directory untouched. Restart the process after changing configuration or environment variables. Hot reload is unavailable.

## HTTP/3

Enable `server.tls.enabled` and configure the certificate and private key, then set `server.http3.enabled: true` or `GOTHROUGH_HTTP3_ENABLED=true`. TCP HTTPS and UDP HTTP/3 share the certificate and `server.port`. Use an HTTPS address covered by the certificate and allow both TCP and UDP through the firewall and any router or cloud mappings. If the desktop launcher opens `localhost` and the certificate covers a domain name, set `server.open_browser: false` and open the matching address.

`server.http3.host` defaults to an empty string and inherits the actual TCP listen address, including the IP selected for a TCP hostname. To bind UDP separately, set `server.http3.host` or `GOTHROUGH_HTTP3_HOST` to an IP address or hostname without a scheme, port, or IPv6 brackets. Explicit `0.0.0.0` listens on all IPv4 interfaces and `::` listens on all IPv6 interfaces. Both listeners still use `server.port`.

GoThrough advertises HTTP/3 over TCP HTTPS with `Alt-Svc`, using the hostname or IP of the original request. With an explicit UDP host, the UDP listener must cover the TCP connection's local IP for GoThrough to advertise HTTP/3. For requests to IP literals, the UDP listener must also cover the requested IP. With an empty UDP host, GoThrough retains its previous advertisement behavior. If UDP is unavailable, browsers can continue using HTTPS over TCP.

When the public UDP port differs from the listening port, set `server.http3.advertised_port` to the public UDP port. This changes the advertised port only. Confirm that a transfer uses HTTP/3 by looking for `h3` in the browser's Network panel protocol column. [Docker port mappings](DOCKER.md#http3)

## Image Clipboard

```yaml
clipboard:
  image:
    enabled: true
    max_size_mb: 10
    max_pixels: 20000000
    max_total_size_mb: 200
```

`max_size_mb` limits both the uploaded image and the normalized PNG (1–50 MiB). `max_pixels` limits width × height (1–40,000,000). `max_total_size_mb` limits the total size of images in history; it must be at least the per-image limit and no more than 10,240 MiB. New images are rejected when the total quota is exceeded; existing history is not automatically cleared. Lowering limits does not delete existing entries. Only one image can be decoded at a time; busy requests return 429. Setting `enabled: false` disables new image publishing without affecting existing images or text features.

| Variable | Configuration field |
| --- | --- |
| `GOTHROUGH_CLIPBOARD_IMAGE_ENABLED` | `clipboard.image.enabled` |
| `GOTHROUGH_CLIPBOARD_IMAGE_MAX_SIZE_MB` | `clipboard.image.max_size_mb` |
| `GOTHROUGH_CLIPBOARD_IMAGE_MAX_PIXELS` | `clipboard.image.max_pixels` |
| `GOTHROUGH_CLIPBOARD_IMAGE_MAX_TOTAL_SIZE_MB` | `clipboard.image.max_total_size_mb` |

The frontend reads the actual limits from the API. Restart the server for configuration changes to take effect.

## Clipboard Data

Text and image metadata are stored in `clipboard/history.json` under the data root; images are in `clipboard/images/`. They are separate from uploaded files and do not appear in the file list. Stop the service and handle the entire `clipboard/` directory when backing up, restoring, or migrating. Use each data root with only one server process.

Startup validates history and images. If clipboard storage cannot be opened or validated, clipboard APIs return `503 CLIPBOARD_UNAVAILABLE` and file transfers remain available. The application preserves the history and images and logs `clipboard.unavailable`. Inspect the log, stop the server, restore the complete clipboard backup, and restart. Orphan images are cleaned only after history loads successfully.

Images are converted to PNG without source metadata, including JPEG EXIF orientation. Deletion, clearing, and automatic eviction beyond the latest 100 entries also remove the corresponding images.

## Frontend Development Proxy

The Vite development proxy is independent of backend configuration. If the backend moves to port 9000, start the frontend with:

```sh
GOTHROUGH_DEV_API_TARGET=http://127.0.0.1:9000 npm --prefix frontend run dev
```

You can also put this variable in `frontend/.env.local`; restart Vite afterward. The embedded frontend uses same-origin `/api` requests and needs no additional proxy configuration. Certificates and backend environment variables are not sent to the browser.
