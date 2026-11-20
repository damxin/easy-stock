# easy-stock

A股 AI 投研工作台。从行情与题材，到个股研究、持仓巡检与 AI 持仓优化的本地优先研究系统。

## Language

### AI 推理链路

**运行时（Runtime）**：
本地 agent 执行引擎，承载 AI 对话、一次性调用、工具与技能执行；可在设置中切换，同一时刻只有一个生效。
_Avoid_：转发、harness、底座、pi

**Agent 会话（Agent Session）**：
一段可恢复的多轮对话上下文，由会话 ID 标识；历史消息的保管方属于运行时的实现细节。
_Avoid_：聊天记录（指前端展示层）、stored session

**一次性调用（One-shot Prompt）**：
巡查、复盘提炼、个股研究等场景发起的单次"提示词进、结论出"调用，不维持对话界面。
_Avoid_：任务、批处理

**模型服务（Model Service）**：
用户配置的大模型端点：服务商、Base URL、模型名与 API 协议（api_mode），密钥仅存于运行时私有存储。
_Avoid_：harness、渠道

### 能力资产

**Skill**：
以 `SKILL.md`（含 frontmatter name）为入口的本机能力包，可导入、启用、禁用；格式遵循行业通用约定，不绑定特定运行时。
_Avoid_：插件、扩展
