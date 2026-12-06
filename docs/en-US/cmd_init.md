# Init

Initialize the workspace from a configuration repo: clone the conf repo and its ports repo, then write `celer.toml`.

## Command Syntax

```shell
celer init --url=<conf-repo> [flags]
```

## Important Behavior

- `--url` is required; use `--force` to re-initialize when config already exists.

## Command Options

| Option | Description |
| --- | --- |
| `-u, --url` | conf repo URL, required |
| `-b, --branch` | branch to use, default is the repo default branch |
| `-f, --force` | re-initialize even if config already exists |

## Common Examples

```shell
celer init --url=https://github.com/celer-pkg/celer-conf.git
celer init --url=... --branch=main
celer init --url=... --force
```
