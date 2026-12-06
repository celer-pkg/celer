# Reverse

List the ports that depend on a package (reverse dependencies).

## Command Syntax

```shell
celer reverse <name@version> [flags]
```

## Important Behavior

- Useful for impact analysis; `-d` also checks dev dependencies.

## Command Options

| Option | Description |
| --- | --- |
| `-d, --dev` | include dev dependencies |

## Common Examples

```shell
celer reverse nasm@2.16.03
celer reverse nasm@2.16.03 --dev
```
