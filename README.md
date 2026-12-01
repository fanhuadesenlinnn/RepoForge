# RepoForge

RepoForge 是一个面向离线、内网和隔离网络环境的 **Linux 软件源制作与分发工具**。

它直接调用本机成熟的包管理器（`dnf`/`yum` + `createrepo_c`，或 `apt-get` + `dpkg-scanpackages`），保证依赖求解与仓库索引 100% 准确；同时将可执行文件、配置、软件包与客户端配置收敛在同一个自包含目录中，**在线制作完成后整体复制到离线机器即可直接使用**。

## 特点

- **开箱即用**：自动识别当前 Linux 发行版、架构和包管理器（支持 Rocky / CentOS / Kylin / openEuler / Debian / Ubuntu 及各类国产发行版），无需手写上游镜像 URL 或复杂 profile。
- **极简命令**：只有 7 个核心命令，敲一次 `repoforge --help` 即可看懂全流程。
- **按需制作与系统升级**：支持命令行直接指定软件、读取 `packages.yaml`、本地 rpm/deb 目录自动补齐依赖、制作当前系统全量升级源。
- **即插即用分发**：离线机器支持一键启用本机 `file://` 源，或启动内置只读 HTTP 服务（含 systemd 托管与客户端配置自动生成）供局域网多机共享。

## 快速开始

### 1. 安装（在线机器）

从 [Releases](https://github.com/fanhuadesenlinnn/RepoForge/releases) 下载对应架构的压缩包并解压：

```bash
sudo tar -C /opt -xzf repoforge_linux_amd64.tar.gz
export PATH="/opt/repoforge/bin:$PATH"
```

### 2. 制作离线源（在线机器）

```bash
# 方式 A：直接指定要打包的软件（自动下载全部依赖并生成索引）
repoforge make vim curl

# 方式 B：初始化示例配置，编辑 config/packages.yaml 后制作
repoforge init
vi /opt/repoforge/config/packages.yaml
repoforge make

# 方式 C：把已有本地 rpm/deb 目录拷入并自动补齐缺失依赖
repoforge make --from-dir /path/to/rpms

# 方式 D：制作当前系统的全量升级离线源
repoforge make-upgrade
```

查看已制作的离线源内容：

```bash
repoforge list
```

### 3. 复制到离线机器并启用

将整个 `/opt/repoforge` 目录复制到离线机器：

```bash
scp -r /opt/repoforge root@offline-host:/opt/repoforge
```

在离线机器上二选一：

```bash
# 选项 1：仅在本机启用 file:// 离线源
sudo /opt/repoforge/bin/repoforge use

# 选项 2：作为局域网只读 HTTP 软件源（自动生成客户端 .repo / .list 配置）
sudo /opt/repoforge/bin/repoforge server enable
/opt/repoforge/bin/repoforge server status
```

## 命令一览

```text
在线制作（联网机器）:
  repoforge init                         初始化目录并生成示例配置
  repoforge make [packages...]           下载指定软件及依赖，生成离线源
  repoforge make --from-dir DIR          从本地包目录导入并补齐缺失依赖
  repoforge make-upgrade                 下载当前系统可升级包，生成升级离线源

离线使用（离线机器）:
  sudo repoforge use                     启用本机 file:// 离线源
  sudo repoforge use --disable           禁用本机离线源
  sudo repoforge use --disable --remove  禁用并删除配置文件
  repoforge server start                 前台启动只读 HTTP 软件源服务
  sudo repoforge server enable           安装并启动 systemd 常驻 HTTP 服务
  sudo repoforge server stop             停止 systemd 服务
  sudo repoforge server disable          禁用并删除 systemd 服务
  repoforge server status                查看服务状态与局域网访问地址

查看与检查:
  repoforge list                         列出本地离线源中的软件包
  repoforge check                        检查系统环境、依赖工具与仓库状态
```

## 配置文件

`repoforge init` 只生成 2 个极简配置文件（一般保持默认即可）：

- `config/packages.yaml`：直接填写软件包名列表。
- `config/config.yaml`：配置 HTTP 服务监听地址与可选制作参数（如 `include_weak_deps`、`package_dirs`）。

所有 systemd unit、`.repo` 与 `.list` 模板均内置于二进制文件中。

## 系统依赖

- **RPM 系统**：`dnf` 或 `yum`，以及 `createrepo_c`（安装：`sudo dnf install -y createrepo_c`）
- **DEB 系统**：`apt-get`，以及 `dpkg-scanpackages`（安装：`sudo apt-get install -y dpkg-dev`）

运行 `repoforge check` 可自动检查缺少的工具并给出安装命令。

## 开发

需要 Go 1.24+：

```bash
go test -race ./...
go vet ./...
go build -o bin/repoforge .
```
