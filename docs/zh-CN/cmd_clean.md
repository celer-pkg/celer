# Clean

删除构建缓存并清理源码仓库。

## 命令语法

```shell
celer clean <name@version|project>... [flags]
```

## 重要行为

- 参数可以是包或项目；不给参数时配合 `-a` 清理全部包。

## 命令选项

| 选项 | 说明 |
| --- | --- |
| `-r, --recursive` | 连同依赖一起清理 |
| `-d, --dev` | 清理 dev 构建缓存 |
| `-a, --all` | 清理全部包 |

## 常用示例

```shell
celer clean x264@stable
celer clean my_first_project
celer clean x264@stable -d
celer clean automake@1.18 -r
celer clean --all
```
