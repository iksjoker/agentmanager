package main

import (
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
		{"flash", "flash"},
		{"3.8", "flash"},
		{"gemini 3.8 flash", "flash"},
		{"gemini-3.8-flash", "flash"},
		{"flash-medium", "flash"},
		{"flash-madium", "flash"},
		{"fast", "flash"},
		{"pro", "pro"},
		{"gemini-pro-api", "pro"},
		{"flash-lite", "flash-lite"},
		{"lite", "flash-lite"},
		{"cli-flash", "cli-flash"},
		{"cli-pro", "cli-pro"},
		{"gemini", "gemini-pro"},
		{"qwen", "local-qwen"},
		{"ollama", "local-qwen"},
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
	menuText, kb := renderModelMenu(models, "flash")

	if !strings.Contains(menuText, "Flash") || !strings.Contains(menuText, "Pro") {
		t.Fatalf("menuText missing model names: %s", menuText)
	}

	foundActive := false
	for _, row := range kb.InlineKeyboard {
		for _, btn := range row {
			if strings.Contains(btn.Text, "✅") {
				foundActive = true
				if *btn.CallbackData != "model:flash" {
					t.Fatalf("expected active button callback model:flash, got %s", *btn.CallbackData)
				}
			}
		}
	}

	if !foundActive {
		t.Fatal("expected active model marker ✅ in keyboard")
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

