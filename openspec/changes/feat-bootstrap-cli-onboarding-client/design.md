## Context

本仓首次真实代码与首次 spec。Go 模块设计基于 [02-client-go-rewrite.md](../../../../our-claude/refactoring/02-client-go-rewrite.md) 给出的"3000-4000 行规模、cmd + internal/* 分层"蓝图,但去除其中针对 our-claude(api-key 路线)的细节,改为对齐 pimix 的"设备授权 + 合成凭证"模型(契约在 [总 change](../../../../pimix/docs/openspec/changes/feat-bootstrap-cli-onboarding))。

技术取舍的大多数已在总 change 的 design.md 决定(路线 A、env 注入、long-polling、字段级 merge、双签),本文只聚焦 **客户端实施层**的本地细节。

## Goals / Non-Goals

**Goals:**

- 一份 Go module 覆盖 macOS / Linux 双架构(4 平台),`CGO_ENABLED=0` 单静态二进制
- CLI 命令面对齐 reclaude 风格,M1 仅实施 4 个核心子命令(`setup` / `login` / `run` / `status`)
- 实施所有 specs 仓总 change 中"客户端 MUST/SHALL" 条款,且本端 spec(`cli-runtime`)覆盖率 100%
- 单一二进制零运行时依赖,卸载零残留(`rm -rf ~/.pimix/` + 还原 `~/.claude.json`/`settings.json`)
- 用 `PIMIX_GATEWAY_URL` env + 本地 mock server 跑通 e2e,无需 server 仓实施

**Non-Goals:**

- Windows 实施(交叉编译产物保留,但不在 M1 验收)
- daemon 强托管(systemd / launchd / Windows Service)——M2 再补
- 自更新(`pimix update` 读 `https://<cdn>/stable.json` 拉新版)——M3
- 卸载完整链路(`pimix uninstall` restore + 清理)——M3
- 桌面 App 拦截 / pf rdr / asar patch / vm-proxy——M4+
- 多组织切换(`pimix org use <id>`)、网关配置子命令(`pimix config gateway set`)——延后
- i18n——架构上预留 gettext 接入点,不在 M1 翻译

## Decisions

### D-C1 · Go 模块拆分

```
pimix-claude-client/
├── go.mod                                   (module: github.com/pimix-hk/pimix-claude-client)
├── cmd/pimix/main.go                        cobra root + 版本注入(ldflags)
├── internal/
│   ├── cli/      (子命令实现,每命令一文件: setup.go login.go run.go status.go)
│   ├── config/   (~/.pimix/config.yaml 读写;含 gateway URL 默认+env 覆盖)
│   ├── paths/    (跨平台路径解析: ~/.pimix/* / ~/.claude.json / ~/.claude/*)
│   ├── ca/       (本地 root CA 生成/加载/leaf 证书签发)
│   ├── proxy/    (本地 HTTPS MITM 代理 + host 改写 + 注 X-Pimix-* 头)
│   ├── creds/    (~/.claude.json 字段级 merge + 备份 + manifest + quarantine 容错)
│   ├── auth/     (device authorization flow: start/poll/approve-payload 解析)
│   ├── spawn/    (claude 子进程拉起 + env 注入)
│   ├── state/    (~/.pimix/state.json 原子读写: 端口/PID/session 元数据)
│   └── version/  (ldflags 注入)
├── install.sh                               (Linux/macOS 安装器)
└── .github/workflows/release.yml            (4 平台交叉编译 + sha256 manifest)
```

**理由**:照搬 [02-client-go-rewrite.md §三](../../../../our-claude/refactoring/02-client-go-rewrite.md) 的目录拆分,但把 `intercept/` 改名为 `proxy/`(本期只走路线 A 不需要 transparent_xxx 子文件),并新增 `auth/` 包独立封装 device flow。`service/`、`update/` 删除(M2/M3 再加)。

### D-C2 · 进程模型:run 期临时代理 + 后退出

**选择**:`pimix run -- <claude args>` 在前台拉起代理 goroutine + spawn `claude` 子进程;子进程退出时代理一同退出。不常驻 daemon。

**理由**:M1 不强托管简化跨平台。daemon 模式下 reclaude 用 systemd/launchd 跑(M2 再补)。临时代理 ~100ms 启动延迟可接受。

**Alternatives**:常驻 daemon(M2)——更稳定但 systemd/launchd 跨平台样板代码量大,M1 阶段不必要。

### D-C3 · MITM 代理本地端口选择

**选择**:每次 `pimix run` 在 127.0.0.1 上随机绑定一个高位端口(`net.Listen("tcp", "127.0.0.1:0")` 让 OS 选),把端口号写到 `~/.pimix/state.json` 供子进程 env 注入。

**理由**:避免端口冲突;无需用户配置;state.json 让 `pimix status` 能查当前代理状态。

### D-C4 · claude 二进制定位

**选择**:`pimix run` 启动时按以下顺序查 `claude`:

1. env `PIMIX_CLAUDE_PATH`(显式指定)
2. 同级目录(`$(dirname pimix)/claude`)
3. `$PATH` 搜索 `which claude`
4. 已知默认安装路径(macOS: `~/.claude/local/claude`,Linux: `~/.local/bin/claude`)

找到后写入 `~/.pimix/claude.path` 缓存(reclaude 同款行为,install.sh 已留接口),后续启动优先读缓存。

### D-C5 · 设备私钥载体

**选择**:首次 login 时客户端生成一对 Ed25519 keypair(`~/.pimix/device.key`,权限 0600);公钥在 POST `/v1/cli/auth/start` 时连同设备指纹一起上报;approved payload 中的 `session_key` 与该 device key **逻辑绑定**(具体绑定细节是 OQ,见下方)。

数据面请求的 `X-Pimix-Signature` 由 device 私钥签名。

**理由**:Ed25519 签名快、二进制小;reclaude 二进制 strings 含 `device key seed has invalid length` 暗示 reclaude 也是固定长度种子生成 keypair(很可能 Ed25519,因其 seed 是 32 字节定长)。

**Alternatives**:ECDSA P-256(与 CA 一致)——也可,但 Ed25519 实现更简洁。

### D-C6 · `~/.pimix/` 目录布局

```
~/.pimix/
├── ca.key                     (ECDSA P-256 私钥, 0600)
├── ca.pem                     (自签 root, 0644)
├── device.key                 (Ed25519 设备私钥, 0600)
├── device.pub                 (设备公钥 / 已上报, 0644)
├── config.yaml                (gateway URL 等, 0644)
├── state.json                 (端口/PID/session 等运行时状态, 0644)
├── claude.path                (claude 二进制路径缓存, 0644)
├── configbackups/
│   └── <ts>-<rand>/
│       ├── manifest.json
│       ├── claude.json        (被备份的原 ~/.claude.json)
│       └── settings.json      (被备份的原 ~/.claude/settings.json)
└── quarantine/
    └── .claude.json.<ts>      (parse 失败的隔离文件)
```

**理由**:所有运行时数据集中在 `~/.pimix/`,卸载 `rm -rf ~/.pimix/` 即彻底(除 `~/.claude.json` / `settings.json` 需要从 configbackups 还原,M3 实现)。

### D-C7 · install.sh 与 reclaude 对齐

直接照搬 reclaude install.sh 的结构(已实测充分理解):

- 平台/架构探测、Rosetta 2 检测、SHA256 校验、`xattr -dr com.apple.quarantine`(macOS Gatekeeper)
- flags: `--version` / `--install-dir` / `--dl-base` / `--uninstall` / `--force`、env `PIMIX_VERSION` / `PIMIX_INSTALL_DIR` / `PIMIX_DL_BASE`
- 末尾自动跑 `pimix setup -y`
- Claude Code 官方 CLI 联动安装(`--no-install-claude` 跳过,默认尝试装)

**唯一差异**:不内置"卸载完整 binary 同时卸载 Claude Code"逻辑,只动 pimix 自己的产物。

### D-C8 · 测试策略

- **单元测试**:`creds/` 的 merge / backup / quarantine 逻辑高优先级单测覆盖
- **集成测试**:跑一个本地 mock gateway server(`PIMIX_GATEWAY_URL=http://localhost:8888`)模拟 `/v1/cli/auth/start` + long-poll + approved 推送,在 CI 里 verify e2e
- **平台 matrix**:macOS amd64/arm64 + Linux amd64/arm64 在 GitHub Actions 跑 build + 单测

## Risks / Trade-offs

- **[Risk] reclaude 实测未覆盖 approved 后真链路** → 本端 spec 中 approved payload 解析逻辑只能按总 change 推断的 schema 实施,server 仓实施时若 schema 调整本端要 minor 改 → Mitigation: 解析层做严格 schema 校验(拒绝非白名单字段),不假设额外字段
- **[Risk] Go 进程 spawn 子进程在 macOS 下因 `SIP` 或 `Hardened Runtime` 行为差异** → claude 是 npm 装的 Node 脚本一般无 SIP 影响,但 fork+exec 在 macOS arm64 上仍有 `errSecInternalComponent` 类边界问题 → Mitigation: 单测覆盖 spawn 路径,失败时 fallback 用 `os/exec` 标准库 + 显式 `Setpgid: true`
- **[Risk] claude 子进程不读 `HTTPS_PROXY` env 的极少数情况**(直接用 native libcurl/winhttp) → Mitigation: 实施期 e2e 验证;如发现需补 `NODE_OPTIONS=--use-system-ca`
- **[Trade-off] 不做 daemon** → `pimix run` 每次启动 100ms 开销,但避免 systemd/launchd 跨平台样板;M2 加 `--daemon` 选项

## Migration Plan

本仓首次 change,无迁移。

**回滚策略**:本端 archive 后如发现严重问题,通过新 change `revert-bootstrap-cli-onboarding-client` REMOVED 整个 `cli-runtime` capability(回到空 spec 状态),代码层删除 `cmd/pimix` + `internal/*`。

## Open Questions

- **OQ-C1**:`session_key` 与 device key 的具体绑定关系——server 仓实施时定。本端 spec 暂将 `session_key` 视为不透明字符串存于 state.json
- **OQ-C2**:`pimix status` 命令的输出格式(JSON / 表格 / TUI)——M1 用简单 key=value 文本即可,M2 视需要加 `--json`
- **OQ-C3**:install.sh 默认 `--install-claude` 是否合理(用户可能自带不同方式装)——本期保持 reclaude 同款默认行为,可通过 `--no-install-claude` 关闭
- **OQ-C4**:M1 阶段是否实施 `pimix logout`(对应 reclaude `reclaude logout`)?它需要把 ~/.claude.json 从 configbackups 还原——倾向延后到 M3 与 uninstall 一起做

## 架构图(M1 实施视图)

> 本节图是 implement 期间的"防跑偏锚点":每动手一个 task 前对照看一眼,确认本任务落在哪个模块、对应数据流哪一步。图过时主动改(改 design 比改代码注释代价低)。同图的稳态副本见 `docs/architecture.md`(本 change archive 后仍可读)。

### 模块依赖图(静态)

```
            curl install.sh | bash    ← 安装入口(shell)
                      │
                      ▼  装到 ~/.local/bin/pimix
        ┌──────────────────────────────────────────┐
        │  cmd/pimix · cobra root + 版本注入       │
        └──────────────────┬───────────────────────┘
                           ▼
   ┌───────────────────────────────────────────────────────────┐
   │  internal/cli/  · 11 个子命令                              │
   │  [实施]  setup  login  run  status                         │
   │  [占位]  unsetup logout update uninstall daemon stop logs  │
   └────┬────────┬────────┬────────┬───────────────────────────┘
        │        │        │        │
        ▼        ▼        ▼        ▼
   ┌────────────────────────────────────────────────────────┐
   │  业务模块  internal/                                    │
   │                                                        │
   │    ca/     ──签 leaf 证书──▶  proxy/                  │
   │    auth/   ──长连接 device flow──▶ (网络)             │
   │    creds/  ──备份 + 字段级 merge──▶ (~/.claude*)      │
   │    proxy/  ──MITM + 注 X-Pimix-* 头──▶ (网络)         │
   │    spawn/  ──定位 claude + env 注入──▶ (子进程)       │
   │    config/ ──gateway URL 优先级解析                    │
   └────────────────┬───────────────────────────────────────┘
                    ▼
   ┌───────────────────────────────────────────────────────┐
   │  基础设施  internal/                                   │
   │   paths/  · 跨平台路径(~/.pimix, ~/.claude*, etc.)    │
   │   state/  · ~/.pimix/state.json 原子读写              │
   │   version/· ldflags 注入版本号                        │
   └────────────────┬──────────────────────────────────────┘
                    ▼ I/O
   ┌───────────────────────────────────────────────────────┐
   │  外部世界                                              │
   │  文件:  ~/.pimix/{ca,device,state,config,backups}     │
   │        ~/.claude.json (merge)  .credentials.json (写) │
   │  网络:  gateway URL (device flow + 数据面)            │
   │  子进:  claude (Node)  ← HTTPS_PROXY + NODE_EXTRA_CA  │
   └───────────────────────────────────────────────────────┘
```

### 数据流图(运行态 `pimix run -- -p "hello"`)

```
 用户          pimix(cli/run)         claude(子进程)         gateway
  │                │                       │                    │
  │ pimix run...   │                       │                    │
  ├───────────────▶│                       │                    │
  │                │                                            │
  │            ① state/ 读 state.json,确认 active session       │
  │            ② proxy/ 在 127.0.0.1:0 绑端口(OS 选,如 54321)  │
  │            ③ spawn/ 定位 claude 二进制                      │
  │                │                                            │
  │            ④ exec claude 子进程,注 3 个 env:                │
  │                │  HTTPS_PROXY=http://127.0.0.1:54321        │
  │                │  NODE_EXTRA_CA_CERTS=~/.pimix/ca.pem       │
  │                │  SSL_CERT_FILE=同上                        │
  │                ├──────────────────────▶│                    │
  │                │                       │                    │
  │                │             ⑤ claude 生成请求             │
  │                │             POST /v1/messages              │
  │                │             Host: api.anthropic.com        │
  │                │             body: {model, messages, ...}   │
  │                │                       │                    │
  │                │             ⑥ CONNECT api.anthropic.com:443
  │                │◀──────────────────────│                    │
  │                │                                            │
  │            ⑦ proxy/ MITM 解密:                              │
  │                ca/ 用 root CA 签发 leaf for api.anthropic.com
  │                claude 因 NODE_EXTRA_CA_CERTS 信任此 leaf    │
  │                │                                            │
  │            ⑧ proxy/sign 注 4 个 X-Pimix-* 头:               │
  │                X-Pimix-Nonce       = base64url(rand 16B)    │
  │                X-Pimix-Body-Sha256 = sha256(body)           │
  │                X-Pimix-Timestamp   = unix-ms                │
  │                X-Pimix-Signature   = Ed25519(device.key, 上四项)
  │                                                             │
  │            ⑨ proxy/ rewrite Host=<gateway-host>,转发         │
  │                ├────────────────────────────────────────────▶
  │                │                                            │
  │                │           ⑩ gateway 验签 + 防重放 + 注真 Bearer
  │                │              → upstream → anthropic.com    │
  │                │                                            │
  │                │           ⑪ SSE 流式响应原样回路           │
  │                ◀────────────────────────────────────────────┤
  │                ├──────────────────────▶│                    │
  │                │             ⑫ claude 解析 SSE,渲染 stdout │
  │ ◀───────────────────────────────────────│                   │
  │   "Hello! How can I help..."           │                    │
  │                │                       │                    │
  │                │             ⑬ claude 进程退出             │
  │                │◀──────────────────────│                    │
  │            ⑭ proxy/ goroutine 同步退出,关 listener         │
  │ ◀──────────────│ (退出码 = claude 退出码)                   │
```

### 另两个流程的浓缩描述

- **setup**:cmd/pimix → cli/setup → paths/(找 `~/.local/bin`)→ 复制自身二进制 + 改 `~/.profile` 加 PATH。**不碰网络、不碰 `~/.claude*`、不调 sudo**
- **login**:cli/login → ca/(首跑生成 root CA)+ auth/(首跑生成 device keypair)→ auth/start 上报指纹+pubkey → 服务端返 `{state, approval_url}` → stdout 打印 URL + 阻塞 → auth/poll 长连接等推送 → 收到 approved → creds/ 备份+merge+quarantine → state/ 写 state.json

### 图上看不出来的设计要点

1. **CA / device keypair 是首跑触发的**(不在 setup 触发),所以 `pimix --version` 都会生成。这是 spec 里的硬约束(`ca/ 模块实施` Requirement 第 1 个 Scenario)
2. **代理只绑 127.0.0.1**,不暴露其他网络接口(端口安全约束在 `run 子命令实施` Requirement 的"代理端口隔离" Scenario)
3. **子进程退出 = 代理同步退出**,无 daemon 残留进程
4. **MITM 信任链**:claude(Node) ← `NODE_EXTRA_CA_CERTS` ← `~/.pimix/ca.pem`(自签) ← signs ← leaf for `api.anthropic.com`(proxy 即时签发)
5. **签名链**:device.key(Ed25519,login 时生成)签名 4 头 → gateway 用上报的 device.pub 验签
