# Python Version Management

> **Automatically manage Python versions for build dependencies across different platforms and configurations**

## 🎯 What is Python Version Management?

Python is increasingly used as a build-time dependency for C/C++ projects. Many modern libraries (like Boost, CMake plugins, and various build tools) require Python during compilation. Celer provides intelligent Python version management to:

- **Project-Specific Python** - Configure Python versions per-project
- **Automatic Fallback** - Use system Python when versions match, or conda when they don't
- **Platform-Aware** - Different strategies for Windows vs Linux/macOS
- **Virtual Environments** - Isolate Python packages per version
- **Seamless Integration** - Automatic setup when dependencies require Python

**Why Do You Need Python Version Management?**

- **Dependency Conflicts** - Different projects may require different Python versions
- **Build Tool Compatibility** - Build tools need specific Python minor versions
- **Cross-Platform** - System Python availability and versions vary across platforms
- **Package Isolation** - Prevent conflicts between project dependencies

---

## 🔧 How Python Version Selection Works

### Decision Tree

Celer uses a smart decision tree to select which Python to use:

```
Is a Python version specified in the project's `[python]` config?
│
├─ YES → Does system Python version match? 
│        │
│        ├─ YES → Use system Python ✅
│        └─ NO  → Use conda Python 📥
│
└─ NO  → Is there a default Python configured?
         │
         ├─ YES (Windows) → Use default Python from buildtools/static 🔧
         ├─ YES (Linux) → Use system Python if available 🖥️
         └─ NO → Error: No Python version available ❌
```

### Platform-Specific Behavior

#### Windows

**Default Python Source:**
- Celer reads the default Python version from `buildtools/static/x86_64-windows.toml`
- This file specifies a pre-configured Python version bundled with Celer
- On first use, Celer downloads and sets up this Python version

**Python Resolution:**
```
1. Check if the project's `[python]` config specifies version
   ├─ If YES, compare with default Windows Python
   │  ├─ If versions match → Use system Python
   │  └─ If versions differ → Download via conda
   └─ If NO, use default Windows Python version
```

**Virtual Environment Storage:**
```
{workspace}/installed/venv-{minor_version}@{project_name}/
├── Scripts/
│   ├── python.exe
│   ├── pip.exe
│   └── ... other tools
└── Lib/
    └── site-packages/
```

#### Linux/macOS

**Default Python Source:**
- Celer attempts to detect system Python3 version
- If system Python is missing, Celer errors; it does not fall back to conda

**Python Resolution:**
```
1. Detect system Python3 version
2. Check if the project's `[python]` config specifies version
   ├─ If YES, compare with system Python
   │  ├─ If versions match → Use system Python
   │  └─ If versions differ → Download via conda
   └─ If NO, use detected system Python version
```

**Virtual Environment Storage:**
```
{workspace}/installed/venv-{minor_version}@{project_name}/
├── bin/
│   ├── python3
│   ├── pip
│   └── ... other tools
└── lib/
    └── python{version}/site-packages/
```

---

## 📝 Configuring Python in Projects

Python configuration is **project-level**: it lives in the project file
(`conf/projects/<project_name>/project.toml`), not in the workspace's `celer.toml`.
This way the same project shares one Python setup across workspaces, and different projects
can use different versions and pip indexes.

### Project Configuration File Format

Add a `[python]` table at the end of the project file:

```toml
# conf/projects/project_xxx/project.toml

ports = [
    "boost@1.83.0",
    "openssl@3.0.1",
    "zlib@1.3.1"
]

vars = [
    "CMAKE_VAR1=value1"
]

# Python configuration (optional)
[python]
  version = "3.11.5"
  index_url = "https://pypi.example.com/simple"
  extra_index_urls = ["https://pypi.internal/simple"]
  trusted_hosts = ["pypi.internal"]
  conda_channels = ["https://mirrors.tuna.tsinghua.edu.cn/anaconda/cloud/conda-forge"]
```

> **Note**: `[python]` is a TOML table — once it appears, every following key belongs to it.
> Keep it at the end of the file (or after other tables) so `ports`, `vars`, etc. are not
> accidentally parsed as fields of `[python]`.

### Configuration Fields

| Field | Required | Description | Example |
|------|------|------|------|
| `version` | ❌ | Python version used to select/provision the virtual environment | `"3.11.5"` |
| `index_url` | ❌ | pip primary index URL, equivalent to `pip install -i` | `"https://pypi.example.com/simple"` |
| `extra_index_urls` | ❌ | pip extra index URLs, equivalent to `--extra-index-url` | `["https://pypi.internal/simple"]` |
| `trusted_hosts` | ❌ | pip trusted hosts, equivalent to `--trusted-host` | `["pypi.internal"]` |
| `conda_channels` | ❌ | conda channels to provision Python (`-c`); overrides `conda-forge` | `["https://mirrors.tuna.tsinghua.edu.cn/anaconda/cloud/conda-forge"]` |

`index_url`, `extra_index_urls` and `trusted_hosts` are passed only to `pip download`; build-tool installs use `pip install --no-index --find-links=...` invocations Celer runs internally, so Python build tools can be installed from a
private PyPI mirror or over self-signed HTTPS.

`conda_channels` sets the `conda create` source (equivalent to `-c`); use a mirror URL to avoid
the upstream conda source.

### Version Specification Format

Python versions should be specified in the following formats:

- **Full version:** `3.11.5` - only `3.11` is used; the patch level is ignored
- **Minor version:** `3.11` - Uses any patch version of 3.11.x
- **Major version:** `3` - Uses any version of Python 3 (not recommended)

**Examples:**
```toml
[python]
  version = "3.11.5"   # 3.11.5 is treated as 3.11
```

```toml
[python]
  version = "3.10.12"  # also treated as 3.10
```

```toml
[python]
  version = "3.12"     # Minor version
```

### Default Behavior When Not Specified

If the project has no `[python]` table, or it has no `version`:

**On Windows:**
- Uses the default Python version from `buildtools/static/x86_64-windows.toml`
- Example: If the static config specifies Python 3.9.0, all projects without `python.version` will use 3.9.0

**On Linux/macOS:**
- Attempts to use detected system Python3
- Celer errors if system Python cannot be detected; it does not fall back to conda

---

## 🧰 Declaring Python Build Tool Libraries

Build-time Python libraries for a port are declared in `build_tools` with a `python3:` prefix. The version is **mandatory** and must use the `name@version` form:

```toml
[[build_configs]]
  build_system = "cmake"
  build_tools = ["python3:mako@1.3.10", "python3:MarkupSafe@2.1.0"]
```

Celer installs each library into the project's virtual environment with pip (`mako==1.3.10`). Entries without a version, such as `python3:mako`, are rejected. The `meson` and `gyp` build systems are provisioned the same way and therefore also require a version (`build_system = "meson@1.11.2"`, `build_system = "gyp@0.19.0"`). See [Build Tools](./best_practice_build_tools.md) and [Python Wheel Cache](./best_practice_pkgcache_python_wheels.md) for details.

---

## 📦 Installing Python Packages

Pure-Python packages use `build_system = "pip"` with `python_packages`:

```toml
[package]
  url = "https://github.com/ament/ament_package.git"
  ref = "humble"

[[build_configs]]
  build_system = "pip"
  python_packages = ["ament_package@0.16.3"]
```

A `pip` port goes into the project venv only when built as a dev dependency or a host dependency of one; as a target library it goes into the target Python instead.

`build_system = "custom"` does not copy files into the venv; installs still land in `installed/<platform>/<project>/<build_type>/`. To call the venv interpreter use `${PYTHON_VENV_DIR}/bin/python3` (Windows: `${PYTHON_VENV_DIR}/Scripts/python.exe`); there is no `${PYTHON_VENV_EXE}` variable.