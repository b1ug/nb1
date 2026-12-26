# nb1

<img src="internal/webui/dist/assets/nb1-mascot.webp" width="96" height="96" alt="nb1 吉祥物">

[English](README.md)

通过 CLI、本机 HTTP、MCP 或内嵌 Web 控制 blink(1)。高级 Action 在 nb1 内编译为低级 Sequence，并交给同一设备 worker 执行。

[安装 nb1 v0.1.5](docs/install.zh-CN.md) 后，同一个程序提供 CLI、daemon、内嵌工作台和 `nb1 mcp`。Agent Skill 可按需单独下载。使用 Homebrew 时，运行 `brew install b1ug/tap/nb1`，再用 `nb1 version` 核对 [tap](https://github.com/b1ug/homebrew-tap) 安装的实际版本。[双语文档站](https://b1ug.github.io/nb1-guide/zh/)提供使用示例。

**[v0.1.5](https://github.com/b1ug/nb1/releases/tag/v0.1.5) 支持设置静默时段。** 用[每周时段或临时覆盖](docs/playback-policy.zh-CN.md)限制新的灯光请求。旧配置默认全天允许播放。运行 `nb1 playback status` 可查看当前服务的策略。此版本提供 16 个 MCP 工具，其中 4 个用于播放策略。修改配置前请阅读[升级与回退说明](docs/install.zh-CN.md#升级与回退)。[开发候选包](docs/candidate-install.zh-CN.md)有单独的安装说明。

nb1 实现 API v1，源码验证与机器当前安装版本分别记录。同一个可执行文件可以作为 CLI，也可以前台运行 daemon：

```sh
nb1 server --devices DEVICE_SERIAL
```

打开 `http://127.0.0.1:5885/demo/` 使用双语 Nightlab 调试器。页面已内嵌，无需 Node 服务、单独安装 Web 或浏览器 WebHID 授权。Play 直接校验并播放当前草稿，Preview 可选；打开页面不会自动播放。从 v0.1.3 起默认端口为 5885，v0.1.2 的默认端口是 8931。若配置文件或已安装的服务指定了端口，升级后请继续使用该端口。server 启动时会打印实际地址。

通过 CLI 播放时，将请求保存在 `action.json`：

```json
{"action":{"kind":"pulse","color":"lime","cycles":2}}
```

在另一个终端调用：

```sh
nb1 control devices
nb1 control run DEVICE_SERIAL action.json --wait
```

需要只看编译计划而不播放时，单独运行 `nb1 control preview action.json`。

`control` 默认连接 `http://127.0.0.1:5885`，可通过 `--endpoint` 指定其他本机端口。daemon 持有 USB，其他入口通过 HTTP 与它交互。一台设备由一个进程拥有。独立的 `on`、`off`、`blink`、`fade`、`play`、`read`、`write` 命令直接访问硬件，需要设备可用。

不需要 daemon 时，可以前台执行一次 Action、Sequence 或已保存的 Pattern：

```sh
nb1 control --direct run DEVICE_SERIAL action.json
```

direct 在打开 USB 前校验输入并解析本机引用，始终等待，并与 daemon 共用设备所有权锁。它需要明确选择设备，不会在 HTTP 请求失败后自动启用。每次调用都是新播放，不接受 `--id`。显式 `--timeout` 限制执行等待，之后还有独立的清理等待。`engine_closed` 只确认关闭；成功与否应检查 Job 状态和命令结果。详见[直连生命周期边界](docs/api-v1.md#cli-connection-policy)。

`server` 只是启动进程，不自动安装开机服务。可以前台运行、作为普通后台进程管理，也可显式选择相应平台的用户服务模式，操作见 `nb1 service --help`。控制灯不需要键盘或输入监控权限。

macOS/Linux 支持用 `nb1 service install --devices DEVICE_SERIAL --start` 显式安装登录服务，默认使用正在运行的 nb1；需要选择另一份程序时提供 `--binary /absolute/path/to/nb1`。[Daemon 平台验收](docs/daemon-validation.md)说明安装、升级与重启证据的范围。Windows 自动服务管理仍未实现。

用 `nb1 version --json` 查看这份程序的构建身份、Go 工具链及硬件依赖版本；该操作不连接 daemon 或 USB。普通源码构建会报告实际提交，无法确认版本时明确显示 development。

CLI 的帮助与诊断在不同语言环境下均使用英文。终端颜色按各输出流判断；非空 `NO_COLOR` 禁用颜色，管道和 `TERM=dumb` 默认使用纯文本，除非显式设置 `CLICOLOR_FORCE` 请求颜色。命令结果写入 stdout，诊断日志（包括 `--debug`）写入 stderr，JSON 始终不着色；Web 工作台保留英文与中文。

## 配置与存储

macOS/Linux 的配置与本机颜色／Pattern 作品库使用 `$XDG_CONFIG_HOME/nb1`；变量为空或未设置时，默认为 `~/.config/nb1`。非空 XDG 根目录必须是绝对路径。Windows 保留 `%APPDATA%\nb1` 原生位置。用 `nb1 config path` 和 `nb1 config show` 查看当前进程选中的文件与解析结果。

设备锁沿用原生系统协调位置，macOS 仍在 `~/Library/Application Support/nb1/device-locks`，使控制器共用默认设备租约。单独改 `--config` 不会移动锁目录或默认作品库，也不会自动搬迁既有文件。macOS/Linux 托管服务还会保留选定的 XDG 根目录。详见[配置与设备选择](docs/api-v1.md#user-configuration)。

## 文档与入口

- [OpenAPI 3.1](docs/api-v1.openapi.json) 描述当前分支的 HTTP 接口。
- [API v1](docs/api-v1.md)：Action、Sequence、Job、颜色、本机 Pattern 和资源限制。
- [统一术语](docs/api-v1-terminology.md)：各入口共用的概念。
- 本机 Agent 可运行 `nb1 mcp`，另一台电脑的 Agent 可通过可选的 HTTPS `/mcp` 访问同一个 daemon。[MCP 工具清单](adapters/mcp/README.md#tools) · [跨机接入](docs/remote-access.zh-CN.md)
- [Agent Skill](skills/blink1-control/SKILL.md)、[安装与使用](docs/agent-guide.zh-CN.md)和 [llms.txt](llms.txt)：Agent 的选择、跟踪和恢复指南。
- [Codex 回合通知](examples/command-notify/CODEX.zh-CN.md)：可选的 notify／Stop 接入，默认预览，通过本机 daemon 播放，包含单次调用配置与软件验收记录。

Web 位于 `/demo/`，默认英文，可切中文。[nb1 Debugger](https://github.com/b1ug/nb1-debugger) 提供经校验后内嵌的静态资源；它调用同一个 nb1 server 的 HTTP API。[nb1 Guide](https://github.com/b1ug/nb1-guide) 提供[双语文档站](https://b1ug.github.io/nb1-guide/zh/)，不申请硬件权限。独立 [nb1 WebHID](https://github.com/b1ug/nb1-webhid) 通过 WebHID 直连，其工作台为开发预览、Chrome 提醒扩展仍为实验版本，不随 nb1 自动安装；使用时需明确交接设备。仅打开或预览不会播放。详见 [Web 组件与构建边界](docs/web-components.zh-CN.md)。

九个动作分别为 `set`、`off`、`fade`、`blink`、`breathe`、`pulse`、`alternate`、`orbit`、`rainbow`。颜色接受名字、Hex、RGB8、HSV/HSB 和 `@本机名字`。Pattern 存在电脑上；要更换灯内保存的上电灯效，可在内嵌调试器打开「设备 Flash」，选预设后点「重置 Flash」，也可执行 `nb1 device reset 序列号 [off|rainbow|starlight|fireflies]`。默认熄灭，其他三种分别为彩虹、星光和流萤。当前支持 MK2 固件 204 和 205。服务会先回读核对 16 行，再请求一次保存。若显示保存待核验，请先断电接充电器检查灯效。[Flash 重置与写入结果](docs/api-v1.md#device-flash-reset)。

从源码构建 nb1 要求 Go 1.25.8 或更新版本；发布产物记录实际构建工具链及固定依赖。预编译程序不需要安装 Go。源码下限反映所选依赖的要求，设备协议与基础库自身的 Go 要求不变。软件、实机 USB、安装和相机光学结果分开记录。Mac/MK2 的有限结果不代表 MK3、Linux/Windows USB 或非易失存储已通过。开发提交不等于 tag 或 Release。
