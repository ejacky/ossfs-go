# 移植笔记

记录 C++ ossfs 1.91.x 到 Go 的模块映射、关键语义与实现决策。C++ 源码只读引用（`git -C E:\my\ossfs show main-v1:<path>`），不在 C++ 仓库里建 worktree。

## 模块映射

| C++（main-v1） | Go | 备注 |
|---|---|---|
| `src/s3fs.cpp` 回调表 + `my_fuse_opt_proc` | `internal/fusefs` + `internal/options` | 30 个回调；852 行 if-链改为 `set()` 分发 |
| `src/metaheader.cpp` | `internal/meta` | 头部名、默认值、时间解析逐条对齐 |
| `src/types.h` xattr 注释 | `internal/meta/xattr` | 浏览器式 JSON+base64，再做 URL encode |
| `src/cache.cpp` | `internal/statcache` | `isfake`/`notruncate`/`noobjcache` 三标志保留 |
| `src/fdcache_page.cpp` | `internal/pagecache` | 有序区间 + loaded/modified，先写表驱动单测 |
| `src/curl.cpp` + `curl_multi` | `internal/store/oss.go` | 签名/multipart/重试交给 Aliyun SDK |
| `src/s3fs_cred.cpp` | `internal/cred` | passwd 文件 + 环境变量；dlopen 插件放弃 |
| `src/s3objlist.cpp` | `internal/vfs` Readdir | 用 `ListObjectsV2` 的 delimiter 语义 |
| `src/direct_reader.cpp` | 待建 `internal/directread` | goroutine + `sync.Pool` |
| `src/mvnode.cpp` | 待建（写路径） | 目录递归改名 |

## 已确认的关键语义（从 C++ 代码读出）

### 元数据头

- 键：`x-oss-meta-{mode,uid,gid,mtime,ctime,atime,symlink-target,xattr}`；
  兼容 `permissions`（s3sync）、`goog-reserved-posix-*`（GCS）。
- 时间是 Unix 秒，可能带小数：小数部分按纳秒截断（`cvt_string_to_time`）。
- 缺头默认：目录（键尾 `/`）0750，文件 0640；uid/gid 取挂载进程。
- 目录判定：`Content-Type` 为 `application/x-directory` / `httpd/unix-directory`，或 `binary/octet-stream` 且键尾 `/`。
- 符号链接：`x-oss-meta-symlink-target`，类型位 `S_IFLNK`。
- xattr：`urlencode({"name":"base64(value)",...})`。

### 属性缓存（`cache.cpp`）

- 两种过期：绝对 TTL 与"相对上次访问"（`stat_cache_interval_expire`）。
- `isfake`：来自 readdir 列表的 stat，调用方需知道它不是 HEAD 结果。
- `notruncate`：rename 期间保护条目不被淘汰。
- 命中路径时先试 `path/`（目录形式），再试 `path`（`overcheck`）。

### 页缓存（`fdcache_page.cpp`）

- 页面状态四位组合：loaded / modified（modified 蕴含 loaded）。
- 区间必须连续、无空洞地覆盖 `[0, size)`，插入时切分并合并同状态邻居。
- 有洞文件整传前必须补齐（`Load(0,0)`），否则对象会被截断。

### 默认值（`s3fs.cpp` / `curl.cpp`）

`multipart_threshold=25MiB`、`singlepart_copy_limit=512MiB`、`max_parallel_cnt=5`、
`max_multireq=20`、`retries=5`、`connect_timeout=300s`、`readwrite_timeout=60s`、
`stat_cache_expire=120s`、`stat_cache_size=10000`。

## 设计决策

| 议题 | 决策 | 理由 |
|---|---|---|
| FUSE 层 | `fuse.RawFileSystem` + inode↔path 表 | 保留 v1 的路径语义，改动面最小 |
| 写失败处理 | 保留缓存并标脏，重试 | 不复制 v1 "失败删缓存" 的静默丢数据风险 |
| 后端抽象 | `store.Store` 接口 + oss/mem 两实现 | 单测无需网络；后续可加 S3 兼容实现跑 105 个 shell 测试 |
| 凭据插件 | 放弃 dlopen | 避免 cgo |
| 许可证 | GPL-2.0 | 衍生自 GPL-2.0 的 ossfs 1.x |

## 开发工作流

1. Windows 侧编辑；`scripts/wsl.ps1 build|test|integration` 在 WSL2 执行。
2. 单测不依赖网络：`memStore` 覆盖 store/vfs 逻辑；`internal/fusefs/mount_test.go` 在 `/dev/fuse` 上做真实挂载。
3. 后续接 105 个 shell 测试时：复制 `test/` 到 `test/v1-suite/`，把 `OSSFS=../src/ossfs` 改成 `${OSSFS:-...}`，追加 `-o meta_prefix=x-amz-meta-`，后端用 MinIO（`scripts/minio-up.sh`）。

## 里程碑

| 阶段 | 内容 | 验收 |
|---|---|---|
| Increment 1（已完成） | 选项/凭据/meta/statcache/PageList/store + 只读 FUSE | 单测全绿 + 真实挂载读写文件 |
| Increment 2 | 写路径、multipart、rename、mkdir/unlink、chmod 系列 | 105 个 shell 测试通过 ~80 |
| Increment 3 | 磁盘缓存、直读、xattr/symlink 写、STS、限速、信号 | 通过 ~95+ |
