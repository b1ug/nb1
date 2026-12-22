# Playback 策略

[English](playback-policy.md)

**检查版本兼容性。** 添加时段前，请使用现有配置运行 `nb1 playback status`。 v0.1.4 无法读取含 `playback` 的配置文件。修改现有配置前，请阅读[升级与回退说明](install.zh-CN.md#试用当前分支与回退)。

Playback 策略决定 daemon 是否接收新的灯光 Job。HTTP、MCP 和连接 daemon 的 CLI 共用同一规则，覆盖 Action、Sequence、Pattern 和 Trigger。Preview、状态查询、取消和其他管理请求在 Playback 被抑制时仍可使用。

`nb1 control --direct run` 会在打开 USB 之前检查持久策略，提交时再次检查。它无法读取或修改 daemon 内存中的临时覆盖和历史记录。直接打开 USB 的旧式顶层命令不经过 daemon 准入流程。需要让临时覆盖和请求记录在多个客户端间共享时，请使用 daemon 接口。

省略 `mode` 时默认为 `always`，省略 `timezone` 时默认为 `local`。这两个字段都不能填空字符串。daemon 启动时读取持久配置，修改 `config.yaml` 后需要重启 daemon。

## 持久配置

```yaml
playback:
  mode: always       # always | weekly | never
  timezone: local    # local 或 IANA 时区，例如 Asia/Shanghai
  history_limit: 100 # 内存中的策略决策条数，范围 1–10000
  weekly: {}
```

`weekly` 只允许表中列出的时段。某天未配置时，前一天跨午夜的允许时段仍可延续到当天。每个星期几最多配置一个允许时段，使用 24 小时制 `HH:MM`；开始时刻包含在内，结束时刻不包含。
`local` 使用机器本地时区；IANA 时区由 Go 内嵌的时区数据库提供后备数据，使同一配置可在 macOS、Linux、Windows 上使用，无需额外模块。

```yaml
playback:
  mode: weekly
  timezone: Asia/Shanghai
  history_limit: 100
  weekly:
    mon: {start: "08:00", end: "20:00"}
    tue: {start: "08:00", end: "20:00"}
    wed: {start: "08:00", end: "20:00"}
    thu: {start: "08:00", end: "20:00"}
    fri: {start: "08:00", end: "20:00"}
```

跨午夜必须显式写 `overnight: true`：

```yaml
playback:
  mode: weekly
  timezone: local
  weekly:
    fri:
      start: "22:00"
      end: "02:00"
      overnight: true
```

这条规则在周五 22:00 开始，到周六 02:00 结束。周五 01:00 是否允许播放取决于周四的规则。周六另设的时段按自己的开始时间生效。全天禁止播放用 `never`，全天允许用 `always`。时段的起止时间不能相同。

### 每晚固定时段禁播示例

如果要按上海时间每天 01:00 至 08:00 禁止新播放请求，将允许时段设为每天 08:00 到次日 01:00。下面是完整的 `playback` 配置段，请用它替换前面的示例。

```yaml
playback:
  mode: weekly
  timezone: Asia/Shanghai
  weekly:
    mon: {start: "08:00", end: "01:00", overnight: true}
    tue: {start: "08:00", end: "01:00", overnight: true}
    wed: {start: "08:00", end: "01:00", overnight: true}
    thu: {start: "08:00", end: "01:00", overnight: true}
    fri: {start: "08:00", end: "01:00", overnight: true}
    sat: {start: "08:00", end: "01:00", overnight: true}
    sun: {start: "08:00", end: "01:00", overnight: true}
```

重启 daemon 后，用 `nb1 playback status` 核对状态。没有临时覆盖时，01:00 起拒绝使用 `reject`、`queue` 或 `preempt` 的新请求。正在播放的 Job 可以继续，已排队的 Job 仍可能启动，保持的灯色也不会自动熄灭。08:00 起重新允许新请求。

## 临时覆盖

daemon 同时只保存一个临时覆盖：

```sh
nb1 playback status
nb1 playback override suppress --for 1h
nb1 playback override permit --for 15m
nb1 playback override clear
nb1 playback requests --limit 20
```

Playback 命令作用于整个 daemon，拒绝显式传入的 `--device` 和 `-d`。设置或清除临时覆盖前，请先取消非空的 `NB1_DEVICE` 环境变量。配置文件中的默认设备不会缩小覆盖范围。保留 `NB1_DEVICE` 时仍可查询状态和历史。设置临时覆盖时只传一次 `--for`。查询历史时最多传一次 `--limit`，取值为十进制整数。

`suppress` 会忽略持久模式并抑制新的播放请求；`permit` 会忽略持久模式并允许播放。新覆盖会替换旧覆盖。`clear` 立即恢复持久策略。覆盖会自动到期，最长 720 小时；daemon 重启后覆盖消失。

## HTTP 与 MCP

| 操作 | 行为 |
| --- | --- |
| `GET /v1/playback` | 查看持久模式、有效的 `allowed` / `suppressed` 状态、原因和当前覆盖。 |
| `GET /v1/playback/requests?limit=20` | 查看最新策略决策，最多返回配置的历史条数。 |
| `POST /v1/playback/override` | 请求体：`{"mode":"suppress","duration_ms":3600000}` 或 `{"mode":"permit","duration_ms":900000}`。 |
| `DELETE /v1/playback/override` | 清除临时覆盖。 |

以上接口只有决策历史支持查询参数。可指定一次 `limit`，取值为 1 至 10,000，省略时使用 `history_limit`，返回条数不超过配置上限。临时覆盖对整个 daemon 生效。给覆盖请求添加 `?serial=20000001` 之类的参数会导致请求被拒绝，原覆盖保持不变。

MCP 提供对应的 `get_playback_status`、`list_playback_requests`、`set_playback_override` 和 `clear_playback_override` 工具。远程 HTTP/MCP 继续使用现有 HTTPS Bearer 鉴权；本机 API 沿用现有可选 Token 设置。

连接的 daemon 需要通过 sequence-v1 API 提供 Playback 策略。如果旧版 daemon 提示找不到该接口，请使用配套版本的 daemon 和 MCP。设置或清除临时覆盖时，若 MCP 返回 `outcome_unknown: true`，先用 `get_playback_status` 查询当前状态，再决定是否重新提交。重复设置会重新计算覆盖的到期时间。

被策略挡下的播放请求返回 HTTP `423` 和错误码 `playback_suppressed`。它不会创建 Job、进入设备队列或发送硬件指令；策略稍后变为允许时也不会自动重放。恢复允许后，调用方可以用新请求重试。

有界历史只记录时间、决策、原因、请求类别、目标设备和调用方提供的请求/Job ID，不保存 Action、Sequence、Pattern 内容或用户文本。历史仅在内存中，默认 100 条，最新记录在前；daemon 重启后清空。历史记录表示策略决策，不代表灯的实体输出已成功。

## 边界

请求确定了受管设备后，禁播会优先于离线或占用错误返回。采用服务默认设备时也遵循这条规则。无效输入或无法确定目标的请求仍可能在策略检查前失败。用原 ID 查询已保留的 Job 不会启动新任务。

`always`、`weekly` 和 `never` 是 Playback 模式。本功能不读取 macOS Focus、Windows 静默时段或 Linux 桌面通知设置。策略只决定是否接收新任务；取消、Job 查询和诊断接口仍可用。周计划结束或覆盖切换时，已经接收的 Job 不会自动停止。
