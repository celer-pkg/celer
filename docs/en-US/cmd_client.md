# Client

List or download Celer binaries from pkgcache.

## Command Syntax

```shell
celer client list
celer client download --version=<ver> --dest=<path>
```

## Important Behavior

- The cache comes from `CELER_PKGCACHE_FS_DIR` / `CELER_PKGCACHE_MINIO_*`, falling back to `celer.toml`, so it works before `init`.
- `list` prints version numbers only, for scripts.
- `download` requires both `--version` and `--dest`.

## Command Options

| Option | Description |
| --- | --- |
| `--version` | version to download, required |
| `--dest` | output file path, required |

## Common Examples

```shell
celer client list
celer client download --version=v0.0.5 --dest=./celer
```
