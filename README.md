# fund-trace

中国公募基金 & A 股实时跟踪终端工具。纯 Go 单二进制，SQLite 持久化，Bubble Tea TUI 交互仪表盘。下载即用，零外部依赖。

## 特性

**双资产支持**
- 基金 T-1 确认净值（腾讯财经）+ 历史净值（东方财富）
- A 股实时行情（腾讯财经非正式接口），沪深市场自动识别
- 统一 TUI 仪表盘混合展示基金与股票

**TUI 交互操作**
- 光标导航（j/k / ↑↓），选中行反显高亮
- `a` 添加基金：输入 6 位代码，自动发现基金名称，立即生效并写入配置
- `a` 添加股票：输入 `sh600519` 或 `sz000001` 格式，或 `stock:sh:600519`
- `d` 删除资产：二次确认后移除，同步更新配置文件
- `A` 设置涨跌告警：切换跌/涨类型，输入阈值百分比
- `s` 打开设置面板：实时编辑刷新间隔、并发数、涨跌颜色方案等参数，Esc 保存到 config.yaml
- `Enter` 查看详情：基金展示历史净值分析，股票展示实时行情 + 日 K 线 SMA/RSI 趋势分析
- `h` 快捷键帮助浮层，随时查看所有可用操作

**数据获取**
- 腾讯财经批量基金净值，所有基金一次请求返回（`NAV` 列即 T-1 确认净值）
- 自动发现基金名称——只需 6 位代码，系统从东方财富 26400+ 基金数据库中匹配全称
- 腾讯财经批量股票行情，股票列表一次请求
- 支持基金历史净值和股票日 K 线查询，默认 30 天，可自定义天数
- 指数推算盘中涨跌：首次刷新时缓存每只基金的业绩基准指数（东财 F10），之后用「指数涨跌 × 基准权重（通常 95%）」推算盘中涨跌，列在 `估算%`，基准指数自身涨跌列在 `指数%`。主动基金没有基准指数，`估算%` 显示 `无基准`；QDII、商品等弱基准基金带 `≈` 前缀
- 指数行情以东财 push2 为主、腾讯 `s_` 指数为兜底（后者覆盖不到 CSI `93xxxx`/`H30xxx` 和黄金现货）；全部失败时复用最近一次成功快照：3 分钟后标为滞后（`Updated` 列变灰），超过 10 分钟放弃推算；失败后 2 分钟内不再请求
- 主表 `Updated` 列显示数据实际产生的时间：基金有估算时为指数行情时间，否则为净值日期

**Sparkline 趋势线**
- 0% 锚定绝对坐标系：▁▂▃▄▅▆▇█，0% 固定在 ▄，正数往上、负数往下
- 数据源为日涨跌幅，每个块直接反映当天涨跌幅度
- 逐块独立染色：正值绿色、负值红色、▄（0% 附近）灰色
- 最右块自动追加当日盘中涨跌幅（基金取指数推算值），始终与 `估算%` 列同步
- TUI 刷新以数据库资产列表为准，配置文件作为空库兜底；因此通过 TUI/CLI 添加的股票都会参与行情和 Trend 刷新

**持久化**
- SQLite WAL 模式存储，崩溃安全
- 六张表：`funds`、`assets`、`nav_snapshots`、`price_snapshots`、`alerts`、`daily_summary`
- 首次运行自动建库建表
- TUI 增删操作自动写回 `config.yaml`，重启不丢失
- TUI 模式下的日志写入配置文件同目录的 `fund-trace.log`，避免破坏全屏界面

**分析**
- SMA(5/10/20) 简单移动平均 + EMA 指数移动平均
- RSI(14) 相对强弱指数，含超买 (>70) / 超卖 (<30) 标识
- 趋势方向判定：SMA5 vs SMA20 交叉

**告警**
- 跌幅 / 涨幅告警，桌面通知（macOS 通知中心）
- 冷却机制，同一告警在冷却期内不重复推送

**导出**
- CSV / HTML 双格式，含 Type/Market/Code/Name/NAV-Price/NAVDate/Est%/Index%/UpdateTime
- 文件名自动带日期戳

## 快速开始

```bash
go build -o fund-trace .
./fund-trace
```

首次运行时若没有 `config.yaml`，会自动生成一份包含 13 只默认基金的配置文件。`fund-trace.db` 也会同时创建在当前目录。

`config.yaml` 是本地配置，不纳入版本控制；仓库里的 `config.yaml.example` 列出了全部可配字段（含注释），需要时对照修改即可。

## CLI 命令参考

### `fund-trace`（默认）

启动全屏 TUI 交互仪表盘。

### `fund-trace list`

表格形式列出所有基金和股票的当前实时数据。

```bash
$ fund-trace list
```

### `fund-trace add <code>`

添加基金，自动发现名称。

```bash
$ fund-trace add 000001
Added fund 000001: 华夏成长混合
```

### `fund-trace stock add <code>`

添加 A 股股票。市场自动推断：6 开头 → sh，0/3 开头 → sz。也可显式指定。

```bash
$ fund-trace stock add 600519        # 自动推断 sh
$ fund-trace stock add sh 600519     # 显式指定
$ fund-trace stock add 000001        # 自动推断 sz
$ fund-trace stock add 300750        # 自动推断 sz
```

### `fund-trace remove <code>`

移除基金。别名：`rm`。

```bash
$ fund-trace remove 000001
Removed fund 000001
```

### `fund-trace stock remove <code>`

移除股票。

```bash
$ fund-trace stock remove 600519
$ fund-trace stock remove sh 600519
```

### `fund-trace history <code> [--days N]`

基金历史净值 + 技术分析。配置中明确为股票的代码会自动显示股票历史。

```bash
$ fund-trace history 011513 --days 60
```

### `fund-trace history stock <code> [--days N]`

A 股日 K 线收盘价 + 技术分析。

```bash
$ fund-trace history stock 600519 --days 60
$ fund-trace history stock sh 600519 --days 60
```

### `fund-trace alert set <code> --drop 3`

设置基金告警阈值。也支持 `--rise`。

```bash
$ fund-trace alert set 011513 --drop 3
```

股票告警：

```bash
$ fund-trace alert set stock 600519 --drop 3
$ fund-trace alert set stock sh 600519 --rise 5
```

### `fund-trace alert list`

列出所有告警。

### `fund-trace alert remove <id>`

按 ID 移除告警。

### `fund-trace backfill [--days N] [--sleep-ms N]`

批量回填所有已跟踪基金的历史净值数据到本地 SQLite。

```bash
$ fund-trace backfill --days 5000
$ fund-trace backfill --days 5000 --sleep-ms 500
```

`--days` 控制每只基金拉取的历史净值条数（默认 5000），`--sleep-ms` 控制基金之间的请求间隔（默认 300ms），避免触发反爬。

### `fund-trace export [--format csv|html]`

导出基金和股票实时数据。

```bash
$ fund-trace export -f csv
$ fund-trace export -f html
```

CSV 列：Type, Market, Code, Name, NAV/Price, NAVDate, Est%, Index%, UpdateTime

## 配置文件

支持两种格式，推荐使用新的 `assets:` 格式。旧 `funds:` 格式自动兼容。

### 推荐格式（新）

```yaml
assets:
  - kind: fund
    code: "011513"
  - kind: stock
    market: sh
    code: "600519"
  - kind: stock
    market: sz
    code: "000001"

settings:
  refresh_interval_sec: 60
  alert_cooldown_min: 30
  max_concurrent_requests: 5
  db_path: fund-trace.db
  change_color_scheme: green_up_red_down
```

`db_path` 可选。不配置时，数据库默认创建在配置文件同目录下：默认 `config.yaml` 对应 `./fund-trace.db`；使用 `--config /path/to/config.yaml` 时对应 `/path/to/fund-trace.db`。如果配置了相对路径，也会按配置文件所在目录解析；绝对路径则直接使用。

`change_color_scheme` 可选，默认 `green_up_red_down`（绿涨红跌）。也可设为 `red_up_green_down`（红涨绿跌）；TUI Settings 面板里可直接切换。

### 兼容格式（旧，自动迁移）

```yaml
funds:
  - code: "011513"
  - code: "011925"
```

TUI 中增删操作自动写回 `assets:` 格式，已保存的旧配置在下次保存时自动升级。

## 股票市场推断规则

| 代码前缀 | 市场 | 说明 |
|---------|------|------|
| 6 | sh（上海） | 主板 |
| 0 | sz（深圳） | 主板 |
| 3 | sz（深圳） | 创业板 |
| 4 | — | 北交所（暂未支持） |
| 8 | — | 北交所（暂未支持） |

## 数据源

| 数据源 | 用途 |
|---|---|
| 腾讯财经 `qt.gtimg.cn`（`jj` 前缀） | 基金 T-1 确认净值 |
| 东方财富 `api.fund.eastmoney.com` | 基金历史净值 |
| 东方财富 `fund.eastmoney.com/js/fundcode_search.js` | 基金名称发现 |
| 东方财富 `fundmobapi.eastmoney.com` | 基金业绩基准指数 |
| 东方财富 `push2.eastmoney.com` | 基准指数实时涨跌（主） |
| 腾讯财经 `qt.gtimg.cn`（`s_` 前缀） | 基准指数实时涨跌（兜底） |
| 腾讯财经 `qt.gtimg.cn` | A 股实时行情 |
| 东方财富 `push2his.eastmoney.com` | A 股日 K 线 |

> ⚠️ 以上均为公开非正式接口，仅用于个人行情查看，不保证长期稳定，不构成投资建议。
> 基金盘中估值已被全行业下线，`估算%` 是按基准指数推算的参考值，不是基金公司公布的净值。
> 新浪 `hq.sinajs.cn` 已于 2026 年 12 月对当前出口 IP 返回 403，且不再是唯一估值来源，故已移除。

## 项目结构

```
fund-trace/
├── main.go
├── go.mod / go.sum
├── config.yaml
└── internal/
    ├── model/       # Asset, Quote, Fund, RealTimeFund, NavSnapshot, Alert
    ├── config/      # YAML 解析、校验、Save（支持新旧格式）
    ├── store/       # SQLite WAL，assets/funds/price_snapshots 表 CRUD
    ├── fetcher/     # 并发 API 客户端（腾讯财经/东方财富）
    ├── analysis/    # SMA, EMA, RSI, TrendSummary
    ├── notifier/    # 桌面通知，冷却去重
    ├── tui/         # Bubble Tea 仪表盘，Sparkline，模态弹窗
    └── cmd/         # Cobra 命令行定义
```

## 构建

```bash
go build -o fund-trace .
```

要求 Go 1.22+。纯 Go 实现，无需 CGO。

## 已知限制

- 北交所股票（代码 4/8 开头）暂未支持
- 港股、美股暂未支持
- 腾讯财经、东方财富行情接口不保证长期稳定
