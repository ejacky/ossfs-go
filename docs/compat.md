# 兼容性矩阵

对照 ossfs 1.91.12 的选项与行为。状态说明：✅ 已实现、🟡 接受但忽略、❌ 未实现（会告警或返回错误）。

## 命令行

| 选项 | 状态 | 说明 |
|---|---|---|
| `<bucket>[:/prefix] <mountpoint>` | ✅ | 与 v1 相同的定位参数 |
| `-o url=` | ✅ | 缺省补 `https://` |
| `-o passwd_file=` | ✅ | 权限校验 600/640 |
| `-o sigv2` / `-o sigv4` | ✅ | V4 需 `-o region=` |
| `-o region=` | ✅ | 仅 V4 使用 |
| `-o use_cache=` | 🟡 | 解析并保存，磁盘缓存尚未实现 |
| `-o use_xattr=1` | 🟡 | 解析；xattr 读已支持，写待 Increment 3 |
| `-o enable_unsigned_payload` | 🟡 | 解析；SDK 侧尚未接入 |
| `-o stat_cache_expire=` | ✅ | `-1` 关闭过期 |
| `-o stat_cache_interval_expire` | ✅ | 相对上次访问的过期 |
| `-o stat_cache_size=` | ✅ | 超出按命中数淘汰，`notruncate` 条目受保护 |
| `-o readdir_optimize` | ❌ | 读取目录时仍逐项走 head（在 Increment 2 优化） |
| `-o dbglevel=` | ✅ | error/warn/info/dbg |
| `-o no_time_stamp_msg` | ✅ | |
| `-o retries=` | 🟡 | 解析；SDK 内建重试，尚未接入计数 |
| `-o connect_timeout=` / `-o readwrite_timeout=` | ✅ | 传给 SDK |
| `-o max_parallel_count=` / `-o max_multireq=` | 🟡 | 解析；multipart 并发在 Increment 2 使用 |
| `-o multipart_size=` / `-o multipart_threshold=` | 🟡 | 解析；写路径待实现 |
| `-o uid=` / `-o gid=` / `-o umask=` | 🟡 | 解析；挂载覆盖语义待写路径实现 |
| `allow_other` / `nonempty` / `kernel_cache` / `auto_cache` / `default_permissions` / `direct_io` | ✅ | 透传给 go-fuse |
| `-f` | ✅ | 前台运行 |
| `-d` | ✅ | 前台 + go-fuse debug |
| `-o store=mem` | ✅ | **非 ossfs 选项**，内存后端，用于测试与演示 |
| `-o meta_prefix=` | ✅ | **非 ossfs 选项**，默认 `x-oss-meta-`；S3 模拟器用 `x-amz-meta-` |

未知 `-o` 选项会被忽略（与 ossfs 对 FUSE 透传选项的宽容行为一致），不中断挂载。

## 语义

| 能力 | 状态 | 说明 |
|---|---|---|
| getattr / readdir / read / open / release / statfs / access / readlink | ✅ | 只读路径 |
| 目录伪对象、前缀目录 | ✅ | 与 v1 一致：尾 `/` + Content-Type 判定 |
| 元数据头 | ✅ | mode/uid/gid/mtime/ctime/atime/xattr/symlink-target |
| 缺头默认值 | ✅ | 文件 0640、目录 0750、uid/gid 取进程 |
| 负缓存 / 伪 stat | ✅ | `isfake` 由 readdir 写入 |
| 写（create/write/flush/truncate） | ❌ | 返回 `EROFS` |
| rename / unlink / mkdir / rmdir | ❌ | 返回 `EROFS` |
| chmod/chown/utimens | ❌ | 依赖写路径（copy 自身改元数据） |
| multipart 上传 / 拷贝 | ❌ | Increment 2 |
| 磁盘页缓存 / 直读预取 | ❌ | Increment 3 |
| STS / RAM 角色刷新 | ❌ | 目前只支持静态 AK 或环境变量 |
| hardlink | ❌ | OSS 无对应语义，v1 也返回 `ENOTSUP` |

## 与 v1 的行为差异（有意为之）

1. **inode 语义**：go-fuse 使用 FUSE 3 协议（inode），通过 `nodeid ↔ path` 表恢复路径语义。rename 后需要同时重写表（写路径落地时实现）。
2. **写失败不删缓存**：v1 在 flush 失败时删除缓存文件；本实现计划保留缓存并标脏，避免网络抖动导致静默数据丢失。
3. **不实现 dlopen 版外部凭据插件**：改为 Go 接口，避免 cgo。
