# 石头局域网插件实现依据

- 独立实现 `driver.go`、`internal/roborock/client.go`、`internal/roborock/protocol.go`，仅向用户指定的设备发起状态查询。会话使用设备所有者提供的本地密钥，协议版本由接入点明确配置。
- 帧格式和会话参数依据 [roborocli v1.1.2 公开协议文档](https://github.com/jwmoss/roborocli/blob/ec9f441f8a0497601de07dc6410d9e164d7a77ce/docs/protocol.md)，文档 SHA-256 为 `bf54d5e1a661867338a85652a493e4b9b8c18779be0fae0bc18c4922911e0689`。[原许可](https://github.com/jwmoss/roborocli/blob/ec9f441f8a0497601de07dc6410d9e164d7a77ce/LICENSE) 及署名附在 [NOTICE](NOTICE) 中。没有引入该项目的源代码或依赖。
- 设备发现、绑定标识、时间范围、读数和失败处理来自本项目 `driver_test.go`、`internal/roborock/protocol_test.go`、`live/case.json` 及 `live/sim.go`。模拟器依赖同一套编解码，另用 Python cryptography、struct 和 zlib 独立生成 1.0、L01 两个合成帧样本，由 `internal/roborock/fixture_test.go` 双向比对。
- 在本机回环随机端口运行独立模拟器，使用临时 Go overlay 仅将服务端口替换为随机端口，`TestStandaloneLiveCase` 两种协议均通过。

## 许可范围

现有 ThingsPanel 自有实现、测试和模拟器使用 [Apache-2.0](LICENSE)。入口、表单转换、绑定同步、运行时及运行时测试和本批海尔云端插件逐文件比对，替换插件标识后内容一致。第三方依赖保留原有许可。

## 离线复核

```sh
GOMAXPROCS=1 GOPROXY=off go test -p 1 -count=1 ./...
GOMAXPROCS=1 GOPROXY=off go test -p 1 -count=1 -tags tpsim ./...
GOMAXPROCS=1 GOPROXY=off go vet -p 1 ./...
```

以上检查仅使用合成数据，未连接真实账号、设备或平台。
