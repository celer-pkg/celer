# Deploy

Build and install every package the current project defines.

## Command Syntax

```shell
celer deploy [flags]
```

## Important Behavior

- `--export-dag` exports the build schedule without deploying; `--apply-dag` collects its nodes from pkgcache.
- `--dryrun` downloads sources and build tools only; nothing is compiled.

## Command Options

| Option | Description |
| --- | --- |
| `-f, --force` | ignore installed packages and redeploy |
| `--snapshot=<dir>` | export a reproducible snapshot after deploying |
| `--strip` | also build the stripped runtime tree |
| `--export-dag=<file>` | export the build schedule only |
| `--apply-dag=<file>` | collect and install nodes from a schedule |
| `--dryrun` | download only, no compile |

## Common Examples

```shell
celer deploy
celer deploy --force
celer deploy --snapshot=snapshots/2026-02-21
celer deploy --export-dag=dag.json
celer deploy --apply-dag=dag.json
```
