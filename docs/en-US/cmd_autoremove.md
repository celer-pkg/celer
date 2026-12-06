# Autoremove

Remove installed and cached packages the current project does not need.

## Command Syntax

```shell
celer autoremove [flags]
```

## Important Behavior

- Keep `ports` in `project.toml` with their dependency tree; keep `dev_dependencies` with their host dependencies.
- Runtime scope is the current `platform` / `project` / `build_type`; dev packages use `<host>-dev`; other projects are untouched.
- Detection merges `installed/infos/traces/...` with `packages/...`; cached packages are included, so `--purge` still cleans leftovers after a trace is removed.
- If the port no longer exists, the whole `buildtrees/<name@version>` is removed.

## Command Options

| Option | Description |
| --- | --- |
| `-p, --purge` | also remove cached packages (dev included) |
| `-c, --build-cache` | also remove build dir and logs |

## Common Examples

```shell
celer autoremove
celer autoremove -p
celer autoremove -c
celer autoremove -p -c
```
