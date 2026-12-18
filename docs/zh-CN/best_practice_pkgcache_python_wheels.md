# 缓存 Python Wheel

> **避免 `build_tools` 中 Python 库的重复 PyPI 下载**

端口会把 Python 库声明为构建工具，如 `build_tools = ["python3:mako@1.3.10", "python3:MarkupSafe@2.1.0"]`，每个条目都必须以 `python3:name@version` 形式指定版本，然后通过 `pip` 装进构建 venv。**Python Wheel 缓存**先用 `pip wheel` 把源码包构建成 wheel（连同传递依赖），再把 wheel 存进 `pkgcache/python-wheels`，后续安装直接 restore 出 wheelhouse，跑完全离线的 `pip install --no-index --find-links`——命中时不打 PyPI，也不需要在离线环境里现场构建源码包。

## 目录结构

```text
python-wheels/<平台范围>/<Name>/<Version>/<wheel 文件>
```

- `<平台范围>` = `py<minor>-<GOOS>-<GOARCH>`，如 `py310-linux-amd64`。按 Python 小版本和 OS/架构隔离，不跨平台串台。
- `<Name>` / `<Version>` 来自 spec。

```text
pkgcache/python-wheels/py310-linux-amd64/
    ├── MarkupSafe/
    │   ├── 2.1.0/MarkupSafe-2.1.0-cp310-cp310-manylinux_2_17_x86_64.whl
    │   └── 2.1.5/MarkupSafe-2.1.5-cp310-cp310-manylinux_2_17_x86_64.whl
    └── Mako/1.2.0/
        ├── Mako-1.2.0-py3-none-any.whl
        └── ...                            # 传递依赖
```

多版本以兄弟目录共存。每个 wheel 用 SHA-256 校验：fs 放 `<wheel>.sha256` sidecar；minio 存对象元数据 `x-amz-meta-sha256`。

## 快速开始

```toml
[pkgcache]
	readonly = false             # 写入 wheel 必须

[pkgcache.fs]
	dir = "/home/test/pkgcache"
```

```toml
# ports/m/mesa/24.0.0/port.toml
[package]
    build_tools = ["python3:mako@1.3.10", "python3:packaging@24.2", "python3:MarkupSafe@2.1.0"]
```

```bash
celer install mesa@24.0.0
```

- **首次**：`pip wheel` 打 PyPI 并把源码包构建成 wheel，存进 `python-wheels/...`。
- **删 venv 重装**：无 PyPI 请求，离线 restore 后安装。旧缓存里只有源码包时，在线环境会自动重新构建 wheel 并回写缓存。
- **换工作区共享同一 `pkgcache`**：同样不打 PyPI，跨机器复用。
