# Update

更新 conf 仓库、ports 仓库，或第三方库源码仓库。

## 命令语法

```shell
celer update [<name@version>...] [flags]
```

## 重要行为

- 不带包名时按选项更新仓库；带包名时更新指定端口的源码。

## 命令选项

| 选项 | 说明 |
| --- | --- |
| `-c, --conf-repo` | 更新 conf 仓库 |
| `-p, --ports-repo` | 更新 ports 仓库 |
| `-r, --recursive` | 连同依赖一起更新 |
| `-f, --force` | 强制更新，覆盖本地修改 |

## 常用示例

```shell
celer update --conf-repo
celer update --ports-repo
celer update zlib@1.3.1
celer update --recursive ffmpeg@3.4.13
celer update --force boost@1.82.0
```
