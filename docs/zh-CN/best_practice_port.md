
# 端口配置（第三方库 Port）

> **为 C/C++ 第三方库统一配置构建规则与依赖**

&emsp;&emsp;Celer 使用一个 git 仓库来管理第三方库的配置文件。该仓库不断扩展，旨在支持越来越多的 C/C++ 第三方库。

## 什么是端口配置？

端口配置（port.toml）定义了 Celer 如何自动化拉取、构建和安装第三方 C/C++ 库。每个端口配置文件描述了源码获取方式、构建系统、依赖关系和特殊构建选项。

**端口文件位置：** 所有端口配置文件存放在 `ports/<库名>/<版本>/port.toml` 目录中。

让我们看一个示例 port.toml 文件：**ports/glog/0.6.0/port.toml**：

### 完整示例配置

```toml
[package]
  url = "https://github.com/google/glog.git"
  ref = "v0.6.0"
  archive = ""                            # 可选字段，仅当 url 不是 git 仓库时有效
  src_dir = "xxx"                         # 可选字段
  build_tool = true|false                 # 可选字段
  checksum = ""                           # 下载链接必填（压缩包 sha-256 校验值）；git 仓库可选（commit hash）
  depth = 0                               # 可选字段，git 浅克隆深度，仅对 ref 为 branch/tag 生效

[[build_configs]]
  system_name = "linux"                   # 可选选择器
  system_names = ["linux", "windows"]     # 可选选择器
  system_name_except = "windows"          # 可选选择器，排除单个系统，与 system_name/system_names 互斥
  system_processor = "x86_64"             # 可选选择器
  toolchain_name = "gcc"                  # 可选选择器
  toolchain_version = "9.5"               # 可选选择器
  build_type = "release"                  # 可选选择器，需与 celer.toml 中的 build_type 一致
  build_system = "cmake"                  # 必填字段，可选值：cmake、makefiles、b2、meson、pip、custom 等
  cmake_generator = []                    # 可选字段
  build_tools = []                        # 可选字段
  python_packages = []                    # 可选字段，仅 build_system = "pip" 有效
  build_shared = true                     # 可选字段，是否构建动态库，默认 shared-only
  build_static = false                    # 可选字段，是否构建静态库，默认 false
  build_shared_option = "--with-shared"   # 可选字段（仅 makefiles），默认 --enable-shared
  build_static_option = "--with-static"   # 可选字段（仅 makefiles），默认 --enable-static
  c_standard = "c99"                      # 可选字段
  cxx_standard = "c++20"                  # 可选字段
  compiler_features = ["span", "ranges"]  # 可选字段，按编译器真实能力门控
  envs = []                               # 可选字段
  include_dirs = []                       # 可选字段，额外头文件搜索目录
  lib_dirs = []                           # 可选字段，额外库文件搜索目录
  patches = []                            # 可选字段
  build_in_source = false                 # 可选字段，默认 false
  shorten_build_folder = false            # 可选字段，默认 false，仅 Windows 目标构建
  autogen_options = []                    # 可选字段
  pre_configure = []                      # 可选字段
  post_configure = []                     # 可选字段
  pre_build = []                          # 可选字段
  vars = []                               # 可选字段，当前 build_config 局部的 KEY=VALUE 变量
  options = []                            # 可选字段
  fix_build = []                          # 可选字段
  post_build = []                         # 可选字段
  pre_install = []                        # 可选字段
  post_install = []                       # 可选字段
  dependencies = []                       # 可选字段
  dev_dependencies = []                   # 可选字段
```

&emsp;&emsp;在 port.toml 中，只有少数字段是必填的，其他都是可选的。大多数情况下，管理一个第三方库都很简单，例如：

```toml
[package]
  url = "https://gitlab.com/libeigen/eigen.git"
  ref = "3.4.0"

[[build_configs]]
  build_system = "cmake"
  options = [
    "-DEIGEN_TEST_NO_OPENGL=1",
    "-DBUILD_TESTING=OFF"
  ]
```

### 主要字段说明

| 字段 | 必选 | 描述 | 示例 |
|------|------|------|------|
| url | ✅ | 库的代码仓库地址，可为 https、ftp 或 file:// 本地路径 | `https://github.com/google/glog.git` |
| ref | ✅ | 标签名、分支名、提交 ID 或压缩包版本号 | `v0.6.0`、`3.4.0` |
| archive | ❌ | 下载压缩包时重命名文件名 | `glog-0.6.0.tar.gz` |
| src_dir | ❌ | 指定 configure/CMakeLists.txt 所在目录 | `icu4c/source` |
| build_tool | ❌ | 是否为"构建期工具"端口（如 m4、automake、libtool、autoconf）。设为 `true` 时始终本机编译、安装路径不含平台/项目/构建类型等层级目录，且仅在 Linux/Darwin 上构建 | `true` |
| checksum | ✅ | 下载链接必填，值为压缩包的 sha-256；git 仓库可选，值为 commit hash。配置后 install 优先从 pkgcache 还原，未命中则回退到 clone+编译 | `b6d328e9...` |
| depth | ❌ | git 浅克隆深度，节省带宽。**仅当 ref 为分支或标签时生效**；ref 为 commit hash 时会被忽略（目标 commit 可能在任意分支上，必须拉取所有 ref 才能保证可达） | `1` |
| ignore_lfs | ❌ | clone 时跳过 Git LFS 下载（设置 `GIT_LFS_SKIP_SMUDGE=1`），LFS 跟踪的文件保持为指针文件，不拉取实际内容 | `true` |
| build_configs | ✅ | 构建配置数组，描述不同平台的构建方式 | 见下方示例 |
| dev_dependencies | ❌ | 构建期所需工具（如 autoconf、nasm） | `autoconf@2.72` |

## 🛠️ 构建配置详解

&emsp;&emsp;**build_configs** 被设计为一个数组，以满足不同系统平台上库的不同编译需求。Celer 会根据 **system_name/system_processor/toolchain_name/toolchain_version/build_type** 自动找到匹配的 **build_config** 来组装编译命令。  
&emsp;&emsp;第三方库的编译配置通常在不同系统上会有差异。这些差异通常涉及平台特定的编译标志或甚至 entirely distinct build steps。一些库甚至需要特殊的预处理或后处理才能在 Windows 上正确编译。

### system_name, system_names, system_processor

&emsp;&emsp;用于匹配 platform toolchain 中的选择器（`toolchain.system_name`、`toolchain.system_names`、`toolchain.system_processor`）。匹配规则如下：

| 选择器 | 描述 |
| --- | --- |
| `system_name` 和 `system_processor` 都不设置 | 匹配所有平台（无选择器约束） |
| `system_name = "linux"` | 匹配所有 Linux 平台 |
| `system_name = "windows"` | 匹配所有 Windows 平台 |
| `system_name = "linux"` + `system_processor = "x86_64"` | 匹配 x86_64 Linux 平台 |
| `system_name = "linux"` + `system_processor = "aarch64"` | 匹配 aarch64 Linux 平台 |
| `system_name = "windows"` + `system_processor = "x86_64"` | 匹配 x86_64 Windows 平台 |

>Note: `system_names` 是一个数组，用于指定多个系统平台，例如：["linux", "windows"]，x264 在 Linux 和 Windows 上的配置是一样的，但 QNX 上的差别较大，因此可以通过 `system_names` 来合并 Linux 和 Windows。

>Note: `system_name_except` 用于排除单个系统，例如：`system_name_except = "windows"` 表示匹配除 Windows 之外的所有平台。**`system_name_except` 与 `system_name`/`system_names` 互斥，不能同时使用。** 该字段适用于"仅排除少数平台"的场景，避免逐一列举支持的所有平台。

### toolchain_name

&emsp;&emsp;可选选择器，按工具链名称匹配（如 `gcc`、`clang`、`clang-cl`、`msvc`、`qcc`）。不设置则匹配任意工具链。

>Note: `toolchain_name` 与 `system_name` / `system_processor` 是 **AND** 关系——必须同时满足所有已设置的选择器才会命中该 `build_config`。

### toolchain_version

&emsp;&emsp;可选选择器，按工具链版本匹配，只比较 **主次版本（major.minor）**（如 `"9.5"` 匹配 `9.5.0`）。不设置则匹配任意版本。

>Note: `toolchain_version` 与 `toolchain_name` / `system_name` / `system_processor` 是 **AND** 关系——必须同时满足所有已设置的选择器才会命中该 `build_config`。

### build_system

&emsp;&emsp;不同的构建工具在交叉编译配置上有显著差异。为了简化使用，Celer 抽象出统一的构建系统选项，目前支持的构建系统如下:

- **cmake**: 标准 CMake 构建系统
- **makefiles**: Autotools/Makefiles 构建系统
- **meson**: Meson 构建系统
- **b2**: Boost.Build 系统
- **gyp**: GYP 构建系统
- **qmake**: Qt 构建系统
- **prebuilt**: 预编译库
- **nobuild**: 无需构建的纯头文件库
- **pip**: 声明式安装 Python 包（通常用于目标平台运行时依赖）
- **custom**: 自定义构建逻辑

> **注意：** `cmake`、`meson` 和 `gyp` 支持版本后缀（`name@version`）。其中 **meson** 和 **gyp** 的版本是**必填**的，因为 Celer 会把它们作为 Python 包（`meson` / `gyp-next`）安装——锁定版本可以保证多年后构建依然可复现：
>
> ```toml
> build_system = "meson@1.11.2"
> build_system = "gyp@0.19.0"
> ```

### cmake_generator

&emsp;&emsp;CMake在configure能根据不同的系统生成Unix Makefiles， Xcodee 或者 Visual Studio xxx等构建文件，同时也支持手动制定构建工具，它的值为： **Ninja**, **Unix Makefiles**, **Visual Studio xxxx**.

### build_tools

&emsp;&emsp;**build_tools** 是一个可选字段，用于指定一些库需要本地安装的额外工具，例如：ruby、perl、甚至通过 pip3 安装的额外 python 库，例如：["ruby", "perl", "python3:setuptools@80.9.0"], Python 库条目必须使用 `python3:name@version` 形式指定版本。

>**Tip:**  
&emsp;&emsp;实际上，Celer 已内置支持多种构建工具，包括：Windows 版的 CMake、MinGit、strawberry-perl、msys2、vswhere 等。虽然这些工具大多不支持用户配置，但当切换不同的构建系统时，Celer 会自动将它们加入构建工具列表。例如在 Windows 上使用 makefiles 编译时，msys2 就会被自动添加到构建工具中。

### pip

&emsp;&emsp;`build_system = "pip"` 用于声明式安装 Python 包，适合目标平台（运行时）依赖，包括 numpy 这类带 C 扩展的包。它和 `build_tools = ["python3:xxx@x.y.z"]` 的区别是：**build_tools 安装到宿主机 venv，用于构建期工具；python_packages 安装到目标平台的 site-packages。**

```toml
[[build_configs]]
  system_names = ["linux"]
  system_processor = "aarch64"
  build_system = "pip"
  build_tools = ["qemu-aarch64"]
  dependencies = ["cpython@3.10.20"]
  python_packages = [
    "lark@1.3.1",
    "numpy@1.26.4",
    "PyYAML@6.0.3",
  ]
```

| 字段 | 必选 | 说明 |
|------|------|------|
| `python_packages` | ✅ | pip 包列表，统一使用 `name@version`|
| `dependencies` | target 必填 | 目标 Python 依赖，通常为 `cpython@<version>`；host/dev 不需要 |

### build_shared，build_static

&emsp;&emsp;可选配置，三态布尔字段，用于声明是否构建动态库和/或静态库。Celer 会根据该意图自动映射到各构建系统的固定参数：

- **cmake**：shared → `-DBUILD_SHARED_LIBS=ON`，static → `-DBUILD_SHARED_LIBS=OFF`
- **meson**：shared → `--default-library=shared`，static → `--default-library=static`，两者皆要 → `--default-library=both`
- **b2**：shared → `link=shared runtime-link=shared`，static → `link=static runtime-link=static`
- **qmake**：shared → `-shared`，static → `-static`
- **makefiles**：使用 `build_shared_option` / `build_static_option`（见 1.2.6），因为 makefiles 的参数因项目而异。

### build_shared_option，build_static_option

&emsp;&emsp;可选配置，**仅 makefiles 有效**。makefiles 的 configure 脚本使用因项目而异的参数来启用动态/静态库（`--enable-shared`、`--with-shared`、`--enable-shared=yes` 等），因此需要按端口指定参数字符串。这两个字段仅在与对应的意图（`build_shared` / `build_static`）为 `true` 时才会被传递。

| 字段 | 默认值 | 示例 |
|------|--------|------|
| `build_shared_option` | `--enable-shared` | `build_shared_option = "--with-shared"` |
| `build_static_option` | `--enable-static` | `build_static_option = "--with-static"` |

>**注意：** cmake、meson、b2、qmake 会忽略这两个字段——它们的动态/静态参数由构建系统固定。

### c_standard, cxx_standard

&emsp;&emsp;可选配置，默认值为空，分别用于指定 c 和 c++ 标准。
- c_standard 的候选值：**c90**, **c99**, **c11**, **c17**, **c23**;
- cxx_standard 的候选值：**c++11**、**c++14**、**c++17**、**c++20**；

### compiler_features

&emsp;&emsp;可选配置，声明工具链编译器必须真实支持的 C++ 特性列表。源码构建前 celer 会用 `cxx_standard`（或工具链默认标准）编译一个小探测程序，缺少特性时提前给出明确错误，而不是让编译过程报出难以理解的错误。`prebuilt` 和 `nobuild` 配置不执行检查，因为它们不编译。

&emsp;&emsp;每一项可以是：
- 标准头文件，带或不带尖括号均可：`"span"`、`"<ranges>"`、`"bits/stdc++.h"`；
- 特性测试宏，即以下划线开头的名称，可选带数值最低版本：`"__cpp_lib_bit_cast"`、`"__cpp_lib_constexpr_string>=201907"`、`"_MSC_VER>=1920"`。

&emsp;&emsp;非法项（例如 `"span>=2020"`、`"__cpp_lib_span>="` 或空字符串）会在端口配置校验阶段被拒绝。探针使用与真实构建相同的工具链环境与参数（包括 sysroot、compiler target、工具链 envs 和 MSVC include 路径），因此探针失败意味着真实构建也会失败。与 `toolchain_version` 不同，它按编译器能力而不是工具链名字/版本门控，因此同一份 build_config 可以同时适用于 gcc、clang、msvc（以及未来的 macOS 工具链）。

&emsp;&emsp;注意：特性测试宏会在可用时先 include `<version>` 再检查，因此最低版本检查在 C++20 及以上的标准库上最可靠；对于较老的 libstdc++，可同时列出一个头文件项。探针使用 `cxx_standard`；如果构建通过 `options` 或 `envs` 修改了标准，请同步设置 `cxx_standard`，确保探针测试的是同一个标准。

### build_type

&emsp;&emsp;可选选择器，按当前构建类型匹配（即 celer.toml 中定义的 `build_type`）。当某个 `build_config` 设置了 `build_type` 时，**只有它与当前构建类型相同时**该配置才会被选中——这使得同一端口可以为不同的构建类型提供不同的配置，例如 Windows 的预编译包，其 release 与 debug 库不能混用。不设置则匹配任意构建类型。
- build_type 的候选值：**release**, **debug**, **relwithdebinfo**, **minsizerel**；
- 若命中的 `build_config` 未设置 build_type，则使用 celer.toml 中定义的 build_type（默认为 **release**）

>**注意：** `build_type` 与 `toolchain_name` / `toolchain_version` / `system_name` / `system_processor` 是 **AND** 关系——必须同时满足所有已设置的选择器才会命中该 `build_config`。

>**注意：** build_type 也会影响 package cache 的键值计算，不同的 build_type 会生成不同的缓存。

### 1.2.9 envs
&emsp;&emsp;可选配置，默认值为空，用于定义一些环境变量，例如 **CXXFLAGS=-fPIC**，或者甚至编译一些库需要设置指定的环境变量，例如：**libxext** 库在交叉编译到 aarch64 平台时需要设置环境变量：**"xorg_cv_malloc0_returns_null=yes"**，目的是屏蔽编译器检查错误报告；  
&emsp;&emsp;此外需注意，每个库的 toml 文件虽然支持定义 envs 环境变量，但在实际编译过程中，这些环境变量彼此完全独立——每当一个库编译完成时，其 toml 文件中定义的 envs 会从当前进程中被清除。当编译下一个库时，若对应的 toml 文件定义了新的 envs，则会重新设置新的环境变量。

> **注意：** 不建议再通过 `CFLAGS`、`CXXFLAGS`、`CPPFLAGS` 或 `LDFLAGS` 配置 `-I`、`-isystem`、`-L` 等搜索目录；请优先使用 `include_dirs` 和 `lib_dirs`。

### include_dirs, lib_dirs

&emsp;&emsp;可选配置，默认值为空，用于声明不在默认搜索路径中的头文件目录和库文件目录。字段值只填写目录，Celer 会根据构建系统自动转换成对应参数，因此不要在目录前手动添加 `-I`、`-isystem` 或 `-L`。

```toml
[[build_configs]]
  build_system = "meson"
  include_dirs = [
    "${STAGING_DIR}/include/valgrind",
  ]
  lib_dirs = [
    "${STAGING_DIR}/lib",
  ]
```

- `include_dirs`：额外头文件搜索目录。
- `lib_dirs`：额外库文件搜索目录。
- 两个字段都支持 `${STAGING_DIR}`、`${DEV_STAGING_DIR}` 等[动态变量](./best_practice_expvars.md)。
- 也可以使用 `include_dirs_windows`、`include_dirs_linux`、`include_dirs_darwin` 和对应的 `lib_dirs_*` 字段追加平台专用目录。

当前明确支持的构建系统及映射方式：

| 构建系统 | `include_dirs` | `lib_dirs` |
| --- | --- | --- |
| `makefiles` | 转换为 `CFLAGS` / `CXXFLAGS` 中的头文件搜索参数 | 转换为 `LDFLAGS` 中的库搜索参数 |
| `meson` | 写入 cross/native file 的 `c_args` / `cpp_args` | 写入 cross/native file 的链接参数 |
| `cmake` | 写入 CMake 的 C/C++ 初始编译参数 | 写入 CMake 的初始链接参数 |

> **注意：** `b2`、`gyp`、`qmake`、`prebuilt`、`nobuild` 和 `custom` 当前不保证支持这两个字段。使用这些构建系统时，请通过各自的 `options`、`envs` 或阶段钩子传递所需参数。

### patches

&emsp;&emsp;可选配置，默认值为空，用于定义一些补丁文件，例如：某些库的源代码包含问题，导致编译错误。传统上，这需要手动修改源代码并重新编译。为了避免手动干预，我们可以为这些修改创建修复补丁。您可以将多个补丁文件（git 补丁或 Linux 补丁格式均支持）放在端口版本目录中。由于此字段接受数组，因此可以定义多个补丁。Celer 会尝试在每个 configure 步骤之前自动应用这些补丁。

### build_in_source

&emsp;&emsp;可选配置，默认值为空，用于指定一些库需要在源代码目录中进行配置和构建，例如：**NASM**、**Boost** 等库。注意：此 **build_in_source** 选项主要适用于 makefiles 项目。  
>需注意：b2 构建已经被封装为专用的构建系统（即 buildsystem = "b2"）。

### apply_envs

&emsp;&emsp;可选配置，默认 **false**。CMake 构建默认跳过 port 的 envs（编译器工具由 toolchain_file.cmake 定义）。设置 **apply_envs = true** 可将 port 的 envs 应用到构建环境。适用于 Rust/Cargo 交叉编译等需要 `CC`/`CXX` 环境变量的场景。

### shorten_build_folder

&emsp;&emsp;可选，默认 **false**，仅 Windows 目标构建。当 `buildtrees` 路径过深、可能触发 MSVC MAX_PATH 限制时，将 build 目录缩短为哈希名（`packages` 路径不变）。Qt 等深层 object 路径的项目可设为 `true`。支持 `shorten_build_folder_windows` 等平台字段。

### autogen_options

&emsp;&emsp;可选配置，默认值为空，用于指定一些库需要在源代码目录中运行 **./autogen.sh** 脚本，例如：**NASM**、**Boost** 等库。注意：此 **autogen_options** 选项主要适用于 makefiles 项目。

### vars

&emsp;&emsp;可选配置，默认为空。一组 `KEY=VALUE` 键值对，声明当前 `build_config` 局部的动态变量，从而把 option 的*参数名*与*取值*分离，并在 `options`/`envs`/钩子中用 `${KEY}` 引用。

```toml
[[build_configs]]
  build_system = "cmake"
  vars = ["BUILD_EXAMPLES=OFF", "BUILD_UNITTESTS=OFF"]
  options = [
    "-DARGS_BUILD_EXAMPLES=${BUILD_EXAMPLES}",
    "-DARGS_BUILD_UNITTESTS=${BUILD_UNITTESTS}",
  ]
```

- 仅作用于当前 `build_config`，不泄漏到兄弟配置、其他 port 或全局。
- value 可引用任意已定义变量（`${SRC_DIR}`、更早的 `vars` 条目等），两端英文双引号会被去除。
- key 不得与已存在变量（内置/全局/项目）重名，同一 `vars` 列表内也不可重复，否则报错。
- 支持平台变体 `vars_windows`/`vars_linux`/`vars_darwin`，合并方式同 `options`。

### dependencies

&emsp;&emsp; 可选配置，默认为空，若当前第三方库在编译时依赖其他第三方库，需在此处定义。这些依赖库将在当前库之前完成编译安装。需注意格式必须为 name@version，且必须显式指定依赖库的版本号。

### dev_dependencies
&emsp;&emsp;可选配置，默认为空，与 dependencies 类似，但此处定义的第三方库依赖项是编译期间所需的工具。例如：许多 makefiles 项目在配置前需要 autoconf、nasm 等工具。所有在 dev_dependencies 中定义的库都将使用本地工具链编译器进行编译安装，它们会被安装到特定目录（如 installed/x86_64-linux-dev），且 installed/x86_64-linux-dev/bin 路径将自动加入 PATH 环境变量，确保编译期间可访问这些工具。

>为什么需要 **dev_dependencies**:   
>- 避免手动使用 **sudo apt install xxx** 安装一些本地工具。  
>- 当编译一个第三方库的新版本时，即使你使用 **apt** 安装了这些工具，仍然可能遇到 **autoconf** 版本过低的错误。在这种情况下，你需要手动下载工具的源代码，本地编译安装，而不是污染系统环境。

### 1.2.17 pre_configure, post_configure, pre_build, fix_build, post_build, pre_install, post_install

&emsp;&emsp;可选配置，默认为空，某些库可能存在代码问题导致编译失败时，可通过补丁修复源码。对于相对较小的问题（如输出文件名错误），可在 post_install 中添加修正命令；同理，若其他阶段出现文件相关问题，也可在对应步骤进行预处理或后处理调整。典型案例如 libffi 库在 Windows 上无法直接编译通过——必须通过多项预处理和后处理步骤才能使其正常工作。

```toml
# =============== build for windows ============ #
[[build_configs]]
  system_name = "windows"
  build_system = "makefiles"
  dev_dependencies = ["autoconf@2.72"]
  pre_install = [
    "cmake -E rename ${BUILD_DIR}/.libs/libffi-8.lib ${BUILD_DIR}/.libs/libffi.lib",
  ]
  post_install = [
    "cmake -E make_directory ${PACKAGE_DIR}/bin",
    "cmake -E copy ${BUILD_DIR}/.libs/libffi.lib ${PACKAGE_DIR}/lib/libffi.lib",
    "cmake -E rename ${PACKAGE_DIR}/lib/libffi-8.dll ${PACKAGE_DIR}/bin/libffi-8.dll",
  ]
  options = [
    "..."
  ]
```

> 注意：Celer 提供了一些动态变量，可在 toml 文件中使用，例如：**${BUILD_DIR}**，在编译过程中会被实际路径替换。完整列表请参考 [动态变量](./best_practice_expvars.md)。

### options

&emsp;&emsp;可选配置，默认值为空，当编译第三方库时，通常会有许多选项需要启用或禁用。我们可以在这里定义它们，例如 **-DBUILD_TESTING=OFF**；
