# 自己部署同步服务

不想把任务放在官方服务器上，可以自己跑一份同步服务，各平台的客户端登录时填上它的地址就行。它是一个 Go 写的程序，数据在一个 SQLite 文件里，附件是旁边的一个文件夹，不需要别的数据库；个人用的话，最小的云服务器就够。

两种装法选一种：[用 Docker](#1-用-docker)（带好了自动 HTTPS，推荐），或者[直接运行](#2-直接运行)。

## 要准备的

- 一台一直开着的机器，手机和电脑都连得上它。
- 一个域名（比如 `todo.example.com`），解析到这台机器，而且 80 和 443 端口从外面能访问，用来自动申请 HTTPS 证书。

**要用 HTTPS**：密码和任务都经过这条连接。安卓正式版也不连明文的 `http://` 地址。

## 1. 用 Docker

要 Docker 和 Compose 2.24 以上（`docker compose version` 看版本）。没有现成的镜像，第一次启动时在本机编。

```sh
git clone https://github.com/kadaliao/opentodo.git
cd opentodo/server/deploy
echo 'OPENTODO_DOMAIN=todo.example.com' > .env     # 换成你的域名
docker compose up -d --build
```

- 下载 Go 模块很慢或失败时，先换个代理编：`docker compose build --build-arg GOPROXY=https://goproxy.cn,direct`，再 `docker compose up -d`。
- 编译比运行吃内存，内存很小的服务器可能编不动。可以在自己电脑上编好镜像（`docker compose build server`，CPU 架构要和服务器一样），用 `docker save` 和 `docker load` 传过去。

打开 `https://你的域名/`，看到“同步服务运行中”就好了，接着看[在客户端里登录](#3-在客户端里登录)。没起来时看日志：`docker compose logs server caddy`。

`compose.yaml` 起两个容器：

- `server`：同步服务。它的端口不对外开放，只有 `caddy` 连得上。数据在 `opentodo_data` 卷里（容器里的 `/data`）。
- `caddy`：占用机器的 80 和 443 端口，自动申请和续期证书，把请求转给 `server`。

### 机器上已经有反向代理

不要起 `caddy` 那个容器，让你的反向代理转到 `server` 就行：

- **代理也在 Docker 里**：把它和 `server` 放进同一个网络，转到 `server:8686`，再把代理在这个网络里的地址写进 `OPENTODO_TRUSTED_PROXIES`。
- **代理直接跑在机器上**：给 `server` 加 `ports: ["127.0.0.1:8686:8686"]`（一定要带 `127.0.0.1`，不然端口就直接对外开放了），转到 `127.0.0.1:8686`。这时 `server` 看到的来源是 Docker 网络的网关（用 `compose.yaml` 里的网段就是 `172.30.86.1`），`OPENTODO_TRUSTED_PROXIES` 填它。

代理要设 `X-Forwarded-For`，请求体的上限至少 20 MB（附件），对 `/v1/ai/*` 不要压缩也不要缓冲。Nginx 可以这样写：

```nginx
location / {
    proxy_pass http://127.0.0.1:8686;
    proxy_set_header X-Forwarded-For $remote_addr;
    client_max_body_size 25m;
    proxy_buffering off;
    proxy_read_timeout 600s;
}
```

### OPENTODO_TRUSTED_PROXIES 是什么

登录和注册按来源 IP 限制次数（每分钟 10 次），防止有人猜密码。请求经过反向代理时，服务看到的来源都是代理，真正的来源写在代理加的 `X-Forwarded-For` 里。但谁都能自己写这个头，所以服务只相信两种来源写的：本机（`127.0.0.1`、`::1`），和 `OPENTODO_TRUSTED_PROXIES` 里列出的地址。

- 默认是空的。代理不在本机又没填时，所有人合用一份次数，一个人试多了，别人也登录不了。
- 只填代理自己的地址，比如 `172.30.86.2`；多个用逗号隔开，也可以写网段（`172.30.86.0/28`）。范围写大了，里面的任何一台机器都能冒充别的来源、绕过限制。
- 写错了服务起不来，日志里会说是哪一个。

## 2. 直接运行

适合带 systemd 的 Linux 服务器，官方服务就是这样跑的。要在自己电脑上装 Go 1.27 以上，并且能用 ssh 登上服务器、用 sudo（脚本编的是 x86-64 的程序）：

```sh
git clone https://github.com/kadaliao/opentodo.git
cd opentodo/server
OPENTODO_HOST=<ssh 主机> ./deploy/deploy.sh --setup
```

它建一个专用用户、装好服务和每天的数据库备份，服务只监听 `127.0.0.1:8686`。再在服务器上装 [Caddy](https://caddyserver.com/docs/install)，照 `server/deploy/Caddyfile.snippet` 加一个站点，把域名换成你的，重载 Caddy。代理就在本机，不用填 `OPENTODO_TRUSTED_PROXIES`。

想自己安排的话，在 `server/` 下编出程序，怎么放都行：

```sh
CGO_ENABLED=0 go build -o opentodo-server ./cmd/opentodo-server
./opentodo-server -addr 127.0.0.1:8686 -db /路径/opentodo.db
```

文件放在哪、怎么看日志，见[开发文档](development.md#6-部署和运维)。

## 3. 在客户端里登录

1. 打开登录或注册的界面（电脑上点侧栏底部的“登录以同步”，手机上在设置里）。
2. 点开“服务器”，填 `https://你的域名`。
3. 第一台设备点“注册”，用邮箱和密码建一个账号。邮箱只当用户名，不会收到邮件。
4. 别的设备填同一个服务器，用同一个账号登录。

还没登录过的设备，本机已有的任务会在登录后传上去。已经登录官方服务的，目前没有搬过来的办法：两边的账号不相通，而退出登录会清掉这台设备上的任务。

### 注册对任何人开放

知道地址的人都能注册，目前没有关掉注册的开关，也没有找回密码。自己的账号建好以后，建议在反向代理上挡住注册：用上面的 Compose 时，把 `server/deploy/Caddyfile.compose` 里 `@register` 那两行前面的 `#` 去掉，再运行 `docker compose restart caddy`。已有的账号照常登录和同步。

## 4. 备份和恢复

要备份的有**两样**，只备份数据库会丢附件：

| | Docker | 直接运行（`deploy.sh`） |
|---|---|---|
| 数据库 | `/data/opentodo.db` | `/var/lib/opentodo/opentodo.db`，每天自动备份到 `backups/`，留 14 份 |
| 附件 | `/data/attachments/` | `/var/lib/opentodo/attachments/`，**不在**自动备份里 |

服务开着时不要直接复制数据库文件，用程序自己的备份命令。用 Docker 时（在 `server/deploy` 下）：

```sh
docker compose exec server opentodo-server -backup-dir /data/backups     # 留最近 14 份
docker compose cp server:/data/backups ./backup/
docker compose cp server:/data/attachments ./backup/
```

放进 crontab 每天跑一次（`exec` 要加 `-T`），再把 `backup/` 复制到别的机器上。附件和数据库都没有加密，备份要放在信得过的地方。

恢复数据库（`<时间>` 换成备份的文件名里的）：

```sh
docker compose stop server
docker compose run --rm --entrypoint sh server -c \
  'cp /data/backups/opentodo-<时间>.db /data/opentodo.db && rm -f /data/opentodo.db-wal /data/opentodo.db-shm'
docker compose start server
```

恢复到旧的备份以后，各设备要退出登录再重新登录，从头同步一次；退出会清掉这台设备上还没同步的改动。

`docker compose down` 不会删数据，`docker compose down -v` 会**连数据一起删掉**。

## 5. 升级

**先升级服务端，再升级客户端**：新版客户端可能会同步旧服务端不认识的数据。升级前先备份。

```sh
cd opentodo && git pull
cd server/deploy && docker compose up -d --build
```

直接运行的，`git pull` 以后在 `server/` 下再跑一次 `OPENTODO_HOST=<ssh 主机> ./deploy/deploy.sh`。

## 6. 可选的设置

都是环境变量。用 Docker 时在 `server/deploy/` 下建 `opentodo.env`，一行一个，改完 `docker compose up -d`；直接运行时写在服务器的 `/etc/opentodo/env`，改完 `sudo systemctl restart opentodo`。这个文件里有密钥，不要传到公开的地方。

- **AI 助手**：默认关着，任务和同步不受影响。填 `OPENTODO_AI_KEY` 打开，默认连 DeepSeek，换别家要一起改地址和模型，见[架构](architecture.md#ai-转发swift-版的-ai-助手用)。费用算在这个密钥的账号上，每人每天的次数有上限。不在服务器上配，也可以在客户端的“设置 › AI 助手”里填自己的服务。
- **附件**：默认打开，单个文件最大 20 MB、每个账号 200 MB、整台服务器 10 GB。磁盘小的话把总量改小：`OPENTODO_ATTACHMENTS_GLOBAL_QUOTA_BYTES`；`OPENTODO_ATTACHMENTS_ENABLED=false` 关掉附件。见[架构](architecture.md#任务附件)。
