# Strip

Build a runtime tree without build-time content.

## Command Syntax

```shell
celer strip
```

## Important Behavior

- Output goes to `stripped/<platform>/<project>/<buildType>/`.
- Keeps symbol-stripped executables, shared libraries, scripts and configs; drops headers, static libraries, CMake/pkg-config files and PDBs.
- The platform config needs `toolchain.strip` (GNU strip, or llvm-strip on Windows).

## Command Options

None.

## Common Examples

```shell
celer strip
```
