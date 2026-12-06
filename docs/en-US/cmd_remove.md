# Remove

Uninstall packages, optionally with dependencies, build cache and cached package files.

## Command Syntax

```shell
celer remove <name@version>... [flags]
```

## Important Behavior

- Multiple packages can be passed at once.

## Command Options

| Option | Description |
| --- | --- |
| `-r, --recursive` | remove dependencies recursively |
| `-p, --purge` | remove cached package files |
| `-c, --build-cache` | remove build cache |
| `-d, --dev` | remove from dev dependencies |

## Common Examples

```shell
celer remove boost@1.87.0
celer remove boost@1.87.0 -r
celer remove boost@1.87.0 -p -c
celer remove boost@1.87.0 -d
```
