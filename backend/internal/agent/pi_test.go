package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"os"
	"path/filepath"

	"easy-stock/backend/internal/appsettings"
)

func writeJSONLine(t *testing.T, w io.Writer, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if _, err := w.Write(append(data, '\n')); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// gatewayReader 在单条管道上复用一个 bufio.Reader，避免多个 Scanner 预读
// 缓冲吞行。
type gatewayReader struct {
	reader *bufio.Reader
	ch     chan rpcFrame
	errs   chan error
}

func newGatewayReader(r io.Reader) *gatewayReader {
	return &gatewayReader{reader: bufio.NewReaderSize(r, 65536), ch: make(chan rpcFrame, 1), errs: make(chan error, 1)}
}

func (g *gatewayReader) read(t *testing.T) rpcFrame {
	t.Helper()
	go func() {
		for {
			line, err := g.reader.ReadString('\n')
			if err != nil {
				g.errs <- err
				return
			}
			if len(strings.TrimSpace(line)) == 0 {
				continue
			}
			var f rpcFrame
			if err := json.Unmarshal([]byte(line), &f); err != nil {
				g.errs <- err
				return
			}
			g.ch <- f
			return
		}
	}()
	select {
	case f := <-g.ch:
		return f
	case err := <-g.errs:
		t.Fatalf("read frame: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("读取帧超时")
	}
	return rpcFrame{}
}

// fakePi 模拟 pi 子进程：应答命令并按脚本回放事件。
type fakePi struct {
	t          *testing.T
	in         io.Reader
	out        io.Writer
	sessionDoc string
}

func (f *fakePi) respond(id string, command string, extra map[string]any) {
	payload := map[string]any{"id": id, "type": "response", "command": command, "success": true}
	for k, v := range extra {
		payload[k] = v
	}
	writeJSONLine(f.t, f.out, payload)
}

func (f *fakePi) run(ctx context.Context, events func()) {
	scanner := bufio.NewScanner(f.in)
	scanner.Buffer(make([]byte, 65536), 1<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		var frame map[string]any
		if json.Unmarshal(line, &frame) != nil {
			continue
		}
		switch stringValue(frame["type"]) {
		case "new_session":
			f.respond(stringValue(frame["id"]), "new_session", nil)
		case "get_state":
			f.respond(stringValue(frame["id"]), "get_state", map[string]any{
				"data": map[string]any{"sessionId": "sess-1", "sessionFile": f.sessionDoc},
			})
		case "switch_session":
			if strings.Contains(stringValue(frame["sessionPath"]), "missing") {
				writeJSONLine(f.t, f.out, map[string]any{"id": frame["id"], "type": "response", "command": "switch_session", "success": false, "error": "session not found"})
			} else {
				f.respond(stringValue(frame["id"]), "switch_session", nil)
			}
		case "prompt":
			f.respond(stringValue(frame["id"]), "prompt", nil)
			events()
		case "abort":
			f.respond(stringValue(frame["id"]), "abort", nil)
		}
		select {
		case <-ctx.Done():
			return
		default:
		}
	}
}

func TestPiWireAPI(t *testing.T) {
	cases := map[string]string{
		"codex_responses":    "openai-responses",
		"responses":          "openai-responses",
		"chat_completions":   "openai-completions",
		"anthropic_messages": "anthropic-messages",
		"":                   "openai-completions",
		"auto":               "openai-completions",
	}
	for mode, want := range cases {
		if got := piWireAPI(appsettings.LLM{APIMode: mode}); got != want {
			t.Errorf("piWireAPI(%q) = %q, want %q", mode, got, want)
		}
	}
}

func TestPiThinkingLevel(t *testing.T) {
	cases := map[string]string{
		"":         "",
		"default":  "",
		"enabled":  "medium",
		"none":     "off",
		"High":     "high",
		"xhigh":    "xhigh",
		"weird-xy": "",
	}
	for effort, want := range cases {
		if got := piThinkingLevel(effort); got != want {
			t.Errorf("piThinkingLevel(%q) = %q, want %q", effort, got, want)
		}
	}
}

func TestPiModelPattern(t *testing.T) {
	for _, ok := range []string{"gpt-4o", "group/auto-magpie", "minimax-cn/MiniMax-M3.1-Flash", "a:b", "x.y_z+1"} {
		if !piModelPattern.MatchString(ok) {
			t.Errorf("模型名 %q 应被接受", ok)
		}
	}
	for _, bad := range []string{"", " a", "a b", "a;rm", "a\nb", "$x"} {
		if piModelPattern.MatchString(bad) {
			t.Errorf("模型名 %q 应被拒绝", bad)
		}
	}
}

// TestRunPiProtocolConversation 覆盖：gateway.ready、session.create（new_session+get_state
// 两段往返）、prompt.submit、text/thinking delta、message.complete（含 usage）。
func TestRunPiProtocolConversation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	clientInR, clientInW := io.Pipe() // 前端 → 协议
	clientOutR, clientOutW := io.Pipe()
	piInR, piInW := io.Pipe() // 协议 → pi
	piOutR, piOutW := io.Pipe()

	go func() {
		if err := runPiProtocol(ctx, clientInR, clientOutW, piInW, piOutR, "secret-value"); err != nil && ctx.Err() == nil {
			t.Errorf("runPiProtocol: %v", err)
		}
	}()

	events := func() {
		writeJSONLine(t, piOutW, map[string]any{"type": "message_update", "assistantMessageEvent": map[string]any{"type": "text_delta", "contentIndex": 0, "delta": "你"}})
		writeJSONLine(t, piOutW, map[string]any{"type": "message_update", "assistantMessageEvent": map[string]any{"type": "thinking_delta", "contentIndex": 0, "delta": "思考中"}})
		writeJSONLine(t, piOutW, map[string]any{"type": "message_update", "assistantMessageEvent": map[string]any{"type": "text_delta", "contentIndex": 0, "delta": "好"}})
		writeJSONLine(t, piOutW, map[string]any{"type": "message_end", "message": map[string]any{
			"role": "assistant",
			"content": []any{
				map[string]any{"type": "thinking", "thinking": "思考中"},
				map[string]any{"type": "text", "text": "你好"},
			},
			"model": "test-model", "stopReason": "stop",
			"usage": map[string]any{"input": 11, "output": 2, "totalTokens": 13},
		}})
		writeJSONLine(t, piOutW, map[string]any{"type": "agent_settled", "aborted": false})
	}
	pi := &fakePi{t: t, in: piInR, out: piOutW, sessionDoc: `D:\sessions\sess-1.jsonl`}
	go pi.run(ctx, events)

	gateway := newGatewayReader(clientOutR)
	ready := gateway.read(t)
	if eventType(ready) != "gateway.ready" || eventText(ready, "runtime") != Pi {
		t.Fatalf("期待 gateway.ready(pi)，实际 %v", ready)
	}

	writeJSONLine(t, clientInW, map[string]any{"id": "c1", "method": "session.create", "params": map[string]any{}})
	created := gateway.read(t)
	if created.ID != "c1" || created.Result == nil {
		t.Fatalf("session.create 应答异常: %+v", created)
	}
	if got := stringValue(created.Result["session_id"]); got != "pi:"+`D:\sessions\sess-1.jsonl` {
		t.Fatalf("session_id = %q", got)
	}

	writeJSONLine(t, clientInW, map[string]any{"id": "p1", "method": "prompt.submit", "params": map[string]any{"text": "测试问题"}})
	accepted := gateway.read(t)
	if accepted.ID != "p1" || accepted.Result == nil {
		t.Fatalf("prompt.submit 应答异常: %+v", accepted)
	}

	first := gateway.read(t)
	if eventType(first) != "message.delta" || eventText(first, "delta") != "你" {
		t.Fatalf("首个 delta 异常: %+v", first)
	}
	reasoning := gateway.read(t)
	if eventType(reasoning) != "reasoning.delta" || eventText(reasoning, "delta") != "思考中" {
		t.Fatalf("reasoning delta 异常: %+v", reasoning)
	}
	second := gateway.read(t)
	if eventType(second) != "message.delta" || eventText(second, "delta") != "好" {
		t.Fatalf("第二个 delta 异常: %+v", second)
	}
	complete := gateway.read(t)
	if eventType(complete) != "message.complete" {
		t.Fatalf("期待 message.complete，实际 %+v", complete)
	}
	if eventText(complete, "content") != "你好" {
		t.Fatalf("complete content = %q", eventText(complete, "content"))
	}
	usage := usageFromFrame(complete)
	if usage.PromptTokens != 11 || usage.CompletionTokens != 2 || usage.Model != "test-model" {
		t.Fatalf("usage 异常: %+v", usage)
	}
	_ = clientInW.Close()
	_ = piOutW.Close()
}

// TestRunPiProtocolResumeFailure 覆盖：switch_session 失败映射为 4007。
func TestRunPiProtocolResumeFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	clientInR, clientInW := io.Pipe()
	clientOutR, clientOutW := io.Pipe()
	piInR, piInW := io.Pipe()
	piOutR, piOutW := io.Pipe()

	go func() {
		_ = runPiProtocol(ctx, clientInR, clientOutW, piInW, piOutR, "secret-value")
	}()
	pi := &fakePi{t: t, in: piInR, out: piOutW}
	go pi.run(ctx, func() {})

	gateway := newGatewayReader(clientOutR)
	_ = gateway.read(t) // gateway.ready

	writeJSONLine(t, clientInW, map[string]any{"id": "r1", "method": "session.resume", "params": map[string]any{"session_id": "pi:D:\\missing.jsonl"}})
	failure := gateway.read(t)
	if failure.ID != "r1" || failure.Error == nil {
		t.Fatalf("期待 resume 错误应答: %+v", failure)
	}
	if failure.Error.Code != 4007 {
		t.Fatalf("错误码 = %d, want 4007", failure.Error.Code)
	}
	_ = clientInW.Close()
	_ = piOutW.Close()
}

// fakeGatewayProcess 模拟一个已说网关协议的 Process，用于 driveGatewayPrompt。
type fakeGatewayProcess struct {
	input  *io.PipeWriter
	output *io.PipeReader
	closed chan struct{}
}

func (p *fakeGatewayProcess) Input() io.WriteCloser { return p.input }
func (p *fakeGatewayProcess) Output() io.ReadCloser { return p.output }
func (p *fakeGatewayProcess) Errors() io.ReadCloser {
	return io.NopCloser(strings.NewReader(""))
}
func (p *fakeGatewayProcess) Wait() error { <-p.closed; return nil }
func (p *fakeGatewayProcess) Stop() error  { return p.input.Close() }

func TestDriveGatewayPrompt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	clientInR, clientInW := io.Pipe()
	clientOutR, clientOutW := io.Pipe()
	closed := make(chan struct{})
	process := &fakeGatewayProcess{input: clientInW, output: clientOutR, closed: closed}

	go func() {
		defer close(closed)
		writeJSONLine(t, clientOutW, map[string]any{"method": "event", "params": map[string]any{"type": "gateway.ready", "payload": map[string]any{"runtime": Pi}}})
		scanner := bufio.NewScanner(clientInR)
		scanner.Buffer(make([]byte, 65536), 1<<20)
		for scanner.Scan() {
			var f rpcFrame
			if json.Unmarshal(scanner.Bytes(), &f) != nil {
				continue
			}
			switch f.Method {
			case "session.create":
				writeJSONLine(t, clientOutW, map[string]any{"id": "create", "result": map[string]any{"session_id": "pi:sess", "stored_session_id": "pi:sess"}})
			case "prompt.submit":
				writeJSONLine(t, clientOutW, map[string]any{"method": "event", "params": map[string]any{"type": "message.delta", "payload": map[string]any{"delta": "部分"}}})
				writeJSONLine(t, clientOutW, map[string]any{"method": "event", "params": map[string]any{"type": "message.complete", "payload": map[string]any{
					"content": "完整回答", "runtime": Pi,
					"usage": map[string]any{"model": "test-model", "prompt_tokens": 5, "completion_tokens": 3, "total_tokens": 8},
				}}})
			}
		}
	}()

	result, err := driveGatewayPrompt(ctx, process, "问个问题", Pi, "fallback-model", PromptOptions{})
	if err != nil {
		t.Fatalf("driveGatewayPrompt: %v", err)
	}
	if result.Runtime != Pi || result.Content != "完整回答" {
		t.Fatalf("结果异常: %+v", result)
	}
	if result.SessionID != "pi:sess" || result.StoredSessionID != "pi:sess" {
		t.Fatalf("会话标识异常: %+v", result.SessionID)
	}
	if result.Usage.TotalTokens != 8 {
		t.Fatalf("usage 异常: %+v", result.Usage)
	}
}

// newTestPiRuntimeRoot 构造一个可被 Status 判定 Available 的最小 pi 运行时目录。
func newTestPiRuntimeRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	pkgDir := filepath.Join(root, "node_modules", "@earendil-works", "pi-coding-agent")
	if err := os.MkdirAll(filepath.Join(pkgDir, "dist", "bundle"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "package.json"), []byte(`{"version":"1.6.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "dist", "bundle", "cli.js"), []byte("// placeholder"), 0o600); err != nil {
		t.Fatal(err)
	}
	node := filepath.Join(root, "node", "node.exe")
	if err := os.MkdirAll(filepath.Dir(node), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(node, []byte("placeholder"), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func newPiTestService(t *testing.T, piRoot string) *Service {
	t.Helper()
	home := t.TempDir()
	cfg := PiConfig{RuntimeRoot: piRoot, Home: t.TempDir(), NodePath: filepath.Join(piRoot, "node", "node.exe")}
	if piRoot == "" {
		cfg = PiConfig{Home: t.TempDir()}
	}
	s := NewService(ServiceConfig{Hermes: HermesConfig{Home: home}, Pi: cfg})
	s.HermesRuntime.llm = appsettings.LLM{Provider: "openai", BaseURL: "https://example.com/v1", Model: "gpt-test", APIMode: "chat_completions"}
	s.HermesRuntime.configured, s.HermesRuntime.hasAPIKey = true, true
	return s
}

// 空保存值时默认 pi（本机可用），显式保存值不静默回退。
func TestServiceRestoreSelectionPrefersPi(t *testing.T) {
	s := newPiTestService(t, newTestPiRuntimeRoot(t))
	s.RestoreSelection("")
	if s.ActiveRuntime() != Pi {
		t.Fatalf("默认运行时 = %q, want pi", s.ActiveRuntime())
	}
	if status := s.Status(); status.Runtime != Pi || !status.Available || !status.Configured {
		t.Fatalf("pi 状态异常: %+v", status)
	}
	s.RestoreSelection(Hermes)
	if s.ActiveRuntime() != Hermes {
		t.Fatalf("显式 hermes 被改写为 %q", s.ActiveRuntime())
	}
	s.RestoreSelection(Codex)
	if s.ActiveRuntime() != Codex {
		t.Fatalf("显式 codex 被改写为 %q", s.ActiveRuntime())
	}
}

// 本机无 pi 运行时时，空保存值回退 hermes。
func TestServiceRestoreSelectionFallsBackToHermes(t *testing.T) {
	s := newPiTestService(t, "")
	s.RestoreSelection("")
	if s.ActiveRuntime() != Hermes {
		t.Fatalf("无 pi 时默认 = %q, want hermes", s.ActiveRuntime())
	}
}

func TestServiceValidateAndSelectPi(t *testing.T) {
	s := newPiTestService(t, newTestPiRuntimeRoot(t))
	if err := s.ValidateSelection(Pi, s.llm); err != nil {
		t.Fatalf("ValidateSelection(pi) = %v", err)
	}
	if err := s.SelectRuntime(Pi); err != nil {
		t.Fatalf("SelectRuntime(pi) = %v", err)
	}
	if s.ActiveRuntime() != Pi {
		t.Fatalf("SelectRuntime 后 = %q", s.ActiveRuntime())
	}
	statuses := s.RuntimeStatuses()
	if _, exists := statuses[Pi]; !exists {
		t.Fatalf("RuntimeStatuses 缺少 pi: %+v", statuses)
	}
	missing := newPiTestService(t, "")
	if err := missing.ValidateSelection(Pi, missing.llm); err == nil {
		t.Fatal("pi 不可用时 ValidateSelection 应报错")
	}
	if err := missing.SelectRuntime(Pi); err == nil {
		t.Fatal("pi 不可用时 SelectRuntime 应报错")
	}
}
