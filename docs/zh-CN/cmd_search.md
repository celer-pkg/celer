# Search

在 ports 仓库中按名字/版本查找端口，支持 `*` 通配。

## 命令语法

```shell
celer search <pattern>
```

## 重要行为

- `zlib@1.3.1` 精确，`zlib*` 前缀，`*@1.3.1` 指定版本，`*lib*` 包含。
- 通配符建议加引号，避免被 shell 提前展开。

## 命令选项

无。

## 常用示例

```shell
celer search zlib@1.3.1
celer search 'zlib*'
celer search '*@1.3.1'
celer search '*ffmpeg*'
```
