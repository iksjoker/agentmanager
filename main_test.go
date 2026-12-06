package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStripANSI(t *testing.T) {
	raw := "\x1b[32mHello\x1b[0m \x1b[1;34mWorld\x1b[0m"
	got := stripANSI(raw)
	if got != "Hello World" {
		t.Fatalf("expected 'Hello World', got %q", got)
	}
}

func TestAgentManagerLifecycle(t *testing.T) {
	models := map[string]ModelConfig{
		"cat": {
			ID:        "cat",
			Name:      "Cat Echo Process",
			Provider:  "test",
			Command:   "cat",
			Args:      []string{},
			IsDefault: true,
		},
		"sh": {
			ID:       "sh",
			Name:     "Shell Echo Process",
			Provider: "test",
			Command:  "sh",
			Args:     []string{"-c", "while read line; do echo \"REPLY:$line\"; done"},
		},
	}

	var mu sync.Mutex
	var outputs []string
	outCh := make(chan string, 10)

	mgr := NewAgentManager(
		t.TempDir(),
		models,
		func(text string) {
			mu.Lock()
			outputs = append(outputs, text)
			mu.Unlock()
			outCh <- text
		},
		nil,
		nil,
	)

	if err := mgr.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer func() { _ = mgr.Stop() }()

	if err := mgr.SendPrompt("ping"); err != nil {
		t.Fatalf("SendPrompt failed: %v", err)
	}

	select {
	case out := <-outCh:
		if strings.TrimSpace(out) != "ping" {
			t.Fatalf("unexpected output: %q", out)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for stdout flush")
	}

	// Test SwitchModel
	info, err := mgr.SwitchModel("sh")
	if err != nil {
		t.Fatalf("SwitchModel failed: %v", err)
	}
	if info.ID != "sh" {
		t.Fatalf("expected model 'sh', got %q", info.ID)
	}

	if err := mgr.SendPrompt("test2"); err != nil {
		t.Fatalf("SendPrompt after switch failed: %v", err)
	}

	select {
	case out := <-outCh:
		if !strings.Contains(out, "REPLY:test2") {
			t.Fatalf("expected 'REPLY:test2', got %q", out)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for stdout after model switch")
	}

	status := mgr.StatusInfo()
	if !strings.Contains(status, "Запущен") {
		t.Fatalf("expected running status, got: %s", status)
	}

	if err := mgr.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}

	// Test Auto-Start when stopped
	if mgr.IsRunning() {
		t.Fatal("expected manager to be stopped")
	}

	if err := mgr.SendPrompt("autostart_ping"); err != nil {
		t.Fatalf("SendPrompt with auto-start failed: %v", err)
	}

	if !mgr.IsRunning() {
		t.Fatal("expected manager to auto-start on prompt")
	}

	select {
	case out := <-outCh:
		if !strings.Contains(out, "REPLY:autostart_ping") {
			t.Fatalf("expected output after auto-start, got: %q", out)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for stdout after auto-start")
	}
}

func TestResolveModelAlias(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{"orchestrator neon", "orchestrator-neon"},
		{"orchestartor neon", "orchestrator-neon"},
		{"gemini-pro-orchestrator-neon", "orchestrator-neon"},
		{"orchestrator", "gemini-pro-orchestrator"},
		{"orchestrator argon", "gemini-pro-orchestrator-argon"},
		{"neon", "neon"},
		{"pro", "neon"},
		{"gemini-pro-api", "neon"},
		{"cli-pro", "neon"},
		{"carbon", "carbon"},
		{"flash", "carbon"},
		{"3.8", "carbon"},
		{"gemini 3.8 flash", "carbon"},
		{"gemini-3.8-flash", "carbon"},
		{"flash-medium", "carbon"},
		{"flash-madium", "carbon"},
		{"fast", "carbon"},
		{"cli-flash", "carbon"},
		{"claude", "claude"},
		{"opus", "opus"},
		{"flash-lite", "flash-lite"},
		{"lite", "flash-lite"},
		{"gemini", "gemini-pro"},
		{"qwen", "local-qwen"},
		{"ollama", "local-qwen"},
		{"gemini-4-neon-xhigh", "gemini-4-neon-xhigh"},
		{"gemini-4-hydrogen-high", "gemini-4-hydrogen-high"},
		{"custom-id", "custom-id"},
	}

	for _, tc := range cases {
		got := resolveModelAlias(tc.input)
		if got != tc.expected {
			t.Errorf("resolveModelAlias(%q) = %q, expected %q", tc.input, got, tc.expected)
		}
	}
}

func TestModelMenuAndKeyboard(t *testing.T) {
	models := defaultModels("")
	mgr := NewAgentManager(t.TempDir(), models, nil, nil, nil)
	if mgr.CurrentModel().ID != "orchestrator-neon" {
		t.Fatalf("expected default model 'orchestrator-neon', got %q", mgr.CurrentModel().ID)
	}

	menuText, kb := renderModelMenu(models, "orchestrator-neon")

	if !strings.Contains(menuText, "Orchestrator (Neon)") || !strings.Contains(menuText, "Neon") || !strings.Contains(menuText, "Carbon") {
		t.Fatalf("menuText missing model names: %s", menuText)
	}

	foundActive := false
	foundRefresh := false
	for _, row := range kb.InlineKeyboard {
		for _, btn := range row {
			if btn.CallbackData != nil && *btn.CallbackData == "model:__refresh__" {
				foundRefresh = true
			}
			if strings.Contains(btn.Text, "✅") {
				foundActive = true
				if *btn.CallbackData != "model:orchestrator-neon" {
					t.Fatalf("expected active button callback model:orchestrator-neon, got %s", *btn.CallbackData)
				}
			}
		}
	}

	if !foundActive {
		t.Fatal("expected active model marker ✅ in keyboard")
	}
	if !foundRefresh {
		t.Fatal("expected refresh button model:__refresh__ in keyboard")
	}
}

func TestParseAgyModelsOutput(t *testing.T) {
	raw := "\x1b[2K\ngemini-4-neon-xhigh\tGemini 4 Neon (XHigh)\n\n" +
		"gemini-pro-orchestrator-neon\tOrchestrator (Neon)\n" +
		"claude-opus-5-5-high   Claude Opus 5.5 (High)\n" +
		"gemini-4-neon-xhigh\tDuplicate Should Ignore\n"

	parsed := parseAgyModelsOutput(raw)
	if len(parsed) != 3 {
		t.Fatalf("expected 3 parsed models, got %d: %+v", len(parsed), parsed)
	}
	if parsed[0].ID != "gemini-4-neon-xhigh" || parsed[0].Name != "Gemini 4 Neon (XHigh)" {
		t.Errorf("unexpected item 0: %+v", parsed[0])
	}
	if parsed[1].ID != "gemini-pro-orchestrator-neon" || parsed[1].Name != "Orchestrator (Neon)" {
		t.Errorf("unexpected item 1: %+v", parsed[1])
	}
	if parsed[2].ID != "claude-opus-5-5-high" || parsed[2].Name != "Claude Opus 5.5 (High)" {
		t.Errorf("unexpected item 2: %+v", parsed[2])
	}
}

func TestResolveAndSwitchDynamicAgyModel(t *testing.T) {
	models := defaultModels("")
	mgr := NewAgentManager(t.TempDir(), models, nil, nil, nil)
	mgr.MergeAgyModels([]AgyModelInfo{
		{ID: "gemini-pro-orchestrator-neon", Name: "Orchestrator (Neon)"},
		{ID: "gemini-4-neon-high", Name: "Gemini 4 Neon (High)"},
		{ID: "gemini-4-neon-xhigh", Name: "Gemini 4 Neon (XHigh)"},
		{ID: "gemini-4-carbon-medium", Name: "Gemini 4 Carbon (Medium)"},
		{ID: "gemini-4-hydrogen-high", Name: "Gemini 4 Hydrogen (High)"},
		{ID: "claude-sonnet-5-5-medium", Name: "Claude Sonnet 5.5 (Medium)"},
		{ID: "claude-opus-5-5-medium", Name: "Claude Opus 5.5 (Medium)"},
		{ID: "gemini-4-carbon-low", Name: "Gemini 4 Carbon (Low)"},
	})

	cases := []struct {
		query    string
		expected string
	}{
		{"orchestartor neon", "orchestrator-neon"},
		{"Orchestrator (Neon)", "orchestrator-neon"},
		{"gemini-4-neon-xhigh", "gemini-4-neon-xhigh"},
		{"neon xhigh", "gemini-4-neon-xhigh"},
		{"hydrogen high", "gemini-4-hydrogen-high"},
	}

	for _, tc := range cases {
		got := mgr.ResolveModel(tc.query)
		if got != tc.expected {
			t.Errorf("ResolveModel(%q) = %q, expected %q", tc.query, got, tc.expected)
			continue
		}
		if _, err := mgr.SwitchModel(got); err != nil {
			t.Errorf("SwitchModel(%q) failed: %v", got, err)
		}
	}
}

func TestAgyPromptErrorHandling(t *testing.T) {
	tmpDir := t.TempDir()
	mockScript := filepath.Join(tmpDir, "mock_agy_err.sh")
	scriptContent := `#!/bin/sh
echo "error: invalid model selection"
echo '{"event":"result","result":{"conversation_id":"","status":"ERROR","response":"","error":"invalid model selection: unknown model"}}'
exit 1
`
	if err := os.WriteFile(mockScript, []byte(scriptContent), 0755); err != nil {
		t.Fatalf("failed to write mock script: %v", err)
	}

	var outputHTML string
	var mu sync.Mutex
	models := map[string]ModelConfig{
		"mock-err": {
			ID:        "mock-err",
			Name:      "Mock Err",
			Provider:  "agy",
			Command:   mockScript,
			Args:      []string{},
			IsDefault: true,
		},
	}

	mgr := NewAgentManager(
		tmpDir,
		models,
		nil,
		func(html string) {
			mu.Lock()
			outputHTML += html + "\n"
			mu.Unlock()
		},
		nil,
	)

	err := mgr.SendPrompt("ping")
	if err == nil {
		t.Fatal("expected SendPrompt to return error on ERROR result")
	}
	if !strings.Contains(err.Error(), "invalid model selection") {
		t.Fatalf("expected error reason in returned error, got: %v", err)
	}

	mu.Lock()
	captured := outputHTML
	mu.Unlock()
	if strings.Contains(captured, "Ответ агента") {
		t.Fatalf("raw stderr leaked as normal agent response: %s", captured)
	}
}

func TestAgyPromptWorkflow(t *testing.T) {
	// Создаем временный скрипт-эмулятор agy для проверки NDJSON стриминга и сохранения conversation_id
	tmpDir := t.TempDir()
	mockScript := filepath.Join(tmpDir, "mock_agy.sh")
	scriptContent := `#!/bin/sh
echo '{"event":"init","conversation_id":"mock-conv-123"}'
echo '{"event":"step_update","step_update":{"step_index":1,"step_type":"tool","state":"ACTIVE","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"git status"}}}}'
echo '{"event":"result","result":{"conversation_id":"mock-conv-123","status":"SUCCESS","response":"Hello from Mock agy CLI"}}'
`
	if err := os.WriteFile(mockScript, []byte(scriptContent), 0755); err != nil {
		t.Fatalf("failed to write mock script: %v", err)
	}

	var outputHTML string
	var mu sync.Mutex

	models := map[string]ModelConfig{
		"mock-agy": {
			ID:        "mock-agy",
			Name:      "Mock Agy",
			Provider:  "agy",
			Command:   mockScript,
			Args:      []string{},
			IsDefault: true,
		},
	}

	mgr := NewAgentManager(
		tmpDir,
		models,
		nil,
		func(html string) {
			mu.Lock()
			outputHTML += html + "\n"
			mu.Unlock()
		},
		nil,
	)

	if err := mgr.SendPrompt("ping"); err != nil {
		t.Fatalf("SendPrompt failed: %v", err)
	}

	mu.Lock()
	captured := outputHTML
	convID := mgr.conversationID
	mu.Unlock()

	if convID != "mock-conv-123" {
		t.Fatalf("expected conversationID 'mock-conv-123', got %q", convID)
	}

	if !strings.Contains(captured, "git status") {
		t.Fatalf("expected tool update in captured output, got: %s", captured)
	}

	if !strings.Contains(captured, "Hello from Mock agy CLI") {
		t.Fatalf("expected final response in captured output, got: %s", captured)
	}
}

func TestFormatToolAction(t *testing.T) {
	cases := []struct {
		tool   string
		params map[string]any
		expect string
	}{
		{
			tool:   "run_command",
			params: map[string]any{"CommandLine": "go test -v ./..."},
			expect: "Команда: go test -v ./...",
		},
		{
			tool:   "read_file",
			params: map[string]any{"Path": "/home/user/code/main.go"},
			expect: "Чтение: main.go",
		},
		{
			tool:   "edit_file",
			params: map[string]any{"Path": "/var/tmp/app.py"},
			expect: "Правка: app.py",
		},
		{
			tool:   "write_file",
			params: map[string]any{"Path": "config.yaml"},
			expect: "Запись: config.yaml",
		},
		{
			tool:   "search_web",
			params: map[string]any{"query": "golang telegram bot"},
			expect: "Поиск: golang telegram bot",
		},
		{
			tool:   "invoke_subagent",
			params: map[string]any{"Role": "Frontend Architect"},
			expect: "Субагент: Frontend Architect",
		},
		{
			tool:   "custom_tool",
			params: map[string]any{"toolSummary": "Спец действие"},
			expect: "Спец действие",
		},
		{
			tool:   "custom_tool",
			params: nil,
			expect: "custom_tool",
		},
	}

	for _, c := range cases {
		got := formatToolAction(c.tool, c.params)
		if got != c.expect {
			t.Errorf("formatToolAction(%q, %v) = %q, expected %q", c.tool, c.params, got, c.expect)
		}
	}
}

func TestLiveStatusTracker(t *testing.T) {
	tracker := &LiveStatusTracker{
		modelName: "⚡ Flash 3.8",
		startedAt: time.Now().Add(-15 * time.Second),
		stopCh:    make(chan struct{}),
		doneCh:    make(chan struct{}),
	}
	close(tracker.doneCh) // for standalone test without telegram API

	// Initial format
	initial := tracker.formatText()
	if !strings.Contains(initial, "Агент работает") || !strings.Contains(initial, "Flash 3.8") {
		t.Fatalf("unexpected initial status: %s", initial)
	}
	if !strings.Contains(initial, "Инициализация задачи...") {
		t.Fatalf("expected initial task state, got: %s", initial)
	}

	// Record steps
	tracker.RecordStep(StepUpdate{StepIndex: 1, ToolName: "read_file", Action: "Чтение: main.go"})
	text1 := tracker.formatText()
	if !strings.Contains(text1, "Шагов: <b>1</b>") || !strings.Contains(text1, "Чтение: main.go") {
		t.Fatalf("step 1 not reflected: %s", text1)
	}

	tracker.RecordStep(StepUpdate{StepIndex: 2, ToolName: "edit_file", Action: "Правка: main.go"})
	tracker.RecordStep(StepUpdate{StepIndex: 3, ToolName: "run_command", Action: "Команда: go test ./..."})
	text3 := tracker.formatText()
	if !strings.Contains(text3, "Шагов: <b>3</b>") {
		t.Fatalf("step 3 count mismatch: %s", text3)
	}
	if !strings.Contains(text3, "Команда: go test ./...") {
		t.Fatalf("current action mismatch: %s", text3)
	}
	if !strings.Contains(text3, "Недавние действия:") || !strings.Contains(text3, "Чтение: main.go") {
		t.Fatalf("recent actions missing: %s", text3)
	}

	// Tracker finish
	tracker.Finish(nil)
	if !tracker.isFinished {
		t.Fatal("expected tracker.isFinished to be true")
	}
}

func TestStepUpdateSuppressesSpam(t *testing.T) {
	tmpDir := t.TempDir()
	mockScript := filepath.Join(tmpDir, "mock_agy.sh")
	scriptContent := `#!/bin/sh
echo '{"event":"init","conversation_id":"compact-conv-1"}'
echo '{"event":"step_update","step_update":{"step_index":1,"step_type":"tool","state":"ACTIVE","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"echo 1"}}}}'
echo '{"event":"step_update","step_update":{"step_index":2,"step_type":"tool","state":"ACTIVE","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"echo 2"}}}}'
echo '{"event":"result","result":{"conversation_id":"compact-conv-1","status":"SUCCESS","response":"Done compact"}}'
`
	if err := os.WriteFile(mockScript, []byte(scriptContent), 0755); err != nil {
		t.Fatalf("failed to write mock script: %v", err)
	}

	var htmlMessages []string
	var stepUpdates []StepUpdate
	var mu sync.Mutex

	models := map[string]ModelConfig{
		"mock-compact": {
			ID:        "mock-compact",
			Name:      "Mock Compact",
			Provider:  "agy",
			Command:   mockScript,
			Args:      []string{},
			IsDefault: true,
		},
	}

	mgr := NewAgentManager(
		tmpDir,
		models,
		nil,
		func(html string) {
			mu.Lock()
			htmlMessages = append(htmlMessages, html)
			mu.Unlock()
		},
		nil,
	)

	mgr.SetStepUpdateHandler(func(su StepUpdate) {
		mu.Lock()
		stepUpdates = append(stepUpdates, su)
		mu.Unlock()
	})

	if err := mgr.SendPrompt("test compact"); err != nil {
		t.Fatalf("SendPrompt failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()

	// In compact mode, tool updates go to stepUpdates, NOT htmlMessages!
	if len(stepUpdates) != 2 {
		t.Fatalf("expected 2 step updates, got %d", len(stepUpdates))
	}
	if stepUpdates[0].Action != "Команда: echo 1" {
		t.Fatalf("unexpected step 1 action: %q", stepUpdates[0].Action)
	}

	// htmlMessages should only contain the final response! No tool messages, no init messages.
	for _, msg := range htmlMessages {
		if strings.Contains(msg, "Сессия agy CLI создана") {
			t.Fatalf("init message leaked into htmlMessages: %s", msg)
		}
		if strings.Contains(msg, "Команда: echo") {
			t.Fatalf("tool message leaked into htmlMessages: %s", msg)
		}
	}
	if len(htmlMessages) != 1 || !strings.Contains(htmlMessages[0], "Done compact") {
		t.Fatalf("expected only final response in htmlMessages, got: %v", htmlMessages)
	}
}

func TestExtractMediaPaths(t *testing.T) {
	tmpDir := t.TempDir()
	img1 := filepath.Join(tmpDir, "logo.png")
	vid1 := filepath.Join(tmpDir, "demo.mp4")
	_ = os.WriteFile(img1, []byte("fake png content"), 0644)
	_ = os.WriteFile(vid1, []byte("fake mp4 content"), 0644)

	text := fmt.Sprintf(`
Вот результаты работы:
![Вариант 1](file://%s)
Посмотрите видео демонстрации: [Видео](%s)
Дубликат не должен отправляться дважды: %s
Несуществующий файл: ![Missing](/tmp/does_not_exist_12345.png)
`, img1, vid1, img1)

	items := extractMediaPaths(text, tmpDir, "", nil)
	if len(items) != 2 {
		t.Fatalf("expected 2 media items, got %d: %v", len(items), items)
	}

	if items[0].Path != img1 || !strings.Contains(items[0].Caption, "Вариант 1") {
		t.Errorf("unexpected item 0: %+v", items[0])
	}
	if items[1].Path != vid1 || !strings.Contains(items[1].Caption, "Видео") {
		t.Errorf("unexpected item 1: %+v", items[1])
	}
}

func TestResolveFilePath(t *testing.T) {
	tmpDir := t.TempDir()
	workDir := filepath.Join(tmpDir, "workspace")
	brainDir := filepath.Join(tmpDir, "brain")
	convDir := filepath.Join(brainDir, "conv-xyz")
	_ = os.MkdirAll(workDir, 0755)
	_ = os.MkdirAll(convDir, 0755)

	mainFile := filepath.Join(workDir, "main.go")
	_ = os.WriteFile(mainFile, []byte("package main"), 0644)

	artifactImg := filepath.Join(convDir, "logo_opt.png")
	_ = os.WriteFile(artifactImg, []byte("fake-logo"), 0644)

	mgr := &AgentManager{
		workDir:        workDir,
		brainDir:       brainDir,
		conversationID: "conv-xyz",
	}

	// 1. Resolve relative to workDir
	p1 := mgr.ResolveFilePath("main.go")
	if p1 != mainFile {
		t.Errorf("expected %q, got %q", mainFile, p1)
	}

	// 2. Resolve artifact inside brain session by basename
	p2 := mgr.ResolveFilePath("logo_opt.png")
	if p2 != artifactImg {
		t.Errorf("expected %q, got %q", artifactImg, p2)
	}

	// 3. Resolve absolute path
	p3 := mgr.ResolveFilePath(artifactImg)
	if p3 != artifactImg {
		t.Errorf("expected %q, got %q", artifactImg, p3)
	}

	// 4. Nonexistent file
	p4 := mgr.ResolveFilePath("nonexistent_file.xyz")
	if p4 != "" {
		t.Errorf("expected empty string for nonexistent file, got %q", p4)
	}
}

func TestStripHTMLTags(t *testing.T) {
	input := `🖼 <b>Вариант 3: Smart Calendar Spark</b><br><div>Text</div>`
	expected := `🖼 Вариант 3: Smart Calendar SparkText`
	res := stripHTMLTags(input)
	if res != expected {
		t.Errorf("expected %q, got %q", expected, res)
	}
}

func TestIsRunningInContainer(t *testing.T) {
	t.Setenv("CONTAINER", "docker")
	if !isRunningInContainer() {
		t.Fatal("expected isRunningInContainer() to return true when CONTAINER=docker")
	}

	t.Setenv("CONTAINER", "")
	// Outside an actual /.dockerenv container, empty CONTAINER should return false
	if _, err := os.Stat("/.dockerenv"); err != nil {
		if isRunningInContainer() {
			t.Fatal("expected isRunningInContainer() to return false when CONTAINER is empty outside container")
		}
	}
}



