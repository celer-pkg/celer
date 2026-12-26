# Create

创建 platform / project / port 配置。

> 创建 port 后需要补全源码和构建配置？参考 [贡献 Port 指南](./best_practice_contributing_ports.md)。

## 命令语法

```shell
celer create --platform=<name> | --project=<name> | --port=<name@version>
```

## 重要行为

- 三个参数互斥，必须且只能给一个。

## 命令选项

| 选项 | 说明 |
| --- | --- |
| `--platform` | 新建平台配置 |
| `--project` | 新建项目配置 |
| `--port` | 新建端口，格式 `name@version` |

## 常用示例

```shell
celer create --platform windows-x86_64-msvc
celer create --project my_first_project
celer create --port opencv@4.8.0
```
