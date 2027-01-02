# 重建数据库后，订单和 Agent 怎么找回来

在[本机商店](http://127.0.0.1:5177/)提交一笔订单，点「交给 Agent 分析」，再点一次「单步执行」。记下订单号、任务号和已保存的步骤数。刷新页面只能证明浏览器读到了数据。要验证持久化，还要确认换一个数据库容器后仍能找回这些记录。

## 数据存在哪里

| 环境 | 存储位置 | 重启后的行为 |
| --- | --- | --- |
| `make shop`、`make observe-ai`、`make observe` | Docker 外部卷 `shiwu-shop-pg16` | 三个入口共享本机后台商店。更换容器或执行 `make observe-down` 后重新启动会复用订单库 |
| `make dev`、`make dev-ai` | 开发栈自己的 `orders_data` 卷 | 与后台商店相互独立，切换启动命令后看到的记录可能不同 |
| GitHub Pages | 当前浏览器的站点存储 | 只演示流程，换浏览器或清理数据后不会从本机 PostgreSQL 恢复 |

**容器**负责运行 PostgreSQL 进程。**数据卷**独立保存数据库文件。过去挂载到数据目录的是内存盘，停止容器就会丢失文件。现在 [Compose 配置](../deployments/monitor/compose.yaml) 把独立命名卷挂到 PostgreSQL 16 的数据目录。首次从旧版升级时保持旧库运行，直接执行 `make shop`，不要先手动关库。旧内存盘已经消失时只能从已有备份找回数据。

```text
浏览器提交版本号 → Go 校验账号和状态 → PostgreSQL 事务
                                     ├─ checkouts 订单与商品快照
                                     ├─ agent_runs 工具结果、用量和审批状态
                                     ├─ inventory_log 库存流水
                                     └─ order_outbox 待发事件
                                        ↓ 提交
                              数据卷中的 WAL 与数据文件
                                        ↓ 重启后重新读取
                         同一买家 → 同一任务号 → 已保存的检查点
```

WAL 是预写日志。同步提交时，数据库先把提交所需的日志写入持久存储，数据页可以稍后再写。异常退出后 PostgreSQL 可以用日志恢复。交易以已提交的事务为准。与数据库共同运行的 Redis 缓存、RabbitMQ 队列、Jaeger 记录仍可能在重建时清空。

## 先验证，再手动体验

在仓库根目录执行，需 Python 3.9 以上版本、Docker Compose、Go 和 Node.js。重启测试使用随机的 Compose 项目、端口和专属测试卷，不会重启正在使用的后台商店。

```bash
make shop
make shop-status
make shop-restart-test
```

1. [重建测试](../integration-test/persistence_test.go)创建两笔订单。一项任务只执行一步，另一项等待批准。
2. 第一次替换数据库容器并重建 Go 服务，核对两个完整检查点、账号隔离、库存和事件。重复同一请求编号不得生成新订单。第一项从第二步继续，第二项由测试显式批准。
3. 第二次替换数据库容器。第一项仍须人工审批，重放第二项批准只读已保存的结果。继续下单时订单号和任务号都应递增。
4. [迁移代码](../migrations/migrate.go)用版本表避免重复建表，[演示数据](../migrations/demo.sql)只插入缺少的商品，不用初始库存覆盖已有库存。

想手动体验时，先执行 `make shop-verify`。确认没有其他人在操作，再执行 `make observe-down` 和 `make shop`。回到[任务页](http://127.0.0.1:5177/#agent)，切回原买家并点「刷新任务」。重启不会自动继续推理或替你批准。待支付订单仍受 15 分钟支付期限约束，过期关单会保留记录，审批时会再次校验订单。列表显示所有未结束任务和最近十个结束任务，详情接口仍能按原任务号读取更早记录。

## 备份与恢复

**旧版升级**　[启动脚本](../scripts/shop_db.py)识别旧内存盘后，先启动无外部网络的目标数据库，再暂停 API 写入，使用 `pg_dump` 导出归档，单事务恢复，按表名、行内容和序列状态比对。只有核对成功才允许 Compose 重建旧库。遇到内容不同的已有卷时不会覆盖。首次完成初始化后，本地标记用于识别卷意外缺失，防止静默创建空库。

**日常备份**　以下命令只读取后台商店，不包括开发库。备份文件保存到 `.local/pg-backups/`，已加入 Git 忽略名单。归档包含业务数据，保存在本机且未加密。需要应对磁盘损坏时，应另存到受保护的异地存储。

```bash
# 导出含表结构、数据和序列的私有归档
make shop-backup
# 新建一份备份并在隔离的临时 PostgreSQL 中试恢复
make shop-verify
# 也可用命令输出的实际文件名检查指定归档
make shop-verify BACKUP=.local/pg-backups/文件名.dump
```

**空库恢复**　仅在后台数据库容器和专属卷都不存在时使用。从可信副本准备好归档和本机配置，在仓库根目录执行。切勿为了练习而先删除现有卷。恢复只包含备份时刻以前已提交的数据。

```bash
make init
make shop-restore BACKUP=.local/pg-backups/文件名.dump
make shop
make shop-status
```

恢复先在临时实例验证归档，再写入新卷并复核。已有数据库、同名卷或无法验证的归档都会阻止覆盖。遇到「原数据卷缺失」时先核对 Docker 上下文和卷名。不要删除本地标记、修改密码或重建空库来消除报错。

## 加密快照与异地备份

**先分清两件事。** PostgreSQL 数据卷解决重建容器后找回数据的问题。如果电脑损坏，本机卷和同一台电脑上的备份可能一起丢失。只有将归档保存到另一处可独立访问的存储，并保管好解密密码，才能在新机器上恢复。

[备份脚本](../scripts/shop_vault.py)调用 restic 客户端。一次快照包含整份 PostgreSQL 归档，涵盖所有买家的订单和 Agent 任务。命令只在本机终端使用，Web API 不提供导出入口。

```text
pg_dump → 核查关键表 → restic 加密并创建快照 → 本机仓库或私有 S3
                                                 ↓ 按本次完整编号取回
上次成功记录 ← 临时 PostgreSQL 恢复 ← 表目录核查 ← 解密后逐字节比较
```

### 在本机体验两个版本

```bash
make shop-vault-init     # 新仓库只执行一次
make shop-vault-backup   # 创建快照并自动回读、比较、恢复
make shop-vault-list     # 每行给出时间和完整快照编号
make shop-status         # 查看这台机器最近一次备份并验证通过的时间
```

默认仓库在 `.local/vault/repository/`，备份容器禁用网络。密码文件为 `.local/vault/local.password`。请将其单独保存到可信密码管理器，避免将密码和仓库放在一起共享。已经初始化过的仓库直接使用 backup，无需重复 init。

**练习**　先备份一项待审批任务，再在商店中改变任务状态，重新备份。用第一条快照的完整编号执行下面的命令，确认取回的是旧版本，在线任务仍为新状态。直接执行 fetch 会留下私有明文归档，只想检查新备份时执行 backup 即可。

```bash
make shop-vault-fetch SNAPSHOT=替换为完整的64位编号
```

fetch 会把通过隔离恢复的文件保存在 `.local/pg-backups/`。若需灾后恢复，在没有旧容器和数据卷的新环境里按上节执行 `make shop-restore BACKUP=取回的归档路径`。请勿为演练删除现有库。已有明文备份不会因创建加密快照而被加密或删除。

### 接入独立的 S3 兼容存储

先准备私有桶、该项目独占的目录和限定权限的访问凭证。仓库格式及端点可参考 [restic 的 S3 配置](https://restic.readthedocs.io/en/stable/030_preparing_a_new_repo.html#amazon-s3)。请勿将凭证粘贴到聊天、网页、命令行参数或版本库中。

```bash
umask 077
mkdir -p .local/vault
touch .local/vault/s3.json
chmod 600 .local/vault/s3.json
```

用本机编辑器填写这个文件。示例域名不可用。按服务商要求填写 region，临时凭证还可添加 session_token。

```json
{
  "repository": "s3:https://objects.example.invalid/private-bucket/shiwu",
  "region": "us-east-1",
  "access_key": "REPLACE_LOCALLY",
  "secret_key": "REPLACE_LOCALLY"
}
```

```bash
make shop-vault-init VAULT=s3       # 仅用于新仓库
make shop-vault-backup VAULT=s3     # 上传整库的加密快照并从远端回读验证
make shop-vault-list VAULT=s3
make shop-vault-fetch VAULT=s3 SNAPSHOT=替换为完整的64位编号
```

- 第一次初始化会生成独立的 `.local/vault/s3.password`。请立即安全地另存一份。新机器连接已有仓库时，用原密码文件和新的有效访问凭证，设置权限为 600，直接执行 list 和 fetch。仅有桶的访问凭证无法解密归档。
- 仅在可信主机和 Docker 环境中执行。临时 restic 容器通过环境变量读取 S3 凭证，Docker 管理员可访问。密码文件只读挂载。远端命令要求 HTTPS，不会在配置缺失时退回本地。
- 备份按需执行。上传和回读是两次操作，可能产生存储与流量费用。脚本不自动定时、不清理历史版本。备份期间需要容纳两份临时明文归档和一份临时恢复库，异常断电后注意检查私有暂存目录。
- 快照出现在列表中仅表示已写入。只有同一编号回读、内容比对及隔离恢复都成功，才更新本机对应目标的验证时间。状态记录只反映上次执行情况，不能证明远端目前可用。更换存储目标后应重新验证。
- `make shop-vault-test` 会启动隔离的 S3Mock 和 PostgreSQL，使用虚构订单验证快照读写、密码错误、归档损坏、内容不匹配和缺失快照。该测试不使用真实云账户，实际服务商的网络、权限和费用需要单独核对。
