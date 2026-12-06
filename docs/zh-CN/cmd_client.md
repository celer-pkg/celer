# Client

从 pkgcache 列出或下载 Celer 可执行文件。

## 命令语法

```shell
celer client list
celer client download --version=<ver> --dest=<path>
```

## 重要行为

- 缓存来源优先 `CELER_PKGCACHE_FS_DIR` / `CELER_PKGCACHE_MINIO_*`，没有时回退到 `celer.toml`，所以 `init` 之前也能用。
- `list` 只输出版本号，便于脚本读取。
- `download` 的 `--version` 和 `--dest` 必填。

## 命令选项

| 选项 | 说明 |
| --- | --- |
| `--version` | 要下载的版本，必填 |
| `--dest` | 输出文件路径，必填 |

## 常用示例

```shell
celer client list
celer client download --version=v0.0.5 --dest=./celer
```
