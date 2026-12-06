# Init

用配置仓库初始化工作区：克隆 conf 仓库及其 ports 仓库，生成 `celer.toml`。

## 命令语法

```shell
celer init --url=<conf-repo> [flags]
```

## 重要行为

- `--url` 必填；已有配置时需要 `--force` 才会重新初始化。

## 命令选项

| 选项 | 说明 |
| --- | --- |
| `-u, --url` | conf 仓库地址，必填 |
| `-b, --branch` | 指定分支，默认仓库默认分支 |
| `-f, --force` | 已有配置时强制重新初始化 |

## 常用示例

```shell
celer init --url=https://github.com/celer-pkg/celer-conf.git
celer init --url=... --branch=main
celer init --url=... --force
```
