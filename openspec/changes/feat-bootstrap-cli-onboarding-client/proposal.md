# feat-bootstrap-cli-onboarding-client

Related: /Users/setonlin/my-workspace/private/pimix/docs/openspec/changes/feat-bootstrap-cli-onboarding

> 本 change 是 specs 仓总 change(上方 Related)的客户端本端落地。所有跨端契约(device 授权 flow / approved payload / 数据面签名头 / `claude_json_patch` 字段集 / 备份 manifest)在总 change 中规定;本 change 只规范**客户端 Go 实现**该契约的 capability。

## Why

`pimix-claude-client` 仓首个真实 change。当前仓内 `openspec/specs/` 完全空白,本 change 同时:

1. 落地总 change(契约层)在客户端的实现职责
2. 首次为客户端仓写入本端 `cli-runtime` capability,确立 Go 模块的 spec 入口

参考实现:reclaude v1.0.6,实测档案见 [pimix/docs/reclaude-probe.md](../../../../pimix/docs/reclaude-probe.md);本仓既有逆向笔记([our-claude-new/docs/client-vs-reclaude.md](../../../../our-claude-new/docs/client-vs-reclaude.md))与重写方案([our-claude/refactoring/02-client-go-rewrite.md](../../../../our-claude/refactoring/02-client-go-rewrite.md))给出 Go 模块拆分(cli/proxy/creds/ca/spawn)的蓝图。

## What Changes

- **新增 Go 模块脚手架**:`cmd/pimix/main.go` + `internal/{cli,config,paths,ca,proxy,creds,spawn,state,version}/`
- **新增 CLI 命令**:`pimix setup` / `pimix login` / `pimix run` / `pimix status`(本期 M1 范围;`unsetup` / `logout` / `update` / `uninstall` / `daemon` / `stop` / `logs` 留占位子命令但不实施)
- **新增 install.sh**:Linux/macOS 一行装,平台·架构探测、SHA256 校验、`--no-install-claude` / `--force` / `--uninstall` flags,最后调用 `pimix setup -y`
- **新增本地 CA 与 MITM 代理**:首跑生成 `~/.pimix/ca.{key,pem}`(ECDSA P-256,10 年),本地 HTTPS 代理监听 127.0.0.1 随机端口,改 host + 注 X-Pimix-* 签名头
- **新增凭证落地逻辑**:`~/.claude.json` 字段级 merge(白名单 6 字段),`~/.claude/.credentials.json` 整文件覆盖,写前备份到 `~/.pimix/configbackups/<ts>-<rand>/` + `manifest.json`
- **新增 `pimix run` spawn 逻辑**:拉起 `claude` 子进程,注入 `HTTPS_PROXY` + `NODE_EXTRA_CA_CERTS` + `SSL_CERT_FILE` 三 env
- **不实施**(本期延后):桌面 App / pf rdr / asar patch / daemon 强托管 / 自更新 / Windows 平台

## Capabilities

### New Capabilities

- `cli-runtime`: 客户端 Go 二进制的运行时职责——CLI 命令面、本地 CA 与代理、设备授权流程实现、凭证落地与备份、`claude` 子进程拉起。该 capability 实现 specs 仓 `contracts-client-server` 中所有"客户端 MUST/SHALL" 条款。

### Modified Capabilities

(无既有 capability)

## Impact

- **本仓代码**:新建 Go module,所有路径如上文"What Changes"
- **install.sh 分发渠道**:本期假定占位 CDN(`https://dl.pimix.ai/<ver>/pimix-<os>-<arch>`),正式 CDN 由运维另行配置
- **依赖**:零外部 Go 依赖目标(仅标准库 + `golang.org/x/crypto` 用于 ECDSA);二进制 `CGO_ENABLED=0`
- **平台**:本期目标 **macOS amd64 + arm64、Linux amd64 + arm64 共 4 平台**;Windows 留交叉编译目标但不在本期验收范围
- **测试**:M1 跑通"setup → login(对接 mock 后端) → run claude" 端到端;mock 后端用 `PIMIX_GATEWAY_URL` env 指向本地 stub server(server 仓未实施期间的临时方案)
- **风险**:server 仓未实施 `/v1/cli/auth/*` → 本 change 无法跑真链路 e2e,仅能用 mock 验证。详见 design.md OQ
