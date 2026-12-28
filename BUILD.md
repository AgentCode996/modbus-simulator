# 构建和发布
- Go 1.27.5，所有运行时依赖已 vendored；Windows x64 免安装 EXE 和 NSIS 图形安装版。
- 版本资源生成（固定构建工具版本，非运行时依赖）：
  ```sh
  go install github.com/tc-hib/go-winres@v0.3.3
  go-winres simply --arch amd64 --product-version 1.0.3.0 --file-version 1.0.3.0 --manifest gui --file-description "Modbus Studio Simulator" --product-name "Modbus Studio" --copyright "Copyright (c) 2026 SimpleAI / AgentCode996" --original-filename ModbusSimulator.exe --icon assets/modbus-icon.png
  ```
- 更新版本时同步 update.go 的 version、README、版本资源与 releases/vX.Y.Z.md。编译时附上 LICENSE、NOTICE、THIRD-PARTY 和三份第三方许可证。
- 正式发行资产必须命名为 ModbusStudio-vX.Y.Z-Windows-x64.zip，GitHub Release 非草稿、非预发布；GitHub asset digest 必须包含 SHA-256。每个正式版同时上传 update.json，格式 {"schema":1,"tag":"vX.Y.Z","name":"ModbusStudio-vX.Y.Z-Windows-x64.zip","size":实际字节数,"digest":"sha256:小写64位十六进制"}；与 SHA256SUMS.txt 和 GitHub 返回的摘要必须一致。更新器拒绝非正式标签、错误资产、非 GitHub 跳转、大小或 digest 不符。
- 不在源码或发行物中包含用户真实设备地址、日志、登录令牌、私有文件或签名私钥。
- 如需自动构建可运行 `go test -mod=vendor -race ./...` 和 `go vet -mod=vendor ./...`，Linux 运行 `python3 integration.py <linux-executable>`。Windows 编译后用测试二进制实际测试六个网络组合，并核对 EXE VersionInfo。

- 增加网页生命周期验收：`python3 lifecycle_integration.py <linux-executable>`（需 Chromium/Playwright），验证真实网页刷新、多页、关闭、端口释放。
- 安装器：使用 NSIS 3.11（Unicode，MUI 中文界面）。将正式 ZIP 解压到安装脚本旁的 `payload/`，复制 NSIS 的版权声明为 `payload/NSIS-COPYRIGHT.txt`，然后运行 `makensis ModbusStudio-Installer.nsi`。安装器和便携版使用完全相同的主 EXE。
- 无浏览器的传输层生命周期回归：执行 `python3 lifecycle_connection_integration.py <linux-executable>`，检查 TCP、UDP、虚拟串口及本地管理端口的释放。Windows 可运行同一脚本检查 TCP/UDP。
- NSIS 编译器来自 Debian trixie NSIS 3.11-1（amd64 和 common），软件包 SHA256 经 Debian Archive 官方签名的 InRelease/Packages 索引验证。安装器无代码签名；若安全软件提示病毒或潜在不需要的软件，应暂停运行，核实具体检测并联系安全厂商，不应关闭防护。
