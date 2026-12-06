# PkgCache: Shared Cache (fs / MinIO)

PkgCache stores build artifacts, source repos, and downloaded files. Pick **one** backend:

- **fs**: a local directory, or an NFS / SMB mount
- **minio**: S3-compatible object storage

- [Cache Build Artifacts](best_practice_pkgcache_artifacts.md)
- [Cache Source Repositories](best_practice_pkgcache_repos.md)
- [Cache Downloaded Files](best_practice_pkgcache_downloads.md)
- [Cache Python Wheels](best_practice_pkgcache_python_wheels.md)

## fs

`dir` must already exist.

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

Set `host` to the S3 API port (usually `:9000`), not the console port. The bucket is always `celer-cache`; Celer creates it if missing.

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

Change one field and leave the rest:

```bash
celer configure --pkgcache-minio-secret-key=new-key
```

## Preparing the MinIO Side (Recommended, Not Required)

The `access_key` configured above must already exist in MinIO. How you create it
is up to you — the MinIO Console, your own IaC (Terraform / Ansible), or the
script shipped here. **This section is a recommendation, not a requirement:**

- Recommended: restrict that credential with `celer-minio-policy.json` (read,
  upload and overwrite allowed; delete limited to the `artifacts-*/` prefix). The
  file can be imported through the Console or loaded with `mc admin policy create`;
  the script is not required.
- Do not enable object locking (versioning) on `celer-cache`; Celer creates the
  bucket without it and the policy denies changing versioning.
- Celer does not delete objects by default. Only when `pkgcache.keep_artifact_count`
  is set does pruning remove old artifacts under `artifacts-*/`; `repos/` and
  `downloads/` are never touched.

If you would rather not do this by hand, the script in this repository does it in
one go:

```text
deploy/minio/
├── celer-minio-access.sh      # one-shot setup (run by an administrator, needs mc)
├── celer-minio-policy.json    # the append-only policy, single source of truth
└── README.md                  # usage, verification, admin deletion
```

```bash
cd deploy/minio
./celer-minio-access.sh --host=http://minio.example.com:9000 \
                        --admin-user=<root-user> --admin-password=<password>
```

The script does three things (idempotent, safe to re-run):

1. creates the bucket `celer-cache` (a plain bucket, no object lock)
2. writes `celer-minio-policy.json` as the policy `celer-append-only` (read, upload and overwrite allowed; delete limited to `artifacts-*/`)
3. creates the credential `celer-pkgcache` with that policy attached, then prints the matching `celer configure` command

Run the printed command once:

```bash
celer configure --pkgcache-minio-host=http://minio.example.com:9000 \
                --pkgcache-minio-access-key=celer-pkgcache \
                --pkgcache-minio-secret-key=<secret printed by the script>
```

Notes:

- The script needs MinIO **administrator** credentials, used only to create the bucket, policy and credential. They are never written to `celer.toml` and never echoed.
- The credential is a plain MinIO user (Console: *Identity → Users → celer-pkgcache*), not a service account.
- It can read, upload and overwrite. Deletion is **scoped to `artifacts-*/`** so celer can prune expired artifacts, and cannot touch `repos/`, `downloads/` or `clients/`; deleting anything else stays a manual administrator action.
- More details (`--rotate`, verification, admin deletion): [`deploy/minio/README.md`](../../deploy/minio/README.md).

## Options

Writing is on by default. A backend must be configured before it can be changed; `readonly = true` turns the node into a pure reader.

```bash
celer configure --pkgcache-readonly=true
```

| Field | Description |
|------|-------------|
| `pkgcache.readonly` | Only controls *writing*: `true` keeps the cache read-only |
| `pkgcache.keep_artifact_count` | Newest N source versions kept per port; older artifacts of a kept version are pruned too. Unset disables pruning. |
| `pkgcache.fs.dir` | Cache root. Must already exist. |
| `pkgcache.minio.host` / `access_key` / `secret_key` | S3 endpoint and credentials |

## Layout

fs writes under `dir`. minio writes into bucket `celer-cache`. Prefixes match except for the client directory:

```text
artifacts-v0.2.x/   # artifacts, shared by Celer v0.2.x patch releases
repos/              # source repos
downloads/          # downloaded files
python-wheels/      # pip wheels for build_tools python libraries
```

Client binaries live under `clients/` in both backends.
