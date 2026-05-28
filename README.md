# pimix-claude-client

our-claude-x 的**客户端①**。对外分发、运行在用户机器上。

- **技术栈**：Go，×5 平台
- **职责**：设备 keypair 登录、本地 MITM + `HTTPS_PROXY` 注入、合成凭证 + `~/.claude.json` 身份同步（写前备份）、每请求 nonce 签名、自更新
- **分发**：`install.sh` / 对象存储·CDN

## 运行态（热路径）
```
claude → 本地 MITM 代理 → [公网 HTTPS + 设备签名 + X-Nonce] → 接入网关②
```

## 安全边界
客户端**会被逆向**，因此**不含任何真凭证 / 服务端护城河代码**：
> 真订阅凭证永不下发，客户端只持"让 Claude 以为已登录"的合成凭证 + 设备密钥；真 Bearer 由服务端注入。

与服务端仓库严格隔离，发布节奏独立。

## 关联仓库
- 服务端：[`pimix-claude-server`](https://github.com/pimix-hk/pimix-claude-server)（Java，真 Bearer 在此注入）
- 前端：[`pimix-claude-frontend`](https://github.com/pimix-hk/pimix-claude-frontend)（React）

## 状态
M1（仅 CLI；桌面 App 列后续）。架构总览见 L0 大框架文档 `x-system-architecture.html`。
