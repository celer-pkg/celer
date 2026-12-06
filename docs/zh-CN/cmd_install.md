# Install

安装包及其依赖。

## 命令语法

```shell
celer install <name@version>... [flags]
```

## 重要行为

- `-r` 和 `--clean-source` 只在配合 `--force` 时生效。
- `--prefer` 限定只从一个来源安装。

## 命令选项

| 选项 | 说明 |
| --- | --- |
| `-d, --dev` | 作为 dev 依赖安装 |
| `-f, --force` | 安装前先卸载 |
| `-r, --recursive` | 配合 `--force`，递归重装依赖 |
| `--clean-source` | 配合 `--force`，重置源码仓库 |
| `--prefer=<src>` | 只从 `source` / `package` / `pkgcache` / `devcache` 安装 |
| `-j, --jobs=<n>` | 并行任务数 |
| `-v, --verbose` | 输出详细信息 |
| `--export-dag=<file>` | 导出该包的构建计划 |
| `--apply-dag=<file>` | 按计划安装该包 |

## 常用示例

```shell
celer install glog@0.6.0
celer install -d cmake@3.30.0
celer install --prefer=pkgcache opencv@4.8.0
celer install --force -r boost@1.87.0
```
