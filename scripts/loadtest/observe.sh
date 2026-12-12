#!/usr/bin/env bash
# 压测期间的服务器观测，在服务器上跑，结果写成 CSV。
#
# 用法：
#   bash observe.sh 3 /tmp/loadtest-observe.csv
#   第一个参数是采样间隔秒（默认 3），第二个是输出文件
#
# 实际两行之间的间隔比参数大约多 2 秒：vmstat 要采满 1 秒，docker stats 自身也要 1 秒。
# 算 QPS 时用相邻两行的 ts 差值，不要拿参数当分母。
#
# 为什么要在服务器本地采而不是压测机上采：
# 压测机看到的是「经过公网 + nginx 之后」的结果，分不清是应用慢还是链路慢。
# 这里采的是 CPU、内存、容器占用、网卡流量、限流计数，配合 k6 的报告才能定位瓶颈。
#
# 采到的 http_req_total 与 rate_limited_total 是累计值，看差值：
# 相邻两行相减就是这一段的 QPS 与被限流的数量，不需要在服务端做任何埋点。

set -u

INTERVAL="${1:-3}"
OUT="${2:-/tmp/loadtest-observe.csv}"
API_CONTAINER="${API_CONTAINER:-forum-api-1}"

# 网卡名按默认路由取。写死 eth0 在有些云主机上会拿到 0。
IFACE="$(ip route 2>/dev/null | awk '/^default/{print $5; exit}')"
if [ -z "$IFACE" ]; then
  IFACE="eth0"
fi

printf 'ts,iso,cpu_idle_pct,load1,mem_avail_mb,api_cpu_pct,web_cpu_pct,mysql_cpu_pct,redis_cpu_pct,rx_kbps,tx_kbps,http_req_total,rate_limited_total,panics_total\n' > "$OUT"

# 读一次网卡累计字节数，返回 "rx tx"。
read_net() {
  awk -v dev="$IFACE:" '$1==dev{print $2, $10}' /proc/net/dev
}

# 一次 docker stats 拿全部容器，避免每个容器各调一次（每次约 1 秒）。
container_cpu() {
  local name="$1"
  echo "$STATS" | awk -v n="$name" '$1==n{gsub(/%/,"",$2); print $2; exit}'
}

# 抓一次指标文本。/metrics 只允许 docker 内网访问，所以走 docker exec 进容器拿。
metrics_text() {
  docker exec "$API_CONTAINER" wget -qO- --timeout=2 http://127.0.0.1:8080/metrics 2>/dev/null
}

prev_rx=0
prev_tx=0
prev_ts=0

echo "开始采样，间隔 ${INTERVAL}s，输出 ${OUT}（Ctrl-C 结束）"

while true; do
  ts="$(date +%s)"
  iso="$(date '+%Y-%m-%dT%H:%M:%S')"

  # vmstat 第一行是开机以来的平均值，第二行才是刚才这一秒，所以取 tail -1。
  cpu_idle="$(vmstat 1 2 2>/dev/null | tail -1 | awk '{print $15}')"
  load1="$(awk '{print $1}' /proc/loadavg)"
  mem_avail="$(free -m | awk '/^Mem:/{print $7}')"

  STATS="$(docker stats --no-stream --format '{{.Name}} {{.CPUPerc}}' 2>/dev/null)"

  set -- $(read_net)
  rx="${1:-0}"
  tx="${2:-0}"

  rx_kbps=0
  tx_kbps=0
  if [ "$prev_ts" -gt 0 ]; then
    dt=$((ts - prev_ts))
    if [ "$dt" -gt 0 ]; then
      rx_kbps=$(( (rx - prev_rx) / 1024 / dt ))
      tx_kbps=$(( (tx - prev_tx) / 1024 / dt ))
    fi
  fi

  snap="$(metrics_text)"
  req_total="$(echo "$snap" | awk '/^http_requests_total\{/{s+=$NF} END{printf "%.0f", s+0}')"
  rl_total="$(echo "$snap" | awk '/^http_rate_limited_total /{print $2; exit}')"
  panics="$(echo "$snap" | awk '/^http_panics_total /{print $2; exit}')"

  printf '%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s\n' \
    "$ts" "$iso" "$cpu_idle" "$load1" "$mem_avail" \
    "$(container_cpu forum-api-1)" "$(container_cpu forum-web-1)" \
    "$(container_cpu forum-mysql-1)" "$(container_cpu forum-redis-1)" \
    "$rx_kbps" "$tx_kbps" "${req_total:-0}" "${rl_total:-0}" "${panics:-0}" >> "$OUT"

  prev_rx="$rx"
  prev_tx="$tx"
  prev_ts="$ts"

  sleep "$INTERVAL"
done
