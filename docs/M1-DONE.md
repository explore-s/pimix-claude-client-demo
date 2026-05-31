# M1 Done — pimix-claude-client

> 完成 change `feat-bootstrap-cli-onboarding-client`(2026-05-30 archive 前快照)。
> 本文记录"实际跑通到什么程度",方便后续 M2 接手的人不必从头读代码。

## 一、M1 范围(交付了什么)

| 模块 | 状态 | 关键文件 |
|---|---|---|
| Go module + cobra 骨架 | ✓ | `cmd/pimix/main.go`, `internal/cli/cli.go` |
| 跨平台路径解析 | ✓ | `internal/paths/paths.go` |
| 本地 root CA(ECDSA P-256, 10 年, ~/.pimix/ca.{key,pem}) | ✓ | `internal/ca/ca.go` |
| 设备 keypair(Ed25519, ~/.pimix/device.{key,pub}) | ✓ | `internal/auth/device.go` |
| `pimix setup -y`(无 sudo,无系统 CA) | ✓ | `internal/cli/setup.go` |
| `pimix login`(device-auth flow + long-polling + 字段级 merge) | ✓ | `internal/cli/login.go`, `internal/auth/*.go`, `internal/creds/*.go` |
| `pimix run`(本地 MITM + 4 头签名注入 + spawn claude) | ✓ | `internal/cli/run.go`, `internal/proxy/*.go`, `internal/spawn/*.go` |
| `pimix status` | ✓ | `internal/cli/status.go` |
| 7 个占位子命令 | ✓ | `internal/cli/cli.go` `newPlaceholderCmd` |
| install.sh(Linux+macOS) | ✓ | `install.sh` |
| Mock gateway(本地 dev/e2e) | ✓ | `cmd/mock-gateway/main.go` |
| CI 4 平台 build + Linux test | ✓ | `.github/workflows/release.yml` |
| e2e smoke 脚本 | ✓ | `scripts/e2e.sh` |

## 二、实际跑通的端到端步骤(本机验证记录)

环境:macOS arm64,Go 1.26.1。所有操作在隔离 `HOME=/tmp/pimix-e2e-*`,**未污染真实 ~/.claude* 或 ~/.pimix**。

```text
1. go build -o pimix ./cmd/pimix                          → 二进制 ~10MB
2. go build -o mock-gateway ./cmd/mock-gateway            → 二进制 ~7MB
3. ./mock-gateway --auto-approve 500ms &                  → 监听 127.0.0.1:8888
4. HOME=$SMOKE ./pimix --version                          → 触发 ca.{key,pem} 生成
5. HOME=$SMOKE PIMIX_GATEWAY_URL=http://.. ./pimix login  → 完整 device flow:
     - POST /v1/cli/auth/start → state + approval_url
     - GET  /v1/cli/auth/poll  → long-poll → approved + payload
     - 严格校验 payload 白名单
     - 备份原 ~/.claude.json → ~/.pimix/configbackups/<ts>-<rand>/manifest.json
     - 字段级 merge 写 ~/.claude.json(只动 oauthAccount + hasCompletedOnboarding)
     - 写 ~/.claude/.credentials.json(sk-pimix- 前缀)
     - 写 ~/.pimix/state.json(session_key + device_id + expires)
6. HOME=$SMOKE ./pimix status                             → login: yes / gateway 来源标注
7. HOME=$SMOKE ./pimix login                              → 二次幂等,立即"已登录"退出
```

## 三、测试覆盖

```text
Total: 50+ test cases across 8 packages.

internal/auth/    8 个(start/poll/payload/keypair)
internal/ca/      6 个(生成、CA 字段断言、幂等、缺失重生成、损坏重生成)
internal/cli/     4 个(setup helpers)
internal/config/  4 个(env > file > default 优先级)
internal/creds/   9 个(merge 字段保留、备份、quarantine)
internal/proxy/   8 个(签名 round-trip、leaf 签发、端到端 MITM)
internal/spawn/   8 个(claude 定位 + env merge + exit code 传播)
internal/state/   6 个(原子读写)

run: `go test ./...`
```

加 1 个端到端集成测(`scripts/e2e.sh`):11 个 verification step,跑全 onboarding 闭环。

## 四、刻意延后的事项(留给 M2+)

- **桌面 App 拦截**(asar patch / pf rdr / vm-proxy)— spec Non-Goals,M4+
- **daemon 强托管**(systemd / launchd 注册自启)— `pimix daemon/stop/logs` 占位,M2
- **自更新**(`pimix update` 读 https://dl.pimix.ai/stable.json)— M3
- **uninstall 完整还原链路**(用 BackupManifest 把 ~/.claude.json 还原)— M3
- **Windows 实施**— release.yml 已留交叉编译路径但 M1 不验证
- **多组织切换**(`pimix org use <id>`)— 延后
- **i18n 翻译**(架构预留,M1 中文文案硬编码)

## 五、Open Questions 现状

design.md 里登记的 4 个 OQ,M1 实施期间没有阻塞,留作 server 实施时再定:

- **OQ-C1** `session_key` 与 device key 的具体绑定 — server 实施前 RFC 化;client 把 `session_key` 视为不透明字符串存 state.json
- **OQ-C2** `pimix status` 输出加 `--json` 选项 — M2
- **OQ-C3** install.sh 默认 `--install-claude` 行为 — 保留 reclaude 同款,允许 `--no-install-claude` 关闭
- **OQ-C4** `pimix logout` 还原 ~/.claude.json — M3 与 uninstall 一起做

## 六、Archive 顺序铁律(实施完成后,且仅当)

按 CLAUDE.md §四 + 本 change spec tasks.md §5:

```sh
# Step 1: client 仓先 archive(本仓)
cd /Users/setonlin/my-workspace/private/pimix-claude-client
openspec archive feat-bootstrap-cli-onboarding-client

# Step 2: 仅在 step 1 完成后,specs 仓后 archive
cd /Users/setonlin/my-workspace/private/pimix/docs
openspec archive feat-bootstrap-cli-onboarding
```

**绝不能反**——契约不能领先于实施。
