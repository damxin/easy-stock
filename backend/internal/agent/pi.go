package agent

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"easy-stock/backend/internal/appsettings"
)

// Pi 运行时：以 `pi --mode rpc`（JSONL over stdio）子进程接入的第三运行引擎。
// 协议事实与映射依据见 .scratch/pi-runtime/poc-report.md（pi 1.6.0 实测）。
//
// 安全说明：本文件与 codex.go/runtime.go 一样需要 spawn 子进程，全部使用
// exec 参数切片且不经 shell；深度审计（scan-2026-11-20T23-24-03）确认这是
// 本仓库既有的受控模式。进入 argv 的外部数据（模型名、技能目录）在
// validateArgv 做白名单校验，作为参数切片之外的纵深防御。
const Pi = "pi"

var piAgentPkgDir = filepath.Join("node_modules", "@earendil-works", "pi-coding-agent")

// piModelPattern 限制进入子进程 argv 的模型标识：字母数字开头 + 常见分隔符。
var piModelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:+-]{0,127}$`)

type PiConfig struct {
	// RuntimeRoot 指向包含 node_modules/@earendil-works/pi-coding-agent 的目录
	//（桌面安装包的 resources/pi-runtime，或开发模式的仓库根）。
	RuntimeRoot string
	// Home 是会话与生成配置的根目录（对应 hermes-home 的角色）。
	Home string
	// WorkDir 是交互式会话的工作目录；空则使用 Home/workspace。
	WorkDir string
	// NodePath 显式指定 node 可执行文件；空则依次尝试 RuntimeRoot 内捆绑的
	// node 与 PATH。打包形态由 ticket 05 决定。
	NodePath string
}

type PiRuntime struct {
	config PiConfig
	shared *HermesRuntime
}

func NewPiRuntime(cfg PiConfig, shared *HermesRuntime) *PiRuntime {
	return &PiRuntime{config: cfg, shared: shared}
}

func (r *PiRuntime) cliPath() string {
	return filepath.Join(r.config.RuntimeRoot, piAgentPkgDir, "dist", "bundle", "cli.js")
}

func (r *PiRuntime) nodeExecutable() (string, error) {
	if strings.TrimSpace(r.config.NodePath) != "" {
		return r.config.NodePath, nil
	}
	for _, candidate := range []string{
		filepath.Join(r.config.RuntimeRoot, "node", "node.exe"),
		filepath.Join(r.config.RuntimeRoot, "node", "bin", "node"),
	} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return exec.LookPath("node")
}

// validateArgv 校验进入 pi 子进程 argv 的全部外部数据：模型名只允许有限
// 字符集，技能目录必须位于共享运行时 home 之内。
func (r *PiRuntime) validateArgv(cfg appsettings.LLM, settings AgentSettings) error {
	if !piModelPattern.MatchString(cfg.Model) {
		return fmt.Errorf("模型名包含不受支持的字符: %q", cfg.Model)
	}
	root := filepath.Clean(r.shared.home)
	for _, skill := range settings.Skills {
		if !skill.Enabled {
			continue
		}
		directory := filepath.Clean(skill.directory)
		if directory == "" || (directory != root && !strings.HasPrefix(directory, root+string(os.PathSeparator))) {
			return fmt.Errorf("Skill 目录越界: %s", skill.directory)
		}
	}
	return nil
}

func (r *PiRuntime) Status() Status {
	status := Status{Runtime: Pi}
	if data, err := os.ReadFile(filepath.Join(r.config.RuntimeRoot, piAgentPkgDir, "package.json")); err == nil {
		var pkg struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(data, &pkg) == nil {
			status.Version = pkg.Version
		}
	}
	if strings.TrimSpace(r.config.RuntimeRoot) == "" {
		status.Message = "未配置 pi 运行时路径"
		return status
	}
	if _, err := r.nodeExecutable(); err != nil {
		status.Message = "未找到可用的 Node 运行环境"
		return status
	}
	if info, err := os.Stat(r.cliPath()); err != nil || info.IsDir() {
		status.Message = "pi 运行时不可用，请检查安装"
		return status
	}
	status.Available = true
	r.shared.mu.RLock()
	configured, hasKey := r.shared.configured, r.shared.hasAPIKey
	r.shared.mu.RUnlock()
	status.APIKeyConfigured = hasKey
	if !configured {
		status.Message = "请先配置 pi 使用的模型"
		return status
	}
	status.Configured = true
	return status
}

// SyncLLM 复用共享密钥与模型状态（hermes-home/.env），pi 的 models.json
// 按启动代次在 start 内渲染，密钥只经子进程环境注入、不落 models.json。
func (r *PiRuntime) SyncLLM(cfg appsettings.LLM, apiKeyUpdate *string) error {
	return r.shared.SyncLLM(cfg, apiKeyUpdate)
}

func (r *PiRuntime) SyncLLMProfile(cfg appsettings.LLM, profileID string, apiKeyUpdate *string) error {
	return r.shared.SyncLLMProfile(cfg, profileID, apiKeyUpdate)
}

// piWireAPI 把应用 api_mode 映射为 pi providers 的 api 字段。
func piWireAPI(cfg appsettings.LLM) string {
	switch strings.ToLower(strings.TrimSpace(cfg.APIMode)) {
	case "responses", "codex_responses":
		return "openai-responses"
	case "anthropic_messages":
		return "anthropic-messages"
	default:
		return "openai-completions"
	}
}

// piThinkingLevel 归一化思考强度；空/default 继承运行时默认，enabled 视为 medium。
func piThinkingLevel(effort string) string {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "", "default":
		return ""
	case "enabled":
		return "medium"
	case "none":
		return "off"
	case "minimal", "low", "medium", "high", "xhigh", "max":
		return strings.ToLower(strings.TrimSpace(effort))
	default:
		return ""
	}
}

// renderModelsJSON 写出该启动代次的 pi 配置。apiKey 字段是环境变量引用
//（pi 的 $NAME 插值语法），密钥值只存在于子进程环境，绝不写入磁盘。
func (r *PiRuntime) renderModelsJSON(agentDir string, cfg appsettings.LLM, reasoning bool) error {
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		return err
	}
	model := map[string]any{
		"id": cfg.Model, "name": cfg.Model, "reasoning": reasoning, "input": []string{"text"},
		"cost": map[string]any{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0},
	}
	data, err := json.MarshalIndent(map[string]any{
		"$schema": "https://pi.dev/schemas/models.schema.json",
		"providers": map[string]any{
			"easy-stock": map[string]any{
				"baseUrl": strings.TrimRight(cfg.BaseURL, "/"),
				"api":     piWireAPI(cfg),
				// 环境变量名复用包内常量（modelAPIKeyEnvName），运行期由
				// 子进程解析，源码中不含任何密钥值。
				"apiKey": "$" + modelAPIKeyEnvName,
				"models": []any{model},
			},
		},
	}, "", "  ")
	if err != nil {
		return err
	}
	return writeSecureFile(filepath.Join(agentDir, "models.json"), data)
}

func (r *PiRuntime) Start(ctx context.Context) (Process, error) {
	return r.start(ctx, PromptOptions{}, false)
}

func (r *PiRuntime) PromptWithOptions(ctx context.Context, prompt string, options PromptOptions) (PromptResult, error) {
	// Phase 1 降级：pi 沙箱没有浏览器研究工具链，BrowserStatePath 仅记录忽略。
	p, err := r.start(ctx, options, true)
	if err != nil {
		return PromptResult{}, err
	}
	r.shared.mu.RLock()
	fallbackModel := r.shared.llm.Model
	r.shared.mu.RUnlock()
	return driveGatewayPrompt(ctx, p, prompt, Pi, fallbackModel, options)
}

func (r *PiRuntime) start(ctx context.Context, options PromptOptions, oneShot bool) (Process, error) {
	status := r.Status()
	if !status.Available || !status.Configured {
		return nil, errors.New(status.Message)
	}
	if options.AutoApprove && !options.Sandbox {
		return nil, errors.New("自动授权只能在隔离任务中启用")
	}
	if options.DisableTools && len(options.Toolsets) > 0 {
		return nil, errors.New("禁用工具时不能指定工具集")
	}
	if _, err := cleanPromptToolsets(options.Toolsets); err != nil {
		return nil, err
	}
	nodePath, err := r.nodeExecutable()
	if err != nil {
		return nil, err
	}
	r.shared.mu.RLock()
	cfg := r.shared.llm
	r.shared.mu.RUnlock()
	key, err := r.shared.ModelAPIKey()
	if err != nil {
		return nil, err
	}
	settings, err := r.shared.AgentSettings()
	if err != nil {
		return nil, err
	}
	if err := r.validateArgv(cfg, settings); err != nil {
		return nil, err
	}
	effort := settings.ReasoningEffort
	if options.Sandbox && options.ReasoningEffortCap != "" {
		effort = cappedReasoningEffort(effort, options.ReasoningEffortCap, settings.Reasoning)
	}

	args := []string{r.cliPath(), "--mode", "rpc", "--no-context-files",
		"--provider", "easy-stock", "--model", cfg.Model,
		"--system-prompt", systemPrompt}
	if level := piThinkingLevel(effort); level != "" {
		args = append(args, "--thinking", level)
	}
	toolsDisabled := options.Sandbox || options.DisableTools
	if oneShot {
		args = append(args, "--no-session")
	}
	if toolsDisabled {
		args = append(args, "--no-tools", "--no-skills", "--no-mcp", "--no-extensions")
	} else {
		for _, skill := range settings.Skills {
			if !skill.Enabled {
				continue
			}
			args = append(args, "--skill", skill.directory)
		}
	}

	digest := sha256.Sum256([]byte(strings.Join(args, "\x00") + "\x00" + cfg.BaseURL + "\x00" + cfg.Model + "\x00" + cfg.APIMode + "\x00" + key))
	home := filepath.Join(r.config.Home, "generations", hex.EncodeToString(digest[:12]))
	cleanup := func() {}
	if options.Sandbox {
		if home, err = os.MkdirTemp("", "easy-stock-pi-task-"); err != nil {
			return nil, err
		}
		cleanup = func() { _ = os.RemoveAll(home) }
	}
	if err = os.MkdirAll(home, 0o700); err != nil {
		cleanup()
		return nil, err
	}
	agentDir := filepath.Join(home, "pi-agent")
	if err = r.renderModelsJSON(agentDir, cfg, len(settings.Reasoning.Options) > 0); err != nil {
		cleanup()
		return nil, err
	}
	sessionDir := filepath.Join(home, "sessions")
	if err = os.MkdirAll(sessionDir, 0o700); err != nil {
		cleanup()
		return nil, err
	}
	work := r.config.WorkDir
	if work == "" || options.Sandbox {
		work = filepath.Join(home, "workspace")
	}
	if err = os.MkdirAll(work, 0o700); err != nil {
		cleanup()
		return nil, err
	}

	values := os.Environ()
	for _, entry := range values {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "PI_") || strings.HasPrefix(name, "MODEL_API_KEY") {
			values = unsetEnv(values, name)
		}
	}
	values = setEnv(values, "PI_CODING_AGENT_DIR", agentDir)
	values = setEnv(values, "PI_CODING_AGENT_SESSION_DIR", sessionDir)
	values = setEnv(values, "PI_OFFLINE", "1")
	values = setEnv(values, "PI_SKIP_VERSION_CHECK", "1")
	values = setEnv(values, modelAPIKeyEnvName, key)
	// HOME 指向本次代次目录：阻止发现用户全局 ~/.agents 技能与 shell 配置，
	// 只允许 --skill 显式传入的应用管理技能。
	values = setEnv(values, "HOME", home)
	values = setEnv(values, "USERPROFILE", home)

	// exec 使用参数切片且不经 shell：nodePath 来自受控配置/PATH 解析，
	// args 各元素均由应用配置构成并经 validateArgv 白名单校验。
	cmd := exec.CommandContext(ctx, nodePath, args...)
	cmd.Dir, cmd.Env = work, values
	IsolateProcess(cmd)
	input, err := cmd.StdinPipe()
	if err != nil {
		cleanup()
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		cleanup()
		return nil, err
	}
	errorsPipe, err := cmd.StderrPipe()
	if err != nil {
		cleanup()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		cleanup()
		return nil, fmt.Errorf("启动 pi: %w", err)
	}
	return newPiProcess(ctx, cmd, input, output, errorsPipe, cleanup, key), nil
}

type piProcess struct {
	cmd      *exec.Cmd
	input    *io.PipeWriter
	output   *io.PipeReader
	stderr   io.ReadCloser
	cancel   context.CancelFunc
	done     chan struct{}
	waitErr  error
	stopOnce sync.Once
}

func (p *piProcess) Input() io.WriteCloser { return p.input }
func (p *piProcess) Output() io.ReadCloser { return p.output }
func (p *piProcess) Errors() io.ReadCloser { return p.stderr }
func (p *piProcess) Wait() error           { <-p.done; return p.waitErr }
func (p *piProcess) Stop() error {
	p.stopOnce.Do(func() {
		p.cancel()
		_ = p.input.Close()
		_ = p.output.Close()
	})
	return nil
}

func newPiProcess(parent context.Context, cmd *exec.Cmd, stdin io.WriteCloser, stdout io.ReadCloser, stderr io.ReadCloser, cleanup func(), secret string) *piProcess {
	ctx, cancel := context.WithCancel(parent)
	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()
	p := &piProcess{cmd: cmd, input: inWriter, output: outReader, stderr: stderr, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(p.done)
		defer cleanup()
		defer cancel()
		defer inReader.Close()
		defer outWriter.Close()
		defer stdin.Close()
		err := runPiProtocol(ctx, inReader, outWriter, stdin, stdout, secret)
		if err != nil && ctx.Err() == nil {
			data, _ := json.Marshal(map[string]any{"method": "event", "params": map[string]any{"type": "gateway.error", "payload": map[string]string{"message": sanitizeHermesDiagnostic(err.Error(), secret)}}})
			_, _ = outWriter.Write(append(data, '\n'))
		}
		_ = stdin.Close()
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		select {
		case p.waitErr = <-exited:
		case <-time.After(3 * time.Second):
			_ = killProcessTree(cmd)
			p.waitErr = <-exited
		}
	}()
	return p
}

// scanGatewayFrames 读取前端网关协议（JSON-RPC 风格）帧。
func scanGatewayFrames(ctx context.Context, reader io.Reader) <-chan rpcFrame {
	ch := make(chan rpcFrame, 8)
	go func() {
		defer close(ch)
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 65536), 4<<20)
		for scanner.Scan() {
			line := scanner.Bytes()
			if len(strings.TrimSpace(string(line))) == 0 {
				continue
			}
			var f rpcFrame
			if json.Unmarshal(line, &f) != nil {
				continue
			}
			select {
			case ch <- f:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch
}

// scanPiFrames 读取 pi 的 JSONL 帧（严格 \n 分帧，容忍尾部 \r）。
func scanPiFrames(ctx context.Context, reader io.Reader) <-chan map[string]any {
	ch := make(chan map[string]any, 8)
	go func() {
		defer close(ch)
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 65536), 4<<20)
		for scanner.Scan() {
			line := scanner.Bytes()
			if len(strings.TrimSpace(string(line))) == 0 {
				continue
			}
			var f map[string]any
			if json.Unmarshal(line, &f) != nil {
				continue
			}
			select {
			case ch <- f:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch
}

type piProtocol struct {
	ctx       context.Context
	clientMu  sync.Mutex
	serverMu  sync.Mutex
	clientOut io.Writer
	serverIn  io.Writer

	pending   map[string]chan map[string]any
	pendingMu sync.Mutex
	sequence  int

	interactions map[string]map[string]any

	sessionFile string
	lastText    string
	lastUsage   TokenUsage
	lastError   string
}

func (p *piProtocol) notifyClient(frameType string, payload map[string]any) error {
	if payload == nil {
		payload = map[string]any{}
	}
	data, err := json.Marshal(map[string]any{"method": "event", "params": map[string]any{"type": frameType, "payload": payload}})
	if err != nil {
		return err
	}
	p.clientMu.Lock()
	defer p.clientMu.Unlock()
	_, err = p.clientOut.Write(append(data, '\n'))
	return err
}

func (p *piProtocol) writeClient(value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	p.clientMu.Lock()
	defer p.clientMu.Unlock()
	_, err = p.clientOut.Write(append(data, '\n'))
	return err
}

// request 向 pi 发送命令并等待对应 id 的响应；error 响应以 "error" 键返回。
func (p *piProtocol) request(command string, params map[string]any) (map[string]any, error) {
	p.sequence++
	id := fmt.Sprintf("easy-stock-%d", p.sequence)
	ch := make(chan map[string]any, 1)
	p.pendingMu.Lock()
	p.pending[id] = ch
	p.pendingMu.Unlock()
	payload := map[string]any{"id": id, "type": command}
	for name, value := range params {
		payload[name] = value
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	p.serverMu.Lock()
	_, writeErr := p.serverIn.Write(append(data, '\n'))
	p.serverMu.Unlock()
	if writeErr != nil {
		return nil, writeErr
	}
	select {
	case resp := <-ch:
		if message := stringValue(resp["error"]); message != "" {
			return nil, errors.New(message)
		}
		return resp, nil
	case <-p.ctx.Done():
		return nil, p.ctx.Err()
	}
}

func (p *piProtocol) handlePiResponse(frame map[string]any) {
	id := stringValue(frame["id"])
	p.pendingMu.Lock()
	ch, exists := p.pending[id]
	if exists {
		delete(p.pending, id)
	}
	p.pendingMu.Unlock()
	if exists {
		ch <- frame
	}
}

// serveGatewayRequest 处理一条前端网关命令：与 pi 做必要的往返后应答。
func (p *piProtocol) serveGatewayRequest(f rpcFrame) {
	switch f.Method {
	case "session.create", "session.resume":
		var err error
		var sessionPath string
		if f.Method == "session.resume" {
			sessionPath = strings.TrimPrefix(stringValue(f.Params["session_id"]), "pi:")
			if _, err = p.request("switch_session", map[string]any{"sessionPath": sessionPath}); err == nil {
				p.sessionFile = sessionPath
			}
		} else {
			if _, err = p.request("new_session", nil); err == nil {
				if state, stateErr := p.request("get_state", nil); stateErr == nil {
					data, _ := stringMap(state["data"])
					p.sessionFile = stringValue(data["sessionFile"])
				}
			}
		}
		if err != nil {
			code := -32000
			if f.Method == "session.resume" {
				// 4007 触发前端既有的"重建会话"回退。
				code = 4007
			}
			_ = p.writeClient(map[string]any{"id": f.ID, "error": map[string]any{"code": code, "message": err.Error()}})
			return
		}
		identifier := "pi:" + p.sessionFile
		_ = p.writeClient(map[string]any{"id": f.ID, "result": map[string]any{"session_id": identifier, "stored_session_id": identifier}})
	case "prompt.submit":
		params := map[string]any{"message": stringValue(f.Params["text"]), "streamingBehavior": "followUp"}
		if _, err := p.request("prompt", params); err != nil {
			_ = p.writeClient(map[string]any{"id": f.ID, "error": map[string]any{"code": -32000, "message": err.Error()}})
			return
		}
		_ = p.writeClient(map[string]any{"id": f.ID, "result": map[string]any{}})
	case "session.interrupt":
		if _, err := p.request("abort", nil); err != nil {
			_ = p.writeClient(map[string]any{"id": f.ID, "error": map[string]any{"code": -32000, "message": err.Error()}})
			return
		}
		_ = p.writeClient(map[string]any{"id": f.ID, "result": map[string]any{}})
	}
}

func (p *piProtocol) handlePiEvent(frame map[string]any) {
	switch stringValue(frame["type"]) {
	case "message_update":
		event, _ := stringMap(frame["assistantMessageEvent"])
		switch stringValue(event["type"]) {
		case "text_delta":
			_ = p.notifyClient("message.delta", map[string]any{"delta": event["delta"]})
		case "thinking_delta":
			_ = p.notifyClient("reasoning.delta", map[string]any{"delta": event["delta"]})
		}
	case "tool_execution_start":
		_ = p.notifyClient("status.update", map[string]any{"kind": "tool", "text": stringValue(frame["toolName"])})
	case "auto_retry_start":
		_ = p.notifyClient("status.update", map[string]any{"kind": "wait", "text": "模型瞬时错误，自动重试…"})
	case "auto_retry_end":
		if success, _ := frame["success"].(bool); !success {
			p.lastError = firstNonEmpty(stringValue(frame["finalError"]), "pi 模型请求失败")
		}
	case "message_end", "turn_end":
		message, _ := stringMap(frame["message"])
		p.observeAssistantMessage(message)
	case "agent_end":
		messages, _ := frame["messages"].([]any)
		for _, item := range messages {
			if message, ok := item.(map[string]any); ok {
				p.observeAssistantMessage(message)
			}
		}
	case "compaction_start":
		_ = p.notifyClient("status.update", map[string]any{"kind": "wait", "text": "整理会话上下文…"})
	case "agent_settled":
		if p.lastError != "" {
			_ = p.notifyClient("message.error", map[string]any{"message": p.lastError})
		} else if strings.TrimSpace(p.lastText) != "" {
			_ = p.notifyClient("message.complete", map[string]any{"content": p.lastText, "usage": p.lastUsage, "runtime": Pi})
		}
		p.lastText, p.lastError = "", ""
	case "extension_ui_request":
		p.handleUIRequest(frame)
	}
}

func (p *piProtocol) observeAssistantMessage(message map[string]any) {
	if message == nil || stringValue(message["role"]) != "assistant" {
		return
	}
	text := piMessageText(message)
	if strings.TrimSpace(text) != "" {
		p.lastText = text
	}
	if usage, ok := stringMap(message["usage"]); ok {
		p.lastUsage = TokenUsage{
			Model:            stringValue(message["model"]),
			PromptTokens:     numberValue(usage["input"]),
			CompletionTokens: numberValue(usage["output"]),
			TotalTokens:      numberValue(usage["totalTokens"]),
		}
	}
	if stringValue(message["stopReason"]) == "error" && p.lastError == "" {
		p.lastError = "pi 模型返回错误"
	}
}

// handleUIRequest 把 pi 扩展对话框翻译成网关 approval/clarify 交互。
func (p *piProtocol) handleUIRequest(frame map[string]any) {
	switch stringValue(frame["method"]) {
	case "confirm":
		p.sequence++
		clientID := fmt.Sprintf("pi-request-%d", p.sequence)
		p.interactions[clientID] = frame
		description := firstNonEmpty(stringValue(frame["title"]), "pi 请求确认") + "\n" + stringValue(frame["message"])
		_ = p.writeClient(map[string]any{"id": clientID, "method": "approval", "params": map[string]any{"description": description}})
	case "select":
		p.sequence++
		clientID := fmt.Sprintf("pi-request-%d", p.sequence)
		p.interactions[clientID] = frame
		choices := []string{}
		if options, ok := frame["options"].([]any); ok {
			for _, option := range options {
				choices = append(choices, stringValue(option))
			}
		}
		_ = p.writeClient(map[string]any{"id": clientID, "method": "clarify", "params": map[string]any{"questions": []any{map[string]any{"qid": "choice", "question": firstNonEmpty(stringValue(frame["title"]), "请选择"), "choices": choices}}}})
	default:
		// notify/setStatus/setWidget/setTitle/set_editor_text 等单向提示：忽略。
	}
}

func (p *piProtocol) handleClientReply(f rpcFrame) {
	original, exists := p.interactions[f.ID]
	if !exists {
		return
	}
	delete(p.interactions, f.ID)
	response := map[string]any{"type": "extension_ui_response", "id": stringValue(original["id"])}
	if result, _ := stringMap(f.Result); result != nil {
		switch stringValue(original["method"]) {
		case "confirm":
			choice := stringValue(result["choice"])
			response["confirmed"] = choice == "once" || choice == "session"
		case "select":
			answer := stringValue(result["answer"])
			if answer == "" {
				if answers, ok := result["answers"].(map[string]any); ok && len(answers) > 0 {
					for _, value := range answers {
						answer = stringValue(value)
					}
				}
			}
			response["value"] = answer
		default:
			response["cancelled"] = true
		}
	} else {
		response["cancelled"] = true
	}
	if data, err := json.Marshal(response); err == nil {
		p.serverMu.Lock()
		_, _ = p.serverIn.Write(append(data, '\n'))
		p.serverMu.Unlock()
	}
}

// piMessageText 拼接 assistant 消息 content 里的 text 块。
func piMessageText(message map[string]any) string {
	blocks, _ := message["content"].([]any)
	parts := []string{}
	for _, block := range blocks {
		if content, ok := block.(map[string]any); ok && stringValue(content["type"]) == "text" {
			if text := stringValue(content["text"]); text != "" {
				parts = append(parts, text)
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

// runPiProtocol 在前端网关协议与 pi JSONL 之间做双向翻译。
func runPiProtocol(ctx context.Context, clientIn io.Reader, clientOut io.Writer, serverIn io.Writer, serverOut io.Reader, secret string) error {
	p := &piProtocol{
		ctx:          ctx,
		clientOut:    clientOut,
		serverIn:     serverIn,
		pending:      map[string]chan map[string]any{},
		interactions: map[string]map[string]any{},
	}
	if err := p.notifyClient("gateway.ready", map[string]any{"runtime": Pi}); err != nil {
		return err
	}
	client := scanGatewayFrames(ctx, clientIn)
	upstream := scanPiFrames(ctx, serverOut)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case f, ok := <-client:
			if !ok {
				return nil
			}
			if _, exists := p.interactions[f.ID]; exists && f.Method == "" {
				p.handleClientReply(f)
				continue
			}
			if f.Method == "" {
				continue
			}
			go p.serveGatewayRequest(f)
		case frame, ok := <-upstream:
			if !ok {
				return errors.New("pi 进程连接已关闭")
			}
			if stringValue(frame["type"]) == "response" {
				p.handlePiResponse(frame)
				continue
			}
			p.handlePiEvent(frame)
		}
	}
}

// driveGatewayPrompt 驱动一次网关协议的一问一答，供 PiRuntime 一次性调用使用。
func driveGatewayPrompt(ctx context.Context, p Process, prompt, runtime, fallbackModel string, options PromptOptions) (PromptResult, error) {
	defer func() { _ = p.Stop(); _ = p.Wait() }()
	go io.Copy(io.Discard, p.Errors())
	frames := make(chan rpcFrame, 1)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(frames)
		scanner := bufio.NewScanner(p.Output())
		scanner.Buffer(make([]byte, 65536), 4<<20)
		for scanner.Scan() {
			var f rpcFrame
			if json.Unmarshal(scanner.Bytes(), &f) == nil {
				select {
				case frames <- f:
				case <-done:
					return
				}
			}
		}
	}()
	send := func(id, method string, params any) error {
		data, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
		_, err := p.Input().Write(append(data, '\n'))
		return err
	}
	result := PromptResult{Runtime: runtime}
	watchdog := newPromptWatchdog(options)
	defer watchdog.close()
	submitted := false
	for {
		select {
		case <-ctx.Done():
			result.Progress = watchdog.snapshot()
			return result, ctx.Err()
		case f, ok := <-frames:
			if !ok {
				return result, errors.New(runtime + " 会话意外结束")
			}
			if f.Error != nil {
				return result, errors.New(f.Error.Message)
			}
			watchdog.observe(f)
			result.Progress = watchdog.snapshot()
			switch eventType(f) {
			case "message.delta":
				result.Content += firstNonEmpty(eventText(f, "delta"), eventText(f, "text"))
			case "gateway.ready":
				if err := send("create", "session.create", map[string]any{}); err != nil {
					return result, err
				}
			case "message.complete":
				result.Content = eventText(f, "content")
				result.Usage = usageFromFrame(f)
				if result.Usage.Model == "" {
					result.Usage.Model = fallbackModel
				}
				if strings.TrimSpace(result.Content) == "" {
					return result, errors.New(runtime + " 未返回有效内容")
				}
				return result, nil
			case "gateway.error", "message.error":
				return result, errors.New(eventText(f, "message"))
			case "approval", "clarify":
				data, _ := json.Marshal(map[string]any{"id": f.ID, "result": map[string]any{"choice": "deny", "answer": ""}})
				if _, err := p.Input().Write(append(data, '\n')); err != nil {
					return result, err
				}
			}
			if f.ID == "create" && f.Result != nil {
				result.SessionID = stringValue(f.Result["session_id"])
				result.StoredSessionID = result.SessionID
				if err := send("submit", "prompt.submit", map[string]any{"text": prompt, "session_id": result.SessionID}); err != nil {
					return result, err
				}
				submitted = true
			}
			if submitted && f.ID == "submit" && f.Error != nil {
				return result, errors.New(f.Error.Message)
			}
		}
	}
}
