# Update

Update the conf repo, the ports repo, or third-party source repositories.

## Command Syntax

```shell
celer update [<name@version>...] [flags]
```

## Important Behavior

- Without package names it updates repos; with package names it updates those ports' sources.

## Command Options

| Option | Description |
| --- | --- |
| `-c, --conf-repo` | update the conf repo |
| `-p, --ports-repo` | update the ports repo |
| `-r, --recursive` | update dependencies recursively |
| `-f, --force` | force update, overwriting local changes |

## Common Examples

```shell
celer update --conf-repo
celer update --ports-repo
celer update zlib@1.3.1
celer update --recursive ffmpeg@3.4.13
celer update --force boost@1.82.0
```
