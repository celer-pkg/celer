# Caching Source Repositories

> **Avoid repeated clones and source downloads with Repo Cache**

## Why Repo Cache?

Artifact cache solves the question of whether an already built library can be reused, while **repo cache** solves whether the **source code itself** can be reused.

One of the core reasons repo cache exists is not just performance, but **unreliable source access**. In some countries or enterprise network environments, access to GitHub, GitLab, or other source hosting services may be restricted. You cannot assume that every developer, every CI machine, or every partner environment has stable external network access, and you especially cannot assume everyone has a working proxy configured.

When a project depends on many git repositories or source archives, repeated clone, download, and extraction steps waste time even if the project still needs to be rebuilt. When external access is restricted, those steps may fail entirely. Celer can package source trees into `pkgcache/repos` and restore them later, instead of hitting the remote repository or downloading the archive again.

**Typical scenarios:**
- **Restricted GitHub access** - Not every team member can reliably reach public source hosting services
- **You cannot require everyone to configure a proxy** - A shared cache lowers the environment barrier
- **Avoid repeated clone and download work** - Especially useful for large repositories or slow networks
- **Speed up CI and local reinstalls** - Faster when recreating source directories
- **Handle temporary upstream outages** - Restore from local cache when the remote source is temporarily unavailable
- **Combine with build artifact cache** - Reuse source first, then decide whether build outputs can also be reused

## Repo Cache vs Artifact Cache

| Capability | Repo Cache | Build Artifact Cache |
|------------|------------|----------------------|
| Cached content | Source code | Installed / built artifacts |
| Active stage | `Clone()` stage | `Install()` stage |
| Problem solved | Avoid repeated clone / download | Avoid repeated configure / build / install |
| Storage path | `pkgcache/repos` | `pkgcache/artifacts-{Major.Minor}.x` |

In simple terms:
- A **repo cache** hit may still lead to a normal build
- An **artifact cache** hit usually means the build step is skipped and Celer goes through the simulated install flow instead

## How It Works

When source code needs to be prepared, Celer follows this flow:

1. Check whether the current source directory already exists and is non-empty
2. If the source directory is already usable, reuse it directly and skip repo cache lookup
3. If the source directory does not exist, a cache backend is configured and the library is defined in `ports/`, try restoring from `pkgcache/repos` first
4. If there is no cache hit, fall back to the normal git clone or archive download/extract flow
5. After the source is ready, if `pkgcache.readonly=false` and the current run is not in offline mode, package that source into repo cache

## Quick Start

### Step 1: Configure `pkgcache`

Configure the cache directory in `celer.toml`:

```toml
[main]
	conf_repo = "https://github.com/celer-pkg/celer-conf.git"
	platform = "x86_64-linux-ubuntu-22.04-gcc-11.5.0"
	project = "project_01"

[pkgcache]
	readonly = false

[pkgcache.fs]
	dir = "/home/test/pkgcache"
```

Notes:
- `dir` must already exist
- Celer writes new source cache entries into `pkgcache/repos` only when `readonly=false`
- `readonly` only gates the write: with `readonly=true`, Celer still restores existing cache entries

### Third-Party Library Caching (Global Policy)

Celer provides an **automatic, project-level caching policy** for third-party libraries. A non-empty `checksum` is not required to cache; filling it lets Celer verify the restored source and pin it to a commit/archive.

## Cache Keys for the Two Source Types

### 1. Git repositories

For git-based sources, the cache key is **`name@version`**.

Example path:

```text
pkgcache/repos/x264/x264@stable.tar.gz
```

This means:
- After the first online clone, Celer packages the source tree into the repo cache under `name@version`
- A later install of the same `name@version` restores that tree and resolves `ref` inside it

> The cache key does not include `ref`: a floating branch or tag hits the cache on later installs, but `ref` is resolved inside the cached tree, which may yield an **old commit**. Write the commit hash into `checksum` to pin the source.

### 2. Source archives

Archive-based sources use the same **`name@version`** key; `checksum` only verifies the restored archive.

Example:

```toml
[package]
	url = "https://example.com/x264-20250101.tar.gz"
	ref = "20250101"
	checksum = "3147391d946bb4b6c68edd901f2add6ac1f31f8c"
```

Example path:

```text
pkgcache/repos/x264/x264@stable.tar.gz
```

These scenarios are similar to git repositories. The real goal is the same: keep source access stable even when the network is restricted.

## Runtime Behavior Details

### When does Celer try to read repo cache?

Celer tries repo cache before clone/download when all of these are true:

- a pkgcache backend is configured
- The current library is defined in `ports/` directory (checked via `shouldCacheRepo()`)
- The current source directory does not exist, or it exists but is empty
- The current package is not a virtual port (`url != "_"`)

### When does Celer write repo cache?

Celer writes the prepared source tree into `pkgcache/repos` when all of these are true:

- a pkgcache backend is configured
- `pkgcache.readonly=false`
- The current library is defined in `ports/` directory (checked via `shouldCacheRepo()`)
- The current run is not in offline mode
- Clone / download / extraction has completed successfully

### Cache Decision Logic

Celer uses a built-in method `shouldCacheRepo()` to determine whether the current library should participate in repo caching. This method checks if the library is defined in the `ports/` directory structure:

```
ports/
  └── <first_letter>/
      └── <library_name>/
          └── <version>/
              └── port.toml
```

For example, `x264@stable` must exist as `ports/x/x264/stable/port.toml` to be eligible for caching. This automatic policy simplifies cache management - you don't need explicit configuration to enable caching for third-party libraries, they are automatically cached if:
1. Defined in `ports/` directory
3. Other conditions are met (cache not read-only, online mode, etc.)

Project-specific overrides defined in `conf/projects/` are **excluded** from repo caching and will always perform fresh clones/downloads to ensure project customizations are respected.

### When will repo cache not hit?

Common cases include:

- the pkgcache.fs dir does not exist
- The current library is a project-specific override defined in `conf/projects/`
- The source directory already exists and is non-empty, so Celer reuses it directly
- Offline mode is enabled

## Directory Layout

Repo cache entries are grouped by port name and named by `name@version` under `pkgcache/repos`:

```text
/home/test/pkgcache/
    └── repos
        ├── x264/
        │   └── x264@stable.tar.gz
        ├── ffmpeg/
        │   └── ffmpeg@6.1.1.tar.xz
        └── opencv/
            └── opencv@4.10.0.tar.gz
```

Breakdown:
- The first level is the fixed `repos` folder
- The second level is the port name, for example `x264`
- The third level is `<name@version>` plus the original extension (`.tar.gz` for git, `.zip` / `.tar.xz` for archives)

## How It Works with Artifact Cache

In a typical install, Celer may work in this order:

1. Try restoring source code from **repo cache**
2. Try restoring built outputs from **artifact cache**
3. If artifact cache misses, continue with a normal build
4. After a successful build, write back repo cache and artifact cache when conditions allow

These two mechanisms do not conflict. They complement each other:
- Repo cache answers "where does the source come from?"
- Artifact cache answers "can the build result be reused directly?"

## Current Notes

- **Repo cache does not contain final install outputs**: A repo cache hit does not mean the build can be skipped
- **An existing source directory has higher priority**: If `buildtrees/.../src` already exists and is non-empty, Celer reuses it instead of restoring repo cache
- **Lock source versions**: the key is `name@version`, so floating branches/tags restore the cached old commit; write `checksum` to pin the source

## Recommended Setup

For projects using both repo cache and build artifact cache, configure in `celer.toml`:

```toml
[pkgcache]
	readonly = false               # true makes this node read-only

[pkgcache.fs]
	dir = "/path/to/shared/cache"  # Local or network-mounted directory
```

**Best practices:**
- In teams with restricted network access, place `pkgcache.fs.dir` on a LAN-shared directory
- Provide accurate `checksum` values (git commit hash or sha256) for third-party libraries in `ports/`
- Keep the cache writable (`readonly = false`) so reusable build outputs keep being shared

This reduces both:
- Source acquisition time
- Repeated build time
