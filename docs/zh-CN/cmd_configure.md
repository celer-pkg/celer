# Configure

修改工作区配置。一次只改一组相关设置，不要混用不同组。

## 命令语法

```shell
celer configure [flags]
```

## 重要行为

- `--project` 会同时应用项目的 `target_platform`。
- `--platform=native` 使用本机检测到的工具链。

## 命令选项

| 选项 | 说明 |
| --- | --- |
| 平台 / 项目 | `--platform=<name\|native>`、`--project=<name>` |
| 构建 | `--build-type=<Release\|Debug\|RelWithDebInfo\|MinSizeRel>`、`--downloads=<dir>`、`--jobs=<n>` |
| 运行 | `--offline=<bool>`、`--verbose=<bool>` |
| PkgCache | `--pkgcache-fs-dir=<dir>`、`--pkgcache-minio-host/access-key/secret-key=<...>`、`--pkgcache-readonly=<bool>`、`--pkgcache-keep-artifact-count=<n>` |
| 代理 | `--proxy-host=<host>`、`--proxy-port=<port>`、`--proxy-remove` |
| CCache | `--ccache-enabled=<bool>`、`--ccache-dir=<dir>`、`--ccache-maxsize=<size>`、`--ccache-remote-storage=<url>`、`--ccache-remote-only=<bool>` |
| 端口 | `--port=<name@version>` + `--port-url=<url>` / `--port-ref=<ref>` |

## 常用示例

```shell
celer configure --platform=x86_64-linux-ubuntu-22.04-gcc-11.5.0
celer configure --project=my_first_project
celer configure --build-type=Release
celer configure --jobs=8
celer configure --pkgcache-fs-dir=/tmp/cache
```
