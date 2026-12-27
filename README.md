# ThingsPanel 石头局域网插件

[在 ThingsPanel 资源中心查看石头扫地机器人局域网的接入说明](https://r.thingspanel.cn/marketplace/plugins/device/roborock-lan)

面向**已拥有设备授权和 localKey 的石头扫地机器人**，通过局域网 TCP
58867 建立 1.0 或 L01 会话，发送 `get_status`，将实际响应作为 ThingsPanel
遥测。一次接入点配置对应一台机器人；沿用现有 Go 运行时、自动绑定同步和 MQTT
上报接口。已使用[模拟用例](live/case.json)验证状态读取，尚未通过真实扫地机器人和平台设备详情的完整验收。

不支持米家通用 miIO、洗地机 Dyad、云端状态兜底、登录取密钥、自动扫描、协议自动
试探、控制和耗材查询。需要机器人本身开放局域网端口，网关能够到达机器人。

## 配置与接入

在 ThingsPanel 的服务接入凭据中填写 JSON，或使用插件表单：

```json
{
  "source_id": "home-vacuum-lan",
  "host": "192.168.1.80",
  "port": 58867,
  "device_id": "YOUR_AUTHORIZED_DEVICE_ID",
  "local_key_env": "ROBOROCK_LOCAL_KEY",
  "protocol_version": "1.0",
  "timeout_ms": 6000
}
```

将已授权设备的 16 字符 ASCII localKey 注入插件进程的 `ROBOROCK_LOCAL_KEY`
环境变量。也可使用密码框 `local_key` 直接填写；两者只能选一个。`local_key_env`
为环境变量名而非变量值，容器需自行注入该变量。不要将真实密钥放进仓库、截图或日志。
插件不输出明文凭据、协议载荷或设备返回的错误详情；错误仅保留可定位类别。

| 字段 | 含义与范围 |
| --- | --- |
| `source_id` | 接入点固定编号，必填，不同来源使用不同值 |
| `host` | 单台机器人 IP 或主机名，不能含 URL 或端口 |
| `port` | TCP 端口，默认 58867，1–65535 |
| `device_id` | 来自已授权设备清单的固定 ID，必填；作为 `remote_id` |
| `local_key` / `local_key_env` | 已授权的本地密钥，二选一 |
| `protocol_version` | 默认 `1.0`，新设备按授权清单的 `pv` 选择 `L01` |
| `timeout_ms` | 整次连接、握手和状态读取总限时，默认 6000，100–30000 ms |

`Discover` 会真实读取一次状态，成功后返回这一台设备。配置的 `device_id` 用于
稳定绑定，协议 `get_status` 不提供设备身份 ID，因此无法独立证明其与云清单 ID
一致；应由设备所有者保证 IP、ID 和密钥配套。修改 IP 可保持 ID，绑定后不要修改
`source_id` 或 `device_id`。列表返回只含固定 ID、名称、说明，不回显凭据。

`Collect` 每次新建会话并读取状态，不缓存成功结果，不在失败时返回旧值或零值。
取消调用会关闭连接。支持分片、粘包及设备的短 HELLO；普通帧严格检查大小、版本、
长度、CRC，L01 还检查 GCM 标签。按 `dps.102.id` 关联请求，最多跳过 16 个确认/无关
响应，并受同一超时限制。支持 `dps.102` 为字符串或对象、带载荷的协议号 1 响应。
应答报文头时间必须在本地时间 ±300 秒内，请保持设备和网关时钟正常。

## 采集字段

所有字段保持设备原始数值；`battery` 和 `state` 必须存在且为整数，电量范围
0–100，状态码范围 0–65535。可选字段缺失时省略；出现但类型错误或负数时整次失败。

| 字段 | 含义 / 单位 |
| --- | --- |
| `battery` | 电量，% |
| `state` | 原始状态码，如 5 清扫中、8 充电中；未知码原样保留 |
| `error_code` | 原始故障码，0 表示设备报告无错误 |
| `clean_time` | 清扫时间，秒 |
| `clean_area` | 清扫面积，平方毫米；除以 1,000,000 得平方米 |
| `fan_power` | 原始吸力档位码 |
| `in_cleaning` | 原始清扫标记 |
| `water_box_mode`、`mop_mode` | 原始水量档 / 拖布模式 |
| `dock_type`、`dry_status` | 原始基座类型 / 烘干状态 |

后五类字段由机型决定，不推断支持能力、不补默认值。未知字段不透传，避免上传设备
附带的非遥测信息。模板可直接使用上表同名属性；本插件不修改平台接口契约。

## 启动与构建

```sh
GOMAXPROCS=2 go test ./...
go build -o ./build/roborock-lan .
docker build -t thingspanel/roborock-lan-connector:local .
```

正式进程沿用清单和 SDK 的环境：`CONNECTOR_SERVICE_IDENTIFIER`、
`CONNECTOR_INSTANCE_ID`、`TP_PLUGIN_RUNTIME_TOKEN`、`THINGSPANEL_BACKEND_URL`、
`TP_MQTT_BROKER` 等。生产平台地址使用有效证书的 HTTPS；本插件没有云 API、
HTTP 端点覆盖或 TLS 跳过校验开关。局域网设备 TCP 加密遵循设备原有协议。
示例目录项中的镜像摘要仅作占位，安装时请使用资源中心提供的版本。

## 独立模拟器

只需要 Go 和已有模块，无 Python 包或其他运行依赖：

```sh
go run ./live
```

默认监听 `0.0.0.0:58867`，可设置 `-listen 0.0.0.0:58867`。在隔离验收网络给模拟器
配置主机名或网络别名 `sim-roborock-lan`，使用 [live/case.json](live/case.json)。
其中 `0123456789abcdef` 是**公开模拟密钥**，不对应真实设备。模拟器同时支持两代
协议，只接受 `get_status`；固定测试数据由模拟器返回，生产驱动不包含这些值。

本机可在保持模拟器运行的另一个终端执行：

```sh
ROBOROCK_LIVE_SIM=1 GOMAXPROCS=2 go test -run TestStandaloneLiveCase -v .
```

这条测试读取 case，只在进程内将主机改为 `127.0.0.1`，轮测 `1.0` 与 `L01`，
不需要改系统 hosts。隔离测试网络使用 `sim-roborock-lan`。

负例可重启模拟器并选择 `-fault bad-crc`、`bad-id`、`bad-status`、`error`、
`timeout`。调用必须失败且不返回遥测。普通 `go test ./...` 已覆盖上述边界、
错误密钥、L01 标签/会话 nonce、短握手、分片粘包、取消、过期报文及平台列表脱敏。

## 许可与归属

GPL-3.0-only。协议实现来自 Feiyudevs/MiHomeHub 指定版本的 C# 代码并修改为 Go；
版权、来源和修改声明见 [NOTICE](NOTICE)、[UPSTREAM-NOTICE](UPSTREAM-NOTICE) 和
[LICENSE](LICENSE)。分发二进制或镜像时须按 GPL 提供对应完整源码和构建材料。
