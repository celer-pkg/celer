# Deploy Snapshot

`celer deploy --snapshot=<dir>` exports a reproducible snapshot after a successful deploy.

## Command Syntax

```shell
celer deploy --snapshot=<dir> [flags]
```

## Important Behavior

- Exports only after a successful deploy; the target directory is cleared first.
- Ports get pinned checksums: git uses the local commit, archives use `sha256`; private repos can pin `package.checksum`.
- Contents: `ports/`, `conf/` (without `.git`), `celer.toml`, `toolchain_file.cmake`, `snapshot.md`, and the current celer binary.

## Command Options

| Option | Description |
| --- | --- |
| `--snapshot=<dir>` | snapshot output directory |
| `-f, --force` | ignore installed packages and redeploy |

## Common Examples

```shell
celer deploy --snapshot=snapshots/2026-02-21
celer deploy --force --snapshot=snapshots/rebuild
```
