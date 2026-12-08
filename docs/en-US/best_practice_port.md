# Port Configuration (Third-Party Library Port)

&emsp;&emsp;Celer uses a git repository to manage third-party library configuration files. This repository is continuously expanding and aims to support more and more C/C++ third-party libraries.

## Introduction to port.toml

Let's look at an example port.toml file: **ports/glog/0.6.0/port.toml**:

```toml
[package]
  url                 = "https://github.com/google/glog.git"
  ref                 = "v0.6.0"
  archive             = ""                    # optional field, only works when url is not a git repo url.
  src_dir             = "xxx"                 # optional field
  build_tool          = true|false            # optional field
  checksum            = ""                    # required for download urls (sha-256 of the archive); optional for git urls (commit hash)
  depth               = 0                     # optional field, git shallow clone depth; only effective when ref is a branch/tag

[[build_configs]]
  system_name         = "linux"               # optional selector
  system_names        = ["linux", "windows"]  # optional selector
  system_name_except  = "windows"             # optional selector, exclude a single system, mutually exclusive with system_name/system_names
  system_processor    = "x86_64"              # optional selector
  toolchain_name      = "gcc"                 # optional selector
  toolchain_version   = "9.5"                 # optional selector
  build_type          = "release"             # optional selector, must match the build_type in celer.toml
  build_system        = "cmake"               # mandatory field, should be **cmake**, **makefiles**, **b2**, **meson**, **pip**, **custom**, etc.
  cmake_generator     = []                    # optional field, should be "Ninja", "Unix Makefiles", "Visual Studio xxx"
  build_tools         = [...]                 # optional field
  python_packages     = [...]                 # optional field, only used by build_system = "pip"
  build_shared        = true                  # optional field, build shared library, default is shared-only
  build_static        = false                 # optional field, build static library, default is false
  build_shared_option = "--with-shared"       # optional field (makefiles only), default is --enable-shared
  build_static_option = "--with-static"       # optional field (makefiles only), default is --enable-static
  c_standard          = "c99"                 # optional field
  cxx_standard        = "c++20"               # optional field
  compiler_features   = ["span", "ranges"]    # optional field, gate on real compiler features
  envs                = [...]                 # optional field
  include_dirs        = [...]                 # optional field, additional header search directories
  lib_dirs            = [...]                 # optional field, additional library search directories
  patches             = [...]                 # optional field
  build_in_source     = false                 # optional field, default is **false**
  shorten_build_folder = false                # optional field, default is **false**, Windows target builds only
  autogen_options     = [...]                 # optional field
  pre_configure       = [...]                 # optional field
  post_configure      = [...]                 # optional field
  pre_build           = [...]                 # optional field
  vars                = [...]                 # optional field, KEY=VALUE pairs local to this build_config
  options             = [...]                 # optional field
  fix_build           = [...]                 # optional field
  post_build          = [...]                 # optional field
  pre_install         = [...]                 # optional field
  post_install        = [...]                 # optional field
  dependencies        = [...]                 # optional field
  dev_dependencies    = [...]                 # optional field
```

&emsp;&emsp;In a port.toml, there are many fields that can be configured, but actually only a few are mandatory, and the rest are optional. Most of the time, managing a third-party library is very simple, for example:

```
[package]
url = "https://gitlab.com/libeigen/eigen.git"
ref = "3.4.0"

[[build_configs]]
build_system = "cmake"
options = [
  "-DEIGEN_TEST_NO_OPENGL=1", 
  "-DBUILD_TESTING=OFF"，
]
```

The following are fields and their descriptions:

| Field | Description |
| --- | --- |
| url | The url to clone or download library code, it can be https or ftp, or **file:///** for local directory or repo. |
| ref | Tag name, branch name, commit id, or version in archive filename. |
| archive | Optional, only works when url is not a git url. Used to rename downloaded archive file. |
| src_dir | Optional, used to specify where **configure** or **CMakeLists.txt** is located. |
| build_tool | Optional. Set to `true` for build-time tools (e.g. m4, automake, libtool, autoconf): always built natively, install path has no platform/project/buildType hierarchical directory segments, and only built on Linux/Darwin. |
| checksum | Download links: required sha-256 of the archive. Git urls: optional commit hash. With a checksum, install restores from pkgcache instead of cloning and building, falling back on a cache miss. |
| depth | Optional. Git shallow clone depth, saves bandwidth. **Only effective when ref is a branch or tag**; ignored when ref is a commit hash (the target commit may live on any branch, so all refs must be fetched to guarantee reachability). |
| ignore_lfs | Optional. Skip Git LFS downloads during git clone by setting `GIT_LFS_SKIP_SMUDGE=1`; LFS-tracked files are left as pointer files instead of being fetched. |
| build_configs | Array, describes how to build the library on different platforms. |
| dev_dependencies | Array, tools required during build (e.g. autoconf, nasm). |

## build_configs

&emsp;&emsp;**build_configs** is an array to meet different compilation requirements on different platforms. Celer will automatically find the matching **build_config** according to **system_name/system_processor/toolchain_name/toolchain_version/build_type** to assemble the compilation command. Build configuration often varies across systems, involving platform-specific flags or distinct build steps. Some libraries require special pre-processing or post-processing to compile correctly on Windows.

### system_name, system_names, system_processor

&emsp;&emsp;Used to match selectors in platform toolchain (`toolchain.system_name`, `toolchain.system_names`, `toolchain.system_processor`). Matching rules are as follows:

| Selector | Description |
| --- | --- |
| `system_name` unset and `system_processor` unset | Match all platforms (no selector constraints) |
| `system_name = "linux"` | Match all Linux platforms |
| `system_name = "windows"` | Match all Windows platforms |
| `system_name = "linux"` + `system_processor = "x86_64"` | Match x86_64 Linux platforms |
| `system_name = "linux"` + `system_processor = "aarch64"` | Match aarch64 Linux platforms |
| `system_name = "windows"` + `system_processor = "x86_64"` | Match x86_64 Windows platforms |

>Note: `system_names` is an array, used to specify multiple system platforms, for example: ["linux", "windows"], x264 in Linux and Windows have the same configuration, but QNX has a significant difference, so you can use `system_names` to merge Linux and Windows.

>Note: `system_name_except` excludes a single system, for example: `system_name_except = "windows"` matches all platforms except Windows. **`system_name_except` is mutually exclusive with `system_name`/`system_names` — you cannot use both at the same time.** This field is ideal for "exclude only a few platforms" scenarios, avoiding the need to enumerate every supported platform.

### toolchain_name

&emsp;&emsp;Optional selector matching the toolchain by name (e.g. `gcc`, `clang`, `clang-cl`, `msvc`, `qcc`). Unset to match any toolchain.

>Note: `toolchain_name` is **AND**-ed with `system_name` / `system_processor` — all set selectors must be satisfied for the `build_config` to match.

### toolchain_version

&emsp;&emsp;Optional selector matching the toolchain by version, comparing only the **major.minor** part (e.g. `"9.5"` matches `9.5.0`). Unset to match any version.

>Note: `toolchain_version` is **AND**-ed with `toolchain_name` / `system_name` / `system_processor` — all set selectors must be satisfied for the `build_config` to match.

### build_system

&emsp;&emsp;Different build tools vary significantly in their cross-compilation configurations. To simplify usage, Celer abstracts them into unified buildsystem options, celer supports build systems as shown below:

- **cmake**: Standard CMake build system
- **makefiles**: Autotools/Makefiles build system
- **meson**: Meson build system
- **b2**: Boost.Build system
- **gyp**: GYP build system
- **qmake**: Qt build system
- **prebuilt**: Pre-built library
- **nobuild**: Header-only libraries requiring no compilation
- **pip**: Declarative Python package installation (usually target/runtime dependencies)
- **custom**: Custom build logic

> **Note:** `cmake`, `meson` and `gyp` accept a version suffix (`name@version`). For **meson** and **gyp** the version is **required**, because Celer installs them as Python packages (`meson` / `gyp-next`) — pinning them keeps builds reproducible over time:
>
> ```toml
> build_system = "meson@1.11.2"
> build_system = "gyp@0.19.0"
> ```

### cmake_generator

&emsp;&emsp;CMake can generate default build system files in different OS and also allows to specify it manually. Currently, celer supports **Ninja**, **Unix Makefiles**, **Visual Studio xxxx**.

### build_tools

&emsp;&emsp;Optional, some libraries require certain tools to be installed, such as: ruby, perl, or even additional python libraries via pip3, for example: `build_tools = ["ruby", "perl", "python3:setuptools@80.9.0"]`. Python library entries must always pin a version using `python3:name@version`. Celer has managered some builtin buildtools: [windows builtin buildtools](../../buildtools/static/x86_64-windows.toml) and [linux builtin buildtools](../../buildtools/static/x86_64-linux.toml), Celer also support definng extral buildtools by creating **x86_64-windows.toml** or **x86_64-linux.toml** under folder of **conf/buildtools**.

>**Tip:**  
&emsp;&emsp;In actuality, Celer has built-in support for a variety of build tools, such as: Windows versions of CMake, MinGit, strawberry-perl, msys2, vswhere, and more. Although most of these tools are not user-configurable, when switching between different buildsystems, Celer automatically adds them to the buildtools list. For example, when compiling with makefiles on Windows, msys2 is automatically added to the buildtools.

### pip

&emsp;&emsp;`build_system = "pip"` installs a declarative list of Python packages into the target (runtime) site-packages, including packages with C extensions such as numpy. This is different from `build_tools = ["python3:xxx@x.y.z"]`: build_tools are installed into the host venv for build-time use, while `python_packages` are installed for the target.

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

| Field | Required | Description |
|-------|----------|-------------|
| `python_packages` | ✅ | pip package list, always `name@version` |
| `dependencies` | required for target | Target Python dependency, usually `cpython@<version>`; not needed for host/dev |

### build_shared, build_static

&emsp;&emsp;Optional, tri-state boolean fields that declare whether to build shared and/or static libraries. Celer maps this intent to each build system's fixed parameters automatically:

- **cmake**: shared → `-DBUILD_SHARED_LIBS=ON`, static → `-DBUILD_SHARED_LIBS=OFF`
- **meson**: shared → `--default-library=shared`, static → `--default-library=static`, both → `--default-library=both`
- **b2**: shared → `link=shared runtime-link=shared`, static → `link=static runtime-link=static`
- **qmake**: shared → `-shared`, static → `-static`
- **makefiles**: uses `build_shared_option` / `build_static_option` (see 1.2.6), because makefiles flags vary per project.

### build_shared_option, build_static_option

&emsp;&emsp;Optional, **makefiles only**. Makefiles configure scripts use project-specific flags to enable shared/static libraries (`--enable-shared`, `--with-shared`, `--enable-shared=yes`, ...), so the flag string must be supplied per port. These fields hold that string and are emitted only when the matching intent (`build_shared` / `build_static`) is `true`.

| Field | Default | Example |
|-------|---------|---------|
| `build_shared_option` | `--enable-shared` | `build_shared_option = "--with-shared"` |
| `build_static_option` | `--enable-static` | `build_static_option = "--with-static"` |

>**Note:** cmake, meson, b2, and qmake ignore these fields — their shared/static flags are fixed per build system.

### c_standard, cxx_standard

&emsp;&emsp;Optional, default is empty, they are used to override the c and c++ standard value that defined in global **celer.toml**.
- c_standard's candicated values：**c90**, **c99**, **c11**, **c17**, **c23**；  
- cxx_standard's candicated values：**c++11**、**c++14**、**c++17**、**c++20**；

### compiler_features

&emsp;&emsp;Optional, a list of C++ features the toolchain compiler must actually support. Before a source build, celer compiles a tiny probe with the toolchain using `cxx_standard` (or the toolchain's default standard); when a feature is missing the build fails early with a clear message instead of a confusing compiler error. Prebuilt and nobuild configs are not checked because they never compile.

&emsp;&emsp;Each entry is one of:
- a standard header, with or without angle brackets: `"span"`, `"<ranges>"`, `"bits/stdc++.h"`;
- a feature-test macro, i.e. a name starting with `_`, optionally with a numeric minimum: `"__cpp_lib_bit_cast"`, `"__cpp_lib_constexpr_string>=201907"`, `"_MSC_VER>=1920"`.

&emsp;&emsp;Invalid entries (for example `"span>=2020"`, `"__cpp_lib_span>="` or an empty string) are rejected when the port configuration is validated. The probe is compiled with the same toolchain environment and flags as the real build (including sysroot, compiler target, toolchain envs and MSVC include paths), so a failure means the build would fail too. Compared with `toolchain_version`, this gates on compiler capability rather than a toolchain name/version, so the same build_config works across gcc, clang and msvc (including future macOS toolchains).

&emsp;&emsp;Note: feature-test macros are looked up after including `<version>` when available, so minimum-version checks are most reliable with C++20 libraries; for older libstdc++ pair the macro with a header entry if needed. The probe uses `cxx_standard`; if the build overrides the standard through `options` or `envs`, keep `cxx_standard` in sync so the probe tests the same standard.

### build_type

&emsp;&emsp;Optional selector matching the current build type (the `build_type` defined in celer.toml). When `build_type` is set on a `build_config`, the config is selected **only when** it equals the current build type; this lets a port ship distinct configs per build type — for example prebuilt Windows packages, whose release and debug libraries must not be mixed. Unset to match any build type.
- build_type's candidate values：**release**, **debug**, **relwithdebinfo**, **minsizerel**；
- If the matched config leaves build_type empty, the build_type defined in celer.toml will be used (defaults to **release**)

>**Note:** `build_type` is **AND**-ed with `toolchain_name` / `toolchain_version` / `system_name` / `system_processor` — all set selectors must be satisfied for the `build_config` to match.

>**Note:** build_type also affects package cache key calculation. Different build_type values will generate different cache entries.

### envs

&emsp;&emsp;Optional, you can define some environment variables here, such as **CXXFLAGS=-fPIC**, or even compile some libraries need to set specified environment variables, such as: the **libxext** library needs to set the environment variable: **"xorg_cv_malloc0_returns_null=yes"** when cross-compiling to the aarch64 platform, the purpose is to mask the compiler check error report;  
&emsp;&emsp;In addition, it should be noted that each library's **toml** file supports defining **envs**, but when compiling them, **envs** are completely independent of each other, as each library compilation ends, the **envs** defined in the **toml** file will be cleared from the current process, and when compiling the next library, if the corresponding **toml** file defines new **envs**, then set the new environment variables.

> **Note:** Defining search paths through `-I`, `-isystem`, or `-L` in `CFLAGS`, `CXXFLAGS`, `CPPFLAGS`, or `LDFLAGS` is deprecated. Prefer `include_dirs` and `lib_dirs`.

### include_dirs, lib_dirs

&emsp;&emsp;Optional, empty by default. These fields declare header and library directories that are not in the default search paths. Specify directories only; Celer converts them to the appropriate build-system arguments, so do not add `-I`, `-isystem`, or `-L` prefixes manually.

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

- `include_dirs`: additional header search directories.
- `lib_dirs`: additional library search directories.
- Both fields support [expression variables](./best_practice_expvars.md), including `${STAGING_DIR}` and `${DEV_STAGING_DIR}`.
- Platform-specific directories can be appended with `include_dirs_windows`, `include_dirs_linux`, `include_dirs_darwin`, and the corresponding `lib_dirs_*` fields.

Currently supported build systems and mappings:

| Build system | `include_dirs` | `lib_dirs` |
| --- | --- | --- |
| `makefiles` | Converted to header search arguments in `CFLAGS` / `CXXFLAGS` | Converted to library search arguments in `LDFLAGS` |
| `meson` | Written to `c_args` / `cpp_args` in the cross/native file | Written to linker arguments in the cross/native file |
| `cmake` | Written to CMake's initial C/C++ compiler arguments | Written to CMake's initial linker arguments |

> **Note:** `b2`, `gyp`, `qmake`, `prebuilt`, `nobuild`, and `custom` do not currently guarantee support for these fields. Use their `options`, `envs`, or lifecycle hooks to pass the required arguments.

### patches

&emsp;&emsp;Optional. Some library source codes may contain issues that cause compilation errors. Traditionally, this requires manual source code modification and recompilation. To avoid manual intervention, we can create fix patches for these modifications. You may place multiple patch files (git patch or Linux patch formats supported) in the port's version directory. As this field accepts an array, multiple patches can be defined. Celer will attempt to apply these patches automatically before each configure step.

### build_in_source

&emsp;&emsp;Optional, a few third-party libraries (e.g., NASM, Boost) require in-source configure and build. Note: This **build_in_source** option primarily serves makefiles projects.   
>Please note that: b2 builds are already encapsulated as a dedicated buildsystem (i.e., buildsystem = "b2").

### apply_envs

&emsp;&emsp;Optional, default **false**. CMake builds normally skip port `envs` (compiler tools are defined in toolchain_file.cmake). Set **apply_envs = true** to apply port `envs` to the build environment. Useful for Rust/Cargo cross-compilation that needs `CC`/`CXX` env vars.

### shorten_build_folder

&emsp;&emsp;Optional, default **false**, Windows target builds only. Shortens the build folder under `buildtrees` to a hash name when the path would exceed MSVC MAX_PATH (`packages` paths unchanged). Use `true` for deep builds such as Qt. Platform-specific fields like `shorten_build_folder_windows` are supported.

### autogen_options

&emsp;&emsp;Optional, a few third-party libraries (e.g., NASM, Boost) require running **./autogen.sh** before configure. This field is used to specify the options to be passed to **./autogen.sh**.

### vars

&emsp;&emsp;Optional, default empty. A list of `KEY=VALUE` pairs declaring expression variables local to this `build_config`, so you can separate an option's *name* from its *value* and reference it via `${KEY}` in `options`/`envs`/hooks.

```toml
[[build_configs]]
  build_system = "cmake"
  vars = ["BUILD_EXAMPLES=OFF", "BUILD_UNITTESTS=OFF"]
  options = [
    "-DARGS_BUILD_EXAMPLES=${BUILD_EXAMPLES}",
    "-DARGS_BUILD_UNITTESTS=${BUILD_UNITTESTS}",
  ]
```

- Scoped to the declaring `build_config` — never leaks to sibling configs, other ports, or global.
- Values may reference any already-defined variable (`${SRC_DIR}`, an earlier `vars` entry, ...); surrounding double quotes are stripped.
- A key must not shadow an existing variable (built-in/global/project), nor repeat within the same `vars` list — rejected with an error.
- Platform variants `vars_windows`/`vars_linux`/`vars_darwin` merge like `options`.

### dependencies

&emsp;&emsp; Optional, if your third-party library depends on other third-party libraries during compilation, you need to define them here. These libraries will be compiled and installed before the current library. Note that the format is **name@version**, and we must explicitly specify the version of the current library.

###  dev_dependencies

&emsp;&emsp;Optional, similar to **dependencies**, but here the third-party library dependencies are tools required during compilation, such as: many makefiles projects require **autoconf**, **nasm**, etc. tools before configure. Any library defined in **dev_dependencies** will be compiled and installed using the local tooolchain compiler. They will be installed to a specific directory, such as: **installed/x86_64-linux-dev**, and the **installed/x86_64-linux-dev/bin** path will be automatically added to the **PATH** environment variable, enabling access to these tools during compilation.

>Why support **dev_dependencies**:   
>- To avoid manually installing some local tools using **sudo apt install xxx**.  
>- When compiling a third-party library that is a newer version, even if you install these tools using **apt**, you may still encounter errors such as **autoconf** version too low. In this case, you need to manually download the tool source code, compile it locally, and install it to the system directory. This is not only time-consuming but also pollutes the system environment.

### pre_configure, post_configure, pre_build, fix_build, post_build, pre_install, post_install

&emsp;&emsp;Optional, there are always libraries with problematic code. When compilation fails, we can provide patches to fix the source code. For relatively minor issues like incorrect output filenames, we can add corrective commands in **post_install**. Similarly, if file-related issues occur in other stages, we can apply pre-processing or post-processing adjustments at the corresponding steps. A typical example is the libffi library, which doesn't compile smoothly on Windows—various pre-and post-processing steps are required to make it work.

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

> Celer provides dynamic variables that can be used in TOML files, such as **${BUILD_DIR}**, which will be replaced with the actual path during compilation. For the complete list, see [Expression Variables](./best_practice_expvars.md).