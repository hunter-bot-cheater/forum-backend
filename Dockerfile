# 后端镜像：Go 编译出静态二进制，再塞进最小运行镜像。
#
# 为什么先编译再拷进 alpine，而不是直接用 golang 镜像跑 go run：
#   - golang 镜像 800MB 起步，构建工具链在运行期完全用不上；
#   - CGO_ENABLED=0 编出来的二进制不依赖 libc，换任意 linux 基础镜像都能跑。
#
# 前端不在这里构建：静态文件由 nginx 镜像托管（见 deploy/web.Dockerfile），
# 一个容器只跑一个进程，日志、重启、横向扩容都简单。

FROM golang:1.26-alpine AS build

WORKDIR /src

# 先只拷依赖清单再 download：只要 go.mod/go.sum 没变，这一层就能命中缓存，
# 改业务代码时不用重新拉一遍模块。
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# -trimpath 去掉本机绝对路径，-s -w 去掉符号表与调试信息，
# 二进制大约能小三分之一，代价是线上 panic 栈没有行号，需要时用不带 -s 的版本复现。
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/forum-server ./cmd/server \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/forum-migrate ./cmd/migrate

FROM debian:bookworm-slim

# 运行镜像从 alpine 换成 debian-slim，只为一件事：LibreOffice。
# alpine 没有可用的 LibreOffice 包（musl 与 glibc 的差距太大），
# 而 .ppt / .doc 转 PDF 只能靠它。二进制本身是 CGO_ENABLED=0 静态编译的，
# 换基础镜像不影响它。
#
# 体积账：alpine 约 15 MB，这个镜像约 500 MB，其中 LibreOffice 约 400 MB、
# 中文字体约 20 MB。磁盘还剩 28 GB，代价可以接受；换来的是老课件能直接看。
#
# 只装 impress 与 writer，不装整个 libreoffice 套件：
# calc（表格）与 base（数据库）用不上，装上只是白白多几百 MB。
#
# fonts-wqy-* 不是可选项：不装中文字体时，转出来的中文全是方块。
# 这一点是实测发现的——第一次在只有英文环境的机器上转换，
# PDF 里每个汉字都变成了方框。
#
# ca-certificates：调大模型接口走 HTTPS，没有根证书会直接握手失败。
# tzdata：日志与 created_at 都按本地时区渲染，容器默认是 UTC。
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        tzdata \
        libreoffice-impress \
        libreoffice-writer \
        fonts-wqy-zenhei \
        fonts-wqy-microhei \
    && rm -rf /var/lib/apt/lists/* \
    && useradd -r -u 10001 -M -s /usr/sbin/nologin forum

WORKDIR /app

COPY --from=build /out/forum-server /out/forum-migrate /app/
COPY config/config.docker.yaml /app/config/config.yaml

# 用非 root 跑：容器被拿到 shell 时，攻击者也只能动 /app 下这几个文件。
USER forum

EXPOSE 8080

# HOME 指向 /tmp：soffice 启动时会往 HOME 下写缓存，
# 非 root 用户没有可写的家目录会直接起不来。
# 转换本身另外用独立的 UserInstallation 目录，两者不冲突。
ENV CONFIG_PATH=/app/config/config.yaml \
    GIN_MODE=release \
    HOME=/tmp

# 迁移不放在启动脚本里：多副本同时起来会并发建表。
# 首次部署先跑 docker compose run --rm migrate，之后正常启动 api。
CMD ["/app/forum-server"]
