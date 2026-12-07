# 贡献指南

感谢你关注 Tensor Cube。项目仍在快速迭代，提交前请先确认改动与当前主产品方向一致：API 和 Conversation Host 负责产品状态，Agent Runtime 负责编排，UI 负责展示和交互。

## 开始之前

1. 阅读根目录 README 和 <code>docs/</code> 中的当前架构文档。
2. 对行为变化先搜索现有实现和测试。
3. 涉及协议、数据库、配置、认证、MCP、文件或 Shell 的改动，先在 Issue 中说明问题和影响范围。

## 本地开发

~~~sh
go test ./...
cd web && npm ci && npm test && npm run build
cd ../desktop && npm ci && npm run test:acp
~~~

本地配置复制 <code>config/config.example.yaml</code> 为 <code>config/config.local.yaml</code>。不要把 Provider key、JWT secret、数据库文件、日志或个人工作区文件提交到仓库。

产品标识、显示名和中文名统一定义在 [product.json](internal/branding/product.json)。Go、Web 和桌面打包都读取这份文件。内部事件、存储键和工具名使用功能名称。

## Pull Request 要求

- 标题说明用户可见的结果，例如 <code>feat: support Anthropic streaming tool calls</code>。
- 描述问题、解决方式、测试命令和已知限制。
- 保持改动集中，不要顺便提交本地数据库、打包产物或编辑器状态文件。
- 修改 API、数据库 schema、配置或用户数据格式时同步更新文档。
- 新增工具时说明权限模式、工作目录、超时、取消和审计行为。
- UI 改动应覆盖加载、空状态、错误和窄窗口布局。

## 提交信息

推荐使用简短的 Conventional Commits 风格：

~~~text
feat: add provider model discovery
fix: preserve streamed assistant messages
docs: explain MCP lifecycle
~~~

## 安全问题

不要在 Issue 或 Pull Request 中公开密钥、个人数据或可复现的高风险漏洞细节。请阅读 [SECURITY.md](SECURITY.md)。
