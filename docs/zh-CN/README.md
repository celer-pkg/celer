<div align="center">

# Celer

**C/C++ 包管理 + 构建环境编排：不改你的工程，把交叉编译做成一份可以传阅的 toolchain 文件。**

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![GitHub release](https://img.shields.io/github/release/celer-pkg/celer.svg)](https://github.com/celer-pkg/celer/releases)
[![CI](https://github.com/celer-pkg/celer/actions/workflows/general-test.yml/badge.svg)](https://github.com/celer-pkg/celer/actions/workflows/general-test.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/celer-pkg/celer)](https://goreportcard.com/report/github.com/celer-pkg/celer)
[![Ports](https://img.shields.io/badge/ports-400%2B-blue)](https://github.com/celer-pkg/ports)

[🌍 English](../../README.md) | [中文](./README.md)

</div>

---

**Celer 不是构建系统。** 端口仍然用项目自己的 CMake、Meson、Makefile、Bazel、B2、GYP 或 QMake；Celer 管它们外面那圈：依赖版本、平台 × 项目隔离、工具链、缓存和交付。

同一套库可以在 Windows MSVC、Linux aarch64、QNX 上各编一份，互不串版本。你的 CMake 工程不用改——Celer 在工程外生成 `toolchain_file.cmake`，把工具链、依赖和编译参数注进去。把这份文件交给同事或 CI，构建环境一起走。

## 🚀 30 秒上手

```bash
# Linux/macOS：一行安装，或从 Releases 下载二进制
go install github.com/celer-pkg/celer@latest

# 示例配置仓库，可换成团队自己的 conf
celer init --url=https://github.com/celer-pkg/celer-conf.git

# 选定平台和项目（一个 platform.toml 就是一套工具链 + sysroot）
celer configure --platform=x86_64-linux-ubuntu-22.04-gcc-11.5.0
celer configure --project=my_first_project

celer install glog@0.6.0
```

```powershell
# Windows
go install github.com/celer-pkg/celer@latest
celer init --url=https://github.com/celer-pkg/celer-conf.git
celer configure --platform=x86_64-windows-msvc-community-14
celer install glog@0.6.0
```

然后在你自己的工程里：

```bash
cmake -B build -DCMAKE_TOOLCHAIN_FILE=$PWD/toolchain_file.cmake
cmake --build build
```

工程本身不必依赖 Celer，只依赖这份工具链文件。

📖 [完整快速入门](./quick_start.md) · [为什么选择 Celer？](./why_celer.md)

## 👀 用起来是什么样

![Celer 安装演示](../assets/workflow.gif)

换个 `--platform`，下一次安装就是另一份独立的构建——不用改参数、不用写 profile、不用写脚本。

## 🧩 新增一个库，是一个 TOML 文件，不是一段脚本

一个端口就是几行声明，构建交给项目自己的构建系统：

```toml
[package]
  url = "https://github.com/google/glog.git"
  ref = "v0.6.0"

[[build_configs]]
  build_system = "cmake"
  dependencies = ["gflags@2.2.2"]
  options = ["-DBUILD_TESTING=OFF"]
```

端口保持声明式：没有脚本要维护，也不用学一套构建 DSL。

> **想贡献一个 port？** 阅读 [贡献 Port 指南](./best_practice_contributing_ports.md)——覆盖 Git/压缩包源码、多 build_config、补丁和依赖。

## 💡 非侵入：工程本身不用改

![workflow](../assets/workflow.svg)

依赖、平台、编译参数活在 Celer 的 conf 里，不写进业务仓库。

- 保留现有 CMake / 目录结构，不必为包管理器改 recipe
- 切换目标：换一个 `platform.toml`，不用重写命令行和 profile
- 生成的工具链文件可单独带走——CI、交接、复现问题都用同一份

## 🎯 谁适合用

- 一个产品要跑在 **Windows、Linux 和嵌入式设备**上，用 **MSVC、GCC 或 Clang** 编译
- 同事和 CI 能拿到**同一份构建结果**，而不是「在我机器上是好的」
- 要在团队内**共享私有库**
- **多个项目**共用一台机器，但不想为依赖版本互相打架

## 🌟 你能直接得到

| 当你需要… | Celer 怎么做 |
| --- | --- |
| **切交叉编译目标** | 一个 [`platform.toml`](./best_practice_platform.md) 收齐工具链、sysroot、环境变量；ARM / x86 / QNX / Windows / Linux |
| **项目之间不串依赖** | 按「平台 × 项目 × 构建类型」隔离版本、宏和 CMake 变量（[项目配置](./best_practice_project.md)） |
| **多种上游构建系统** | [CMake、Makefiles、Meson、B2、QMake、Bazel、GYP、自定义脚本](./best_practice_port.md) |
| **接入一个新库** | 跟着 [贡献 Port 指南](./best_practice_contributing_ports.md)：声明式 `port.toml`，不用写 recipe 脚本 |
| **私有库 / 预编译包** | 按构建哈希缓存制品，团队和 CI 共用（[制品缓存](./best_practice_pkgcache_artifacts.md)） |
| **外网不稳定** | 访问过的三方库 Git 仓库和工具自动进缓存（[Repo 缓存](./best_practice_pkgcache_repos.md)） |
| **可复现 CI** | 导出工作区快照，配置原样进流水线（[部署](./cmd_deploy_snapshot.md)） |
| **一个项目分给多台机器编** | `--export-dag` 拆成「每个 port 一个 job」，用依赖关系串起来；`--apply-dag` 从 pkgcache 把产物收回（[Jenkins](../../deploy/jenkins/README.md)） |

Windows 与 Linux 上的 MSVC / Clang / GCC 已可用；macOS 仍在完善。更多目标（含 QNX）见平台配置说明。

## 🧩 VS Code 插件

推荐安装：[celer-vscode](https://github.com/celer-pkg/celer-vscode)，以图形化方式操作 Celer。

## 📚 文档

**5 分钟上手：**
- [快速开始指南](./quick_start.md) · [初始化工作区](./quick_start.md#初始化-conf)
- [创建平台 / 项目 / 端口](./cmd_create.md)
- [安装库](./cmd_install.md) · [部署](./cmd_deploy.md)

**深入阅读：**
- [生成 CMake 配置文件](./best_practice_generate_cmake_config.md)
- [平台配置详解](./best_practice_platform.md) · [端口（Port）配置详解](./best_practice_port.md) · [项目配置详解](./best_practice_project.md)
- [PkgCache：共享缓存（fs / minio）](./best_practice_pkgcache.md) · [制品缓存](./best_practice_pkgcache_artifacts.md) · [Repo 缓存](./best_practice_pkgcache_repos.md) · [下载缓存](./best_practice_pkgcache_downloads.md) · [Python Wheel 缓存](./best_practice_pkgcache_python_wheels.md)
- [CCache 集成](./best_practice_ccache.md)
- [CUDA 自动识别](./best_practice_cuda_support.md)
- [动态变量](./best_practice_expvars.md)
- [依赖冲突检测](./best_practice_detect_conflict_circular.md)
- [Python 版本管理](./best_practice_python_management.md)
- [构建工具](./best_practice_build_tools.md)
- [分布式编译（Jenkins）](../../deploy/jenkins/README.md)
- [导出快照](./cmd_deploy_snapshot.md)

**命令参考：**
- [configure](./cmd_configure.md) · [install](./cmd_install.md) · [remove](./cmd_remove.md) · [update](./cmd_update.md) · [search](./cmd_search.md) · [tree](./cmd_tree.md) · [clean](./cmd_clean.md) · [reverse](./cmd_reverse.md) · [integrate](./cmd_integrate.md) · [strip](./cmd_strip.md) · [version](./cmd_version.md)

## 🤝 贡献

想新增第三方库？先看 [贡献 Port 指南](./best_practice_contributing_ports.md)：按源码类型、build_config、补丁和依赖给出可直接套用的模板。

欢迎参与核心、ports 和插件仓库：

- **[celer](https://github.com/celer-pkg/celer)** — 包管理器核心
- **[ports](https://github.com/celer-pkg/ports)** — 端口定义与构建配置
- **[celer-vscode](https://github.com/celer-pkg/celer-vscode)** — VS Code 插件

## 📄 许可证

MIT。详见 [LICENSE](../../LICENSE)。`ports/` 中的第三方库遵循各自原始许可证。

---

<div align="center">

**C/C++ 包管理器：不改你的工程，把交叉编译做成可交付的工具链文件**

[⭐ 在 GitHub 上点星](https://github.com/celer-pkg/celer) | [📖 文档](./quick_start.md) | [🐛 报告问题](https://github.com/celer-pkg/celer/issues)

</div>
