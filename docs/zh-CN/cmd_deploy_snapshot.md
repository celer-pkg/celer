# Deploy 快照

`celer deploy --snapshot=<dir>` 在部署成功后导出可复现快照。

## 命令语法

```shell
celer deploy --snapshot=<dir> [flags]
```

## 重要行为

- 只有部署成功才导出；目标目录会先清空。
- 端口写入固定 checksum：Git 取本地 commit，压缩包取 `sha256`；私有仓库可用 `package.checksum`。
- 内容：`ports/`、`conf/`（不含 `.git`）、`celer.toml`、`toolchain_file.cmake`、`snapshot.md`、当前 celer 可执行文件。

## 命令选项

| 选项 | 说明 |
| --- | --- |
| `--snapshot=<dir>` | 快照输出目录 |
| `-f, --force` | 忽略已安装，强制重新部署 |

## 常用示例

```shell
celer deploy --snapshot=snapshots/2026-02-21
celer deploy --force --snapshot=snapshots/rebuild
```
