# Create

Scaffold a platform, project or port configuration.

> Creating a port? See the [Port Contribution Guide](./best_practice_contributing_ports.md) for source types, build configs, patches, and dependencies.

## Command Syntax

```shell
celer create --platform=<name> | --project=<name> | --port=<name@version>
```

## Important Behavior

- The three options are mutually exclusive; exactly one is required.

## Command Options

| Option | Description |
| --- | --- |
| `--platform` | create a platform config |
| `--project` | create a project config |
| `--port` | create a port, `name@version` |

## Common Examples

```shell
celer create --platform windows-x86_64-msvc
celer create --project my_first_project
celer create --port opencv@4.8.0
```
