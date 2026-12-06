# Configure

Change workspace settings. Configure one related group per command; do not mix groups.

## Command Syntax

```shell
celer configure [flags]
```

## Important Behavior

- `--project` also applies the project's `target_platform`.
- `--platform=native` uses the toolchain detected on this machine.

## Command Options

| Option | Description |
| --- | --- |
| Platform / project | `--platform=<name\|native>`, `--project=<name>` |
| Build | `--build-type=<Release\|Debug\|RelWithDebInfo\|MinSizeRel>`, `--downloads=<dir>`, `--jobs=<n>` |
| Runtime | `--offline=<bool>`, `--verbose=<bool>` |
| PkgCache | `--pkgcache-fs-dir=<dir>`, `--pkgcache-minio-host/access-key/secret-key=<...>`, `--pkgcache-readonly=<bool>`, `--pkgcache-keep-artifact-count=<n>` |
| Proxy | `--proxy-host=<host>`, `--proxy-port=<port>`, `--proxy-remove` |
| CCache | `--ccache-enabled=<bool>`, `--ccache-dir=<dir>`, `--ccache-maxsize=<size>`, `--ccache-remote-storage=<url>`, `--ccache-remote-only=<bool>` |
| Port | `--port=<name@version>` + `--port-url=<url>` / `--port-ref=<ref>` |

## Common Examples

```shell
celer configure --platform=x86_64-linux-ubuntu-22.04-gcc-11.5.0
celer configure --project=my_first_project
celer configure --build-type=Release
celer configure --jobs=8
celer configure --pkgcache-fs-dir=/tmp/cache
```
