# Modbus Studio 1.0.3（模拟服务器）
Windows x64 便携版和安装版（均可从 [v1.0.3 发行页](https://github.com/AgentCode996/modbus-simulator/releases/tag/v1.0.3) 下载），程序独立运行；界面在默认浏览器打开，仅使用 127.0.0.1 本地管理端口，不需要 Python、Java 或联网。关闭最后一个管理标签页或浏览器后，约 5 秒自动停止定时写入，断开客户端、释放 TCP/UDP/串口及本地管理端口，并退出进程。刷新网页有 5 秒重连宽限；打开多个标签页时，关闭其中一个不影响其他页面。切换到其他标签页或最小化浏览器不会主动停止。也可点击右上角“退出程序”立即退出。关闭前如需保存模拟数据，请先导出 JSON。仅命令行明确使用 -headless 时允许独立后台运行。程序未做数字签名，只有在核对来源和 SHA256 校验值后运行。旧版曾出现 Windows 病毒/PUA 拦截，原因未确认；v1.0.3 已通过独立重建、ClamAV 扫描和 Defender 实时防护开启时的 Windows 安装、覆盖、卸载复验，未检出，但不保证所有安全软件均不报警。若再次发生检测或拦截，停止运行，不关闭或绕过防护。

## 三步开始
1. 安装版先运行 Setup.exe，再从开始菜单打开 Modbus Studio；便携版解压后双击 ModbusSimulator.exe。选择协议格式（TCP/RTU/ASCII）和链路（TCP/UDP/串口），默认 TCP+TCP，127.0.0.1:1502，从站 1。
2. 在数据读写区选择目标从站、数据区、0 基起始地址、数据类型、字节序，输入数值并“写入数据”；比如保持寄存器 100、UInt16、1234。
3. 点击“开始监听”。客户端按同样的格式、链路和站号连接；请求 FC03、地址 100、数量 1，应读取 1234（0x04D2）。日志显示十六进制 RX/TX、异常及在线连接数。

## 协议与链路
| 报文格式 | TCP | UDP | 串口 |
| --- | --- | --- | --- |
| Modbus TCP (MBAP) | 标准 | 扩展 | 扩展 |
| Modbus RTU (CRC16) | RTU over TCP | RTU over UDP | 标准 |
| Modbus ASCII (LRC) | ASCII over TCP | ASCII over UDP | 标准 |

扩展组合要求客户端采用相同格式；不能将 RTU over TCP 当作标准 Modbus TCP。UDP 每个数据报放一个完整 ADU；TCP 流支持常用功能码的拆包、粘包。未知 RTU 功能码按空闲间隔处理，低速串口/网络超长抖动可能造成帧超时。ASCII 标准串口配置通常为 7 数据位，具体以对端设备为准。串口设置波特率、数据位、校验、停止位；本版通过系统串口 API 收发，需要真实 COM/虚拟串口配对才能在 Windows 进行完整联调。
网络默认只绑定回环。需要局域网联调时手动选择本机测试网卡 IP 或 0.0.0.0，并按操作系统的防火墙策略放行；普通 Modbus 无认证或加密，不应暴露公网。不主动连接 PLC，也不会改系统的防火墙设置。

## 地址与类型
- 每站各四区、每区完整 PDU 地址 0–65535（共 65536 个）。最多 32 个独立从站；RTU/ASCII 站号 1–247，0 为写广播且不响应；MBAP 支持 0–255，未配置站号不响应。
- 传统图纸地址 40001 对应保持寄存器 **0**，30001 对应输入寄存器 0，10001 对应离散输入 0，00001 对应线圈 0。不是把 40001 直接当作 0 基地址。客户端可能使用不同地址显示规则。
- 每个请求遵从协议的数量上限，不是一次读取整个寄存器范围；位读最多 2000，寄存器读最多 125，批量位写最多 1968，批量寄存器写最多 123。越界返回异常 02，非法数值/数量返回 03。
- 功能码（十六进制）：01/02/03/04 读取；05/06 单写；0F/10 批写；16 掩码写；17 读写多个寄存器；08 仅 0000 回显测试。其他返回异常 01。
- 本地编辑可模拟四种区域；远端客户端不能写离散输入和输入寄存器。
- short/ushort/int/uint/long/ulong、Float32、Float64、Hex16、Bool、UTF-8 字符串、批量寄存器。64 位整数字符串保持完整精度。字符串使用原始 UTF-8 高字节在前、NUL 填充；长度单位为寄存器（2 字节）。

## 字节序
用 32 位值 0x11223344 举例（A=11 B=22 C=33 D=44）：
| 选项 | 字节排列 | 两个 16 位保持寄存器 |
|---|---|---|
| ABCD | 11 22 33 44 | 1122 3344 |
| BADC | 22 11 44 33 | 2211 4433 |
| CDAB | 33 44 11 22 | 3344 1122 |
| DCBA | 44 33 22 11 | 4433 2211 |
16 位时 ABCD/CDAB 不换字节，BADC/DCBA 交换字节。64 位约定 ABCDEFGH、BADCFEHG、GHEFCDAB、HGFEDCBA（反转全部 16 位字顺序/字内字节），注意与实际设备约定匹配。字节序用于类型转换，不修改标准线路对每个 16 位寄存器的大端编码。原始批量/字符串不受字节序影响。

## 模拟功能
表格快速修改、分页、实时监视、服务端定时写入（100 ms–1 小时，重复写固定值；切换从站、导入或启动新监听时停止定时写）、运行日志最近 300 条；导出/导入 JSON 保存所有非零值和站号。关闭程序前如需保存请导出。导入须先停止监听；从站删除会丢弃其模拟数据。可通过“应用从站地址”先配置并编辑多个从站。UDP 和串口无 TCP 在线连接数。

## 版本与升级
在 EXE 属性“详细信息”以及应用顶栏显示当前版本；默认启动检查正式 GitHub Releases，可在检查更新面板关闭自动检查。先通过官方最新发行页确认版本，相同版本无需 REST API；REST 限流时使用该正式发行的 update.json 校验清单。检查只查询公开发行信息，不上传模拟数据、设备地址或账号。发现较新的正式版本后，经你确认才下载；严格核对该版本对应的官方 ZIP 文件长度和 SHA-256。下载后请先导出数据、退出当前版本，再解压新版运行；不会自动运行下载文件或覆盖旧程序。旧版可保留作为回退。
官方发布源：https://github.com/AgentCode996/modbus-simulator/releases

## 编译和测试
参考 [Modbus 官方协议文档](https://www.modbus.org/modbus-specifications)。源码采用 PolyForm Noncommercial 1.0.0；商业用途须通过 GitHub 取得授权。第三方许可见 NOTICE 与 THIRD-PARTY.txt。源码使用 Go，串口依赖 github.com/bugst/go-serial；版本固定在 go.mod/go.sum。
```sh
go test -mod=vendor -v ./...
go vet ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -mod=vendor -buildvcs=false -trimpath -ldflags="-s -w -H windowsgui" -o ModbusSimulator.exe .
go build -buildvcs=false -o ../dist/ModbusSimulator-linux-amd64 .
python3 integration.py ../dist/ModbusSimulator-linux-amd64
```
Linux 测试通过伪终端模拟实体串口；不等于 Windows 实际 USB-RS485/RS232 线缆测试。Windows 网络测试通过实际 loopback 套接字进行。
