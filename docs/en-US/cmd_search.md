# Search

Search ports by name/version in the ports repository, with `*` wildcards.

## Command Syntax

```shell
celer search <pattern>
```

## Important Behavior

- `zlib@1.3.1` exact, `zlib*` prefix, `*@1.3.1` version, `*lib*` contains.
- Quote wildcards to keep the shell from expanding them.

## Command Options

None.

## Common Examples

```shell
celer search zlib@1.3.1
celer search 'zlib*'
celer search '*@1.3.1'
celer search '*ffmpeg*'
```
