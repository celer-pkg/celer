# PkgCache：共享缓存（fs / MinIO）

PkgCache 缓存构建产物、源码仓库和下载文件。后端只能选一个：

- **fs**：本地目录，或 NFS / SMB 挂载
- **minio**：S3 兼容对象存储

- [缓存构建产物](best_practice_pkgcache_artifacts.md)
- [缓存源码仓库](best_practice_pkgcache_repos.md)
- [缓存下载文件](best_practice_pkgcache_downloads.md)
- [缓存 Python Wheel](best_practice_pkgcache_python_wheels.md)

## fs

`dir` 必须已存在。

```toml
[pkgcache]
  readonly = false

[pkgcache.fs]
  dir = "/home/test/pkgcache"
```

```bash
celer configure --pkgcache-fs-dir=/home/test/pkgcache
```

## minio

`host` 填 S3 API 端口（一般是 `:9000`），不要填控制台端口。bucket 固定为 `celer-cache`，没有就自动建。

```toml
[pkgcache.minio]
  host = "http://minio.example.com:9000"
  access_key = "xxx"
  secret_key = "yyy"
```

```bash
celer configure --pkgcache-minio-host=http://minio.example.com:9000 \
                --pkgcache-minio-access-key=xxx \
                --pkgcache-minio-secret-key=yyy
```

只改一项也可以，其余不动：

```bash
celer configure --pkgcache-minio-secret-key=new-key
```

## MinIO 服务端准备（推荐，非强制）

上面填的 `access_key` 需要先在 MinIO 侧存在。怎么创建由你决定——MinIO Console、你自己的 IaC（Terraform / Ansible），或者用下面附带脚本，**本节只是推荐做法**：

- 建议按 `celer-minio-policy.json` 限制该凭证的权限：读/传/覆盖允许，删除仅限 `artifacts-*/` 前缀。策略文件可以直接用 Console 导入，或用 `mc admin policy create` 加载，不一定要跑脚本。
- bucket `celer-cache` 不需要开启对象锁（celer 以非锁定模式创建）；策略也拒绝修改版本控制。
- celer 默认不删除对象；只有显式配置 `pkgcache.keep_artifact_count` 时，prune 才会删除 `artifacts-*/` 下的旧制品，不会动 `repos/`、`downloads/`。

不想手写这些的话，仓库里的脚本可以一次搞定：

```text
deploy/minio/
├── celer-minio-access.sh      # 一次性初始化脚本（管理员执行，需要 mc）
├── celer-minio-policy.json    # append-only 策略，唯一来源
└── README.md                  # 用法、验证与管理员删除说明
```

```bash
cd deploy/minio
./celer-minio-access.sh --host=http://minio.example.com:9000 \
                        --admin-user=<root 账号> --admin-password=<密码>
```

脚本会做三件事（幂等，可重复执行）：

1. 创建 bucket `celer-cache`（普通 bucket，不启用对象锁）
2. 把 `celer-minio-policy.json` 写入为策略 `celer-append-only`（读/传/覆盖允许，删除仅限 `artifacts-*/`）
3. 创建凭证 `celer-pkgcache` 并挂上该策略，最后打印对应的 `celer configure` 命令

把打印出来的命令执行一次即可：

```bash
celer configure --pkgcache-minio-host=http://minio.example.com:9000 \
                --pkgcache-minio-access-key=celer-pkgcache \
                --pkgcache-minio-secret-key=<脚本打印的 secret>
```

几点说明：

- 脚本需要 MinIO **管理员**凭证，只用于建桶/策略/凭证；不会写进 `celer.toml`，也不会回显。
- 这个凭证是一个普通 MinIO 用户（Console 里在 *Identity → Users → celer-pkgcache*），不是 service account。
- 它能读、能传、能覆盖；删除**仅限 `artifacts-*/` 前缀**，用于清理过期制品，删不到 `repos/`、`downloads/`、`clients/`。其他对象的删除仍需管理员手动执行。
- 更多细节（`--rotate` 轮换、验证步骤、管理员删除）见 [`deploy/minio/README.md`](../../deploy/minio/README.md)。

## 选项

默认就是可写；改之前必须先配好 fs 或 minio。`readonly = true` 会把节点变成纯读取方。

```bash
celer configure --pkgcache-readonly=true
```

| 字段 | 说明 |
|------|------|
| `pkgcache.readonly` | **只管写入**：`true` 时为只读缓存 |
| `pkgcache.keep_artifact_count` | 每个 port 保留最新 N 个源码版本的制品，同版本的旧制品一并清理；不配置则不清理 |
| `pkgcache.fs.dir` | 缓存根目录，必须已存在 |
| `pkgcache.minio.host` / `access_key` / `secret_key` | S3 地址和凭证 |

## 布局

fs 写在 `dir` 下；minio 写在 bucket `celer-cache` 里。除客户端目录外前缀一致：

```text
artifacts-v0.2.x/   # 构建产物（v0.2.x 补丁版本共享）
repos/              # 源码仓库
downloads/          # 下载文件
python-wheels/      # build_tools python 库的 pip wheel
```

客户端可执行文件统一放在 `clients/` 下。
