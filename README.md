# pimix-claude-client

pimix-claude 的**客户端①**。对外分发、运行在用户机器上。

## 一键安装(M1 demo)

> demo 服务端: `http://47.86.37.91:8888`(URL 已烤进二进制,无需配置 env)
> 推荐在干净的 Linux 测试机上跑(VPS / Docker / 全新装的 Ubuntu)

```sh
# 1. 装 Node + Claude Code CLI (国内 npm 镜像)
curl -fsSL https://deb.nodesource.com/setup_20.x | sudo -E bash -
sudo apt-get install -y nodejs
sudo npm install -g @anthropic-ai/claude-code --registry=https://registry.npmmirror.com

# 2. 装 pimix (一行装,从 GitHub Release 拉对应平台二进制)
curl -fsSL https://github.com/explore-s/pimix-claude-client-demo/releases/latest/download/install.sh | bash
source ~/.profile

# 3. 用
pimix login
# → 终端打印 approval URL,任何浏览器(电脑/手机)打开 → 点"批准"
pimix run -- -p "Say hello in one sentence."
# → Claude 真实回答
```

### 高级用法

```sh
pimix --version           # 看版本
pimix status              # 看当前 session / gateway / claude 路径
pimix run -- <claude args>  # 任意 claude 参数透传
```

### 升级 / 重装

```sh
curl -fsSL https://github.com/explore-s/pimix-claude-client-demo/releases/latest/download/install.sh | bash -s -- --force
```

### 重新登录(session 过期 / server 重启 / 切账号)

```sh
rm -f ~/.pimix/state.json
pimix login
```

### 切到自己的 server

```sh
# 临时(当前 shell):
export PIMIX_GATEWAY_URL=http://your-server:port
# 永久:写进 ~/.bashrc
echo 'export PIMIX_GATEWAY_URL=http://your-server:port' >> ~/.bashrc
```

### 卸载(M3 完整 uninstall 未实施,M1 手动)

```sh
rm -rf ~/.pimix ~/.local/bin/pimix
# 如果需要恢复登录前的 ~/.claude.json:从 ~/.pimix/configbackups/<最新>/ 找
```

---

## 项目说明

- **技术栈**:Go(1.26+,单静态二进制,`CGO_ENABLED=0`)× 4 平台(linux/amd64, linux/arm64, darwin/amd64, darwin/arm64)
- **职责**:设备 keypair 登录、本地 MITM + `HTTPS_PROXY` 注入、合成凭证 + `~/.claude.json` 身份同步(写前备份)、每请求 nonce+sha256+ed25519 签名、自更新(M3)
- **分发**:`install.sh` / 对象存储·CDN

## 运行态(热路径)

```
claude → 本地 MITM 代理 → [公网 HTTPS + 设备签名 + X-Pimix-*] → 接入网关 ②
```

## 安全边界

客户端**会被逆向**,因此**不含任何真凭证 / 服务端护城河代码**:

> 真订阅凭证永不下发,客户端只持"让 Claude 以为已登录"的合成凭证 + 设备密钥;真 Bearer 由服务端注入。

与服务端仓库严格隔离,发布节奏独立。

## 关联仓库

- 服务端:[`pimix-claude-server`](https://github.com/pimix-hk/pimix-claude-server)(Java,真 Bearer 在此注入)
- 前端:[`pimix-claude-frontend`](https://github.com/pimix-hk/pimix-claude-frontend)(React)
- 跨端契约:`pimix/docs/openspec/specs/contracts-client-server/`

## 状态

**M1 完成**(2026-05-30,实现 change `feat-bootstrap-cli-onboarding-client`):

| 子命令 | 实施 |
|---|---|
| `setup` | ✓ 安装到 `~/.local/bin/pimix` + 改 `~/.profile`/`~/.zshrc` PATH(不调 sudo,不动 `~/.claude*`) |
| `login` | ✓ device-auth flow + 字段级 merge `~/.claude.json` + 写合成 `~/.claude/.credentials.json` |
| `run` | ✓ 启本地 MITM 代理(127.0.0.1:随机端口)+ spawn claude + 4 头签名注入 |
| `status` | ✓ 显示 session / gateway 来源 / claude 定位 / 文件存在性 |
| `unsetup` / `logout` / `update` / `uninstall` / `daemon` / `stop` / `logs` | 占位(M2/M3) |

桌面 App 拦截、Windows 平台、daemon 强托管列后续。架构总览见 [`docs/architecture.md`](docs/architecture.md)。

## 安装与使用(M1 演示)

```sh
# 远端发布后(M3):
curl -fsSL https://dl.pimix.ai/install.sh | bash

# 本地 dev(对接 mock gateway):
go build -o pimix ./cmd/pimix
go build -o mock-gateway ./cmd/mock-gateway

./mock-gateway --addr 127.0.0.1:8899 --auto-approve 2s &

export PIMIX_GATEWAY_URL=http://127.0.0.1:8899
./pimix login          # device-auth flow 跑通,合成凭证落地
./pimix status         # 显示 session / gateway / claude 定位
./pimix run -- -p "hello"   # 启代理 + spawn claude(需真 claude CLI)
```

完整 e2e:`bash scripts/e2e.sh`(在隔离 `HOME=/tmp/pimix-e2e-*` 下,不影响真实环境)。

## 开发

```sh
go test ./...                                  # 全部单测
go test ./internal/<pkg>/... -v                # 单包详细
bash scripts/e2e.sh                            # 端到端 smoke test
```

CI:`.github/workflows/release.yml` — 4 平台交叉编译 + sha256 manifest + Linux 上跑 `go test ./...`。
