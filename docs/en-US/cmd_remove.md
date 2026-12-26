# Remove

Uninstall packages, optionally with dependencies, build cache and cached package files, or remove packages no longer needed by the current project.

## Command Syntax

```shell
celer remove <name@version>... [flags]
celer remove --autoremove [flags]
```

## Important Behavior

- Multiple packages can be passed at once.
- With `--autoremove`, packages required by `ports`, `dev_dependencies`, and their dependencies are kept.
- `--autoremove` also checks cached packages; use `--purge` to remove them.
- `--recursive` and `--dev` cannot be combined with `--autoremove`.

## Command Options

| Option | Description |
| --- | --- |
| `-r, --recursive` | remove dependencies recursively |
| `-p, --purge` | remove cached package files |
| `-c, --build-cache` | remove build cache |
| `-d, --dev` | remove from dev dependencies |
| `-a, --autoremove` | remove packages not needed by the current project |

## Common Examples

```shell
celer remove boost@1.87.0
celer remove boost@1.87.0 -r
celer remove boost@1.87.0 -p -c
celer remove --autoremove
celer remove --autoremove -p -c
```
