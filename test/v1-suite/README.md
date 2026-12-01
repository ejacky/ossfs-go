# v1 集成测试套件（待接入）

这里将放置从 `E:\my\ossfs` 的 `main-v1` 分支复制的 105 个 shell 集成测试，用来验收 Go 版行为。

接入步骤（Increment 2 开始）：

1. 从 C++ 仓库导出测试：

   ```bash
   git -C /mnt/e/my/ossfs archive main-v1 test | tar -x -C /tmp
   cp -r /tmp/test/* test/v1-suite/
   ```

2. 打两处补丁：

   - `integration-test-common.sh` 里 `OSSFS=../src/ossfs` → `OSSFS="${OSSFS:-../src/ossfs}"`；
   - 在 `start_ossfs` 的公共参数里追加 `-o meta_prefix=x-amz-meta-`（本地 S3 模拟器只保留 `x-amz-meta-*`）。

3. 启动本地后端（MinIO）：

   ```bash
   ./scripts/minio-up.sh            # 监听 127.0.0.1:9000，ak=local-identity/sk=local-credential
   ```

4. 运行：

   ```bash
   cd test/v1-suite
   OSSFS=/mnt/e/my/ossfs-go/ossfs-go \
   S3PROXY_BINARY="" \
   OSS_URL=http://127.0.0.1:9000 \
   OSSFS_CREDENTIALS_FILE=passwd-ossfs \
   TEST_BUCKET_1=ossfs-integration-test \
   ./small-integration-test.sh
   ```

目标通过率：Increment 2 约 80/105，Increment 3 约 95+/105。
