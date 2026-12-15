# 动态变量

> **Celer 支持的动态变量清单，以及可用位置**

## 语法

- `${VAR}`：推荐写法。
- `$VAR`：同样支持。
- `$ENV{NAME}`：读取当前进程环境变量。
- `~`：展开为 `$ENV{HOME}`的值。

## 内置变量

| 变量 | 来源 | 说明 |
| --- | --- | --- |
| `${BUILDTREES_DIR}` | Celer 上下文 | buildtrees 根目录 |
| `${INSTALLED_DIR}` | Celer 上下文 | 当前平台/项目/构建类型的安装目录 |
| `${INSTALLED_DEV_DIR}` | Celer 上下文 | 主机工具的 dev 安装目录 |
| `${CMAKE_TOOLCHAIN_FILE}` | Celer 上下文 | Celer 生成的 `toolchain_file.cmake` 路径 |
| `${CMAKE_BUILD_TYPE}` | Celer 上下文 | 当前构建类型（小写，如 `release`、`debug`） |
| `${CMAKE_BUILD_PARALLEL_LEVEL}` | Celer 上下文 | 并行构建任务数，来自 `celer.toml` 的 `jobs` |

## 平台变量

这些变量在平台配置加载后注入。

| 变量 | 来源 | 说明 |
| --- | --- | --- |
| `${HOST}` | `toolchain.host` | 目标 host triple |
| `${SYSTEM_NAME}` | 平台工具链元数据 | 用于配置匹配的系统选择变量 |
| `${SYSTEM_PROCESSOR}` | `toolchain.system_processor` | CPU 架构选择变量 |
| `${SYSTEM_VERSION}` | `toolchain.system_version` | 系统版本号，Android系统必填 |
| `${CROSSTOOL_PREFIX}` | `toolchain.crosstool_prefix` | 工具链可执行前缀 |
| `${TOOLCHAIN}` | 工具链根目录 | 用于平台表达式展开的工具链根目录 |
| `${SYSROOT}` | `rootfs` | 仅在配置了 rootfs 时可用 |
| `${CC}` | `toolchain.cc` | C 编译器。可用于 Rust 交叉编译，如 `CC_aarch64_unknown_linux_gnu=${CC}` |
| `${CXX}` | `toolchain.cxx` | C++ 编译器 |
| `${CPP}` | `toolchain.cpp` | C 预处理器 |
| `${AR}` | `toolchain.ar` | 静态库归档器 |
| `${LD}` | `toolchain.ld` | 链接器 |
| `${AS}` | `toolchain.as` | 汇编器 |
| `${OBJCOPY}` | `toolchain.objcopy` | 目标文件复制 |
| `${OBJDUMP}` | `toolchain.objdump` | 目标文件转储 |
| `${STRIP}` | `toolchain.strip` | 去除符号 |
| `${READELF}` | `toolchain.readelf` | ELF 读取器 |
| `${SIZE}` | `toolchain.size` | 段大小 |
| `${STRINGS}` | `toolchain.strings` | 可打印字符串 |
| `${NM}` | `toolchain.nm` | 符号表 |
| `${RANLIB}` | `toolchain.ranlib` | 归档索引 |
| `${GCOV}` | `toolchain.gcov` | 覆盖率工具 |
| `${ADDR2LINE}` | `toolchain.addr2line` | 地址转行号 |
| `${CXXFILT}` | `toolchain.cxxfilt` | 符号反修饰 |
| `${FC}` | `toolchain.fc` | Fortran 编译器 |

## Windows SDK 变量

仅在 Windows 主机上检测到 Windows SDK 后注入。路径统一使用 `/`，可直接用于 CMake cache 变量；例如在 `CMAKE_FIND_ROOT_PATH_MODE_*` 为 `ONLY` 时传入 DirectInput 路径：

| 变量 | 来源 | 说明 |
| --- | --- | --- |
| `${WINDOWS_SDK_DIR}` | Windows Kit | Windows SDK 根目录 |
| `${WINDOWS_SDK_VERSION}` | Windows Kit | SDK 版本，如 `10.0.26100.0` |
| `${WINDOWS_SDK_INCLUDE_DIR}` | Windows Kit | `<sdk>/Include/<version>/um`，DirectInput、DSOUND、XInput 等头文件目录 |
| `${WINDOWS_SDK_SHARED_INCLUDE_DIR}` | Windows Kit | `<sdk>/Include/<version>/shared`，例如 `d3d9.h` |
| `${WINDOWS_SDK_LIB_DIR}` | Windows Kit | `<sdk>/Lib/<version>/um/<arch>`，架构为 `x64`、`arm64` 或 `x86` |

```toml
options_windows = [
  "-DDINPUT_INCLUDE_DIR=${WINDOWS_SDK_INCLUDE_DIR}",
  "-DDINPUT_LIBRARY=${WINDOWS_SDK_LIB_DIR}/dinput8.lib",
]
```

## 可选全局变量

| 变量 | 来源 | 说明 |
| --- | --- | --- |
| `${PYTHON_PATH}` | 自动识别 Python3 | Python3 可执行文件路径（相对于工作区） |
| `${PYTHON_VENV_DIR}` | 自动识别 Python3 | 虚拟环境根目录的绝对路径 |
| `${PYTHON_VERSION}` | `[python].version`，未配置时取系统 Python | Python 主次版本号，如 `3.12` |

## 端口构建变量

这些变量会在匹配到 `build_config` 后、构建执行前注入。

| 变量 | 来源 | 说明 |
| --- | --- | --- |
| `${REPO_DIR}` | 当前端口 | 端口源码仓库目录 |
| `${SRC_DIR}` | 当前端口 | 端口源码解压目录 |
| `${BUILD_DIR}` | 当前端口 | 端口构建目录；Windows 上若启用 `short_build_folder`，此处可能为缩短后的哈希目录名 |
| `${PACKAGE_DIR}` | 当前端口 | 端口打包输出目录 |
| `${DEV_STAGING_DIR}` | 当前端口 | `<staging-root>/<host>-dev`；汇聚 `dev_dependencies`（主机构建工具） |
| `${STAGING_DIR}` | 当前端口 | `<staging-root>/<platform>/<project>/<build_type>`，host / `dev_dependencies` 构建时为 `<staging-root>/<host>-dev`；汇聚 `dependencies`（运行时依赖库） |

## 端口局部变量（`vars`）

`[[build_configs]]` 块可通过 `vars` 字段声明自己的 `KEY=VALUE` 变量，仅作用于当前
build_config（不泄漏到兄弟配置、其他 port 或全局），用 `${KEY}` 引用，key 不得与
已有变量重名。详见 [端口配置 — vars](./best_practice_port.md#vars)。

## 变量替换生效位置

- 平台 TOML 中 `toolchain.envs`。
- `project.vars`、`project.envs`、`project.macros`、`toolchain.cflags`、`toolchain.cxxflags`、`toolchain.ldflags`。
- 端口 `build_config` 中的 `envs`、`options` 等字段。

## 构建阶段额外占位符

以下占位符不属于 `ExprVars`，但在构建选项展开时也会替换：

- `${CC}`
- `${CXX}`
