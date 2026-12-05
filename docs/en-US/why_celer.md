# Why Choose Celer?

> *Celer is a C/C++ package manager for engineering delivery. It does not replace your build system — it manages what surrounds it: dependency versions, platforms, toolchains, caches, and the handoff to teammates and CI.*

## 🎯 Four design choices

### 1. A port is a TOML file

A library is described with `port.toml`: url, ref, build system, options, patches, dependencies.

```toml
[package]
  url = "https://github.com/google/glog.git"
  ref = "v0.6.0"

[[build_configs]]
  build_system = "cmake"
  dependencies = ["gflags@2.2.2"]
  options = ["-DBUILD_TESTING=OFF"]
```

No recipe code and no build DSL to learn. The project keeps using its own CMake, Meson or Makefiles; Celer drives the configure, build and install steps. Adding or changing a library is a config edit, not a programming task.

See [Port configuration](./base_practice_port.md) for the full schema.

### 2. Platform × project × build type isolation

Everything installed lives under a path that already carries the three dimensions:

```text
installed/
  x86_64-linux-ubuntu-22.04-gcc-11.5.0/
    project_a/release/...
    project_a/debug/...
  aarch64-linux-ubuntu-22.04-gcc-11.5.0/
    project_a/release/...
```

Switch with:

```bash
celer configure --project=project_a
celer configure --platform=aarch64-linux-ubuntu-22.04-gcc-11.5.0
```

No profiles and no naming conventions: two targets coexist on one machine without leaking into each other.

See [Platform configuration](./base_practice_platform.md).

### 3. Reproducible by construction: meta → hash

Every build records `meta`, a text description of **everything that can change the result**. `sha256(meta)` is the cache key:

| Factor | Included |
| --- | --- |
| `port.toml` content | url, ref, checksum, patches, options, envs, dependencies |
| Transitive dependencies | expanded recursively — a change at any depth changes the hash |
| Exact commit | resolved from git, not the ref name |
| Platform toolchain | compiler, sysroot, flags |
| Build type | release / debug / relwithdebinfo |
| Build tool versions | cmake, ninja, ... |

Any change means a new hash and a cache miss — no manual declaration and no false hits.

On restore, Celer also verifies that `sha256(meta file)` equals the build hash, so a tampered or corrupted cache is rejected instead of silently used.

### 4. Delivery is one command

```bash
celer deploy                        # build and install everything the project needs
celer deploy --snapshot=env.json    # export the exact environment for replay
celer deploy --export-dag=dag.json  # export the build schedule for distributed builds
```

`--snapshot` records the ports and revisions, so the same environment can be replayed on another machine.

`--export-dag` is for **distributed builds**: the schedule names one job per port and carries the dependency edges between them. A CI system (a Jenkins template is included) turns those nodes into parallel jobs. Each worker runs `celer install --apply-dag=dag.json <name@version>` for its node, and a final `celer deploy --apply-dag=dag.json` collects every node's artifact from pkgcache. One build, many machines.

## 🧱 Multi-level cache

| Level | What it stores |
| --- | --- |
| Build tools | cmake, ninja, git, msys2 — downloaded and cached automatically |
| Source repos | clones of GitHub and other remotes, shared on the LAN |
| Artifacts (pkgcache) | meta-hash keyed packages, shared through a filesystem (FS) or MinIO backend |
| Dev artifacts (devcache) | devDep/hostDep builds in `~/celer/<host>-dev`, reused across workspaces |

See [PkgCache](./base_practice_pkgcache.md).

## 🎯 Who Celer is for

- Teams that integrate third-party and in-house libraries every week
- Products that ship to several platforms and sub-projects
- CI that must rebuild the same result, not "works on my machine"

[Get Started →](./quick_start.md) | [Back to README →](../../README.md)
