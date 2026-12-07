import type { LanguageId } from "./language";

type Pair = readonly [string, string];

// This migration table keeps the existing components source-compatible while
// making the already shipped UI language-aware. The bridge is intentionally
// limited to static labels and never touches conversation content or code.
const pairs: Pair[] = [
  ["执行工具前请求确认", "Ask for confirmation before running tools."],
  ["默认模型", "Default model"], ["默认模型说明", "About the default model"], ["保存默认模型", "Save default model"], ["任务、界面指令和新对话未指定模型时使用。", "Used when a task, interface instruction, or new conversation does not specify a model."],
  ["Agent 无需审批即可运行命令、修改或删除文件，可能造成数据丢失。", "The agent can run commands, modify files, or delete files without approval. This may cause data loss."],
  ["直接使用宿主机 SSH", "Use host SSH directly"], ["沙箱允许读取宿主机 SSH 配置和私钥，适合没有可用 SSH Agent 的环境；请只在信任的任务中启用。", "The sandbox may read the host SSH config and keys; use this only for trusted tasks when no SSH agent is available."],
  ["进入你的智能工作台", "Enter your intelligent workspace"], ["连接模型、工具与工作空间，继续你的 Agent 对话。", "Connect models, tools, and workspaces to continue your agent conversation."],
  ["Account", "账号"], ["Password", "密码"], ["Signing in", "正在登录"], ["Log in", "登录"], ["Agent login", "Agent 登录"],
  ["Primary navigation", "主导航"], ["Home", "主页"], ["People management", "人员管理"], ["MCP management", "MCP 管理"], ["Skill management", "Skill 管理"], ["Knowledge base management", "知识库管理"], ["Settings", "设置"], ["Log out", "退出登录"],
  ["Agent config", "Agent 配置"], ["工作模式", "Work mode"], ["Code：软件开发", "Code: software development"], ["Work：通用协作", "Work: general collaboration"], ["沙箱网络权限", "Sandbox network access"], ["关闭网络（Sandbox）", "No network (Sandbox)"], ["允许网络（Sandbox）", "Allow network (Sandbox)"], ["Git / SSH 凭据", "Git / SSH credentials"], ["禁止访问", "Disabled"], ["使用宿主机 SSH Agent", "Use host SSH agent"], ["仅转发 SSH_AUTH_SOCK，并只读使用 known_hosts，不会复制私钥。", "Only forwards SSH_AUTH_SOCK and reads known_hosts; private keys are never copied."], ["Saving", "保存中"], ["Save", "保存"], ["Language", "语言"], ["选择界面语言。语言列表可继续扩展。", "Choose the interface language. More languages can be added later."], ["Appearance", "外观"], ["Models", "模型"], ["Runtime", "运行时"], ["Speech", "语音"], ["对话通道", "Conversation channels"], ["微信", "WeChat"], ["Close settings", "关闭设置"], ["Settings sections", "设置栏目"],
  ["Speech services", "语音服务"], ["Provider", "供应商"], ["Endpoint", "端点"], ["Available", "可用"], ["Unavailable", "不可用"], ["Not checked", "未检测"], ["Checking", "检测中"], ["Check", "检测"], ["微信 Bot", "WeChat Bot"], ["通过微信扫码连接 iLink Bot。扫码成功后账号和 Token 会自动保存。", "Connect to the iLink Bot by scanning with WeChat. The account and token are saved after scanning."], ["启用微信 Bot", "Enable WeChat Bot"], ["iLink 地址", "iLink URL"], ["默认 Agent ID", "Default Agent ID"], ["工作目录", "Working directory"], ["保存中...", "Saving..."], ["已保存", "Saved"], ["未配置", "Not configured"], ["已配置", "Configured"], ["获取二维码", "Get QR code"], ["正在获取二维码...", "Getting QR code..."], ["请使用微信扫码", "Scan with WeChat"], ["扫码成功，正在保存", "Scan successful, saving"], ["二维码已过期，请重新扫码", "QR code expired, scan again"],
  ["Loading speech settings", "正在加载语音设置"], ["Disabled", "已停用"], ["Speech settings request failed", "语音设置请求失败"],
  ["Checking speech input", "正在确认语音输入状态"], ["Speech input unavailable", "语音输入暂不可用"], ["Last checked", "上次检测"],
  ["MCP 管理", "MCP management"], ["配置供 Agent 使用的本地进程和远程 MCP 服务。", "Configure local processes and remote MCP services for the agent."], ["MCP servers", "MCP 服务"], ["Add MCP server", "添加 MCP 服务"], ["No MCP servers mounted", "暂无已挂载的 MCP 服务"], ["Cancel", "取消"], ["Save MCP", "保存 MCP"], ["Name", "名称"], ["Transport", "传输方式"], ["Local stdio", "本地 stdio"], ["Streamable HTTP", "Streamable HTTP"], ["Endpoint", "端点"], ["Headers JSON", "Headers JSON"], ["Command", "命令"], ["Arguments", "参数"], ["Environment JSON", "环境变量 JSON"], ["Working directory", "工作目录"], ["Remote connection", "远程连接"], ["Local process", "本地进程"], ["Edit MCP", "编辑 MCP"], ["Remove MCP", "删除 MCP"], ["Enable MCP", "启用 MCP"], ["Disable MCP", "停用 MCP"],
  ["Skill 管理", "Skill management"], ["读取当前 Agent 进程用户目录下的 `~/.agents/skills/`。", "Read skills from the agent process user's `~/.agents/skills/` directory."], ["添加 Skill", "Add Skill"], ["刷新 Skill", "Refresh skills"], ["正在读取 Skill...", "Loading skills..."], ["暂无 Skill", "No skills"], ["请在 `~/.agents/skills/` 下放置包含 `SKILL.md` 的目录。", "Add directories containing `SKILL.md` under `~/.agents/skills/`."], ["查看 SKILL.md", "View SKILL.md"], ["关闭 Skill 内容", "Close skill content"], ["添加 Skill", "Add Skill"], ["保存到 ~/.agents/skills/", "Save to ~/.agents/skills/"], ["名称", "Name"], ["描述", "Description"], ["SKILL.md 指令内容", "SKILL.md instructions"], ["写入 Agent 执行该 Skill 时需要遵循的指令。", "Instructions the agent follows when using this skill."], ["保存中", "Saving"],
  ["知识库管理", "Knowledge base management"], ["知识库", "Knowledge bases"], ["管理 Agent 可查询的文本、图片和文档目录。", "Manage text, image, and document directories available to the agent."], ["刷新知识库", "Refresh knowledge bases"], ["新建知识库", "New knowledge base"], ["正在读取...", "Loading..."], ["还没有知识库", "No knowledge bases yet"], ["选择或新建一个知识库", "Select or create a knowledge base"], ["新建文件", "New file"], ["目录为空", "Directory is empty"], ["编辑", "Edit"], ["预览", "Preview"], ["保存文件", "Save file"], ["删除文件", "Delete file"], ["新建 Markdown 文件", "New Markdown file"], ["文件路径", "File path"], ["内容", "Content"], ["创建文件", "Create file"],
  ["People", "人员"], ["人员管理", "People management"], ["Add person", "添加人员"], ["Edit person", "编辑人员"], ["Delete person", "删除人员"], ["Close person dialog", "关闭人员弹窗"], ["Save person", "保存人员"],
  ["New conversation", "新建对话"], ["先设置可选信息，发送首条消息时才会创建会话。", "Set optional details first. The conversation is created when you send the first message."], ["Conversation", "对话"], ["标题可以留空，首条消息发送后会自动生成。", "The title can be empty and will be generated after the first message."], ["Title", "标题"], ["Description", "描述"], ["Workspace directories", "工作目录"], ["每个目录都可以独立使用原目录或 Git worktree。", "Each directory can use the original path or an independent Git worktree."], ["Additional directories", "副目录"], ["Primary directory", "主目录"], ["Mode", "模式"], ["Use selected directory", "使用所选目录"], ["Create temporary worktree", "创建临时 worktree"], ["Creating", "创建中"], ["Create conversation", "创建对话"], ["Select directory", "选择目录"], ["Select a directory", "选择目录"], ["Browse", "浏览"], ["Select this directory", "选择此目录"], ["Select directory", "选择目录"], ["Go to parent directory", "返回上级目录"], ["Parent directory", "上级目录"], ["输入目录路径后回车", "Enter a directory path and press Enter"], ["Loading directories...", "正在读取目录..."], ["No subdirectories.", "没有子目录。"], ["Use this directory", "使用此目录"],
  ["Allow tool execution?", "允许执行工具？"], ["Agent tool", "Agent 工具"], ["The agent requested this tool while working on your conversation.", "Agent 在处理当前对话时请求执行此工具。"], ["No arguments", "无参数"], ["Reject", "拒绝"], ["Allow once", "允许一次"], ["Reject tool", "拒绝工具"], ["会话已过期", "Session expired"], ["您的登录会话已过期，需要重新登录后才能继续操作。", "Your login session has expired. Sign in again to continue."], ["当前编辑的内容不会丢失，请选择登录方式。", "Your current edits will not be lost. Choose a sign-in option."], ["返回登录页", "Return to login"], ["在新页面中登录", "Sign in in a new page"],
  ["Conversation members", "对话成员"], ["Close members drawer", "关闭成员面板"], ["成员名称", "Member name"], ["角色", "Role"], ["职责描述", "Role description"], ["添加成员", "Add member"], ["Remove member", "删除成员"], ["Browser address", "浏览器地址"], ["Enter URL", "输入 URL"], ["Browser unavailable", "浏览器不可用"], ["Browser automation is available in the desktop app.", "浏览器自动化仅在桌面应用中可用。"], ["Native Terminal", "原生终端"], ["Terminal output", "终端输出"], ["Terminal connection failed", "终端连接失败"], ["Terminal connection closed", "终端连接已关闭"], ["Files", "文件"], ["Directory", "目录"], ["No files in this directory.", "此目录没有文件。"], ["Workspace root", "工作区根目录"], ["Working tree changes", "工作区变更"], ["Clean working tree", "工作区干净"], ["No unstaged changes.", "没有未暂存的变更。"], ["Review workspace", "审阅工作区"], ["Audit", "审计"], ["Git whitespace checks", "Git 空白检查"], ["No findings", "没有发现问题"], ["Workspace checks are clean.", "工作区检查通过。"], ["findings", "项问题"], ["Diff", "差异"], ["Tool workspace", "工具工作区"], ["New tool", "新建工具"],
  ["Live output", "实时输出"], ["Live speech output", "实时语音输出"], ["Finalizing transcript", "正在完成语音转写"], ["trace", "追踪"], ["turn", "轮次"], ["conversation", "对话"], ["audio", "音频"], ["Primary navigation", "主导航"], ["Close", "关闭"],
  ["Realtime agent control room", "实时 Agent 控制台"], ["Voice agent workbench", "语音 Agent 工作台"], ["Conversations", "对话列表"], ["Conversation list", "对话列表"], ["Pinned", "已置顶"], ["Recent", "最近"], ["Search conversations", "搜索对话"], ["Search", "搜索"], ["No conversations", "暂无对话"], ["Open conversations", "打开对话列表"], ["More actions", "更多操作"], ["More conversation actions", "更多对话操作"], ["Show tools", "显示工具"], ["Hide tools", "隐藏工具"], ["Expand tools panel", "展开工具面板"], ["Collapse tools panel", "收起工具面板"], ["Resize tools panel", "调整工具面板宽度"], ["Agent conversation", "Agent 对话"], ["Text message", "文字消息"], ["Send message", "发送消息"], ["Recording", "录音中"], ["Stop recording", "停止录音"], ["Cancel turn", "取消本轮"], ["Processing text", "正在处理文字"], ["Connecting", "连接中"], ["Thinking", "思考中"], ["Processing", "处理中"], ["Show conversation details", "显示对话详情"], ["Hide conversation details", "隐藏对话详情"], ["Tool permission mode", "工具权限模式"], ["请求批准", "Request approval"], ["完全权限", "Full access"], ["Event debug stream", "事件调试流"], ["Conversation events", "对话事件"], ["Selected directory", "所选目录"], ["Temporary worktree", "临时 worktree"], ["Not set", "未设置"], ["None", "无"], ["Model", "模型"], ["Reasoning effort", "推理强度"],
  ["Workspace tools", "工具工作区"], ["Open a tool to inspect and work with this conversation.", "打开一个工具来查看和处理当前对话。"], ["New workspace tool tabs", "新建工作区工具标签"], ["Terminal", "终端"], ["Review", "审阅"], ["Files", "文件"], ["Diff", "差异"], ["Audit", "审计"], ["Chat", "侧边聊天"], ["New tool tab", "新建工具标签"],
  ["Performance", "性能"], ["Message cache conversations", "消息缓存会话数"], ["Only limits the number of loaded conversations kept in frontend memory. Evicted conversations are loaded from the database when opened again.", "仅限制前端内存中的已加载消息数量。淘汰后再次打开会话时，会从数据库重新加载历史记录。"],
  ["Unable to read member status", "无法读取成员状态"], ["Unable to save member", "保存成员失败"], ["Add member failed", "添加成员失败"], ["Remove member failed", "删除成员失败"], ["Schedule", "调度"], ["Member name", "成员名称"], ["Role", "角色"], ["Role description", "职责描述"], ["Dispatch history", "调度历史"],
  ["File manager", "文件管理器"], ["Open failed", "打开失败"], ["Context information", "上下文信息"], ["System prompt", "系统提示词"], ["History messages", "历史消息"], ["Current input", "当前输入"], ["Not triggered", "未触发"], ["Compacting", "压缩中"], ["Completed", "已完成"], ["Failed", "失败"], ["Sub-agent", "子 Agent"], ["In progress", "进行中"], ["Current turn changes", "本轮文件修改"], ["Send...", "发送中..."], ["No primary directory", "没有主目录"],
  ["Need to sign in before browsing directories.", "需要登录后浏览目录。"], ["Unable to read directory.", "无法读取目录。"], ["My interfaces", "我的界面"], ["Let Agent create and adjust this interface through conversation.", "通过对话让 Agent 创建和调整这个界面。"], ["Unable to read interface", "无法读取界面"], ["Interface management", "界面管理"], ["Refresh interface", "刷新界面"], ["Not provided", "未填写描述"], ["An interface maintained by you and the Agent", "由 Agent 和你共同维护的界面"], ["Delete interface", "删除界面"], ["Create interface failed", "创建界面失败"], ["New interface", "新建界面"], ["Project status dashboard", "项目状态看板"], ["What information should this interface show?", "这个界面用于展示什么信息？"], ["Create interface", "创建界面"], ["Title", "标题"], ["Metric", "指标"], ["Status", "状态"], ["Unknown", "未知"], ["Tag", "标签"], ["Progress", "进度"], ["Data table", "数据表"], ["List", "列表"], ["Action", "操作"], ["Input", "输入"], ["Select", "选择"], ["Switch", "开关"],
  ["Unable to read knowledge bases", "无法读取知识库"], ["Unable to read knowledge base directory", "无法读取知识库目录"], ["Unable to read file", "无法读取文件"], ["Save file failed", "保存文件失败"], ["Delete file failed", "删除文件失败"], ["Knowledge base management", "知识库管理"], ["Refresh knowledge bases", "刷新知识库"], ["Save file", "保存文件"], ["Delete file", "删除文件"], ["Create knowledge base failed", "创建知识库失败"], ["New knowledge base", "新建知识库"], ["Knowledge base directory", "知识库目录"], ["New Markdown file", "新建 Markdown 文件"], ["Please enter a file name.", "请输入文件名。"], ["Save adds the .md suffix automatically.", "保存时会自动添加 .md 后缀。"], ["New file failed", "新建文件失败"], ["Create file", "创建文件"],
  ["Interface", "界面"], ["Scheduled tasks", "定时任务"], ["Conversation creation failed.", "创建对话失败。"], ["For example: review concurrency issues in the payment module", "例如：审查支付模块的并发问题"], ["Describe the task goal, constraints, and desired result.", "描述任务目标、约束和希望得到的结果。"], ["Unable to read scheduled tasks", "无法读取定时任务"], ["Scheduled task operation failed", "定时任务操作失败"], ["Scheduled task management", "定时任务管理"], ["Refresh scheduled tasks", "刷新定时任务"], ["Resume task", "恢复任务"], ["Pause task", "暂停任务"], ["Run now", "立即执行"], ["Edit task", "编辑任务"], ["Delete task", "删除任务"], ["Not run yet", "尚未运行"], ["Please enter a task name and instruction", "请填写任务名称和执行指令"], ["Save scheduled task failed", "保存定时任务失败"], ["Edit scheduled task", "编辑定时任务"], ["New scheduled task", "新建定时任务"], ["Daily project status check", "每日检查项目状态"], ["Optional", "可选"], ["Check the current project build and summarize anomalies.", "请检查当前项目的构建状态，并汇总异常。"], ["Project directory", "项目主目录"], ["Project configuration", "项目配置"], ["New conversation directory", "新对话目录"], ["Directory mode", "目录模式"], ["Use directory directly", "直接使用目录"], ["Run in a temporary worktree", "创建临时 worktree"], ["Save task", "保存任务"], ["One time", "一次性"], ["Bind an existing conversation", "绑定已有对话"], ["Create a new conversation each time", "每次创建新对话"], ["Running", "运行中"], ["Paused", "已暂停"], ["Executing", "执行中"], ["Error", "有错误"],
  ["Add to message context", "加入消息上下文"], ["Unable to read Skill list", "无法读取 Skill 列表"], ["Unable to read Skill content", "无法读取 Skill 内容"], ["The current connection does not support adding Skills", "当前连接不支持添加 Skill"], ["No description", "无描述"], ["View SKILL.md", "查看 SKILL.md"], ["Close Skill content", "关闭 Skill 内容"], ["The name may contain only letters, numbers, underscores, and hyphens, and cannot start with a number.", "名称只能使用字母、数字、下划线和连字符，且不能以数字开头。"], ["Please enter Skill instructions.", "请填写 Skill 指令内容。"], ["Create Skill failed", "创建 Skill 失败"], ["Code review workflow", "代码审查工作流"], ["Instructions the Agent follows when running this Skill.", "写入 Agent 执行该 Skill 时需要遵循的指令。"],
  ["Optional, generated after the first message", "可选，首条消息后自动生成"], ["Optional, describe the task goal and constraints", "可选，描述任务目标和约束"], ["New member name", "新成员名称"], ["Added message context", "已加入的消息上下文"], ["Remove", "移除"], ["Failed to read attachment", "读取附件失败"], ["Context window used: ${percent}%", "已使用 ${percent}% 上下文窗口"], ["Show context window usage after sending a message", "发送消息后显示上下文窗口使用情况"],
  ["Unable to read WeChat configuration", "读取微信配置失败"], ["WeChat runtime status unavailable", "读取微信运行状态失败"], ["Save WeChat configuration failed", "保存微信配置失败"], ["Saving configuration and getting QR code...", "正在保存配置并获取二维码..."], ["Get QR code failed", "获取二维码失败"], ["Scan successful, loading configuration", "扫码成功，正在读取配置"], ["Scan successful. Enable WeChat Bot and save.", "扫码成功，请开启微信 Bot 并保存"], ["Scan successful. Complete the default Agent ID and working directory, then save.", "扫码成功，请补充默认 Agent ID 和工作目录并保存"], ["Scan successful. Bot is starting", "扫码成功，Bot 正在启动"], ["Scan status unavailable", "读取扫码状态失败"], ["Scanned. Confirm in WeChat", "已扫码，请在微信中确认"], ["Saved Agent ID", "保存后的 Agent ID"], ["Waiting for scan", "等待扫码"], ["Connect WeChat", "扫码连接微信"], ["WeChat Bot login QR code", "微信 Bot 登录二维码"], ["Checking channel status", "正在检测通道状态"], ["Channel disabled", "通道未启用"], ["Configuration incomplete", "配置不完整"], ["Starting channel", "正在启动通道"], ["Long-polling connection", "长轮询连接中"], ["Starting long polling", "正在建立长轮询"], ["Long polling connected", "长轮询已连接"], ["Long-polling error, retrying", "长轮询异常，正在重试"], ["Channel stopped", "通道已停止"],
  ["Processing steps", "处理过程"], ["Thought process", "思考过程"], ["Delete interface failed", "删除界面失败"], ["Product documentation", "产品文档"], ["Delete additional directory", "删除副目录"], ["Attachment upload failed.", "附件上传失败。"], ["Edit message failed.", "编辑消息失败。"], ["Unable to create Skill", "无法创建 Skill"], ["Interface request failed", "界面请求失败"], ["Knowledge base request failed", "知识库请求失败"], ["Scheduled task request failed", "定时任务请求失败"], ["Conversation messages", "对话消息"], ["Simplified Chinese", "简体中文"], ["Blue-purple", "蓝紫色"], ["Blue-purple dark", "蓝紫色-暗"], ["Blue-yellow", "蓝黄色"], ["Light blue", "淡蓝色"],
  ["Member", "成员"], ["Send", "发送"], ["Refresh", "刷新"], ["Delete", "删除"], ["Resume", "恢复"], ["Pause", "暂停"], ["Create task", "新建任务"],
  ["Refresh MCP status", "刷新 MCP 状态"], ["Unable to refresh MCP status", "无法刷新 MCP 状态"],
  ["Save workspace", "保存工作区"], ["Edit workspaces", "编辑工作区"], ["Delete side chat", "删除侧边聊天"], ["Copy code", "复制代码"], ["Copy command", "复制命令"], ["Copy input", "复制输入"], ["Copy output", "复制输出"],
  ["Create personal workbenches, dashboards, monitoring views, and device control interfaces.", "创建个人操作台、数据看板、监控视图和设备控制界面。"], ["No interfaces yet", "还没有界面"], ["Create a blank interface, or ask Agent to create one in conversation.", "可以新建一个空白界面，或直接在对话中让 Agent 创建。"], ["Select an interface", "选择一个界面"], ["Use interfaces for information dashboards, monitoring data, news, home devices, and developer tools.", "界面可以用于信息看板、监控数据、新闻资讯、家庭设备和开发工具。"],
  ["Manage the people profiles that can join conversations.", "管理可以加入对话的人员档案。"], ["Create a person profile first, then select members when creating a conversation.", "先创建人员档案，再在新建对话时选择成员。"], ["Run one-off, interval, or Cron plans so Agent can execute tasks automatically.", "按一次性、间隔或 Cron 计划，让 Agent 自动执行任务。"], ["My tasks", "我的任务"], ["No scheduled tasks yet", "还没有定时任务"], ["Tasks run in the background according to their schedule after creation.", "创建后，任务会在后台按计划运行。"], ["Select a scheduled task", "选择一个定时任务"], ["Tasks can bind an existing conversation or project, or create a new conversation each time.", "任务可以绑定已有对话、项目，或每次创建新对话。"],
  ["Open with", "打开方式"], ["Loading conversation", "正在加载对话"], ["Fill in a message to create a new conversation.", "填写消息后，将创建一个新的对话。"], ["Frontend real-time estimate", "前端实时预估值"], ["Context compaction", "上下文压缩"], ["You can add optional members", "可选成员"], ["No selectable members", "暂无可选成员"], ["Fixed interval", "固定间隔"], ["Interval (seconds)", "间隔（秒）"], ["Cron expression", "Cron 表达式"], ["Execution target", "执行目标"], ["Existing conversation", "已有对话"], ["Project", "项目"], ["New chat", "新对话"], ["Select conversation", "选择对话"], ["Please select a conversation", "请选择对话"], ["Run plan", "运行计划"], ["Next run", "下次运行"], ["Last run", "最近运行"], ["Instruction", "执行指令"], ["No files selected", "未选择文件"],
  ["Select provider", "选择供应商"], ["Select model", "选择模型"], ["Choose file", "选择文件"], ["Add files and images", "添加文件和图片"], ["Show detailed information after a turn", "发送一轮对话后显示详细信息"], ["Directory is empty", "目录为空"], ["Choose a file to start editing", "选择一个文件开始编辑"], ["This file type can be managed in the directory but is not editable online yet.", "该文件类型可以在目录中管理，但暂不支持在线编辑。"],
  ["People library", "人员库"], ["Agent restored", "Agent 已恢复"], ["Conversation model", "对话模型"], ["Tools", "工具"], ["Open tools", "已打开工具"], ["No messages yet", "暂无消息"], ["Copy message", "复制消息"], ["Copied", "已复制"], ["Edit and resend message", "编辑并重新发送消息"], ["Fork conversation from this message", "从此消息分叉对话"], ["Final result", "最终结果"], ["Details", "详情"], ["Show tool input and output", "查看工具输入和输出"], ["Show subagent details", "查看子 Agent 详情"], ["Choose a directory", "选择目录"],
];

const interfaceAutomationPairs: Pair[] = [
  ["Interface command", "界面指令"], ["Run manually or let Agent update this interface on a schedule", "手动执行或按计划让 Agent 更新这个界面"], ["Execution command", "执行指令"], ["For example: fetch today's AI news, organize it for this interface, and update the interface.", "例如：获取今天的 AI 行业资讯，整理成适合这个界面展示的内容并更新界面。"], ["Save command", "保存指令"], ["Save interface command failed", "保存界面指令失败"], ["Please fill in the interface command first", "请先填写界面指令"], ["Run interface command failed", "执行界面指令失败"], ["Update interface schedule failed", "更新界面计划失败"], ["Automatic schedule", "自动执行计划"], ["Enabled", "已启用"], ["Disabled", "未启用"], ["Every interval", "固定间隔"], ["Once", "一次性"], ["Next run", "下次执行"], ["Last run", "最近执行"], ["Runs", "已执行"], ["Interface command is not configured", "未配置"],
];

const lookup = new Map<string, Pair>();
for (const pair of pairs) {
  lookup.set(pair[0], pair);
  lookup.set(pair[1], pair);
}
for (const pair of interfaceAutomationPairs) {
  lookup.set(pair[0], pair);
  lookup.set(pair[1], pair);
}

type DynamicTranslation = {
  pattern: RegExp;
  translate(value: string, language: LanguageId, match: RegExpMatchArray): string | undefined;
};

// A small set of UI-only patterns keeps counters and durations localized while
// leaving conversation text, model output, paths, and file contents untouched.
const dynamicTranslations: DynamicTranslation[] = [
  { pattern: /^已使用 (\d+)% 上下文窗口$/u, translate: (value, language, match) => language === "en" ? `Context window used: ${match[1]}%` : value },
  { pattern: /^Context window used: (\d+)%$/u, translate: (value, language, match) => language === "zh-CN" ? `已使用 ${match[1]}% 上下文窗口` : value },
  { pattern: /^上下文窗口 (.+) \/ (.+) tokens 系统 (.+) · 历史 (.+) 工具 (.+) · 当前输入 (.+)$/u, translate: (value, language, match) => language === "en" ? `Context window ${match[1]} / ${match[2]} tokens · system ${match[3]} · history ${match[4]} · tools ${match[5]} · input ${match[6]}` : value },
  { pattern: /^Context window (.+) \/ (.+) tokens · system (.+) · history (.+) · tools (.+) · input (.+)$/u, translate: (value, language, match) => language === "zh-CN" ? `上下文窗口 ${match[1]} / ${match[2]} tokens 系统 ${match[3]} · 历史 ${match[4]} · 工具 ${match[5]} · 当前输入 ${match[6]}` : value },
  { pattern: /^(\d+) 项$/u, translate: (value, language, match) => language === "en" ? `${match[1]} items` : value },
  { pattern: /^(\d+) items$/u, translate: (value, language, match) => language === "zh-CN" ? `${match[1]} 项` : value },
  { pattern: /^用时\s+(.+)$/u, translate: (value, language, match) => language === "en" ? `Duration ${match[1]}` : value },
  { pattern: /^Duration (.+)$/u, translate: (value, language, match) => language === "zh-CN" ? `用时 ${match[1]}` : value },
  { pattern: /^已压缩 (\d+) 条历史消息，节省 (.+) tokens$/u, translate: (value, language, match) => language === "en" ? `Compacted ${match[1]} history messages, saved ${match[2]} tokens` : value },
  { pattern: /^Compacted (\d+) history messages, saved (.+) tokens$/u, translate: (value, language, match) => language === "zh-CN" ? `已压缩 ${match[1]} 条历史消息，节省 ${match[2]} tokens` : value },
  { pattern: /^本轮修改 (\d+) 个文件 \+ (\d+) - (\d+)$/u, translate: (value, language, match) => language === "en" ? `Changes this turn · ${match[1]} files · +${match[2]} -${match[3]}` : value },
  { pattern: /^Changes this turn · (\d+) files · \+(\d+) -(\d+)$/u, translate: (value, language, match) => language === "zh-CN" ? `本轮修改 ${match[1]} 个文件 + ${match[2]} - ${match[3]}` : value },
  { pattern: /^每 (\d+) 秒$/u, translate: (value, language, match) => language === "en" ? `Every ${match[1]} seconds` : value },
  { pattern: /^Every (\d+) seconds$/u, translate: (value, language, match) => language === "zh-CN" ? `每 ${match[1]} 秒` : value },
  { pattern: /^(\d+)小时(\d+)分钟(\d+)秒$/u, translate: (value, language, match) => language === "en" ? `${match[1]}h ${match[2]}m ${match[3]}s` : value },
  { pattern: /^(\d+)h (\d+)m (\d+)s$/u, translate: (value, language, match) => language === "zh-CN" ? `${match[1]}小时${match[2]}分钟${match[3]}秒` : value },
  { pattern: /^(\d+)分钟(\d+)秒$/u, translate: (value, language, match) => language === "en" ? `${match[1]}m ${match[2]}s` : value },
  { pattern: /^(\d+)m (\d+)s$/u, translate: (value, language, match) => language === "zh-CN" ? `${match[1]}分钟${match[2]}秒` : value },
  { pattern: /^(\d+)秒$/u, translate: (value, language, match) => language === "en" ? `${match[1]}s` : value },
  { pattern: /^(\d+)s$/u, translate: (value, language, match) => language === "zh-CN" ? `${match[1]}秒` : value },
];

function translated(value: string, language: LanguageId) {
  const pair = lookup.get(value.trim());
  if (!pair) {
    for (const rule of dynamicTranslations) {
      const match = value.trim().match(rule.pattern);
      if (match) return rule.translate(value, language, match);
    }
    return undefined;
  }
  const firstIsChinese = /[\u3400-\u9fff]/u.test(pair[0]);
  const secondIsChinese = /[\u3400-\u9fff]/u.test(pair[1]);
  if (firstIsChinese && !secondIsChinese) return language === "en" ? pair[1] : pair[0];
  if (secondIsChinese && !firstIsChinese) return language === "en" ? pair[0] : pair[1];
  return pair[1];
}

function replaceText(node: Text, language: LanguageId) {
  const raw = node.nodeValue ?? "";
  const value = raw.trim();
  if (!value) return;
  const next = translated(value, language);
  if (!next || next === value) return;
  const start = raw.indexOf(value);
  node.nodeValue = `${raw.slice(0, start)}${next}${raw.slice(start + value.length)}`;
}

function shouldSkip(element: Element) {
  return Boolean(element.closest("script,style,pre,code,[contenteditable=\"true\"],.message-body,.conversation-message,.chat-message,.live-turn"));
}

export function translateDocument(language: LanguageId) {
  if (typeof document === "undefined") return;
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  const nodes: Text[] = [];
  let node: Node | null;
  while ((node = walker.nextNode())) {
    if (node.parentElement && !shouldSkip(node.parentElement)) nodes.push(node as Text);
  }
  nodes.forEach((item) => replaceText(item, language));
  document.querySelectorAll<HTMLElement>("[aria-label],[title],[placeholder]").forEach((element) => {
    if (shouldSkip(element)) return;
    for (const attribute of ["aria-label", "title", "placeholder"]) {
      const value = element.getAttribute(attribute);
      const next = value ? translated(value, language) : undefined;
      if (next && next !== value) element.setAttribute(attribute, next);
    }
  });
}

export function watchDocumentLanguage(language: LanguageId) {
  translateDocument(language);
  const observer = new MutationObserver(() => translateDocument(language));
  observer.observe(document.body, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ["aria-label", "title", "placeholder"] });
  return () => observer.disconnect();
}
