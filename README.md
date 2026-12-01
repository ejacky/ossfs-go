# ossfs-go

`ossfs-go` 是 [aliyun/ossfs](https://github.com/aliyun/ossfs) **1.91.x（main-v1 分支）** 的 Go 移植版：把阿里云 OSS bucket 挂载成本地文件系统，行为对齐 C++ 版 ossfs。

- 源码位置：`E:\my\ossfs-go`（与 C++ 版 `E:\my\ossfs` 同级）
- 许可：**GPL-2.0**（衍生自 GPL-2.0 的 ossfs 1.x，见 `COPYING`）
- 目标平台：Linux（开发在 Windows + WSL2）

## 当前状态

**Increment 1（读写路径分层骨架）已完成**：

| 能力 | 状态 |
|---|---|
| `-o` 选项解析（ossfs 1.x 命令行兼容） | ✅ |
| `passwd-ossfs` / 环境变量凭据 | ✅ |
| 对象头元数据编解码（`x-oss-meta-*`） | ✅ |
| 属性缓存（TTL / 间隔过期 / 负缓存 / 伪 stat） | ✅ |
| 脏页区间表 `PageList` | ✅ |
| OSS 后端（Aliyun SDK，V1/V4 签名） | ✅ |
| 内存后端（`-o store=mem`，测试/演示） | ✅ |
| FUSE 只读：lookup/getattr/readdir/read/open/release/statfs/access/readlink | ✅ |
| 写路径（create/write/flush/truncate/rename/xattr） | ⏳ 下一增量 |
| 磁盘页缓存、直读、STS 刷新 | ⏳ 后续 |

写操作目前返回 `EROFS`，挂载点是只读的。

## 构建与测试

需要 Go 1.25+ 与 Linux（FUSE）。Windows 上通过 WSL2：

```bash
# 在 WSL 里
cd /mnt/e/my/ossfs-go
export GOMODCACHE=/mnt/d/go/pkg/mod   # 复用 Windows 的模块缓存
go build ./...
go test ./internal/...                # 单元测试
go test ./internal/fusefs -run TestMountReadOnly -v   # 真实挂载（需要 /dev/fuse）
```

或使用脚本：

```powershell
# Windows
.\scripts\wsl.ps1 test
```

### 演示挂载（无云后端）

```bash
sudo mkdir -p /mnt/demo
./ossfs-go demo /mnt/demo -o store=mem -f &
ls /mnt/demo
fusermount -u /mnt/demo
```

### 挂载真实 bucket

```bash
export OSS_ACCESS_KEY_ID=...
export OSS_ACCESS_KEY_SECRET=...
./ossfs-go my-bucket /mnt/oss \
  -o url=https://oss-cn-hangzhou.aliyuncs.com \
  -o region=cn-hangzhou -o sigv4 -f
```

也支持 ossfs 的 `passwd-ossfs`：

```bash
echo "my-bucket:AK:SK" > ~/.passwd-ossfs && chmod 600 ~/.passwd-ossfs
./ossfs-go my-bucket /mnt/oss -o url=... -o region=... -f
```

## 目录结构

```
cmd/ossfs-go/        命令行入口
internal/options/    -o 解析与默认值
internal/cred/       passwd-ossfs / 环境变量凭据
internal/meta/       x-oss-meta-* 编解码、stat 转换
internal/store/      对象后端接口 + ossStore + memStore
internal/statcache/  属性缓存
internal/pagecache/  PageList（脏页区间）
internal/vfs/        路径级操作（stat/readdir/open/read）
internal/fusefs/     go-fuse RawFileSystem 适配 + inode 表
docs/                兼容性矩阵与移植笔记
scripts/             WSL / MinIO 辅助脚本
```

## 与 C++ 版的差异（已决定）

| 议题 | C++ ossfs 1.x | ossfs-go |
|---|---|---|
| FUSE | libfuse2 高层（路径） | go-fuse/v2 低层（inode + 路径表） |
| 并发 | pthread + 线程池 | goroutine + mutex/errgroup |
| HTTP | libcurl + 手写 V1/V4 签名 | Aliyun Go SDK |
| 构建 | autotools | go build |
| 外部 credlib | dlopen 插件 | 不支持（改为 Go 接口） |

## 路线图

1. **Increment 2**：写路径（create/write/flush/fsync/truncate、mkdir/rmdir/unlink、rename、chmod/chown/utimens）+ 页缓存 + multipart。
2. **Increment 3**：磁盘缓存、直读预取、xattr/symlink、STS/RAM 角色、限速、信号与缓存校验。
3. **验收**：复用 ossfs 1.x 的 105 个 shell 集成测试（对 S3 兼容后端运行）。

详见 `docs/porting-notes.md`。
