# Tree

Print the dependency tree of a package or project, checking circular dependencies and version conflicts.

## Command Syntax

```shell
celer tree <target> [flags]
```

## Important Behavior

- `<target>` is either `name@version` or a project name.

## Command Options

| Option | Description |
| --- | --- |
| `--hide-dev` | hide dev dependencies |

## Common Examples

```shell
celer tree boost@1.87.0
celer tree my_first_project
celer tree opencv@4.11.0 --hide-dev
```
