# Autoremove

删除不属于当前项目的已安装包和缓存包。

## 命令语法

```shell
celer autoremove [flags]
```

## 重要行为

- 保留 `project.toml` 的 `ports` 及递归依赖，保留 `dev_dependencies` 及 host 依赖。
- 运行时只看当前 `platform` / `project` / `build_type`；dev 包看 `<host>-dev`；其他项目不受影响。
- 检测范围是 `installed/infos/traces/...` 与 `packages/...` 的并集；缓存包也在内，所以 trace 被清掉后 `--purge` 仍能清理残留。
- 端口已不存在时，直接删 `buildtrees/<name@version>`。

## 命令选项

| 选项 | 说明 |
| --- | --- |
| `-p, --purge` | 追加删除缓存包（含 dev） |
| `-c, --build-cache` | 追加删除构建目录和日志 |

## 常用示例

```shell
celer autoremove
celer autoremove -p
celer autoremove -c
celer autoremove -p -c
```
