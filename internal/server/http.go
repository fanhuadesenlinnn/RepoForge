package server

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fanhuadesenlinnn/RepoForge/internal/backend"
	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
)

// Handler returns a read-only multi-repository HTTP handler that dynamically
// serves all RPM/DEB/multi-arch repositories under root, plus:
//   - GET /          : live HTML overview of all hosted repos & setup commands
//   - GET /setup.sh  : smart one-line client installer matching client OS & arch
func Handler(root string, directoryListing bool) (http.Handler, error) {
	resolvedRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("软件源根目录不可用 %s: %w", root, err)
	}
	fileServer := http.FileServer(http.Dir(resolvedRoot))

	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet && request.Method != http.MethodHead {
			response.Header().Set("Allow", "GET, HEAD")
			http.Error(response, "只允许 GET 和 HEAD", http.StatusMethodNotAllowed)
			return
		}

		if request.URL.Path == "/setup.sh" {
			serveSetupScript(response, request, resolvedRoot)
			return
		}

		if request.URL.Path == "/" && directoryListing {
			serveIndexDashboard(response, request, resolvedRoot)
			return
		}

		target, err := secureTarget(resolvedRoot, request.URL.Path)
		if err != nil {
			http.Error(response, "禁止访问", http.StatusForbidden)
			return
		}
		info, err := os.Stat(target)
		if os.IsNotExist(err) {
			http.NotFound(response, request)
			return
		}
		if err != nil {
			http.Error(response, "读取文件失败", http.StatusInternalServerError)
			return
		}
		if info.IsDir() {
			if !directoryListing {
				http.Error(response, "目录浏览已关闭", http.StatusForbidden)
				return
			}
			fileServer.ServeHTTP(response, request)
			return
		}
		http.ServeFile(response, request, target)
	}), nil
}

func requestBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if host == "" {
		host = "127.0.0.1:8080"
	}
	return scheme + "://" + host
}

func serveIndexDashboard(w http.ResponseWriter, r *http.Request, resolvedRoot string) {
	repos, _ := config.DiscoverReposInDir(resolvedRoot)
	baseURL := requestBaseURL(r)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	var b strings.Builder
	b.WriteString("<!doctype html><html><head><meta charset=\"utf-8\"><title>RepoForge LAN Mirror</title>")
	b.WriteString("<style>body{font-family:system-ui,sans-serif;max-width:960px;margin:2rem auto;padding:0 1rem;color:#222}code,pre{background:#f4f4f4;padding:.2rem .4rem;border-radius:4px}pre{padding:.8rem;overflow:auto}table{border-collapse:collapse;width:100%;margin-top:1rem}th,td{border:1px solid #ddd;padding:.5rem .75rem;text-align:left}th{background:#fafafa}</style>")
	b.WriteString("</head><body><h1>RepoForge 局域网软件源</h1>")
	fmt.Fprintf(&b, "<p>一键自动接入（自动识别客户端发行版与架构）：</p><pre>curl -fsSL %s/setup.sh | sudo sh</pre>", html.EscapeString(baseURL))

	if len(repos) == 0 {
		b.WriteString("<p>暂无已制作的软件源。</p>")
	} else {
		b.WriteString("<table><thead><tr><th>仓库</th><th>格式</th><th>架构</th><th>包数</th><th>地址</th><th>指定接入</th></tr></thead><tbody>")
		for _, repo := range repos {
			ext := ".rpm"
			if repo.Backend == "deb" {
				ext = ".deb"
			}
			cnt, _, _ := backend.CountRepoPackages(repo.PackageDir, ext)
			repoURL := baseURL + "/" + repo.URLPath + "/"
			setupCmd := fmt.Sprintf("curl -fsSL '%s/setup.sh?repo=%s' | sudo sh", baseURL, url.QueryEscape(repo.Name))
			arch := repo.Arch
			if arch == "" {
				arch = "-"
			}
			fmt.Fprintf(&b, "<tr><td>%s</td><td>%s</td><td>%s</td><td>%d</td><td><a href=\"/%s/\">%s</a></td><td><code>%s</code></td></tr>",
				html.EscapeString(repo.Name),
				html.EscapeString(repo.Backend),
				html.EscapeString(arch),
				cnt,
				html.EscapeString(repo.URLPath),
				html.EscapeString(repoURL),
				html.EscapeString(setupCmd),
			)
		}
		b.WriteString("</tbody></table>")
	}
	b.WriteString("</body></html>")
	_, _ = w.Write([]byte(b.String()))
}

func serveSetupScript(w http.ResponseWriter, r *http.Request, resolvedRoot string) {
	repos, _ := config.DiscoverReposInDir(resolvedRoot)
	baseURL := requestBaseURL(r)
	explicit := strings.TrimSpace(r.URL.Query().Get("repo"))

	var repoLines strings.Builder
	for _, repo := range repos {
		fmt.Fprintf(&repoLines, "%s|%s|%s|%s\n", repo.Name, repo.Backend, repo.Arch, repo.URLPath)
	}

	script := fmt.Sprintf(`#!/bin/sh
set -eu

BASE_URL=%q
EXPLICIT_REPO=%q
REPOS_DATA=$(cat <<'__REPOFORGE_REPOS__'
%s__REPOFORGE_REPOS__
)

if [ "$(id -u)" -ne 0 ]; then
  echo "[RepoForge] 请使用 root 权限运行，例如: curl -fsSL $BASE_URL/setup.sh | sudo sh" >&2
  exit 1
fi

HOST_BACKEND=""
if command -v dnf >/dev/null 2>&1 || command -v yum >/dev/null 2>&1; then
  HOST_BACKEND="rpm"
elif command -v apt-get >/dev/null 2>&1; then
  HOST_BACKEND="deb"
else
  echo "[RepoForge] 未识别到 dnf/yum 或 apt-get" >&2
  exit 1
fi

RAW_ARCH=$(uname -m)
case "$RAW_ARCH" in
  x86_64|amd64)
    RPM_ARCH="x86_64"; DEB_ARCH="amd64" ;;
  aarch64|arm64)
    RPM_ARCH="aarch64"; DEB_ARCH="arm64" ;;
  *)
    RPM_ARCH="$RAW_ARCH"; DEB_ARCH="$RAW_ARCH" ;;
esac
HOST_ARCH="$RPM_ARCH"
[ "$HOST_BACKEND" = "deb" ] && HOST_ARCH="$DEB_ARCH"

OS_ID=""
if [ -r /etc/os-release ]; then
  OS_ID=$(. /etc/os-release && printf '%%s' "${ID:-}" | tr '[:upper:]' '[:lower:]')
fi

MATCH=""
if [ -n "$EXPLICIT_REPO" ]; then
  MATCH=$(printf '%%s\n' "$REPOS_DATA" | awk -F'|' -v want="$EXPLICIT_REPO" -v arch="$HOST_ARCH" '
    $1 == want { print; exit }
    $1 == (want "/" arch) { print; exit }
  ')
else
  MATCH=$(printf '%%s\n' "$REPOS_DATA" | awk -F'|' -v b="$HOST_BACKEND" -v a="$HOST_ARCH" -v os="$OS_ID" '
    $2 == b && ($3 == a || $3 == "") && os != "" && index(tolower($1), os) > 0 { print; exit }
  ')
  if [ -z "$MATCH" ]; then
    MATCH=$(printf '%%s\n' "$REPOS_DATA" | awk -F'|' -v b="$HOST_BACKEND" -v a="$HOST_ARCH" '
      $2 == b && ($3 == a || $3 == "") { print; exit }
    ')
  fi
fi

if [ -z "$MATCH" ]; then
  echo "[RepoForge] 未找到匹配当前系统 ($HOST_BACKEND/$HOST_ARCH) 的软件源。可用源：" >&2
  printf '%%s\n' "$REPOS_DATA" | awk -F'|' 'NF>=4 { printf "  - %%s (%%s/%%s)\n", $1, $2, $3 }' >&2
  echo "可使用 ?repo=<名称> 显式指定。" >&2
  exit 1
fi

REPO_NAME=$(printf '%%s' "$MATCH" | cut -d'|' -f1)
REPO_BACKEND=$(printf '%%s' "$MATCH" | cut -d'|' -f2)
REPO_URL_PATH=$(printf '%%s' "$MATCH" | cut -d'|' -f4)
FULL_URL="$BASE_URL/$REPO_URL_PATH"

echo "[RepoForge] 正在接入软件源: $REPO_NAME ($REPO_BACKEND) -> $FULL_URL"
if [ "$REPO_BACKEND" = "rpm" ]; then
  cat > /etc/yum.repos.d/repoforge-lan.repo <<EOF
[repoforge-lan]
name=RepoForge LAN ($REPO_NAME)
baseurl=$FULL_URL
enabled=1
gpgcheck=0
EOF
  MGR=$(command -v dnf || command -v yum)
  "$MGR" makecache --disablerepo="*" --enablerepo="repoforge-lan"
  echo "[RepoForge] 接入完成！现在可执行: $MGR install --disablerepo=\"*\" --enablerepo=\"repoforge-lan\" <软件包>"
else
  cat > /etc/apt/sources.list.d/repoforge-lan.list <<EOF
deb [trusted=yes] $FULL_URL ./
EOF
  apt-get update -o Dir::Etc::sourcelist=/etc/apt/sources.list.d/repoforge-lan.list -o Dir::Etc::sourceparts=- -o APT::Get::List-Cleanup=0
  echo "[RepoForge] 接入完成！现在可执行: apt-get install <软件包>"
fi
`, baseURL, explicit, repoLines.String())

	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	_, _ = w.Write([]byte(script))
}

// Serve runs the foreground repository HTTP server until the context is canceled.
func Serve(ctx context.Context, listen, root string, directoryListing bool) error {
	handler, err := Handler(root, directoryListing)
	if err != nil {
		return err
	}
	httpServer := &http.Server{
		Addr:              listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	errs := make(chan error, 1)
	go func() {
		errs <- httpServer.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdownCtx)
	case err := <-errs:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf(`HTTP 服务启动失败，监听地址 %s

解决建议：
1. 请检查端口是否被占用；
2. 可使用 ss -lntp 查看监听端口；
3. 或修改 config/config.yaml 中的 server.listen: %w`, listen, err)
	}
}

func secureTarget(root, requestPath string) (string, error) {
	decoded, err := url.PathUnescape(requestPath)
	if err != nil || strings.ContainsRune(decoded, '\x00') {
		return "", errors.New("invalid path")
	}
	for _, segment := range strings.Split(strings.ReplaceAll(decoded, "\\", "/"), "/") {
		if segment == ".." {
			return "", errors.New("path traversal")
		}
	}
	relative := strings.TrimPrefix(filepath.Clean(filepath.FromSlash(decoded)), string(filepath.Separator))
	return filepath.Join(root, relative), nil
}
