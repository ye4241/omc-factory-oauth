# OMC Factory OAuth

在 [Oh My CPA](https://github.com/WizisCool/oh-my-cpa) 中登录和使用 Factory 账号，
也适用于支持插件的 [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI)。
无需额外运行服务或安装 Factory 客户端。

[English](README.md) · [简体中文](README.zh-CN.md)

## 功能

- **多语言页面**：支持简体中文、繁体中文、英文和马来文，在 OMC 中跟随面板语言。
- **两种登录方式**：使用 Factory API Key，或通过浏览器完成 OAuth 授权。
- **支持 US / EU 账号**：登录时选择账号所属区域。
- **在现有客户端使用模型**：支持流式对话、工具调用和用量统计。
- **直接查看额度**：在账号列表中查看 Standard / Core 的 5 小时、每周和每月额度，
  以及 Factory 返回的 Extra Usage 余额。
- **分别管理额度池**：一个额度池用尽，不影响另一个仍有额度的池。
- **不自动开启额外付费**：不会替你启用 Extra Usage，也不会在请求失败后自动换 Key 重试。

## 安装

1. 使用支持原生插件的 Oh My CPA 或 CLIProxyAPI。
2. 如果已有发布包，选择与你的系统匹配的版本，按面板或管理员提供的方式安装并启用。
3. 确认面板中出现 **Factory** 入口，再添加账号。

尚无匹配安装包时，可请管理员从源码构建；操作说明见
[开发与构建指南](CONTRIBUTING.md)。

## 登录

### 使用 API Key

1. 在面板侧栏打开 **Factory**。
2. 输入 Factory API Key，选择 **美国（US）** 或 **欧洲（EU）**，默认美国。
3. 点击 **验证并添加**，等待页面提示完成。

无需填写邮箱。API Key 账号默认使用 Factory 用户 ID，OAuth 账号使用邮箱，方便区分；
名称可之后在面板中调整。同一账号重复添加时，会更新对应登录方式的账号及其设置，
而不是再创建一份；API Key 和 OAuth 账号分开保存，互不覆盖。

### 使用 OAuth

1. 打开面板的 **OAuth 管理**，选择 **Factory**。
2. 按提示打开授权页面，输入设备码并完成登录授权。
3. 返回面板等待账号添加完成。

无需手动复制令牌或填写回调地址。授权完成后，登录续期由系统处理。

## 使用与额度

添加账号后，可在现有客户端选择可用的 Factory 模型。在面板的账号列表中查看额度；
刷新后即可获取最新状态。

- 可用模型以你的 Factory 套餐和账号权限为准，列表中出现不代表一定有权使用。
- 模型 ID 默认带 `factory/` 前缀，可在插件配置中通过 `model_prefix` 自定义或设为空字符串以关闭前缀（关闭前缀时可能与其他 Provider 的同名模型冲突）。
- Standard 和 Core 分别计算额度；某个池耗尽后，该账号暂时不能用于对应的模型。
- Extra Usage 是否开启及其余额以 Factory 为准，插件只展示，不修改你的付费设置。
- 模型参考价仅供参考，不代表 Factory 的实际扣费，也不会修改你原有的计费设置。

## 常见问题

**Key 验证失败？** 先检查 Key 是否完整、区域是否与账号一致，以及网络是否可达。

**授权中断了？** 重新从 OAuth 管理发起登录；未完成的授权不会在插件重载后继续。

**如何保护账号？** 只在可信管理面板中输入 Key，不要将 Key、授权令牌或账号文件发到公开仓库、
Issue 或截图中。

## 参与贡献

开发、测试和构建请看 [CONTRIBUTING.md](CONTRIBUTING.md)；Agent 操作指引见
[AGENTS.md](AGENTS.md)。

## 致谢

感谢 [magpie-community/plugins](https://github.com/magpie-community/plugins/tree/main/packages/factory) 的贡献者。
本项目在实现设备码登录、令牌刷新、模型目录和额度跟踪时，主要参考了该项目的 Factory 插件。

其他参考来源和第三方许可证见 [NOTICE.md](NOTICE.md)。

## 许可证

[MIT](LICENSE)
