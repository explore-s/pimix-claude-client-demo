# pimix-claude-client 架构图(稳态)

> **本文是 client 仓的稳态架构参考**。
>
> 源头来自 change `feat-bootstrap-cli-onboarding-client` 的 `design.md`(M1);该 change archive 后 design.md 进入 `openspec/changes/archive/`,本文是它的"稳态副本",方便随时翻看,不必每次 archive 后去翻历史 change 目录。
>
> **维护约定**:
> - 架构本身演进(模块拆分、数据流变化、新增组件)时,**先在新 change 的 design.md 改图,通过 propose 流程评审**;archive 后再同步刷新本文
> - 不要直接改本文跳过 OpenSpec 流程——会导致 design 与稳态架构漂移
> - 本文不画细到方法级——那是代码注释和单测自己的事
>
> _最后同步:M1 / 2026-05-30_

## 模块依赖图(静态)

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

## 数据流图(运行态 `pimix run -- -p "hello"`)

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

## 另两个流程的浓缩描述

- **setup**:cmd/pimix → cli/setup → paths/(找 `~/.local/bin`)→ 复制自身二进制 + 改 `~/.profile` 加 PATH。**不碰网络、不碰 `~/.claude*`、不调 sudo**
- **login**:cli/login → ca/(首跑生成 root CA)+ auth/(首跑生成 device keypair)→ auth/start 上报指纹+pubkey → 服务端返 `{state, approval_url}` → stdout 打印 URL + 阻塞 → auth/poll 长连接等推送 → 收到 approved → creds/ 备份+merge+quarantine → state/ 写 state.json

## 图上看不出来的设计要点

1. **CA / device keypair 是首跑触发的**(不在 setup 触发),所以 `pimix --version` 都会生成。这是 spec 里的硬约束(`ca/ 模块实施` Requirement 第 1 个 Scenario)
2. **代理只绑 127.0.0.1**,不暴露其他网络接口(端口安全约束在 `run 子命令实施` Requirement 的"代理端口隔离" Scenario)
3. **子进程退出 = 代理同步退出**,无 daemon 残留进程
4. **MITM 信任链**:claude(Node) ← `NODE_EXTRA_CA_CERTS` ← `~/.pimix/ca.pem`(自签) ← signs ← leaf for `api.anthropic.com`(proxy 即时签发)
5. **签名链**:device.key(Ed25519,login 时生成)签名 4 头 → gateway 用上报的 device.pub 验签

## 相关文档

- 跨端契约(client ↔ server 双签头、device flow、payload schema、备份/merge/quarantine 契约语义): [pimix/docs/openspec/specs/contracts-client-server/spec.md](../../pimix/docs/openspec/specs/contracts-client-server/spec.md)(archive 后路径)
- 本端 spec(模块实施约束、CLI 命令面、占位命令): `openspec/specs/cli-runtime/spec.md`(archive 后路径)
- reclaude v1.0.6 实测档案(本架构的决策依据): [pimix/docs/reclaude-probe.md](../../pimix/docs/reclaude-probe.md)
- Go 模块拆分蓝图: [our-claude/refactoring/02-client-go-rewrite.md](../../our-claude/refactoring/02-client-go-rewrite.md)
