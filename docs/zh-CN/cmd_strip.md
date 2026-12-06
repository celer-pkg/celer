# Strip

生成运行时目录，去掉构建期内容。

## 命令语法

```shell
celer strip
```

## 重要行为

- 输出到 `stripped/<platform>/<project>/<buildType>/`。
- 保留剥离符号后的可执行文件、共享库、脚本和配置；去掉头文件、静态库、CMake/pkg-config 文件、PDB。
- 平台配置需提供 `toolchain.strip`（GNU strip，Windows 上可用 llvm-strip）。

## 命令选项

无。

## 常用示例

```shell
celer strip
```
