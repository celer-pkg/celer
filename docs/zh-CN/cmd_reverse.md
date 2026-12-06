# Reverse

列出依赖目标包的端口（反向依赖）。

## 命令语法

```shell
celer reverse <name@version> [flags]
```

## 重要行为

- 用于影响面分析；`-d` 同时查 dev 依赖。

## 命令选项

| 选项 | 说明 |
| --- | --- |
| `-d, --dev` | 同时查 dev 依赖 |

## 常用示例

```shell
celer reverse nasm@2.16.03
celer reverse nasm@2.16.03 --dev
```
