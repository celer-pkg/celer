# Deploy

构建并安装当前项目的全部包。

## 命令语法

```shell
celer deploy [flags]
```

## 重要行为

- `--export-dag` 只导出构建计划，不部署；`--apply-dag` 按计划从 pkgcache 收集节点。
- `--dryrun` 只下载源码和构建工具，不编译。

## 命令选项

| 选项 | 说明 |
| --- | --- |
| `-f, --force` | 忽略已安装，强制重新部署 |
| `--snapshot=<dir>` | 部署成功后导出可复现快照 |
| `--strip` | 同时生成 stripped 运行时目录 |
| `--export-dag=<file>` | 只导出构建计划 |
| `--apply-dag=<file>` | 按计划收集并安装节点 |
| `--dryrun` | 只下载，不编译 |

## 常用示例

```shell
celer deploy
celer deploy --force
celer deploy --snapshot=snapshots/2026-02-21
celer deploy --export-dag=dag.json
celer deploy --apply-dag=dag.json
```
