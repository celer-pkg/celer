# 贡献 Port 指南

> 面向准备为 Celer 添加第三方库的贡献者。本文按“源码获取 → 多平台构建配置 → 补丁 → 依赖 → 本地验证”的顺序给出可直接修改的模板；完整字段列表见 [Port 配置详解](./best_practice_port.md)。

Port 的丰富程度决定了 Celer 能支持多少第三方库：每新增一个 port，就多一个 C/C++ 库可以在 Windows MSVC、Linux GCC/Clang 和交叉编译目标上获得一致的构建方式。

## 1. Port 放在哪里

一个 port 版本对应一个目录：

```text
ports/<首字母>/<库名>/<版本>/
├── port.toml
├── fix-build.patch          # 可选
└── cmake_config.toml        # 可选：非 CMake 构建或预编译库生成 CMake 包配置
```

例如 `ports/g/glog/0.6.0/port.toml`。可以先用 `celer create --port=glog@0.6.0` 生成骨架，再编辑 `port.toml`。

最小可用示例：

```toml
[package]
  url = "https://github.com/google/glog.git"
  ref = "v0.6.0"

[[build_configs]]
  build_system = "cmake"
  dependencies = ["gflags@2.2.2"]
  options = ["-DBUILD_TESTING=OFF"]
```

本地验证：

```bash
celer configure --platform=x86_64-linux-ubuntu-22.04-gcc-11.5.0
celer install glog@0.6.0 --force
```

调试时也可以在当前项目内覆盖端口，而不修改共享的 `ports/` 仓库：`conf/projects/<project>/ports/<name>/<version>/port.toml` 或 `conf/projects/<project>/<name>/<version>/port.toml`，项目内端口优先于全局端口。

## 2. 选择源码获取方式

Celer 根据 `[package] url` 自动判断获取源码的方式：

| 来源类型 | 判断方式 | 必填字段 | 说明 |
| --- | --- | --- | --- |
| Git 仓库 | `url` 以 `.git` 结尾 | `url`、`ref` | clone 后检出 `ref`；可选 `checksum` 固定到 commit |
| 源码压缩包 | 其他 http/https/ftp/file URL | `url`、`ref`、`checksum` | 下载并解压，`checksum` 是压缩包 sha-256 |
| 预编译压缩包 | build_config 中 `build_system = "prebuilt"` | `ref` + 各 build config 的 `url`/`checksum` | 按平台/架构下载预编译产物 |
| 虚拟/本地端口 | `url` 为空 | `ref` | 源码由本地工程或工作区提供，用于特殊场景 |

> ⚠️ Git 仓库的 `url` 必须以 `.git` 结尾，否则会被当作压缩包下载。GitHub 网页地址不要直接填，需要使用仓库 clone URL（通常以 `.git` 结尾）。

### 2.1 Git 克隆端口

```toml
[package]
  url = "https://github.com/google/glog.git"
  ref = "v0.6.0"
  # checksum = "<40 位 commit hash>"   # 可选：固定到精确 commit
  # depth = 1                           # 可选：浅克隆，仅对 branch/tag 的 ref 生效
  # src_dir = "subdir"                  # 可选：实际源码根目录
  # ignore_submodule = false
  # ignore_lfs = true

[[build_configs]]
  build_system = "cmake"
```

- `ref`：分支、标签或 commit。正式提交的 port 建议使用 tag 或完整 commit。
- `checksum`：git 端口可选。填写时表示 commit hash；Celer 会把它作为精确源码版本使用，并可用于 repo 缓存校验。
- `depth`：浅克隆深度，仅在 `ref` 是 branch/tag 时生效；`ref` 是 commit 时会被忽略（需要完整拉取）。
- `ignore_submodule`：设为 `true` 时跳过 submodule。
- `ignore_lfs`：设为 `true` 时设置 `GIT_LFS_SKIP_SMUDGE=1`，不下载 Git LFS 的实际文件。

### 2.2 源码压缩包端口

```toml
[package]
  url = "https://example.com/releases/libfoo-1.2.3.tar.gz"
  ref = "1.2.3"
  checksum = "<压缩包的 sha-256>"
  # archive = "libfoo-1.2.3.tar.gz"    # 可选，默认取 url 的文件名
  # src_dir = "src"                    # 可选，解压后的源码子目录

[[build_configs]]
  build_system = "cmake"
  options = ["-DLIBFOO_BUILD_TESTS=OFF"]
```

- 除 git 和 `file:///` 本地路径外，非空 `url` 必须提供 `checksum`（压缩包 sha-256），否则安装前校验会报错。
- `ref` 仍然必填，填写版本标识（通常与目录名/版本号一致）；压缩包端口不会用 `ref` 拼接下载 URL。
- `archive` 可选，用于指定下载到 `downloads/` 中的文件名。URL 带查询参数或文件名没有扩展名时建议显式设置，否则解压器可能无法识别格式。
- 支持的压缩格式：`.tar.gz`、`.tgz`、`.tar.xz`、`.tar.bz2`、`.zip`、`.7z`。
- 解压后如果只有一个顶层目录且目录名不是 `include`，Celer 会自动展开该目录，因此通常不需要设置 `src_dir`。如果归档有多个顶层目录，或实际构建文件位于子目录中，再设置 `src_dir`。

生成校验值：

```bash
sha256sum libfoo-1.2.3.tar.gz                           # Linux
shasum -a 256 libfoo-1.2.3.tar.gz                       # macOS
Get-FileHash .\libfoo-1.2.3.tar.gz -Algorithm SHA256    # Windows PowerShell
```

### 2.3 预编译压缩包端口（prebuilt）

预编译端口按平台/架构分别提供归档，`url` 和 `checksum` 写在每个 `[[build_configs]]` 中（普通源码端口写在 `[package]` 中）：

```toml
[package]
  ref = "5.1.6"

[[build_configs]]
  system_name = "linux"
  system_processor = "x86_64"
  build_system = "prebuilt"
  url = "https://example.com/prebuilt-ffmpeg@5.1.6@x86_64-linux.tar.gz"
  checksum = "<该归档的 sha-256>"

[[build_configs]]
  system_name = "windows"
  system_processor = "x86_64"
  build_system = "prebuilt"
  url = "https://example.com/prebuilt-ffmpeg@5.1.6@x86_64-windows.zip"
  checksum = "<该归档的 sha-256>"
```

预编译归档解压后应包含最终要安装的目录结构（如 `include/`、`lib/`，Windows 也可能包含 `bin/`）。如果归档中有 `CMakeLists.txt`，Celer 会通过 CMake 安装；否则直接把归档内容复制到 package 目录。需要为没有自带 CMake 包配置的库生成 `FindPackage` 配置时，可以在端口目录添加 `cmake_config.toml`，详见 [生成 CMake 配置文件](./best_practice_generate_cmake_config.md)。

预编译归档不是 git 仓库，不应在其 `build_config` 中配置 `patches`。

### 2.4 实际源码根目录：src_dir

- `src_dir` 是相对于 `buildtrees/<name>@<version>/src` 的**相对路径**。
- 不设置时源码根就是 `.../src`。
- 适用于 monorepo（例如 `icu4c/source`）或压缩包内有多级目录的情况。
- 它同时决定 `${SRC_DIR}`，以及构建系统查找 `CMakeLists.txt` / `configure` 的位置。
- 如果压缩包只有一个顶层目录并被自动展开，就不要再把该顶层目录写进 `src_dir`。

```toml
[package]
  url = "https://github.com/icu-project/icu.git"
  ref = "release-75-1"
  src_dir = "icu4c/source"
```

## 3. 多 build_config：区分系统、工具链、版本和架构

Celer 会根据当前选中的 platform、toolchain 和 build_type，从 `[[build_configs]]` 中选出**唯一一个**匹配项。没有匹配或匹配到多个都会报错。所有已设置的选择器之间是 AND 关系：

| 选择器 | 含义 | 示例 |
| --- | --- | --- |
| `system_name` | 目标系统名 | `linux`、`windows`、`android`、`qnx`、`generic` |
| `system_names` | 多个目标系统 | `["linux", "windows"]` |
| `system_name_except` | 排除一个系统，与 `system_name`/`system_names` 互斥 | `windows` |
| `system_processor` | CPU 架构 | `x86_64`、`aarch64`、`arm` |
| `toolchain_name` | 工具链名称 | `gcc`、`clang`、`clang-cl`、`msvc`、`qcc` |
| `toolchain_version` | 工具链最低版本，只比较 major.minor | `11.5` |
| `build_type` | 当前构建类型，需与 celer.toml 一致 | `release`、`debug`、`relwithdebinfo`、`minsizerel` |
| `c_standard` / `cxx_standard` | 端口要求的最低 C/C++ 标准，同时用作选择器 | `c99`、`c++17` |

不设置的选择器匹配任意值。例如同时不写 `system_name` 和 `system_processor` 的 config 会匹配所有平台，需要确保它不会和其他更具体的 config 重叠。

这些值来自当前 platform 配置 `[toolchain]` 中的 `name`、`version`、`system_name`、`system_processor`，以及当前 `celer.toml` 的 `build_type`。

示例：不同系统/架构使用不同构建系统：

```toml
[[build_configs]]
  system_name = "linux"
  system_processor = "x86_64"
  build_system = "cmake"
  options = ["-DBUILD_TESTING=OFF"]

[[build_configs]]
  system_name = "windows"
  system_processor = "x86_64"
  toolchain_name = "msvc"
  toolchain_version = "14.3"
  build_system = "cmake"
  options = ["-DBUILD_TESTING=OFF"]

[[build_configs]]
  system_names = ["linux", "windows"]
  system_processor = "aarch64"
  build_system = "makefiles"
  options = ["--disable-assembly"]
```

`toolchain_version` 是最低版本选择器：`toolchain_version = "11.5"` 表示 11.5 及以上，补丁位被忽略。只有高版本才需要的差异，可以用 `toolchain_name` 与 `toolchain_version` 组合出配置，注意保证各 config 的匹配范围不重叠。

### 3.1 平台专用字段（_windows / _linux / _darwin）

同一个 build_config 内还可以用带系统后缀的字段覆盖基础字段：

```toml
[[build_configs]]
  system_names = ["linux", "windows"]
  build_system = "cmake"
  options = ["-DBUILD_TESTING=OFF", "-DCMAKE_BUILD_TYPE=Release"]
  options_windows = [
    "-DBUILD_TESTING=OFF",
    "-DCMAKE_BUILD_TYPE=Release",
    "-DCMAKE_MSVC_RUNTIME_LIBRARY=MultiThreadedDLL",
  ]
```

注意：平台后缀字段在对应目标上是**覆盖**而不是追加。Windows 目标只会使用 `options_windows`，不会自动带上 `options` 里的内容，因此公共项需要重复写。常见支持该后缀的字段包括 `options`、`envs`、`patches`、`dependencies`、`dev_dependencies`、`build_tools`、`cmake_generator`、`include_dirs`、`lib_dirs`、`build_shared`、`build_static`、`build_type`、`c_standard`、`cxx_standard`、`vars`、`autogen_options` 和各生命周期钩子；完整列表见 [Port 配置详解](./best_practice_port.md)。

非 windows/linux/darwin 目标（例如 qnx、generic）应使用系统选择器拆分 build_config，不要依赖 `_linux` 等平台后缀。

## 4. 补丁：patches

把补丁文件放在与 `port.toml` 相同的版本目录中，然后在 build_config 中用相对路径列出：

```text
ports/f/foo/1.2.3/
├── port.toml
├── fix-build.patch
└── windows-fix.patch
```

```toml
[[build_configs]]
  system_name = "windows"
  build_system = "cmake"
  patches = ["fix-build.patch", "windows-fix.patch"]
```

- 补丁在源码获取/解压之后、configure 之前应用。
- 支持 git diff 补丁（包含 `diff --git` 头）和普通 unified diff（通过 `patch -Np1` 应用）。
- 补丁在源码仓库根目录 `RepoDir` 应用，而不是 `src_dir`；如果源码位于 monorepo 子目录，生成补丁时需要保留相对于仓库根目录的路径。
- 如果补丁已经应用，Celer 会通过反向检查跳过它，重复安装不会失败。
- `patches_windows` 等平台后缀字段同样使用覆盖语义；更推荐为不同平台拆成不同 build_config，并分别列出完整的补丁列表。
- 预编译归档端口（`prebuilt`）不适用补丁，因为其源目录不是 git 仓库。

生成补丁示例：

```bash
git clone https://github.com/example/foo.git /tmp/foo
# 修改文件后
git -C /tmp/foo diff > ports/f/foo/1.2.3/fix-build.patch
```

## 5. 依赖与构建工具

```toml
[[build_configs]]
  build_system = "cmake"
  dependencies = ["zlib@1.3.1", "openssl@3.2.0"]
  dev_dependencies = ["autoconf@2.72"]
```

- `dependencies`：目标平台运行时/链接时会用到的库。Celer 会在当前库之前编译并安装它们，构建时汇聚到 staging 目录。必须写成 `name@version`，不支持通配或省略版本。
- `dev_dependencies`：只用于构建期的主机工具（autoconf、nasm 等），总是按主机工具链构建，安装到 host-dev 目录并自动加入 `PATH`。
- `build_tools`：构建系统需要的额外工具/包，例如 `["ruby", "perl", "python3:setuptools@80.9.0"]`；Python 工具必须带版本。
- 如果端口本身就是一个构建工具（m4、automake 等），设置 `[package] build_tool = true`，它会被当作主机工具处理。
- `dependencies_windows` 等平台变体会覆盖基础 `dependencies`；应避免遗漏公共依赖。工具类依赖放在 `dev_dependencies`，不要放到 `dependencies`。

依赖冲突和循环依赖会被单独检查，详见 [依赖冲突检测](./best_practice_detect_conflict_circular.md)。

## 6. 不同构建系统的最小模板

完整的构建字段说明见 [Port 配置详解](./best_practice_port.md)；下面只是贡献时最常见的模板。

### CMake

```toml
[[build_configs]]
  build_system = "cmake"
  options = ["-DBUILD_TESTING=OFF"]
```

### Autotools / Makefiles

```toml
[[build_configs]]
  build_system = "makefiles"
  dev_dependencies = ["autoconf@2.72"]
  build_in_source = true
  options = ["--disable-dependency-tracking"]
```

### Meson

Meson 和 gyp 通过 Python 包提供，必须显式固定构建系统版本：

```toml
[[build_configs]]
  build_system = "meson@1.11.2"
  options = ["-Dtests=false"]
```

其他可选值：`b2`、`qmake`、`gyp@x.y.z`、`bazel`、`prebuilt`、`nobuild`、`pip`、`custom`。Bazel、GYP 等细节请参考对应端口示例和配置参考。

## 7. 提交前检查清单

- [ ] `port.toml` 位于 `ports/<首字母>/<name>/<version>/`，目录版本与 `ref` / 归档版本一致。
- [ ] Git 端口 `url` 以 `.git` 结尾，`ref` 使用可复现的 tag/commit；只有 branch/tag 才设置 `depth`。
- [ ] 压缩包端口有合法的 sha-256 `checksum`；URL 需要重命名时设置了 `archive`。
- [ ] 需要子目录构建时使用了正确的 `src_dir`，没有误把自动展开的顶层目录再次写进去。
- [ ] 每个 `[[build_configs]]` 的选择器互不重叠，且至少覆盖你声称支持的平台。
- [ ] 平台后缀字段使用覆盖语义，公共选项没有遗漏。
- [ ] 补丁路径相对于 `port.toml` 所在目录，且可以在源码仓库根目录应用。
- [ ] `dependencies` / `dev_dependencies` 都带有明确版本。
- [ ] 至少在目标平台执行 `celer install <name>@<version> --force` 验证。
- [ ] 修改或新增文档时同步 `docs/en-US` 和 `docs/zh-CN`。

## 相关文档

- [Port 配置详解](./best_practice_port.md)
- [平台配置详解](./best_practice_platform.md)
- [动态变量](./best_practice_expvars.md)
- [依赖冲突检测](./best_practice_detect_conflict_circular.md)
- [生成 CMake 配置文件](./best_practice_generate_cmake_config.md)
