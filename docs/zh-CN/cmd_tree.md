# Tree

打印包或项目的依赖树，同时检查循环依赖和版本冲突。

## 命令语法

```shell
celer tree <target> [flags]
```

## 重要行为

- `<target>` 可以是 `name@version`，也可以是项目名。

## 命令选项

| 选项 | 说明 |
| --- | --- |
| `--hide-dev` | 隐藏 dev 依赖 |

## 常用示例

```shell
celer tree boost@1.87.0
celer tree my_first_project
celer tree opencv@4.11.0 --hide-dev
```
