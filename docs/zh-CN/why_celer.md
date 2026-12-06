# 为什么选择 Celer？

> *Celer 是面向工程交付的 C/C++ 包管理器。它不替换你的构建系统，而是管构建系统外面那圈：依赖版本、平台、工具链、缓存，以及交给同事和 CI 的那一步。*

## 🎯 四个设计取舍

### 1. 一个端口就是一份 TOML 文件

一个库用 `port.toml` 描述：url、ref、构建系统、options、patches、依赖。

```toml
[package]
  url = "https://github.com/google/glog.git"
  ref = "v0.6.0"

[[build_configs]]
  build_system = "cmake"
  dependencies = ["gflags@2.2.2"]
  options = ["-DBUILD_TESTING=OFF"]
```

不用写 recipe 代码，也不用学一套构建 DSL。项目继续用它的 CMake、Meson 或 Makefile，Celer 负责 configure、build、install 这几步。加一个库或改一个选项，是改配置，不是写程序。

完整字段见 [端口配置](./best_practice_port.md)。

### 2. 平台 × 项目 × 构建类型隔离

所有安装内容都在一条已经包含三个维度的路径下：

```text
installed/
  x86_64-linux-ubuntu-22.04-gcc-11.5.0/
    project_a/release/...
    project_a/debug/...
  aarch64-linux-ubuntu-22.04-gcc-11.5.0/
    project_a/release/...
```

切换只需要：

```bash
celer configure --project=project_a
celer configure --platform=aarch64-linux-ubuntu-22.04-gcc-11.5.0
```

不需要 profile，也不需要命名约定：两个目标可以在同一台机器上共存，互不污染。

详见 [平台配置](./best_practice_platform.md)。

### 3. 可复现性来自构造：meta → hash

每次构建都会记录 `meta`——一段描述**所有会影响结果的因素**的文本，`sha256(meta)` 就是缓存键：

| 因素 | 是否包含 |
| --- | --- |
| `port.toml` 内容 | url、ref、校验和、patches、options、envs、依赖 |
| 传递依赖 | 递归展开，任意一层变化都会改变 hash |
| 精确 commit | 从 git 解析，而不是 ref 名字 |
| 平台工具链 | 编译器、sysroot、flags |
| 构建类型 | release / debug / relwithdebinfo |
| 构建工具版本 | cmake、ninja…… |

任何一项变化 → 新 hash → 缓存自动不命中；不需要手动声明，也不会误命中。

从缓存恢复时，Celer 还会校验 `sha256(meta 文件) == buildhash`，被篡改或损坏的缓存会被拒绝，而不是被悄悄使用。

### 4. 交付就是一条命令

```bash
celer deploy                        # 构建并安装项目需要的全部内容
celer deploy --snapshot=env.json    # 导出可复现的环境
celer deploy --export-dag=dag.json  # 导出构建计划，用于分布式编译
```

`--snapshot` 记录端口和版本，用于在另一台机器上重放同一套环境。

`--export-dag` 是给**分布式编译**用的：导出的计划里，每个端口是一个 job，并带有它们之间的依赖边。CI（仓库里带 Jenkins 模板）把节点变成并行任务；每台机器执行 `celer install --apply-dag=dag.json <name@version>` 编译自己的节点，最后由 `celer deploy --apply-dag=dag.json` 从 pkgcache 收集全部产物。一次构建，多机并行。

## 🧱 多级缓存

| 层级 | 存什么 |
| --- | --- |
| 构建工具 | cmake、ninja、git、msys2，自动下载并缓存 |
| 源码仓库 | GitHub 等远端仓库的 clone 结果，局域网内共享 |
| 制品（pkgcache） | 以 meta hash 为键的构建产物，通过文件系统（FS）或 MinIO 后端共享 |
| 开发缓存（devcache） | devDep/hostDep 的构建产物，放在 `~/celer/<host>-dev`，跨工作区复用 |

详见 [PkgCache](./best_practice_pkgcache.md)。

## 🎯 谁适合用

- 每周都要接入第三方库和内部共享库的团队
- 产品要交付到多个平台、多个子项目
- CI 必须重建出同样的结果，而不是「在我机器上是好的」

[开始使用 →](./quick_start.md) | [返回 README →](../../README.md)
