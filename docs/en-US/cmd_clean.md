# Clean

Remove build cache and clean the source repository.

## Command Syntax

```shell
celer clean <name@version|project>... [flags]
```

## Important Behavior

- Arguments are packages or projects; without arguments use `-a` to clean everything.

## Command Options

| Option | Description |
| --- | --- |
| `-r, --recursive` | clean dependencies recursively |
| `-d, --dev` | clean dev build cache |
| `-a, --all` | clean all packages |

## Common Examples

```shell
celer clean x264@stable
celer clean my_first_project
celer clean x264@stable -d
celer clean automake@1.18 -r
celer clean --all
```
