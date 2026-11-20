# 用 pi 运行时替换 hermes/codex

AI 推理链路（AI 对话、巡查、复盘提炼、个股研究、题材分析）目前绑定 hermes-agent（Python 3.14，随包分发数百 MB）与备选 codex 运行时。决定引入基于 earendil-works/pi（TypeScript，MIT）的第三运行时 `pi` 并设为默认：以 CLI `pi --mode rpc`（JSONL over stdio）子进程接入，Go 侧写协议翻译层（镜像 codex.go 对 Codex CLI 的做法）。选择 pi 的理由：原生覆盖 openai-completions / openai-responses / anthropic-messages 三协议；技能机制直接消费现有 `.agents/skills/*/SKILL.md`（Agent Skills 规范），资产零迁移；原生会话（fork/恢复）取代自建会话存储；npm 分发让 Python/uv 彻底退出发布链路。

落地分两步：pi 设为默认、hermes/codex 保留共存一个版本，跑稳后第二个 PR 物理删除。版本锁定镜像 `HERMES_AGENT_VERSION` 模式（锁 tag、准备脚本校验），以对冲 pi 仓库迁移与 API 快速演进的风险。

Status: accepted

## Considered Options

- Vercel AI SDK + 自建薄 agent 层（次选）：三协议原生、最稳的库级底座，但会话/技能/compaction 需自研数百行 TS；若 pi 的 PoC 验证不通过则降级至此。
- 保留 hermes：零改动，但 Python 运行时体积与开发模式准备成本是既成痛点。

## Consequences

- 前端协议（Hermes 风格 JSON-RPC，10 个消息类型）保持不变，全部适配发生在 Go 翻译层内。
- 现有模型设置（provider/base_url/api_mode/api_key）语义不变，由 pi 运行时映射为其 provider 配置。
