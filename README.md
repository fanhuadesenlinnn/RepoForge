# RepoForge

RepoForge 是一个面向离线、内网和隔离网络环境的 **多系统、多架构 Linux 软件源制作与分发工具**。

它结合了**本机原生包管理器求解（100% 依赖准确）**、**纯 Go 并发镜像与 DEB 索引引擎（零外部依赖、极速同步）**与**跨平台双模式（无容器直连 + Docker/Podman 容器）**，让一台机器即可为整个内网的 RPM / DEB、x86_64 / ARM64 机器制作、瘦身导出并单进程统一托管离线软件源。

## 核心特点

- **单一极简配置**：只有 1 个 `config/config.yaml`，同时支持单机快速制作与多系统/多架构批量配置；软件名、本地 `.rpm`/`.deb` 文件与目录直接混写自动识别。
- **4 种包同步策略**：支持按需指定软件（`none`）、当前系统或离线快照升级（`upgrade`）、同步上游源全部最新包（`newest`）、同步上游源所有包含历史版（`all`）。
- **分目录多系统多架构**：按 `repos/<系统名>/<架构>/` 严格隔离，支持 `arch: [x86_64, aarch64]` 自动展开与 `$arch` / `$releasever` 变量替换。
- **跨发行版制作（支持 Arch Linux 等任意系统）**：
  - **无容器直连**：在 Arch Linux 等系统上安装 `dnf` 或 `apt-get`，配置 `backend` + `upstream_repos` 即可直接制作；`sync: newest|all` 更是纯 Go 零依赖直接并发拉取。
  - **容器化兜底（`--target`）**：无需安装 `dnf`/`apt`，自动调用 `docker`/`podman`（含 `--platform` 跨架构）在目标发行版容器内制作。
- **单进程多源托管 + 一行命令接入**：一个 `repoforge server` 同时托管所有 RPM/DEB/多架构源；内置首页总览与 `/setup.sh`，客户端执行 `curl -fsSL http://<ip>:8080/setup.sh | sudo sh` 自动识别系统与架构一步接入。
- **极速与瘦身**：
  - 纯 Go 多核并发生成 DEB `Packages`/`Packages.gz`（免 `dpkg-scanpackages`）；`createrepo_c` 多核+缓存；零 fork 统计；硬链接零拷贝导入；自动清理同包旧版本。
  - 缓存目录自动与分发目录隔离；`repoforge export` 支持 `--since manifest.json` **增量差量导出**。
  - 离线机 `repoforge use --only` 自动安全备份并屏蔽公网源（DEB 仅刷新本机源，断网 1 秒完成绝不超时），`--disable` 一键还原。

## 快速开始

### 1. 在线制作

```bash
# 方式 A：直接混写软件名与本地包/目录（自动下载全部依赖并生成索引）
repoforge make vim curl ./my-rpms/

# 方式 B：制作当前系统升级源（或按离线机快照精准制作）
repoforge make --upgrade
repoforge make --upgrade --from-snapshot host.snap

# 方式 C：同步上游源全部最新包 / 所有包
repoforge make --sync newest
repoforge make --sync all

# 方式 D：在 Arch Linux 等任意系统上跨发行版/跨架构制作
repoforge make --target rockylinux:9 --arch aarch64 vim curl
repoforge make --backend rpm --arch x86_64 --releasever 9 \
  --upstream https://mirrors.tuna.tsinghua.edu.cn/rocky/9/BaseOS/x86_64/os/ vim

# 方式 E：初始化唯一配置文件 config/config.yaml，批量制作多系统/多架构源
repoforge init
vi config/config.yaml
repoforge make --dry-run   # 预览制作矩阵
repoforge make             # 一键全部制作
```

### 2. 瘦身导出到离线机（支持增量差量包）

```bash
# 首次全量瘦身导出（自动排除 cache/ 和 logs/）
repoforge export -o offline-full.tar.gz --manifest v1.json

# 后续仅导出新增/变更的包与最新索引
repoforge export -o offline-delta.tar.gz --since v1.json --manifest v2.json
```

### 3. 离线机启用与局域网多源托管

```bash
# 选项 1：仅本机使用（--only 自动屏蔽公网源，断网直接 dnf/apt install，--disable 一键还原）
sudo repoforge use --only

# 选项 2：单进程托管 repos/ 下所有系统与架构源
sudo repoforge server enable
repoforge server status

# 其他内网机器一行命令自动接入（自动匹配对应系统与架构源）
curl -fsSL http://<server-ip>:8080/setup.sh | sudo sh
```

### 4. 离线机快照精准升级（无需同构在线机）

```bash
# 离线机导出已装包快照（仅几十 KB）
repoforge snapshot -o host.snap

# 带到联网机为该离线机精准制作升级源
repoforge make --upgrade --from-snapshot host.snap
```

## 目录结构（多系统多架构隔离）

```text
repos/
├── rocky-9/
│   ├── x86_64/          # 独立 RPM 源（含 repodata/）
│   └── aarch64/         # 独立 RPM 源（含 repodata/）
└── debian-12/
    ├── amd64/           # 独立 DEB 源（含 Packages / Packages.gz）
    └── arm64/           # 独立 DEB 源（含 Packages / Packages.gz）
```

## 开发与验证

需要 Go 1.24+：

```bash
make check   # gofmt + go test -race ./... + go vet ./...
make build   # 编译瘦身静态二进制 bin/repoforge
```
