<div align="center">

# Celer

**C/C++ package management + build-environment orchestration: don't change your project, ship cross-compilation as a toolchain file.**

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![GitHub release](https://img.shields.io/github/release/celer-pkg/celer.svg)](https://github.com/celer-pkg/celer/releases)
[![CI](https://github.com/celer-pkg/celer/actions/workflows/general-test.yml/badge.svg)](https://github.com/celer-pkg/celer/actions/workflows/general-test.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/celer-pkg/celer)](https://goreportcard.com/report/github.com/celer-pkg/celer)
[![Ports](https://img.shields.io/badge/ports-400%2B-blue)](https://github.com/celer-pkg/ports)

[English](../../README.md) | [🌍 中文](../zh-CN/README.md)

</div>

---

**Celer is not a build system.** Your ports keep using their own CMake, Meson, Makefiles, Bazel, B2, GYP or QMake; Celer manages what surrounds them: dependency versions, platform × project isolation, toolchains, caches and delivery.

The same libraries can be built for Windows MSVC, Linux aarch64 and QNX without versions leaking across targets. Your CMake project stays unchanged: Celer generates a `toolchain_file.cmake` outside the tree and injects the toolchain, dependencies and flags. Hand that file to a teammate or CI and the build environment goes with it.

## 🚀 30-second start

```bash
# Linux/macOS: one-line install, or grab a binary from Releases
go install github.com/celer-pkg/celer@latest

# Example config repo — swap in your team's conf
celer init --url=https://github.com/celer-pkg/celer-conf.git

# Pick a platform and project (one platform.toml = toolchain + sysroot)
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

Then, in your own project:

```bash
cmake -B build -DCMAKE_TOOLCHAIN_FILE=$PWD/toolchain_file.cmake
cmake --build build
```

📖 [Full quick start](./quick_start.md) · [Why Celer?](./why_celer.md)

## 👀 What it looks like

![Celer install demo](../assets/workflow.gif)

Switch `--platform` and the next install builds a separate copy — no flags, no profiles, no scripts.

## 🧩 Adding a library is a TOML file, not a recipe

A port is a handful of declarative lines; Celer drives the project's own build system for you:

```toml
[package]
  url = "https://github.com/google/glog.git"
  ref = "v0.6.0"

[[build_configs]]
  build_system = "cmake"
  dependencies = ["gflags@2.2.2"]
  options = ["-DBUILD_TESTING=OFF"]
```

The recipe stays declarative — no script to maintain, no build DSL to learn.

> **Want to contribute a port?** Read the [Port Contribution Guide](./best_practice_contributing_ports.md) — it covers Git and archive sources, multiple build configs, patches, and dependencies.

## 💡 Non-intrusive: the project does not change

![workflow](../assets/workflow.svg)

Dependencies, platforms and compiler flags live in Celer's conf — not in your application repo.

- Keep your existing CMake layout; no recipe rewrite for the package manager
- Switch targets by swapping a `platform.toml`, not rewriting CLI flags and profiles
- The generated toolchain file travels on its own — CI, handoff and bug reproduction use the same file

## 🎯 Who this is for

- One product runs on **Windows, Linux and embedded devices**, built with **MSVC, GCC or Clang**
- Teammates and CI get the **same build**, not "works on my machine"
- You share **private libraries** within your team
- **Many projects** share one machine without fighting over dependency versions

## 🌟 What you get

| When you need… | What Celer does |
| --- | --- |
| **Cross-compile** | One [`platform.toml`](./best_practice_platform.md) holds toolchain, sysroot and env vars — ARM / x86 / QNX / Windows / Linux |
| **Isolation** | Isolate versions, macros and CMake vars by platform × project × build type ([project](./best_practice_project.md)) |
| **Build systems** | [CMake, Makefiles, Meson, B2, QMake, Bazel, GYP, custom recipes](./best_practice_port.md) |
| **Onboard a new library** | Follow the [Port Contribution Guide](./best_practice_contributing_ports.md): declarative `port.toml`, no recipe code |
| **Private artifacts** | Hash-based artifact cache shared by the team and CI ([pkgcache](./best_practice_pkgcache_artifacts.md)) |
| **Git access** | Repos of third-party libraries and tools you already fetched are cached ([repo cache](./best_practice_pkgcache_repos.md)) |
| **Reproducible CI** | Export a workspace snapshot; the same config enters the pipeline ([deploy](./cmd_deploy_snapshot.md)) |
| **Distributed builds** | `--export-dag` splits it into one job per port, wired by dependency edges; `--apply-dag` collects the artifacts back from the shared pkgcache ([Jenkins](../../deploy/jenkins/README.md)) |

MSVC / Clang / GCC are ready on Windows and Linux; macOS is still in progress. Additional targets (including QNX) are defined as platform configs.

## 🧩 VS Code extension

Recommended: [celer-vscode](https://github.com/celer-pkg/celer-vscode) — use Celer graphically.

## 📚 Documentation

**Get started in 5 minutes:**
- [Quick Start Guide](./quick_start.md) · [Init a Workspace](./quick_start.md#initialize-conf)
- [Create a Platform / Project / Port](./cmd_create.md)
- [Install a Library](./cmd_install.md) · [Deploy](./cmd_deploy.md)

**Deep dives:**
- [Generate CMake Config Files](./best_practice_generate_cmake_config.md)
- [Platform Config Deep Dive](./best_practice_platform.md) · [Port Config Deep Dive](./best_practice_port.md) · [Project Config Deep Dive](./best_practice_project.md)
- [PkgCache: Shared Cache (fs / MinIO)](./best_practice_pkgcache.md) · [Artifact Cache](./best_practice_pkgcache_artifacts.md) · [Repo Cache](./best_practice_pkgcache_repos.md) · [Download Cache](./best_practice_pkgcache_downloads.md) · [Python Wheel Cache](./best_practice_pkgcache_python_wheels.md)
- [CCache Integration](./best_practice_ccache.md)
- [CUDA Auto-detection](./best_practice_cuda_support.md)
- [Expression Variables](./best_practice_expvars.md)
- [Dependency Conflict Detection](./best_practice_detect_conflict_circular.md)
- [Python Version Management](./best_practice_python_management.md)
- [Build Tools](./best_practice_build_tools.md)
- [Distributed Build (Jenkins)](../../deploy/jenkins/README.md)
- [Export Snapshots](./cmd_deploy_snapshot.md)

**Reference:**
- [configure](./cmd_configure.md) · [install](./cmd_install.md) · [remove](./cmd_remove.md) · [update](./cmd_update.md) · [search](./cmd_search.md) · [tree](./cmd_tree.md) · [clean](./cmd_clean.md) · [reverse](./cmd_reverse.md) · [integrate](./cmd_integrate.md) · [strip](./cmd_strip.md) · [version](./cmd_version.md)

## 🤝 Contributing

Adding a new library? Start with the [Port Contribution Guide](./best_practice_contributing_ports.md): ready-to-adapt templates for source types, build configs, patches, and dependencies.

Contributions are welcome in the core, ports, and extension:

- **[celer](https://github.com/celer-pkg/celer)** — core package manager
- **[ports](https://github.com/celer-pkg/ports)** — port definitions & build configs
- **[celer-vscode](https://github.com/celer-pkg/celer-vscode)** — VS Code extension

## 📄 License

MIT. See [LICENSE](../../LICENSE). Third-party libraries in `ports/` remain under their original licenses.

---

<div align="center">

**A C/C++ package manager: don't change the project. Make cross-compilation a toolchain file you can ship.**

[⭐ Star us on GitHub](https://github.com/celer-pkg/celer) | [📖 Documentation](./quick_start.md) | [🐛 Report Issues](https://github.com/celer-pkg/celer/issues)

</div>
