# Contributing a Port

> A practical guide for adding third-party C/C++ libraries to Celer. It walks through source types, multi-platform build configuration, patches, dependencies, and local testing. For the full field reference, see [Port Configuration](./best_practice_port.md).

Ports define how broad Celer's library coverage is: each new port adds one more C/C++ library that can be built consistently on Windows MSVC, Linux GCC/Clang, and cross-compiled targets.

## 1. Where a port lives

Each port version has its own directory:

```text
ports/<first-letter>/<name>/<version>/
├── port.toml
├── fix-build.patch          # optional
└── cmake_config.toml        # optional, for generated CMake package configs
```

For example: `ports/g/glog/0.6.0/port.toml`. You can scaffold one with `celer create --port=glog@0.6.0`, then edit `port.toml`.

A minimal port:

```toml
[package]
  url = "https://github.com/google/glog.git"
  ref = "v0.6.0"

[[build_configs]]
  build_system = "cmake"
  dependencies = ["gflags@2.2.2"]
  options = ["-DBUILD_TESTING=OFF"]
```

Test it locally:

```bash
celer configure --platform=x86_64-linux-ubuntu-22.04-gcc-11.5.0
celer install glog@0.6.0 --force
```

While developing, you can also keep a project-local override instead of editing the shared `ports/` repository: `conf/projects/<project>/ports/<name>/<version>/port.toml` or `conf/projects/<project>/<name>/<version>/port.toml`. Project-local ports take precedence over global ports.

## 2. Choose how the source is fetched

Celer decides how to fetch the source from `[package] url`:

| Source type | How it is detected | Required fields | Notes |
| --- | --- | --- | --- |
| Git repository | `url` ends with `.git` | `url`, `ref` | Clone and check out `ref`; optional `checksum` pins the commit |
| Source archive | Any other http/https/ftp/file URL | `url`, `ref`, `checksum` | Download and extract; `checksum` is the archive sha-256 |
| Prebuilt archive | `build_system = "prebuilt"` in the build config | `ref` + per-build-config `url`/`checksum` | Download prebuilt artifacts per platform/architecture |
| Virtual/local port | Empty `url` | `ref` | Sources supplied by the local project/workspace; special cases |

> ⚠️ A Git repository `url` must end with `.git`; otherwise Celer treats it as an archive download. Do not paste a GitHub web page URL — use the repository clone URL (normally ending in `.git`).

### 2.1 Git-cloned ports

```toml
[package]
  url = "https://github.com/google/glog.git"
  ref = "v0.6.0"
  # checksum = "<40-character commit hash>"   # optional: pin an exact commit
  # depth = 1                                 # optional: shallow clone, only for branch/tag refs
  # src_dir = "subdir"                        # optional: actual source root directory
  # ignore_submodule = false
  # ignore_lfs = true

[[build_configs]]
  build_system = "cmake"
```

- `ref`: a branch, tag, or commit. Prefer a tag or full commit for submitted ports.
- `checksum`: optional for Git ports. When set, it is treated as a commit hash; Celer uses it as the exact source revision and for repo cache verification.
- `depth`: shallow clone depth, effective only when `ref` is a branch or tag; ignored for commit refs because the full history is needed to reach the commit.
- `ignore_submodule`: when `true`, skip submodules.
- `ignore_lfs`: when `true`, set `GIT_LFS_SKIP_SMUDGE=1` and skip fetching Git LFS contents.

### 2.2 Source archive ports

```toml
[package]
  url = "https://example.com/releases/libfoo-1.2.3.tar.gz"
  ref = "1.2.3"
  checksum = "<sha-256 of the archive>"
  # archive = "libfoo-1.2.3.tar.gz"    # optional; defaults to the file name in url
  # src_dir = "src"                    # optional; source subdirectory after extraction

[[build_configs]]
  build_system = "cmake"
  options = ["-DLIBFOO_BUILD_TESTS=OFF"]
```

- For non-empty `url` values other than Git repositories and `file:///` local paths, `checksum` is required (sha-256 of the archive); otherwise validation fails before installation.
- `ref` is still required. Use the archive version identifier (usually matching the directory/version name); the archive URL is not built from `ref`.
- `archive` is optional and sets the downloaded filename under `downloads/`. Set it explicitly when the URL has query parameters or a filename without a recognized archive extension.
- Supported archive formats: `.tar.gz`, `.tgz`, `.tar.xz`, `.tar.bz2`, `.zip`, `.7z`.
- After extraction, if there is a single top-level directory and it is not named `include`, Celer flattens it automatically, so `src_dir` is usually unnecessary. Set `src_dir` when the archive has multiple top-level directories or the build files live in a subdirectory.

Generate the checksum:

```bash
sha256sum libfoo-1.2.3.tar.gz                           # Linux
shasum -a 256 libfoo-1.2.3.tar.gz                       # macOS
Get-FileHash .\libfoo-1.2.3.tar.gz -Algorithm SHA256    # Windows PowerShell
```

### 2.3 Prebuilt archive ports (`prebuilt`)

Prebuilt ports provide one archive per platform/architecture. Put `url` and `checksum` in each `[[build_configs]]` (for regular source ports they go in `[package]`):

```toml
[package]
  ref = "5.1.6"

[[build_configs]]
  system_name = "linux"
  system_processor = "x86_64"
  build_system = "prebuilt"
  url = "https://example.com/prebuilt-ffmpeg@5.1.6@x86_64-linux.tar.gz"
  checksum = "<sha-256 of this archive>"

[[build_configs]]
  system_name = "windows"
  system_processor = "x86_64"
  build_system = "prebuilt"
  url = "https://example.com/prebuilt-ffmpeg@5.1.6@x86_64-windows.zip"
  checksum = "<sha-256 of this archive>"
```

A prebuilt archive should contain the final installable layout (for example `include/`, `lib/`, and possibly `bin/` on Windows). If the archive contains a `CMakeLists.txt`, Celer installs through CMake; otherwise it copies the archive contents into the package directory. If the library does not ship CMake package configs, add a `cmake_config.toml` in the port directory to generate them — see [Generate CMake Config Files](./best_practice_generate_cmake_config.md).

Prebuilt archives are not Git repositories and should not declare `patches` in their build configs.

### 2.4 The actual source root: src_dir

- `src_dir` is a **relative path** under `buildtrees/<name>@<version>/src`.
- When unset, the source root is `.../src`.
- Use it for monorepos (for example `icu4c/source`) or archives with nested source directories.
- It determines `${SRC_DIR}` and where the build system looks for `CMakeLists.txt` / `configure`.
- If an archive has a single top-level directory that Celer already flattens, do not repeat that directory in `src_dir`.

```toml
[package]
  url = "https://github.com/icu-project/icu.git"
  ref = "release-75-1"
  src_dir = "icu4c/source"
```

## 3. Multiple build configs: systems, toolchains, versions, and architectures

For the current platform, toolchain, and build type, Celer selects **exactly one** matching entry from `[[build_configs]]`. No match or multiple matches are errors. All specified selectors are combined with AND:

| Selector | Meaning | Examples |
| --- | --- | --- |
| `system_name` | Target system name | `linux`, `windows`, `android`, `qnx`, `generic` |
| `system_names` | Multiple target systems | `["linux", "windows"]` |
| `system_name_except` | Exclude one system; mutually exclusive with `system_name`/`system_names` | `windows` |
| `system_processor` | CPU architecture | `x86_64`, `aarch64`, `arm` |
| `toolchain_name` | Toolchain name | `gcc`, `clang`, `clang-cl`, `msvc`, `qcc` |
| `toolchain_version` | Minimum toolchain version; only major.minor is compared | `11.5` |
| `build_type` | Current build type; must match `celer.toml` | `release`, `debug`, `relwithdebinfo`, `minsizerel` |
| `c_standard` / `cxx_standard` | Minimum C/C++ standard required by the port; also a selector | `c99`, `c++17` |

Unset selectors match anything. For example, a config with neither `system_name` nor `system_processor` matches every platform — make sure it does not overlap with more specific configs.

The values come from `name`, `version`, `system_name`, and `system_processor` in the current platform's `[toolchain]`, plus `build_type` from `celer.toml`.

Example: different systems/architectures using different build systems:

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

`toolchain_version` is a minimum-version selector: `"11.5"` means 11.5 or newer, and the patch component is ignored. When only newer toolchains need different behavior, combine `toolchain_name` and `toolchain_version`, taking care that configs remain disjoint.

### 3.1 Platform-specific fields (`_windows` / `_linux` / `_darwin`)

Within one build config, system-suffixed fields can override the base fields:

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

Note that platform-suffixed fields **replace** the base field for that target rather than appending to it. A Windows target uses only `options_windows`; it does not automatically include entries from `options`, so common entries must be repeated. Common fields supporting these suffixes include `options`, `envs`, `patches`, `dependencies`, `dev_dependencies`, `build_tools`, `cmake_generator`, `include_dirs`, `lib_dirs`, `build_shared`, `build_static`, `build_type`, `c_standard`, `cxx_standard`, `vars`, `autogen_options`, and the lifecycle hooks; see [Port Configuration](./best_practice_port.md) for the complete list.

For targets other than Windows/Linux/Darwin (for example QNX or Generic), split build configs with system selectors instead of relying on `_linux`-style suffixes.

## 4. Patches

Place patch files in the same version directory as `port.toml`, then list them by relative path in the build config:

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

- Patches are applied after the source is fetched/extracted and before configure.
- Both Git-style patches (with a `diff --git` header) and regular unified diffs (applied with `patch -Np1`) are supported.
- Patches are applied at the source repository root (`RepoDir`), not at `src_dir`. For monorepo subdirectories, keep paths relative to the repository root when generating the patch.
- Already-applied patches are skipped via a reverse check, so reinstalling does not fail.
- Platform-suffixed fields such as `patches_windows` also use replace semantics; prefer separate build configs per platform with complete patch lists.
- Prebuilt archive ports should not use patches because their source directory is not a Git repository.

Generating a patch:

```bash
git clone https://github.com/example/foo.git /tmp/foo
# edit files, then
git -C /tmp/foo diff > ports/f/foo/1.2.3/fix-build.patch
```

## 5. Dependencies and build tools

```toml
[[build_configs]]
  build_system = "cmake"
  dependencies = ["zlib@1.3.1", "openssl@3.2.0"]
  dev_dependencies = ["autoconf@2.72"]
```

- `dependencies`: target libraries needed at runtime/link time. Celer builds and installs them before the current library and gathers them into the staging directory. Entries must be `name@version`; wildcards and omitted versions are not supported.
- `dev_dependencies`: host-only tools used during the build (autoconf, nasm, etc.). They are always built with the host toolchain, installed under host-dev, and added to `PATH`.
- `build_tools`: extra tools/packages needed by the build system, such as `["ruby", "perl", "python3:setuptools@80.9.0"]`; Python tools must pin a version.
- If the port itself is a build tool (m4, automake, etc.), set `[package] build_tool = true` so it is treated as a host tool.
- Platform variants such as `dependencies_windows` override the base `dependencies`; avoid dropping common dependencies. Put tool dependencies in `dev_dependencies`, not `dependencies`.

Dependency conflicts and circular dependencies are checked separately; see [Dependency Conflict Detection](./best_practice_detect_conflict_circular.md).

## 6. Minimal templates for common build systems

See [Port Configuration](./best_practice_port.md) for the complete field reference; these are the most common starting points for contributions.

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

Meson and gyp are provisioned as Python packages, so their build-system version must be pinned explicitly:

```toml
[[build_configs]]
  build_system = "meson@1.11.2"
  options = ["-Dtests=false"]
```

Other build systems: `b2`, `qmake`, `gyp@x.y.z`, `bazel`, `prebuilt`, `nobuild`, `pip`, and `custom`. See existing ports and the configuration reference for Bazel, GYP, and other details.

## 7. Checklist before submitting

- [ ] `port.toml` is under `ports/<first-letter>/<name>/<version>/`, and the directory version matches `ref` / the archive version.
- [ ] Git ports have a `url` ending in `.git` and a reproducible tag/commit `ref`; `depth` is used only with branch/tag refs.
- [ ] Archive ports have a valid sha-256 `checksum`; `archive` is set when the URL needs renaming.
- [ ] Subdirectory builds use the right `src_dir` and do not repeat a top-level directory that Celer already flattens.
- [ ] `[[build_configs]]` selectors do not overlap and cover every platform you claim to support.
- [ ] Platform-suffixed fields use replace semantics and do not drop common options.
- [ ] Patch paths are relative to the directory containing `port.toml` and apply at the source repository root.
- [ ] `dependencies` / `dev_dependencies` entries all pin explicit versions.
- [ ] Run `celer install <name>@<version> --force` on each target platform you claim to support.
- [ ] Keep `docs/en-US` and `docs/zh-CN` in sync when adding or changing documentation.

## Related documentation

- [Port Configuration](./best_practice_port.md)
- [Platform Configuration](./best_practice_platform.md)
- [Expression Variables](./best_practice_expvars.md)
- [Dependency Conflict Detection](./best_practice_detect_conflict_circular.md)
- [Generate CMake Config Files](./best_practice_generate_cmake_config.md)
