# Platform Configuration

> **Configure cross-compilation environments for different target platforms**

## What is Platform Configuration?

Platform configuration defines how Celer compiles C/C++ libraries for specific target systems. Each platform configuration contains two core components:

- **Toolchain** - Compilers, linkers, and other build tools
- **Rootfs (Root Filesystem)** - Header files and libraries for the target system

**Why Do You Need Platform Configuration?**

Building C/C++ projects requires the correct compiler and system libraries. Platform configuration enables Celer to:
- Build for different operating systems (Linux, Windows, macOS)
- Support cross-compilation (e.g., build ARM binaries on x86)
- Use specific compiler versions (GCC 9.5, Clang 14, MSVC 2022)
- Manage multi-platform build environments

**Platform File Location:** All platform configuration files are stored in the `conf/platforms` directory.

---

## 📝 Platform Naming Convention

Platform configuration files follow a unified naming format:

```
<architecture>-<system>-<distribution>-<compiler>-<version>.toml
```

**Examples:**
- `x86_64-linux-ubuntu-22.04-gcc-11.5.0.toml`
- `aarch64-linux-gnu-gcc-9.2.toml`
- `x86_64-windows-msvc-14.44.toml`

**Naming Components:**

| Component | Description | Examples |
|-----------|-------------|----------|
| Architecture | CPU architecture | `x86_64`, `aarch64`, `arm` |
| System | Operating system | `linux`, `windows`, `darwin` |
| Distribution | System distribution (optional) | `ubuntu-22.04`, `centos-7` |
| Compiler | Toolchain type | `gcc`, `clang`, `msvc`, `qcc` |
| Version | Compiler version | `11.5.0`, `14.44` |

> 💡 **Tip**: Consistent naming helps teams quickly identify and select the correct platform configuration.

## 🛠️ Configuration Field Details

### Complete Example Configuration

Let's look at a complete Linux platform configuration file `x86_64-linux-ubuntu-22.04-gcc-9.5.toml`:

```toml
[rootfs]
  url = "https://github.com/celer-pkg/celer-conf/releases/download/resource/ubuntu-base-20.04.5-base-amd64.tar.gz"
  sha256 = "<rootfs archive sha256>"            # required for http/ftp
  path = "ubuntu-base-20.04.5-base-amd64"
  pkg_config_path = [
    "usr/lib/x86_64-linux-gnu/pkgconfig",
    "usr/share/pkgconfig",
    "usr/lib/pkgconfig"
  ]

[toolchain]
  url = "https://github.com/celer-pkg/celer-conf/releases/download/resource/gcc-9.5.0.tar.gz"
  sha256 = "<toolchain archive sha256>"         # required for http/ftp
  path = "gcc-9.5.0/bin"
  name = "gcc"
  version = "9.5"
  system_name = "Linux"
  system_version = "6.18.35.2"                # Mandatory for Android system
  system_processor = "x86_64"
  host = "x86_64-linux-gnu"
  crosstool_prefix = "x86_64-linux-gnu-"
  cc = "x86_64-linux-gnu-gcc"
  cxx = "x86_64-linux-gnu-g++"
  cflags = ["-fPIC"]                          # Optional field
  cxxflags = ["-fPIC", "-stdlib=libc++"]      # Optional field
  ldflags = ["-Wl,--as-needed"]               # Optional field
  cmake_policy_version_minimum = "3.5"        # Optional field
  cmake_vars = ["CMAKE_XXX=ON"]               # Optional field
  fc = "x86_64-linux-gnu-gfortran"            # Optional field
  ranlib = "x86_64-linux-gnu-ranlib"          # Optional field
  ar = "x86_64-linux-gnu-ar"                  # Optional field
  nm = "x86_64-linux-gnu-nm"                  # Optional field
  objdump = "x86_64-linux-gnu-objdump"        # Optional field
  strip = "x86_64-linux-gnu-strip"            # Optional field
```

### 1. Toolchain Configuration Fields

| Field | Required | Description | Examples |
|-------|----------|-------------|----------|
| `url` | ✅ | Toolchain download URL or local path. Supports http/https/ftp protocols. Local paths must start with `file:///` | `https://...gcc-9.5.0.tar.gz`<br>`file:///C:/toolchains/gcc.tar.gz` |
| `sha256` | ❌ | Archive checksum. **Required** for http/ftp; not needed for `file:///` | `3a7ef1c4...` |
| `archive` | ❌ | Rename the downloaded archive to avoid conflicts | `gcc-9.5.0.tar.gz` |
| `path` | ✅ | Relative path to the toolchain bin directory. Celer adds it to PATH environment variable and CMake's `$ENV{PATH}` | `gcc-9.5.0/bin` |
| `system_name` | ✅ | Target operating system name | `Linux`, `Windows`, `Darwin` |
| `system_version` | ❌ | Target operating system version | Required for Android |
| `system_processor` | ✅ | Target CPU architecture | `x86_64`, `aarch64`, `arm`, `i386` |
| `host` | Linux ✅ | Toolchain target triple; defaults to `x86_64-w64-mingw32` on Windows | `x86_64-linux-gnu`<br>`aarch64-linux-gnu`<br>`i686-w64-mingw32` |
| `crosstool_prefix` | Linux ✅ | Prefix for toolchain executables; not used by MSVC | `x86_64-linux-gnu-`<br>`arm-none-eabi-` |
| `cc` | Linux ✅ | C compiler executable name; not needed by MSVC | `x86_64-linux-gnu-gcc`<br>`clang` |
| `cxx` | Linux ✅ | C++ compiler executable name; not needed by MSVC | `x86_64-linux-gnu-g++`<br>`clang++` |
| `name` | ✅ | Toolchain name (for identification) | `gcc`, `clang`, `msvc`, `qcc` |
| `version` | ✅ | Toolchain version number | `9.5`, `11.3`, `14.0.0` |
| `c_compiler_target` | ❌ | C compiler target variant passed to CMake (`CMAKE_C_COMPILER_TARGET`) | `gcc_ntoaarch64le` |
| `cxx_compiler_target` | ❌ | C++ compiler target variant passed to CMake (`CMAKE_CXX_COMPILER_TARGET`) | `gcc_ntoaarch64le_cxx` |
| `envs` | ❌ | Extra environment variables for toolchains that require runtime env setup (for example QNX) | `["QNX_CONFIGURATION=/dir/of/qnx/license"]` |
| `cflags` | ❌ | Appended to `CMAKE_C_FLAGS_INIT` in `toolchain_file.cmake` | `["-fPIC", "--sysroot=${SYSROOT}"]` |
| `cxxflags` | ❌ | Appended to `CMAKE_CXX_FLAGS_INIT` in `toolchain_file.cmake` | `["-fPIC", "-stdlib=libc++"]` |
| `ldflags` | ❌ | Appended to `CMAKE_EXE/SHARED/MODULE_LINKER_FLAGS_INIT` in `toolchain_file.cmake` | `["-Wl,--as-needed"]` |
| `cflags_debug` | ❌ | C compiler flags preferred when `build_type=debug`; falls back to `cflags` when unset | `["-O0", "-g3"]` |
| `cxxflags_debug` | ❌ | C++ compiler flags preferred when `build_type=debug`; falls back to `cxxflags` when unset | `["-O0", "-g3"]` |
| `ldflags_debug` | ❌ | Linker flags preferred when `build_type=debug`; falls back to `ldflags` when unset | `["-Wl,--export-dynamic"]` |
| `cmake_policy_version_minimum` | ❌ | Minimum CMake policy version, passed as `-DCMAKE_POLICY_VERSION_MINIMUM=<value>` on the cmake **command line**. Needed by ports that declare `cmake_minimum_required(VERSION < 3.5)` under CMake 4.x (which removed `< 3.5` compatibility). Defaults to `3.5` when unset | `"3.5"`<br>`"3.6"` |
| `cmake_vars` | ❌ | Platform-level CMake cache variables, written into `toolchain_file.cmake` as `set(KEY VALUE CACHE STRING "")`. Keys must start with `CMAKE_` and cannot override celer-generated variables; no `FORCE`, so a command-line `-D` wins | `["CMAKE_MSVC_RUNTIME_LIBRARY=MultiThreadedDLL"]`<br>`["CMAKE_CROSSCOMPILING_EMULATOR=qemu-aarch64"]` |
| `fc` | ❌ | Fortran compiler (if needed) | `x86_64-linux-gnu-gfortran` |
| `ranlib` | ❌ | Library index generator | `x86_64-linux-gnu-ranlib` |
| `ar` | ❌ | Static library archiver | `x86_64-linux-gnu-ar` |
| `nm` | ❌ | Symbol table viewer | `x86_64-linux-gnu-nm` |
| `objdump` | ❌ | Object file analyzer | `x86_64-linux-gnu-objdump` |
| `strip` | ❌ | Symbol stripping tool; **required** by `celer strip` / `deploy --strip`. On Windows use `llvm-strip.exe` for PE | `x86_64-linux-gnu-strip` / `llvm-strip.exe` |

> ⚠️ **Note**: Optional tools (fc, ranlib, etc.) will be automatically located using `crosstool_prefix` if not specified.

> ℹ️ **Note**: `cmake_policy_version_minimum` is passed on the cmake command line because `CMAKE_POLICY_VERSION_MINIMUM` must take effect before `cmake_minimum_required()`. `cmake_vars` writes a CACHE entry without `FORCE`, so a command-line `-D` wins; keys such as `CMAKE_C_COMPILER` and `CMAKE_SYSROOT` are generated by celer and are rejected.

### 2. Rootfs (Root Filesystem) Configuration Fields

| Field | Required | Description | Examples |
|-------|----------|-------------|----------|
| `url` | ❌ | Rootfs download URL or local path. Supports http/https/ftp protocols. Local paths must start with `file:///`; an empty `url = ""` reuses the toolchain sysroot | `https://...ubuntu-base.tar.gz`<br>`file:///D:/sysroots/ubuntu.tar.gz` |
| `sha256` | ❌ | Archive checksum. Required for http/ftp; not needed when `url = ""` | `08442eca...` |
| `archive` | ❌ | Rename the downloaded archive | `ubuntu-base.tar.xz` |
| `path` | ✅ | Directory name after rootfs extraction | `ubuntu-base-20.04.5-base-amd64` |
| `pkg_config_path` | ❌ | List of pkg-config search paths, relative to rootfs root directory |
| `include_dirs` / `lib_dirs` | ❌ | Extra include/library dirs | `["usr/include/ffmpeg"]` | `["usr/lib/x86_64-linux-gnu/pkgconfig", "usr/share/pkgconfig"]` |

---

## 💼 Real-World Configuration Examples

### Linux Platform Configurations

#### GCC Toolchain

```toml
[rootfs]
  url = "https://github.com/celer-pkg/celer-conf/releases/download/resource/ubuntu-base-22.04.5-base-amd64.tar.xz"
  sha256 = "08442eca9ccf64fd307d8a92582902315a66dc075216812d454596b1208da3bb"
  path = "ubuntu-base-22.04-amd64"
  pkg_config_path = [
      "usr/lib/x86_64-linux-gnu/pkgconfig",
      "usr/share/pkgconfig"
  ]

[toolchain]
  url = "https://github.com/celer-pkg/celer-conf/releases/download/resource/gcc-11.5.0.tar.xz"
  sha256 = "511a7f2f2e3bece19187dc9c5a6ac3412eee12b7bbb88d9f2d2118f181403014"
  path = "gcc-11.3.0/bin"
  system_name = "Linux"
  system_processor = "x86_64"
  host = "x86_64-linux-gnu"
  crosstool_prefix = "x86_64-linux-gnu-"
  cc = "x86_64-linux-gnu-gcc"
  cxx = "x86_64-linux-gnu-g++"
```

#### Clang Toolchain

```toml
[toolchain]
  url = "file:///opt/llvm-14.0.0"
  path = "bin"
  system_name = "Linux"
  system_processor = "x86_64"
  host = "x86_64-linux-gnu"
  cc = "clang"
  cxx = "clang++"
```

### QNX Platform Configuration

```toml
[toolchain]
  url = "https://github.com/celer-pkg/celer-conf/releases/download/resource/qnx800.tar.xz"
  sha256 = "3e64f39e6a4900efdc06187b48483f71f6ebba04878505c853b6df709c84a42f"
  path = "qnx800/host/linux/x86_64/usr/bin"
  name = "qcc"
  version = "12.2.0"
  system_name = "qnx"
  system_processor = "aarch64"
  host = "aarch64-nto-qnx"
  crosstool_prefix = "ntoaarch64-"
  cc = "qcc"
  cxx = "q++"
  ld = "ntoaarch64-ld"
  ranlib = "ntoaarch64-ranlib"
  ar = "ntoaarch64-ar"
  nm = "ntoaarch64-nm"
  objdump = "ntoaarch64-objdump"
  strip = "ntoaarch64-strip"
  c_compiler_target = "gcc_ntoaarch64le"
  cxx_compiler_target = "gcc_ntoaarch64le_cxx"
  envs = [
    "QNX_CONFIGURATION=${TOOLCHAIN}/.qnx",
    "QNX_CONFIGURATION_EXCLUSIVE=${TOOLCHAIN}/.qnx",
  ]
```

> ⚠️ **Important**: QNX needs to provide some additional environment variables, such as: the path to the license, as defined above.

### ARM Cortex-M MCU Configuration

Embedded systems (like MCUs or bare-metal environments) require special configuration because they don't have a full operating system:

```toml
[toolchain]
  url = "https://developer.arm.com/-/media/files/downloads/gnu-rm/10.3-2021.10/gcc-arm-none-eabi-10.3-2021.10-aarch64-linux.tar.bz2"
  sha256 = "f605b5f23ca898e9b8b665be208510a54a6e9fdd0fa5bfc9592002f6e7431208"
  path = "gcc-arm-none-eabi-10.3-2021.10-aarch64-linux/bin"
  system_name = "Generic"
  system_processor = "arm"
  host = "arm-none-eabi"
  crosstool_prefix = "arm-none-eabi-"
  cc = "arm-none-eabi-gcc"
  cxx = "arm-none-eabi-g++"
  ar = "arm-none-eabi-ar"
  objcopy = "arm-none-eabi-objcopy"
  objdump = "arm-none-eabi-objdump"
```

> 💡 **Key Points**:
> - `system_name = "Generic"` indicates no specific operating system
> - `host = "arm-none-eabi"` is the standard triple for bare-metal ARM toolchain
> - No rootfs configuration needed, as MCUs don't have a filesystem

### Windows Platform Configurations

#### MSVC 2022 Configuration

Windows uses MSVC to compile C/C++ projects. MSVC configuration differs from Linux GCC:
- Compiler filenames are fixed (`cl.exe`, `link.exe`)
- Header files and libraries are scattered across multiple directories
- Celer automatically handles all path configurations

**Simplified MSVC configuration:**

```toml
[toolchain]
url = "file:///C:/Program Files/Microsoft Visual Studio/2022/Community"
name = "msvc"
version = "14.44.35207"
system_name = "Windows"
system_processor = "x86_64"
```

> 💡 **Tip**: Celer automatically detects MSVC installation paths, including Windows SDK, UCRT, and compiler tools.
