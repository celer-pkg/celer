# Remove

卸载已安装的包，可选连带依赖、构建缓存和缓存包。

## 命令语法

```shell
celer remove <name@version>... [flags]
```

## 重要行为

- 可以一次传多个包。

## 命令选项

| 选项 | 说明 |
| --- | --- |
| `-r, --recursive` | 递归删除依赖 |
| `-p, --purge` | 删除缓存包文件 |
| `-c, --build-cache` | 删除构建缓存 |
| `-d, --dev` | 从 dev 依赖中删除 |

## 常用示例

```shell
celer remove boost@1.87.0
celer remove boost@1.87.0 -r
celer remove boost@1.87.0 -p -c
celer remove boost@1.87.0 -d
```
