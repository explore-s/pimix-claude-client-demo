> **本 spec 的定位**:仅描述 client **本端独有职责**(CLI 命令面、Go 二进制特性、模块组织、实施层硬约束)。**所有跨端契约义务**(HTTP 接口形状、字段集、签名头规范、payload schema、备份/merge/quarantine 的契约语义)定义在 [contracts-client-server](../../../../pimix/docs/openspec/specs/contracts-client-server/spec.md),本 spec 通过 `**Implements**:` 链引用,**不重复描述**。修改跨端契约 → 改 contracts;修改本端实施 → 改本 spec。

## ADDED Requirements

### Requirement: 单一 Go 二进制分发

`pimix` **MUST** 编译为单一静态二进制(`CGO_ENABLED=0`),目标平台 **MUST** 覆盖 `linux/amd64`、`linux/arm64`、`darwin/amd64`、`darwin/arm64`(`windows/amd64` **MAY** 在 M2 加入)。二进制 **MUST** 通过 `pimix --version` 输出语义版本号 + 构建时刻 + Git commit short hash(由 ldflags 注入)。

#### Scenario: 版本号显示

- **WHEN** 用户执行 `pimix --version`
- **THEN** 输出 **MUST** 形如 `pimix v0.1.0 (2026-05-29T10:00:00Z, abc1234)`,退出码 0

#### Scenario: 二进制零运行时依赖

- **WHEN** 在干净 Linux/macOS 容器(无 Go、无 npm、无 Python)运行下载的 `pimix` 二进制
- **THEN** 二进制 **MUST** 正常启动,**MUST NOT** 因缺少动态库报错

### Requirement: install.sh 一行装

仓库 **MUST** 在根目录提供 `install.sh`(Linux/macOS),通过 `curl -fsSL <release-url>/install.sh | bash` 完成:

- 探测 OS / 架构(含 macOS Rosetta 2 检测)
- 下载对应平台 `pimix-<os>-<arch>` 二进制到 `${PIMIX_INSTALL_DIR:-~/.local/bin}/pimix`
- SHA256 校验
- macOS 下执行 `xattr -dr com.apple.quarantine`(避开 Gatekeeper)
- 设置可执行权限
- 末尾自动调用 `pimix setup -y`
- 支持 flags: `--version <v>`、`--install-dir <path>`、`--dl-base <url>`、`--uninstall`、`--force`、`--no-install-claude`
- 支持 env: `PIMIX_VERSION`、`PIMIX_INSTALL_DIR`、`PIMIX_DL_BASE`

#### Scenario: 一行装成功

- **WHEN** 用户在干净机器执行 `curl -fsSL <release-url>/install.sh | bash`
- **THEN** 二进制下载到默认路径,校验通过,`pimix setup -y` 自动跑完
- **AND** `which pimix` 能定位

#### Scenario: SHA256 校验失败

- **WHEN** 下载的二进制 SHA256 与发布 manifest 不匹配
- **THEN** install.sh **MUST** 删除已下载的二进制并退出非零,**MUST NOT** 继续执行 setup

### Requirement: setup 子命令最小副作用

`pimix setup -y` **MUST** 仅执行以下副作用:

- 创建 `~/.local/bin` 目录(如不存在)+ 写入 `pimix` 二进制
- 在 `~/.profile` / `~/.zshrc` 中追加 `PATH` 导出(如尚未包含 `~/.local/bin`)
- **MUST NOT** 装系统 CA、**MUST NOT** 调用 sudo、**MUST NOT** 注册 systemd/launchd 服务、**MUST NOT** 触碰 `~/.claude*`、**MUST NOT** 发出任何网络请求(除已 cached binary 复制不算)

#### Scenario: setup 不污染系统

- **WHEN** 用户跑 `pimix setup -y`
- **THEN** 系统 CA store(`/etc/ssl/certs/`、macOS Keychain)文件数 **MUST** 不变
- **AND** `~/.claude.json` / `~/.claude/` 内容 **MUST** 不变
- **AND** **MUST NOT** 出现 sudo 提示

### Requirement: ca/ 模块实施

**Implements**: [contracts-client-server "客户端本地 CA 生成与不污染原则"](../../../../pimix/docs/openspec/specs/contracts-client-server/spec.md) + [contracts-client-server "claude 子进程信任注入"](../../../../pimix/docs/openspec/specs/contracts-client-server/spec.md)

CA 与信任注入相关的契约义务在 contracts 中规定。本端 **MUST** 通过 `internal/ca/` 包实施,且 **MUST** 满足以下实施层约束:

- CA 与 leaf 证书签发逻辑只用 Go 标准库(`crypto/x509` + `crypto/ecdsa`),不引入外部 CA 库
- 首跑检测必须在任何 `internal/*` 包初始化时执行(不挂在子命令上),保证 `pimix --version` 也能触发
- 部分文件缺失(只剩 `ca.key` 或只剩 `ca.pem`)时 **MUST** 视为不一致,一并重新生成
- `ca/` 单测 **MUST** 覆盖:CA 证书 ASN.1 字段断言、有效期断言、KeyUsage/BasicConstraints 断言、文件权限断言

#### Scenario: 首跑生成

- **WHEN** 用户在干净机器跑任意 `pimix` 子命令(含 `--version`)
- **THEN** `~/.pimix/ca.{key,pem}` 生成完成、权限 0600/0644、ASN.1 字段符合契约
- **AND** 同次进程后续调用复用,不重复生成

#### Scenario: 部分文件缺失重生成

- **WHEN** 用户手动删除 `~/.pimix/ca.pem` 后跑 `pimix --version`
- **THEN** `ca/` 模块检测到 key/pem 状态不一致 → 同时重生成 `ca.{key,pem}`(不允许只重生成单文件)

### Requirement: 设备 keypair 持有

客户端 **MUST** 持有一对 Ed25519 设备 keypair,首次需要时(login 流程或测试调用)自动生成,落点 `~/.pimix/device.{key,pub}`(私钥 0600,公钥 0644),由 `internal/auth/` 包负责。device key **MUST** 仅用于:

- login 流程上报公钥到服务端(契约见 contracts)
- 数据面请求的 `X-Pimix-Signature` 签名(契约见 contracts)

设备私钥 **MUST NOT** 上报远端,**MUST NOT** 用于本端 CA 或证书签名。

#### Scenario: keypair 生成幂等

- **WHEN** 客户端首次需要 device key(`pimix login` 或单测)
- **THEN** `~/.pimix/device.key` + `~/.pimix/device.pub` 生成,权限正确
- **AND** 再次调用 **MUST** 复用已有 keypair,不重新生成

### Requirement: login 子命令实施

**Implements**: [contracts-client-server "设备授权流程发起" / "长连接审批轮询" / "approved 下发 payload"](../../../../pimix/docs/openspec/specs/contracts-client-server/spec.md)

`pimix login` 是上述三条契约的客户端命令封装。本命令的契约级行为(请求/响应字段、long-poll、payload 校验)按 contracts 执行;本端 **MUST** 实施以下命令面与状态层约束:

- 命令开始前 **MUST** 检查 `~/.pimix/state.json` 是否有未过期 active session;有则立即退出 0 并提示"已登录"(避免重复请求)
- approval URL **MUST** 通过 stdout 直接打印,前置中文提示"请在浏览器打开此 URL 授权此 CLI 会话:"
- long-poll 阻塞期间 **MUST** 显示某种进度指示(spinner 或周期性"等待审批..."),用户能感知未卡死
- approved 后写文件的顺序 **MUST** 为:① 备份原文件 → ② 写 `~/.claude.json` → ③ 写 `~/.claude/.credentials.json` → ④ 写 `~/.pimix/state.json`;任一步失败 **MUST** 回滚已写入项目(已写文件 unlink、备份已建立的目录保留作 forensics)
- 命令成功退出 0 + 输出"登录成功";`denied`/`expired` 退出 1 + 对应中文提示

#### Scenario: 已登录幂等退出

- **WHEN** 用户已 login 且 session 未过期,再次跑 `pimix login`
- **THEN** 命令 **MUST** 立即退出 0,**MUST NOT** 发起任何网络请求

#### Scenario: 写文件中途失败回滚

- **WHEN** approved 后写 `~/.claude.json` 成功但写 `~/.claude/.credentials.json` 失败(磁盘满)
- **THEN** 客户端 **MUST** unlink 已写的 `~/.claude.json`(实际由 backup 恢复)、**MUST NOT** 写 state.json,退出非零

### Requirement: run 子命令实施

**Implements**: [contracts-client-server "claude 子进程信任注入" / "数据面请求双签"](../../../../pimix/docs/openspec/specs/contracts-client-server/spec.md)

`pimix run [-- <claude args>...]` 通过本地代理 + spawn claude 子进程把数据面契约对接起来。本端 **MUST** 实施以下命令面与代理实施约束:

- 命令开始前 **MUST** 检查 active session,无则提示"请先 `pimix login`"退出非零
- 本地代理 **MUST** 监听 `127.0.0.1` + 随机端口(`net.Listen("tcp", "127.0.0.1:0")` 让 OS 选),端口号写入 `~/.pimix/state.json` 供 `pimix status` 查询
- 代理 **MUST** 仅接受来自 127.0.0.1 的连接,**MUST NOT** 暴露给其他网络接口
- 子进程退出后代理 goroutine **MUST** 同步退出 + 清理 listener,`pimix run` 返回与子进程相同的退出码
- claude 二进制定位顺序 **MUST** 为:env `PIMIX_CLAUDE_PATH` → 同级目录 → `$PATH` → 默认安装位置(`~/.claude/local/claude` / `~/.local/bin/claude`);命中后 **SHOULD** 写 `~/.pimix/claude.path` 缓存,后续启动优先读缓存

#### Scenario: 完整端到端

- **WHEN** 已 login 用户执行 `pimix run -- -p "hello"`
- **THEN** 本地代理在 127.0.0.1 随机端口启动 → 定位 claude → spawn `claude -p hello` 子进程 + 注入 env → 子进程出站请求被代理拦截(按契约注入 X-Pimix-* 头)
- **AND** 子进程结束后代理同步退出,`pimix run` 返回相同退出码

#### Scenario: 未 login 拒绝

- **WHEN** 未 login 用户执行 `pimix run -- -p "hello"`
- **THEN** 命令 **MUST** 退出非零,**MUST NOT** spawn claude、**MUST NOT** 启动代理

#### Scenario: 代理端口隔离

- **WHEN** `pimix run` 启动代理
- **THEN** 该端口 **MUST** 仅 127.0.0.1 可访问;其他主机或本机其他接口尝试连接 **MUST** 失败

### Requirement: status 子命令

`pimix status` **MUST** 输出当前 session 与运行时状态,至少包含:

- 是否已 login(基于 `~/.pimix/state.json` 是否存在 + session 是否过期)
- session 的 device_id、登录时间、过期时间(若有)
- gateway URL(实际生效的,**MUST** 显示来源——若为 `PIMIX_GATEWAY_URL` 覆盖,**MUST** 标注 `(from PIMIX_GATEWAY_URL)`)
- 当前 `claude` 二进制路径(如果定位过)
- `~/.pimix/` 各关键文件存在性

输出格式 M1 为简单文本(`key: value` 一行一项),退出码 0 表"健康",非零表"有异常"。

#### Scenario: 已 login 健康输出

- **WHEN** 用户已 login,跑 `pimix status`
- **THEN** 输出含 `login: yes`、`device_id: <uuid>`、`gateway: <url>`、`claude: <path>`,退出码 0

#### Scenario: gateway 覆盖来源标注

- **WHEN** 用户跑 `PIMIX_GATEWAY_URL=http://localhost:8888 pimix status`
- **THEN** 输出 **MUST** 含 `gateway: http://localhost:8888 (from PIMIX_GATEWAY_URL)`

#### Scenario: 未 login

- **WHEN** 用户未 login,跑 `pimix status`
- **THEN** 输出含 `login: no`,退出码 1

### Requirement: creds/ 模块实施

**Implements**: [contracts-client-server "~/.claude.json 字段级 merge 与备份" / "~/.claude.json 损坏容错"](../../../../pimix/docs/openspec/specs/contracts-client-server/spec.md)

`~/.claude.json` 的备份、merge、quarantine 契约在 contracts 中规定。本端 **MUST** 通过 `internal/creds/` 包实施,且 **MUST** 满足以下实施层约束(契约级行为不在此重复):

- 白名单字段集 **MUST** 编码为 Go 包级常量(如 `creds.AllowedPatchFields`),**MUST NOT** 接受外部配置或运行时参数改动
- 写 `~/.claude.json` **MUST** 用原子 rename(写临时文件 `~/.claude.json.tmp.<rand>` → `os.Rename` 到目标),避免 kill -9 留半写状态
- 写入失败(磁盘满 / 权限拒绝)**MUST** 删除临时文件,保留原文件不动
- `BackupManifest` JSON 结构 **MUST** 是版本化的(顶层有 `schema_version: 1`),便于未来兼容
- `creds/` 包单测 **MUST** 覆盖:用户既有字段(machineId、projects、mcpServers、themes、firstStartTime)byte-equal 保留断言、原子写中断模拟、quarantine 并发冲突重试
- 整包测试覆盖率 **MUST** ≥ 70%

#### Scenario: 白名单常量化

- **WHEN** 审视 `internal/creds/` 包源码
- **THEN** 白名单字段集 **MUST** 是包级 `const` 或不可变 `var`,**MUST NOT** 从 config 文件或 env 读取

#### Scenario: 写入原子性

- **WHEN** 客户端写 `~/.claude.json` 过程中进程被 kill -9
- **THEN** 用户的 `~/.claude.json` **MUST** 保持上一次成功状态(byte-equal)
- **AND** 临时文件 `~/.claude.json.tmp.*` **MAY** 残留,但下次启动 **SHOULD** 清理

#### Scenario: 单测覆盖既有字段保留

- **WHEN** 跑 `go test ./internal/creds/`
- **THEN** **MUST** 含至少一个测试用例,输入 fixture `~/.claude.json` 内含 `machineId`、`projects`、`mcpServers`、`themes`、`firstStartTime`;merge patch 后这 5 个字段值 **MUST** 与输入 byte-equal

### Requirement: config 模块与 gateway URL 来源

**Implements**: [contracts-client-server "调试 env 覆盖网关地址"](../../../../pimix/docs/openspec/specs/contracts-client-server/spec.md)

`PIMIX_GATEWAY_URL` env 覆盖契约在 contracts 中规定。本端 **MUST** 通过 `internal/config/` 包实施,且 **MUST** 满足以下实施层约束:

- gateway URL 解析优先级 **MUST** 为:`PIMIX_GATEWAY_URL` env(最高)→ `~/.pimix/config.yaml` 中 `gateway_url` → 编译期默认(由 ldflags 注入,如 `https://api.pimix.ai`)
- 配置加载后 **MUST** 记录"实际生效值"与"来源"两个字段,供 `pimix status` 查询
- `config/` **MUST NOT** 把 `PIMIX_GATEWAY_URL` 的值持久化到 `~/.pimix/config.yaml`(env 是会话级覆盖,不写盘)

#### Scenario: env 优先于 config 文件

- **WHEN** `~/.pimix/config.yaml` 有 `gateway_url: https://api.example.com`,且环境变量 `PIMIX_GATEWAY_URL=http://localhost:8888`
- **THEN** 实际生效值 **MUST** 是 `http://localhost:8888`,来源标记 `PIMIX_GATEWAY_URL`

#### Scenario: env 不写盘

- **WHEN** 用户跑 `PIMIX_GATEWAY_URL=http://localhost:8888 pimix login`
- **THEN** login 后查看 `~/.pimix/config.yaml`(若存在)**MUST NOT** 含该 URL

### Requirement: proxy/ + auth/ 模块实施(签名头与 device flow)

**Implements**: [contracts-client-server "数据面请求双签" / "设备授权流程发起"](../../../../pimix/docs/openspec/specs/contracts-client-server/spec.md)

数据面双签头与 device flow 契约在 contracts 中规定。本端 **MUST** 通过 `internal/proxy/` + `internal/auth/` 包实施,且 **MUST** 满足以下实施层约束:

- 签名生成代码 **MUST** 用 Go 标准库 `crypto/ed25519`,**MUST NOT** 引入外部签名库
- nonce 生成 **MUST** 用 `crypto/rand`(非伪随机),16 字节,base64url 编码(无 padding)
- `X-Pimix-Body-Sha256` 计算 **MUST** 用 `crypto/sha256`;对空 body 也生成
- 时间戳 **MUST** 用 `time.Now().UnixMilli()`(毫秒),不接受外部时钟注入(单测除外)
- `proxy/` 包单测 **MUST** 覆盖:签名生成 + 离线验证的 round-trip 测试、空 body 的 sha256 断言

#### Scenario: 签名 round-trip

- **WHEN** 跑 `go test ./internal/proxy/`
- **THEN** **MUST** 含至少一个测试,生成签名 + 用 device 公钥离线验证通过

### Requirement: 占位子命令存在但提示未实施

`unsetup` / `logout` / `update` / `uninstall` / `daemon` / `stop` / `logs` 子命令 **MUST** 在 CLI 中注册存在(`pimix --help` 列出),但 M1 阶段执行时 **MUST** 仅输出"此命令计划在 M<n> 实施,暂未提供"并以非零退出。

#### Scenario: 占位命令反馈

- **WHEN** 用户跑 `pimix daemon`
- **THEN** 输出 `daemon: planned for M2, not yet available`,退出码非零
- **AND** **MUST NOT** 执行任何副作用
