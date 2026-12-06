# Install

Install packages and their dependencies.

## Command Syntax

```shell
celer install <name@version>... [flags]
```

## Important Behavior

- `-r` and `--clean-source` only apply together with `--force`.
- `--prefer` limits installation to one source.

## Command Options

| Option | Description |
| --- | --- |
| `-d, --dev` | install as a dev dependency |
| `-f, --force` | uninstall before installing |
| `-r, --recursive` | with `--force`, reinstall dependencies recursively |
| `--clean-source` | with `--force`, reset the source repo |
| `--prefer=<src>` | install only from `source` / `package` / `pkgcache` / `devcache` |
| `-j, --jobs=<n>` | number of parallel jobs |
| `-v, --verbose` | verbose output |
| `--export-dag=<file>` | export the build schedule of the package |
| `--apply-dag=<file>` | install the package from a schedule |

## Common Examples

```shell
celer install glog@0.6.0
celer install -d cmake@3.30.0
celer install --prefer=pkgcache opencv@4.8.0
celer install --force -r boost@1.87.0
```
