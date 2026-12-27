# ThingsPanel 石头局域网插件

通过局域网查看石头扫地机器人的电量、状态、故障码和清扫数据。每个接入点对应一台机器人，需有设备授权及 localKey。确认插件主机能访问机器人的 TCP 端口（默认 58867），并手动选择协议 1.0 或 L01。

不支持通用 miIO、洗地机 Dyad、自动扫描、自动切换协议、云端回退、登录获取密钥、设备控制和耗材查询。

[在 ThingsPanel 资源中心查看插件](https://r.thingspanel.cn/marketplace/plugins/device/roborock-lan)

## 在 ThingsPanel 中接入

1. 管理员在平台可安装列表中查找 `roborock-lan`，安装并确认服务运行。
2. 租户打开「设备接入 → 三方接入」，选择插件并新建接入点。按本文填写参数，将敏感凭据保存在受控配置中。
3. 保存并发现设备，选择目标设备并绑定。打开设备详情，核对读数和单位，再等一次上报，检查更新时间。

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

每轮都会重新读取状态，失败时不返回旧值或零值。设备与网关的时间差须在 300 秒以内。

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
附带的非遥测信息。模板可直接使用上表同名属性。

[许可证](LICENSE) · [版权与修改声明](NOTICE)
