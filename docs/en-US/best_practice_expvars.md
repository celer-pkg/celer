# Expression Variables

> **All dynamic variables supported by Celer and where they can be used**

## Syntax

- `${VAR}`: recommended form.
- `$VAR`: also supported.
- `$ENV{NAME}`: read from process environment variables.
- `~`: expanded to value of `$ENV{HOME}`.

## Built-in Variables

| Variable | Source | Notes |
| --- | --- | --- |
| `${BUILDTREES_DIR}` | Celer context | Buildtrees root directory |
| `${INSTALLED_DIR}` | Celer context | Installed directory for current platform/project/build type |
| `${INSTALLED_DEV_DIR}` | Celer context | Installed dev directory for host tools |
| `${CMAKE_TOOLCHAIN_FILE}` | Celer context | Path to the generated `toolchain_file.cmake` |
| `${CMAKE_BUILD_TYPE}` | Celer context | Current build type (lowercase, e.g. `release`, `debug`) |
| `${CMAKE_BUILD_PARALLEL_LEVEL}` | Celer context | Parallel build jobs, from `jobs` in `celer.toml` |

## Platform Variables

These are injected after platform loading.

| Variable | Source | Notes |
| --- | --- | --- |
| `${HOST}` | `toolchain.host` | Target host triple |
| `${SYSTEM_NAME}` | platform toolchain metadata | System selector variable used by configs |
| `${SYSTEM_VERSION}` | `toolchain.system_version` | system version，it's mandatory for Android system |
| `${SYSTEM_PROCESSOR}` | `toolchain.system_processor` | CPU architecture selector |
| `${CROSSTOOL_PREFIX}` | `toolchain.crosstool_prefix` | Prefix for toolchain executables |
| `${TOOLCHAIN}` | toolchain root dir | Toolchain root directory used by platform expression expansion |
| `${SYSROOT}` | `rootfs` | Available only when rootfs is configured |
| `${CC}` | `toolchain.cc` | C compiler. Useful for Rust cross-compilation, e.g. `CC_aarch64_unknown_linux_gnu=${CC}` |
| `${CXX}` | `toolchain.cxx` | C++ compiler |
| `${CPP}` | `toolchain.cpp` | C preprocessor |
| `${AR}` | `toolchain.ar` | Static library archiver |
| `${LD}` | `toolchain.ld` | Linker |
| `${AS}` | `toolchain.as` | Assembler |
| `${OBJCOPY}` | `toolchain.objcopy` | Object file copy |
| `${OBJDUMP}` | `toolchain.objdump` | Object file dump |
| `${STRIP}` | `toolchain.strip` | Strip symbols |
| `${READELF}` | `toolchain.readelf` | ELF reader |
| `${SIZE}` | `toolchain.size` | Section sizes |
| `${STRINGS}` | `toolchain.strings` | Printable strings |
| `${NM}` | `toolchain.nm` | Symbol table |
| `${RANLIB}` | `toolchain.ranlib` | Archive index |
| `${GCOV}` | `toolchain.gcov` | Coverage tool |
| `${ADDR2LINE}` | `toolchain.addr2line` | Address to line |
| `${CXXFILT}` | `toolchain.cxxfilt` | Demangler |
| `${FC}` | `toolchain.fc` | Fortran compiler |

## Optional Global Variables

| Variable | Source | Notes |
| --- | --- | --- |
| `${PYTHON_PATH}` | detected Python3 | Python3 executable path (relative to workspace) |
| `${PYTHON_VENV_DIR}` | detected Python3 | Absolute path to the venv root directory |
| `${PYTHON_VERSION}` | `[python].version`, else detected Python | Python major.minor, e.g. `3.12` |

## Port Build Variables

These are injected per matched `build_config` before build execution.

| Variable | Source | Notes |
| --- | --- | --- |
| `${REPO_DIR}` | current port | Port source repo path |
| `${SRC_DIR}` | current port | Port source extraction path |
| `${BUILD_DIR}` | current port | Port build directory; on Windows with `short_build_folder` enabled, this may be a shorte hash-based path |
| `${PACKAGE_DIR}` | current port | Port package output directory |
| `${DEV_STAGING_DIR}` | current port | `<staging-root>/<host>-dev`; where `dev_dependencies` (host build tools) are gathered |
| `${STAGING_DIR}` | current port | `<staging-root>/<platform>/<project>/<build_type>`, or `<staging-root>/<host>-dev` for host / `dev_dependencies` builds; where `dependencies` are gathered |

## Port-Local Variables (`vars`)

A `[[build_configs]]` block may declare its own `KEY=VALUE` variables via the
`vars` field. They are scoped to that one build_config (no leakage to sibling
configs, other ports, or global) and referenced via `${KEY}` like any built-in.
A key must not shadow an existing variable. See
[Port Configuration — vars](./best_practice_port.md#vars) for details.

## Where Replacement Happens

- `toolchain.envs` in platform TOML.
- `project.vars`, `project.envs`, `project.macros`, `toolchain.cflags`, `toolchain.cxxflags`, `toolchain.ldflags`.
- Port `build_config` fields such as `envs` and `options`.

## Extra Placeholders in Build Options

These are not part of `ExprVars`, but are also replaced during build option expansion:

- `${CC}`
- `${CXX}`
