# CodeBuddy OAuth2 客户端

点击 **Login CodeBuddy** 前往 CodeBuddy 授权。授权完成后，浏览器回到本应用，服务端用一次性授权码换取访问令牌，通过用户信息端点读取当前用户的资料，随后自动进入 API 测试台。

也可以点击 **跳过登录，进入 API 测试台**，无需配置 OAuth 即可使用访客模式。调用接口仍需提供对应 API 凭证。访客配置仅保存在当前会话的服务端内存中，与账号配置隔离。点击右上角 **返回测试登录** 会清除访客配置并回到登录页。访客会话最长 30 天，服务重启后失效。

## 本地运行

1. 安装 Go 1.24 或更高版本。项目自动读取当前目录的 `.env`。首次配置且文件不存在时执行 `cp .env.example .env`，同名环境变量优先。使用访客模式可跳至第 4 步。
2. 在本机的 `.env` 中填写自己的 `CLIENT_ID` 和 `CLIENT_SECRET`。
3. 在 CodeBuddy 应用后台把重定向 URI 登记为 `http://127.0.0.1:3000/oauth/callback`，与 `REDIRECT_URI` 完全一致。
4. 在项目目录执行 `go run .`，打开 <http://127.0.0.1:3000>，选择登录或跳过登录。首次运行会下载 Markdown 渲染依赖，按 Ctrl+C 可停止服务。

## 端点配置

默认使用下表第二列的端点。官方手册的示例使用第三列的端点。如果应用后台给出了不同的端点，请在 `.env` 中使用该应用对应的一组地址，并重启服务。[CodeBuddy 开放平台手册](https://www.codebuddy.cn/apiDocs/open-platform.html)

| 环境变量 | 当前配置 | 官方手册示例 |
| --- | --- | --- |
| AUTHORIZATION_ENDPOINT | `https://www.codebuddy.cn/oauth2` | `https://tencent.sso.copilot.tencent.com/authorize` |
| TOKEN_ENDPOINT | `https://www.codebuddy.cn/oauth2/token` | `https://copilot.tencent.com/oauth2/token` |
| USERINFO_ENDPOINT | `https://www.codebuddy.cn/oauth2/userinfo` | `https://copilot.tencent.com/oauth2/userinfo` |

客户端请求 `openid` 范围，校验当前浏览器会话的一次性 `state`，并发送 PKCE S256 参数。服务端以表单方式调用令牌端点，再用 Bearer 令牌 POST 到用户信息端点。浏览器只接收会话 Cookie 和用户资料。已登录会话的用户资料和绝对到期时间保存在项目的 `.sessions/` 私有目录中。在同一项目目录重启后，原浏览器可继续使用未过期的会话。本地会话自登录成功起固定有效 30 天，访问不会续期。退出登录会删除对应记录。CodeBuddy 访问令牌仅用于登录时获取用户资料，其有效期不变，令牌不会保存在会话中。进行中的授权请求仅保存在内存中，有效期为 10 分钟。

执行 `go test ./...` 可使用模拟的 CodeBuddy 端点验证流程，无需真实密钥。

## API 测试台

登录成功后自动进入 API 测试台。目录收录 [CodeBuddy 企业管理](https://www.codebuddy.cn/apiDocs/api.yaml) 的 107 个操作，以及 [WorkBuddy Managed Agents](https://cloud.tencent.com/document/product/1831/140342) 的 29 个控制面操作。按名称或路径搜索，在「公共配置 → 使用凭证」中可添加多组命名凭证，每组保存企业 ID 和 API Key，选择已有凭证立即生效。选择接口后只需填写该接口的其余参数。JSON 接口提供可编辑模板和字段说明，技能与专家包接口支持 multipart 文件上传。

「发送请求」会实际调用选中的企业接口，创建、更新、删除等操作会影响对应企业的数据。「生成 cURL」只生成命令，使用当前填写的 Key 和参数。命令适用于 Bash 等 POSIX shell；上传文件时，在对应文件所在目录运行。公共配置按 OAuth 账号标识 sub 保存在本机私有目录中。退出、会话到期或服务重启后，同一账号再次登录可继续使用；缺少 sub 时只在当前会话内保存。网页登录会话使用原有 OAuth 流程。

默认 API 地址为 `https://api.copilot.tencent.com/api/v1`。专享版或私有化部署可在服务端 `.env` 设置 `CODEBUDDY_API_BASE_URL` 为企业对应的 HTTPS 地址，包含 `/api/v1`，重启服务后生效。

模型、成员、用户组、技能、专家、分类、连接器和下发策略的部分 ID 参数支持关联选择。打开对应接口后，测试台会使用当前企业配置读取列表，选择名称即可填入 ID；分页接口可加载更多。切换技能或专家的来源会重新读取候选项。仍可直接输入已有 ID，点击「发送请求」才会执行当前选中的操作。

### WorkBuddy Managed Agents

在左侧目录搜索 `Managed Agents`，可用「列出 Agent」验证当前企业的授权，并在 Agent 详情、版本、会话等操作中按名称选择 Agent。发送请求和生成 cURL 共用公共配置中的企业 ID 和应用 Key。请求体使用 PascalCase；需要同时出现在路径和请求体里的 ID 由平台从路径参数填入。

SaaS 默认使用 `https://www.workbuddy.cn`。专享版和私有化环境请将 `WORKBUDDY_MANAGED_ORIGIN` 设置为本企业对应的 HTTPS 域名并重启。这个配置独立于原有的 `CODEBUDDY_API_BASE_URL`。创建会话及调用运行时可能产生企业用量。此目录覆盖 REST 控制面，ACP 流式对话另有接入协议。[官方接入示例](https://cloud.tencent.com/document/product/1831/140759)

### 腾讯云 API 3.0

在「腾讯云 API 3.0」页签打开「腾讯云凭证」，输入名称、SecretId 和 SecretKey。使用临时密钥时同时填写 Token。云凭证按当前账号保存在本机，可在多组凭证间切换。目录包含 [WorkBuddy Enterprise API 概览](https://cloud.tencent.com/document/api/1831/138590) 中的 37 个操作。默认打开只读的 DescribeAgentList，修改 JSON 参数后即可发送或生成 cURL。服务端签名后发送到 workbuddyenterprise.tencentcloudapi.com，API 版本为 2026-07-09。生成的 cURL 包含限时签名，使用临时密钥时也含 Token，请在五分钟内执行。
