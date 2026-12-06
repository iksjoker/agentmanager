package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

// ModelConfig describes a model configuration and execution mode (agy CLI, agentapi bridge, or CLI pipe).
type ModelConfig struct {
	ID        string
	Name      string
	Provider  string   // "antigravity-api", "antigravity", "gemini", "local"
	Command   string   // Executable binary to run
	Args      []string // Launch arguments (or model name for agentapi)
	IsDefault bool
}

var ansiRegex = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]|\x1b\].*?\x07`)
var uuidRegex = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
var htmlTagRegex = regexp.MustCompile(`<[^>]*>`)

func stripANSI(s string) string {
	return ansiRegex.ReplaceAllString(s, "")
}

func stripHTMLTags(s string) string {
	return htmlTagRegex.ReplaceAllString(s, "")
}

func resolveAgentAPIBin() string {
	if p, err := exec.LookPath("agentapi"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".gemini", "antigravity", "bin", "agentapi"),
		filepath.Join(home, ".gemini", "antigravity", "bin", "agentapi.cmd"),
		filepath.Join(home, ".gemini", "antigravity", "bin", "agentapi.exe"),
		filepath.Join(home, ".gemini", "antigravity-ide", "bin", "agentapi"),
		filepath.Join(home, ".gemini", "antigravity-ide", "bin", "agentapi.cmd"),
		filepath.Join(home, ".gemini", "antigravity-ide", "bin", "agentapi.exe"),
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return "agentapi"
}

func resolveAgyBin() string {
	if p, err := exec.LookPath("agy"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".local", "bin", "agy"),
		filepath.Join(home, ".local", "bin", "agy.cmd"),
		filepath.Join(home, ".local", "bin", "agy.exe"),
		filepath.Join(home, "AppData", "Local", "Programs", "antigravity", "bin", "agy.cmd"),
		filepath.Join(home, "AppData", "Local", "Programs", "antigravity", "bin", "agy.exe"),
		"/usr/local/bin/agy",
		"/usr/bin/agy",
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return "agy"
}

// AgyModelInfo describes a model returned by `agy models`.
type AgyModelInfo struct {
	ID   string
	Name string
}

// parseAgyModelsOutput parses `agy models` stdout into a list of model IDs and display names.
func parseAgyModelsOutput(raw string) []AgyModelInfo {
	clean := stripANSI(raw)
	clean = strings.ReplaceAll(clean, "\r\n", "\n")
	clean = strings.ReplaceAll(clean, "\r", "\n")

	var result []AgyModelInfo
	seen := make(map[string]bool)

	for _, line := range strings.Split(clean, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var id, name string
		if strings.Contains(line, "\t") {
			parts := strings.SplitN(line, "\t", 2)
			id = strings.TrimSpace(parts[0])
			name = strings.TrimSpace(parts[1])
		} else {
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			id = fields[0]
			if len(fields) > 1 {
				name = strings.Join(fields[1:], " ")
			} else {
				name = id
			}
		}
		if id == "" || seen[id] {
			continue
		}
		if name == "" {
			name = id
		}
		seen[id] = true
		result = append(result, AgyModelInfo{ID: id, Name: name})
	}
	return result
}

func fetchAgyModels(agyBin string) ([]AgyModelInfo, error) {
	if strings.TrimSpace(agyBin) == "" {
		agyBin = resolveAgyBin()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, agyBin, "models")
	// Use cmd.Output() to ignore the interactive spinner written to stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("failed to run %s models: %w", agyBin, err)
	}
	models := parseAgyModelsOutput(string(out))
	if len(models) == 0 {
		return nil, fmt.Errorf("%s models returned an empty list", agyBin)
	}
	return models, nil
}

func defaultModels(defaultBin string) map[string]ModelConfig {
	agentAPIBin := resolveAgentAPIBin()
	agyBin := resolveAgyBin()
	if defaultBin != "" {
		agyBin = defaultBin
	}

	return map[string]ModelConfig{
		"orchestrator-neon": {
			ID:        "orchestrator-neon",
			Name:      "Orchestrator (Neon) — agy CLI",
			Provider:  "agy",
			Command:   agyBin,
			Args:      []string{"--dangerously-skip-permissions", "--model", "gemini-pro-orchestrator-neon", "--output-format", "stream-json"},
			IsDefault: true,
		},
		"neon": {
			ID:       "neon",
			Name:     "Gemini 4 Neon (High) — agy CLI",
			Provider: "agy",
			Command:  agyBin,
			Args:     []string{"--dangerously-skip-permissions", "--model", "gemini-4-neon-high", "--output-format", "stream-json"},
		},
		"carbon": {
			ID:       "carbon",
			Name:     "Gemini 4 Carbon (Medium) — agy CLI",
			Provider: "agy",
			Command:  agyBin,
			Args:     []string{"--dangerously-skip-permissions", "--model", "gemini-4-carbon-medium", "--output-format", "stream-json"},
		},
		"claude": {
			ID:       "claude",
			Name:     "Claude Sonnet 5.5 (Medium) — agy CLI",
			Provider: "agy",
			Command:  agyBin,
			Args:     []string{"--dangerously-skip-permissions", "--model", "claude-sonnet-5-5-medium", "--output-format", "stream-json"},
		},
		"opus": {
			ID:       "opus",
			Name:     "Claude Opus 5.5 (Medium) — agy CLI",
			Provider: "agy",
			Command:  agyBin,
			Args:     []string{"--dangerously-skip-permissions", "--model", "claude-opus-5-5-medium", "--output-format", "stream-json"},
		},
		"flash-lite": {
			ID:       "flash-lite",
			Name:     "Gemini 4 Carbon (Low) — agy CLI",
			Provider: "agy",
			Command:  agyBin,
			Args:     []string{"--dangerously-skip-permissions", "--model", "gemini-4-carbon-low", "--output-format", "stream-json"},
		},
		"ide-pro": {
			ID:       "ide-pro",
			Name:     "Antigravity IDE Bridge (agentapi)",
			Provider: "antigravity-api",
			Command:  agentAPIBin,
			Args:     []string{"pro"},
		},
		"local-qwen": {
			ID:       "local-qwen",
			Name:     "Local Qwen (Ollama Fallback)",
			Provider: "local",
			Command:  "ollama",
			Args:     []string{"run", "qwen2.5-coder"},
		},
	}
}

type transcriptEntry struct {
	StepIndex int    `json:"step_index"`
	Source    string `json:"source"`
	Type      string `json:"type"`
	Status    string `json:"status"`
	Content   string `json:"content"`
	ToolCalls []struct {
		Name string            `json:"name"`
		Args map[string]string `json:"args"`
	} `json:"tool_calls"`
	Media []struct {
		MimeType string `json:"mime_type"`
		URI      string `json:"uri"`
	} `json:"media"`
}

type StepUpdate struct {
	StepIndex int
	ToolName  string
	Action    string
	State     string
}

// formatToolAction formats a tool call into a short informative line for the live status card.
func formatToolAction(toolName string, params map[string]any) string {
	if params == nil {
		return toolName
	}
	if s, ok := params["toolSummary"].(string); ok && strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	if a, ok := params["toolAction"].(string); ok && strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a)
	}

	switch toolName {
	case "run_command":
		if cmd, ok := params["CommandLine"].(string); ok && cmd != "" {
			cmd = strings.TrimSpace(cmd)
			if len(cmd) > 60 {
				cmd = cmd[:57] + "..."
			}
			return fmt.Sprintf("Command: %s", cmd)
		}
	case "read_file":
		if p, ok := params["Path"].(string); ok && p != "" {
			return fmt.Sprintf("Read: %s", filepath.Base(p))
		}
	case "edit_file":
		if p, ok := params["Path"].(string); ok && p != "" {
			return fmt.Sprintf("Edit: %s", filepath.Base(p))
		}
	case "write_file":
		if p, ok := params["Path"].(string); ok && p != "" {
			return fmt.Sprintf("Write: %s", filepath.Base(p))
		}
	case "search_web":
		if q, ok := params["query"].(string); ok && q != "" {
			q = strings.TrimSpace(q)
			if len(q) > 45 {
				q = q[:42] + "..."
			}
			return fmt.Sprintf("Search: %s", q)
		}
	case "invoke_subagent":
		role, _ := params["Role"].(string)
		typeName, _ := params["TypeName"].(string)
		if role != "" {
			return fmt.Sprintf("Subagent: %s", role)
		}
		if typeName != "" {
			return fmt.Sprintf("Subagent: %s", typeName)
		}
	case "ask_question":
		return "User question"
	}

	if p, ok := params["TargetFile"].(string); ok && p != "" {
		return fmt.Sprintf("File: %s", filepath.Base(p))
	}
	if p, ok := params["AbsolutePath"].(string); ok && p != "" {
		return fmt.Sprintf("File: %s", filepath.Base(p))
	}
	if p, ok := params["Path"].(string); ok && p != "" {
		return fmt.Sprintf("File: %s", filepath.Base(p))
	}
	return toolName
}

// LiveStatusTracker manages a single live status message in Telegram,
// updating the timer [00:15], spinner, step count, and current action instead of spamming separate messages.
type LiveStatusTracker struct {
	bot        *tgbotapi.BotAPI
	chatID     int64
	messageID  int
	modelName  string
	startedAt  time.Time
	stopCh     chan struct{}
	doneCh     chan struct{}
	mu         sync.Mutex
	stepCount  int
	currAction string
	recentActs []string
	spinIdx    int
	lastEditAt time.Time
	lastText   string
	isFinished bool
}

func NewLiveStatusTracker(bot *tgbotapi.BotAPI, chatID int64, modelName string) *LiveStatusTracker {
	t := &LiveStatusTracker{
		bot:       bot,
		chatID:    chatID,
		modelName: modelName,
		startedAt: time.Now(),
		stopCh:    make(chan struct{}),
		doneCh:    make(chan struct{}),
	}
	if bot == nil || chatID == 0 {
		close(t.doneCh)
		return t
	}

	initialText := fmt.Sprintf("⏳ <b>Agent starting...</b> [<code>00:00</code>]\nModel: <b>%s</b>", html.EscapeString(modelName))
	msg := tgbotapi.NewMessage(chatID, initialText)
	msg.ParseMode = tgbotapi.ModeHTML
	sent, err := bot.Send(msg)
	if err != nil {
		log.Printf("Failed to send initial LiveStatusTracker message: %v", err)
		close(t.doneCh)
		return t
	}
	t.messageID = sent.MessageID
	t.lastText = initialText
	t.lastEditAt = time.Now()
	t.start()
	return t
}

func (t *LiveStatusTracker) start() {
	if t.messageID == 0 || t.bot == nil {
		return
	}
	go func() {
		defer close(t.doneCh)
		ticker := time.NewTicker(1200 * time.Millisecond)
		defer ticker.Stop()

		typingTicker := time.NewTicker(4 * time.Second)
		defer typingTicker.Stop()

		_, _ = t.bot.Send(tgbotapi.NewChatAction(t.chatID, tgbotapi.ChatTyping))

		for {
			select {
			case <-t.stopCh:
				return
			case <-typingTicker.C:
				_, _ = t.bot.Send(tgbotapi.NewChatAction(t.chatID, tgbotapi.ChatTyping))
			case <-ticker.C:
				t.update(false)
			}
		}
	}()
}

func (t *LiveStatusTracker) RecordStep(su StepUpdate) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.isFinished {
		return
	}
	t.stepCount++
	if t.currAction != "" && t.currAction != su.Action {
		t.recentActs = append(t.recentActs, t.currAction)
		if len(t.recentActs) > 3 {
			t.recentActs = t.recentActs[len(t.recentActs)-3:]
		}
	}
	t.currAction = su.Action
}

func (t *LiveStatusTracker) formatText() string {
	elapsed := time.Since(t.startedAt)
	mins := int(elapsed.Minutes())
	secs := int(elapsed.Seconds()) % 60
	timeStr := fmt.Sprintf("%02d:%02d", mins, secs)

	spinners := []string{"⏳", "⚙️", "🔄", "⚡", "✨"}
	spinner := spinners[t.spinIdx%len(spinners)]

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%s <b>Agent working</b> [<code>%s</code>] • <b>%s</b>\n",
		spinner, timeStr, html.EscapeString(t.modelName)))
	sb.WriteString(fmt.Sprintf("Steps: <b>%d</b>\n\n", t.stepCount))

	if t.currAction != "" {
		sb.WriteString(fmt.Sprintf("▶️ <code>%s</code>\n", html.EscapeString(t.currAction)))
	} else {
		sb.WriteString("▶️ <i>Initializing task...</i>\n")
	}

	if len(t.recentActs) > 0 {
		sb.WriteString("\n<b>Recent actions:</b>\n")
		for _, act := range t.recentActs {
			sb.WriteString(fmt.Sprintf("• <code>%s</code>\n", html.EscapeString(act)))
		}
	}

	return sb.String()
}

func (t *LiveStatusTracker) update(force bool) {
	t.mu.Lock()
	if (t.isFinished && !force) || t.bot == nil || t.messageID == 0 {
		t.mu.Unlock()
		return
	}
	t.spinIdx++
	text := t.formatText()
	if text == t.lastText && !force {
		t.mu.Unlock()
		return
	}
	if !force && time.Since(t.lastEditAt) < 1000*time.Millisecond {
		t.mu.Unlock()
		return
	}
	t.lastText = text
	t.lastEditAt = time.Now()
	msgID := t.messageID
	chatID := t.chatID
	bot := t.bot
	t.mu.Unlock()

	edit := tgbotapi.NewEditMessageText(chatID, msgID, text)
	edit.ParseMode = tgbotapi.ModeHTML
	_, _ = bot.Send(edit)
}

func (t *LiveStatusTracker) Finish(err error) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.isFinished {
		t.mu.Unlock()
		return
	}
	t.isFinished = true
	select {
	case <-t.stopCh:
	default:
		close(t.stopCh)
	}
	elapsed := time.Since(t.startedAt).Round(time.Second)
	stepCnt := t.stepCount
	modelName := t.modelName
	msgID := t.messageID
	chatID := t.chatID
	bot := t.bot
	t.mu.Unlock()

	<-t.doneCh

	if bot == nil || msgID == 0 {
		return
	}

	var finalText string
	if err != nil {
		finalText = fmt.Sprintf("❌ <b>Execution failed</b> (elapsed: %s • steps: %d • <b>%s</b>)\n<code>%s</code>",
			elapsed, stepCnt, html.EscapeString(modelName), html.EscapeString(err.Error()))
	} else {
		finalText = fmt.Sprintf("✅ <b>Completed in %s</b> (steps: %d • <b>%s</b>)",
			elapsed, stepCnt, html.EscapeString(modelName))
	}

	edit := tgbotapi.NewEditMessageText(chatID, msgID, finalText)
	edit.ParseMode = tgbotapi.ModeHTML
	_, _ = bot.Send(edit)
}

var autoMediaExtensions = map[string]string{
	".png":  "photo",
	".jpg":  "photo",
	".jpeg": "photo",
	".webp": "photo",
	".bmp":  "photo",
	".gif":  "animation",
	".mp4":  "video",
	".webm": "video",
	".mov":  "video",
	".pdf":  "doc",
}

type MediaItem struct {
	Path    string
	Caption string
}

func extractMediaPaths(text string, workDir string, convID string, brainDirs []string) []MediaItem {
	var results []MediaItem
	seen := make(map[string]bool)

	addItem := func(p string, customCaption string) {
		p = strings.TrimSpace(p)
		p = strings.TrimPrefix(p, "file://")
		p = strings.Trim(p, `"'<>`)
		if p == "" {
			return
		}

		candidates := []string{p}
		if !filepath.IsAbs(p) {
			if workDir != "" {
				candidates = append(candidates, filepath.Join(workDir, p))
			}
			for _, bDir := range brainDirs {
				if convID != "" {
					candidates = append(candidates, filepath.Join(bDir, convID, p))
				}
				candidates = append(candidates, filepath.Join(bDir, p))
			}
		}

		for _, cand := range candidates {
			clean := filepath.Clean(cand)
			if seen[clean] {
				return
			}
			ext := strings.ToLower(filepath.Ext(clean))
			if _, ok := autoMediaExtensions[ext]; !ok {
				continue
			}
			info, err := os.Stat(clean)
			if err == nil && !info.IsDir() && info.Size() > 0 && info.Size() <= 50*1024*1024 {
				seen[clean] = true
				caption := customCaption
				if caption == "" {
					caption = fmt.Sprintf("📎 <code>%s</code>", html.EscapeString(filepath.Base(clean)))
				}
				results = append(results, MediaItem{Path: clean, Caption: caption})
				return
			}
		}
	}

	// 1. Markdown images: ![caption](path)
	mdImageRe := regexp.MustCompile(`!\[([^\]]*)\]\(([^)]+)\)`)
	for _, m := range mdImageRe.FindAllStringSubmatch(text, -1) {
		if len(m) > 2 {
			caption := strings.TrimSpace(m[1])
			if caption != "" {
				caption = fmt.Sprintf("🖼 <b>%s</b>", html.EscapeString(caption))
			}
			addItem(m[2], caption)
		}
	}

	// 2. Markdown links: [caption](path)
	mdLinkRe := regexp.MustCompile(`\[([^\]]*)\]\(([^)]+)\)`)
	for _, m := range mdLinkRe.FindAllStringSubmatch(text, -1) {
		if len(m) > 2 {
			caption := strings.TrimSpace(m[1])
			if caption != "" {
				caption = fmt.Sprintf("📎 <b>%s</b>", html.EscapeString(caption))
			}
			addItem(m[2], caption)
		}
	}

	// 3. Absolute file paths or file:// paths with media extensions
	fileRe := regexp.MustCompile(`(?:file://)?(/[a-zA-Z0-9_\-./]+\.(?:png|jpg|jpeg|webp|gif|mp4|webm|mov|pdf))`)
	for _, m := range fileRe.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			addItem(m[1], "")
		}
	}

	return results
}

func findNewMediaFiles(dirs []string, since time.Time) []string {
	var result []string
	seen := make(map[string]bool)

	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if info.IsDir() {
				base := filepath.Base(path)
				if (strings.HasPrefix(base, ".") && base != ".gemini" && base != ".system_generated") ||
					base == "node_modules" || base == ".git" || base == ".venv" {
					if path != dir {
						return filepath.SkipDir
					}
				}
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if _, ok := autoMediaExtensions[ext]; !ok {
				return nil
			}
			if info.ModTime().After(since) && info.Size() > 0 && info.Size() <= 50*1024*1024 {
				clean := filepath.Clean(path)
				if !seen[clean] {
					seen[clean] = true
					result = append(result, clean)
				}
			}
			return nil
		})
	}
	return result
}

func sendMediaFile(bot *tgbotapi.BotAPI, chatID int64, filePath string, caption string) error {
	if bot == nil || chatID == 0 {
		return nil
	}
	info, err := os.Stat(filePath)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return fmt.Errorf("file is unavailable or empty")
	}
	if info.Size() > 50*1024*1024 {
		return fmt.Errorf("file size (%d bytes) exceeds Telegram 50MB limit", info.Size())
	}

	ext := strings.ToLower(filepath.Ext(filePath))
	kind := autoMediaExtensions[ext]

	if len([]rune(caption)) > 1000 {
		caption = string([]rune(caption)[:997]) + "..."
	}

	switch kind {
	case "photo":
		photo := tgbotapi.NewPhoto(chatID, tgbotapi.FilePath(filePath))
		if caption != "" {
			photo.Caption = caption
			photo.ParseMode = tgbotapi.ModeHTML
		}
		if _, err := bot.Send(photo); err != nil {
			log.Printf("sendPhoto failed for %s (%v), fallback to sendDocument", filePath, err)
			doc := tgbotapi.NewDocument(chatID, tgbotapi.FilePath(filePath))
			if caption != "" {
				doc.Caption = caption
				doc.ParseMode = tgbotapi.ModeHTML
			}
			_, docErr := bot.Send(doc)
			return docErr
		}
		return nil

	case "video":
		video := tgbotapi.NewVideo(chatID, tgbotapi.FilePath(filePath))
		if caption != "" {
			video.Caption = caption
			video.ParseMode = tgbotapi.ModeHTML
		}
		if _, err := bot.Send(video); err != nil {
			log.Printf("sendVideo failed for %s (%v), fallback to sendDocument", filePath, err)
			doc := tgbotapi.NewDocument(chatID, tgbotapi.FilePath(filePath))
			if caption != "" {
				doc.Caption = caption
				doc.ParseMode = tgbotapi.ModeHTML
			}
			_, docErr := bot.Send(doc)
			return docErr
		}
		return nil

	case "animation":
		anim := tgbotapi.NewAnimation(chatID, tgbotapi.FilePath(filePath))
		if caption != "" {
			anim.Caption = caption
			anim.ParseMode = tgbotapi.ModeHTML
		}
		if _, err := bot.Send(anim); err != nil {
			doc := tgbotapi.NewDocument(chatID, tgbotapi.FilePath(filePath))
			if caption != "" {
				doc.Caption = caption
				doc.ParseMode = tgbotapi.ModeHTML
			}
			_, docErr := bot.Send(doc)
			return docErr
		}
		return nil

	default: // documents, code, archives, etc.
		doc := tgbotapi.NewDocument(chatID, tgbotapi.FilePath(filePath))
		if caption != "" {
			doc.Caption = caption
			doc.ParseMode = tgbotapi.ModeHTML
		}
		_, err := bot.Send(doc)
		return err
	}
}

// AgentManager manages agy CLI sessions, Antigravity IDE sessions (via agentapi + transcript),
// and direct child CLI processes (via Stdin/Stdout pipes).
type AgentManager struct {
	workDir        string
	brainDir       string
	agyBin         string
	models         map[string]ModelConfig
	currentModel   ModelConfig
	conversationID string
	watcherStop    chan struct{}
	lastStepIndex  int
	lastFileOffset int64

	cmd          *exec.Cmd
	stdin        io.WriteCloser
	mu           sync.Mutex
	isRunning    bool
	startedAt    time.Time
	onOutput     func(text string)
	onHTML       func(htmlText string)
	onMedia      func(filePath string, caption string)
	onExit       func(err error)
	onStepUpdate func(su StepUpdate)
}

func (m *AgentManager) SetStepUpdateHandler(handler func(su StepUpdate)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onStepUpdate = handler
}

func (m *AgentManager) SetMediaHandler(handler func(filePath string, caption string)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onMedia = handler
}

func (m *AgentManager) brainDirs() []string {
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".gemini", "antigravity-cli", "brain"),
		filepath.Join(home, ".gemini", "antigravity", "brain"),
	}
	if m.brainDir != "" {
		candidates = append([]string{m.brainDir}, candidates...)
	}
	var existing []string
	seen := make(map[string]bool)
	for _, d := range candidates {
		clean := filepath.Clean(d)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			existing = append(existing, clean)
		}
	}
	return existing
}

func (m *AgentManager) sendExtractedMedia(responseText string) {
	m.mu.Lock()
	mediaCb := m.onMedia
	convID := m.conversationID
	workDir := m.workDir
	bDirs := m.brainDirs()
	startedAt := m.startedAt
	m.mu.Unlock()

	if mediaCb == nil {
		return
	}

	seen := make(map[string]bool)

	// 1. Links extracted from response text
	if responseText != "" {
		items := extractMediaPaths(responseText, workDir, convID, bDirs)
		for _, it := range items {
			if !seen[it.Path] {
				seen[it.Path] = true
				mediaCb(it.Path, it.Caption)
			}
		}
	}

	// 2. New files generated in session or project directories
	var searchDirs []string
	if convID != "" {
		for _, b := range bDirs {
			searchDirs = append(searchDirs, filepath.Join(b, convID))
		}
	}
	searchDirs = append(searchDirs, workDir)
	newFiles := findNewMediaFiles(searchDirs, startedAt)
	for _, f := range newFiles {
		if !seen[f] {
			seen[f] = true
			caption := fmt.Sprintf("📎 <code>%s</code>", html.EscapeString(filepath.Base(f)))
			mediaCb(f, caption)
		}
	}
}

// ResolveFilePath searches for a file by relative or absolute path in the workspace and brain directories.
func (m *AgentManager) ResolveFilePath(reqPath string) string {
	m.mu.Lock()
	workDir := m.workDir
	convID := m.conversationID
	bDirs := m.brainDirs()
	m.mu.Unlock()

	reqPath = strings.TrimSpace(reqPath)
	reqPath = strings.TrimPrefix(reqPath, "file://")
	reqPath = strings.Trim(reqPath, `"'`)
	if reqPath == "" {
		return ""
	}

	// 1. Direct absolute path
	if filepath.IsAbs(reqPath) {
		if info, err := os.Stat(reqPath); err == nil && !info.IsDir() {
			return reqPath
		}
	}

	// 2. Relative to workspace directory
	workCandidate := filepath.Join(workDir, reqPath)
	if info, err := os.Stat(workCandidate); err == nil && !info.IsDir() {
		return workCandidate
	}

	// 3. Inside brain session directory
	for _, bDir := range bDirs {
		if convID != "" {
			sessionCandidate := filepath.Join(bDir, convID, reqPath)
			if info, err := os.Stat(sessionCandidate); err == nil && !info.IsDir() {
				return sessionCandidate
			}
		}
	}

	// 4. Search by basename
	base := filepath.Base(reqPath)
	var found string
	for _, bDir := range bDirs {
		if convID != "" {
			sessionDir := filepath.Join(bDir, convID)
			_ = filepath.Walk(sessionDir, func(p string, info os.FileInfo, err error) error {
				if err != nil || found != "" {
					return nil
				}
				if !info.IsDir() && filepath.Base(p) == base {
					found = p
					return filepath.SkipAll
				}
				return nil
			})
			if found != "" {
				return found
			}
		}
	}

	_ = filepath.Walk(workDir, func(p string, info os.FileInfo, err error) error {
		if err != nil || found != "" {
			return nil
		}
		if info.IsDir() {
			d := filepath.Base(p)
			if d == ".git" || d == "node_modules" || d == ".venv" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Base(p) == base {
			found = p
			return filepath.SkipAll
		}
		return nil
	})

	return found
}

func extractModelArg(cfg ModelConfig) string {
	for i := 0; i < len(cfg.Args)-1; i++ {
		if cfg.Args[i] == "--model" {
			return cfg.Args[i+1]
		}
	}
	return ""
}

func NewAgentManager(workDir string, models map[string]ModelConfig, onOutput func(string), onHTML func(string), onExit func(error)) *AgentManager {
	var defaultModel ModelConfig
	foundDefault := false
	for _, m := range models {
		if m.IsDefault {
			defaultModel = m
			foundDefault = true
			break
		}
	}
	if !foundDefault {
		for _, fallbackKey := range []string{"orchestrator-neon", "neon", "pro"} {
			if m, ok := models[fallbackKey]; ok {
				defaultModel = m
				foundDefault = true
				break
			}
		}
	}
	if !foundDefault {
		for _, m := range models {
			defaultModel = m
			break
		}
	}

	agyBin := ""
	for _, m := range models {
		if m.Provider == "agy" && strings.TrimSpace(m.Command) != "" {
			agyBin = m.Command
			break
		}
	}
	if agyBin == "" {
		agyBin = resolveAgyBin()
	}

	home, _ := os.UserHomeDir()
	brainDir := filepath.Join(home, ".gemini", "antigravity", "brain")

	return &AgentManager{
		workDir:        workDir,
		brainDir:       brainDir,
		agyBin:         agyBin,
		models:         models,
		currentModel:   defaultModel,
		lastStepIndex:  -1,
		lastFileOffset: 0,
		onOutput:       onOutput,
		onHTML:         onHTML,
		onExit:         onExit,
	}
}

// ModelsSnapshot returns a thread-safe shallow copy of the models map.
func (m *AgentManager) ModelsSnapshot() map[string]ModelConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	snap := make(map[string]ModelConfig, len(m.models))
	for k, v := range m.models {
		snap[k] = v
	}
	return snap
}

// MergeAgyModels adds discovered agy models into the registry and validates the current model.
func (m *AgentManager) MergeAgyModels(discovered []AgyModelInfo) int {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.models == nil {
		m.models = make(map[string]ModelConfig)
	}
	agyBin := m.agyBin
	if agyBin == "" {
		agyBin = resolveAgyBin()
	}

	validIDs := make(map[string]bool, len(discovered))
	added := 0
	for _, info := range discovered {
		if info.ID == "" {
			continue
		}
		validIDs[info.ID] = true
		if _, exists := m.models[info.ID]; !exists {
			displayName := info.Name
			if displayName == "" {
				displayName = info.ID
			}
			m.models[info.ID] = ModelConfig{
				ID:       info.ID,
				Name:     displayName + " — agy CLI",
				Provider: "agy",
				Command:  agyBin,
				Args:     []string{"--dangerously-skip-permissions", "--model", info.ID, "--output-format", "stream-json"},
			}
			added++
		}
	}

	if len(validIDs) > 0 && m.currentModel.Provider == "agy" {
		currArg := extractModelArg(m.currentModel)
		if currArg != "" && !validIDs[currArg] {
			if fallback, ok := m.models["orchestrator-neon"]; ok && validIDs[extractModelArg(fallback)] {
				m.currentModel = fallback
			} else if len(discovered) > 0 {
				if first, ok := m.models[discovered[0].ID]; ok {
					m.currentModel = first
				}
			}
		}
	}

	return added
}

// RefreshAgyModels queries available models via `agy models` and updates the registry.
func (m *AgentManager) RefreshAgyModels() ([]AgyModelInfo, error) {
	m.mu.Lock()
	agyBin := m.agyBin
	m.mu.Unlock()

	list, err := fetchAgyModels(agyBin)
	if err != nil {
		return nil, err
	}
	m.MergeAgyModels(list)
	return list, nil
}

func tokenizeModelText(s string) []string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "orchestartor", "orchestrator")
	replacer := strings.NewReplacer(
		"(", " ", ")", " ",
		"—", " ", "-", " ", "_", " ",
		".", " ", "/", " ", ":", " ",
	)
	s = replacer.Replace(s)
	return strings.Fields(s)
}

// ResolveModel matches user input against a model key in m.models.
func (m *AgentManager) ResolveModel(input string) string {
	rawTrimmed := strings.TrimSpace(input)
	rawLower := strings.ToLower(rawTrimmed)
	rawLower = strings.TrimPrefix(rawLower, "/models")
	rawLower = strings.TrimPrefix(rawLower, "/model")
	rawLower = strings.TrimSpace(rawLower)
	rawLower = strings.ReplaceAll(rawLower, "orchestartor", "orchestrator")
	normHyphen := strings.Join(strings.Fields(rawLower), "-")

	m.mu.Lock()
	defer m.mu.Unlock()

	// 1. Direct key match
	if _, ok := m.models[rawLower]; ok {
		return rawLower
	}
	if _, ok := m.models[normHyphen]; ok {
		return normHyphen
	}

	// 2. Alias table lookup
	aliased := resolveModelAlias(input)
	if _, ok := m.models[aliased]; ok {
		return aliased
	}

	// 3. Exact match against --model flag or display name
	cleanInputTokens := strings.Join(tokenizeModelText(rawLower), " ")
	for key, cfg := range m.models {
		modelArg := strings.ToLower(extractModelArg(cfg))
		if modelArg != "" && (modelArg == rawLower || modelArg == normHyphen) {
			return key
		}
		shortName := strings.TrimSuffix(cfg.Name, " — agy CLI")
		if strings.Join(tokenizeModelText(shortName), " ") == cleanInputTokens && cleanInputTokens != "" {
			return key
		}
	}

	// 4. Token-subset matching (tolerant to word reordering and typos)
	queryTokens := tokenizeModelText(rawLower)
	if len(queryTokens) > 0 {
		type candidateMatch struct {
			key       string
			isCurated bool
			tokenDiff int
			nameLen   int
		}
		var best *candidateMatch
		for key, cfg := range m.models {
			modelArg := extractModelArg(cfg)
			candStr := key + " " + strings.TrimSuffix(cfg.Name, " — agy CLI") + " " + modelArg
			candTokens := tokenizeModelText(candStr)
			candSet := make(map[string]bool, len(candTokens))
			for _, ct := range candTokens {
				candSet[ct] = true
			}

			allFound := true
			for _, qt := range queryTokens {
				if !candSet[qt] {
					allFound = false
					break
				}
			}
			if !allFound {
				continue
			}

			isCurated := key != modelArg
			diff := len(candSet) - len(queryTokens)
			if diff < 0 {
				diff = 0
			}
			cand := candidateMatch{
				key:       key,
				isCurated: isCurated,
				tokenDiff: diff,
				nameLen:   len(cfg.Name),
			}
			if best == nil {
				c := cand
				best = &c
			} else if cand.isCurated != best.isCurated {
				if cand.isCurated {
					c := cand
					best = &c
				}
			} else if cand.tokenDiff != best.tokenDiff {
				if cand.tokenDiff < best.tokenDiff {
					c := cand
					best = &c
				}
			} else if cand.nameLen != best.nameLen {
				if cand.nameLen < best.nameLen {
					c := cand
					best = &c
				}
			} else if cand.key < best.key {
				c := cand
				best = &c
			}
		}
		if best != nil {
			return best.key
		}
	}

	return aliased
}

// AttachConversation attaches the manager to an existing Antigravity conversation and starts watching its transcript.
func (m *AgentManager) AttachConversation(convID string, skipExisting bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.stopWatcherLocked()
	m.conversationID = convID
	m.isRunning = true
	if m.startedAt.IsZero() {
		m.startedAt = time.Now()
	}

	if skipExisting {
		m.lastStepIndex, m.lastFileOffset = m.initExistingOffset(convID)
	} else {
		m.lastStepIndex = -1
		m.lastFileOffset = 0
	}

	stopCh := make(chan struct{})
	m.watcherStop = stopCh
	go m.watchTranscript(convID, stopCh)
	return nil
}

func (m *AgentManager) stopWatcherLocked() {
	if m.watcherStop != nil {
		close(m.watcherStop)
		m.watcherStop = nil
	}
}

// transcriptPath returns the path to the compact transcript log (transcript.jsonl),
// falling back to transcript_full.jsonl across all known brain directories.
func (m *AgentManager) transcriptPath(convID string) string {
	for _, bDir := range m.brainDirs() {
		compact := filepath.Join(bDir, convID, ".system_generated", "logs", "transcript.jsonl")
		if _, err := os.Stat(compact); err == nil {
			return compact
		}
		full := filepath.Join(bDir, convID, ".system_generated", "logs", "transcript_full.jsonl")
		if _, err := os.Stat(full); err == nil {
			return full
		}
	}
	return filepath.Join(m.brainDir, convID, ".system_generated", "logs", "transcript.jsonl")
}

func (m *AgentManager) initExistingOffset(convID string) (int, int64) {
	path := m.transcriptPath(convID)
	f, err := os.Open(path)
	if err != nil {
		return -1, 0
	}
	defer f.Close()

	maxStep := -1
	var offset int64 = 0
	reader := bufio.NewReader(f)
	for {
		line, err := reader.ReadBytes('\n')
		offset += int64(len(line))
		if len(bytes.TrimSpace(line)) > 0 {
			var entry transcriptEntry
			if jsonErr := json.Unmarshal(line, &entry); jsonErr == nil {
				if entry.StepIndex > maxStep {
					maxStep = entry.StepIndex
				}
			}
		}
		if err != nil {
			break
		}
	}
	return maxStep, offset
}

func (m *AgentManager) watchTranscript(convID string, stopCh <-chan struct{}) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			m.pollTranscript(convID)
		}
	}
}

func (m *AgentManager) pollTranscript(convID string) {
	path := m.transcriptPath(convID)
	st, err := os.Stat(path)
	if err != nil {
		return
	}

	m.mu.Lock()
	currentOffset := m.lastFileOffset
	// Performance optimization: exit immediately with zero extra I/O if file size has not changed
	if st.Size() <= currentOffset {
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()

	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	if currentOffset > 0 {
		if _, err := f.Seek(currentOffset, io.SeekStart); err != nil {
			_, _ = f.Seek(0, io.SeekStart)
			currentOffset = 0
		}
	}

	reader := bufio.NewReader(f)
	bytesRead := currentOffset
	for {
		line, err := reader.ReadBytes('\n')
		bytesRead += int64(len(line))
		if len(bytes.TrimSpace(line)) > 0 {
			var entry transcriptEntry
			if jsonErr := json.Unmarshal(line, &entry); jsonErr == nil {
				m.mu.Lock()
				alreadySeen := entry.StepIndex <= m.lastStepIndex
				if !alreadySeen {
					m.lastStepIndex = entry.StepIndex
				}
				m.mu.Unlock()

				if !alreadySeen {
					m.formatAndSendStep(entry)
				}
			}
		}
		if err != nil {
			break
		}
	}

	m.mu.Lock()
	m.lastFileOffset = bytesRead
	m.mu.Unlock()
}

func (m *AgentManager) formatAndSendStep(entry transcriptEntry) {
	if entry.Source != "MODEL" || entry.Type != "PLANNER_RESPONSE" {
		return
	}

	if entry.Status == "ERROR" {
		if m.onHTML != nil {
			m.onHTML(fmt.Sprintf("⚠️ <b>Agent error (step %d):</b>\n<pre>%s</pre>",
				entry.StepIndex, html.EscapeString(entry.Content)))
		}
		return
	}

	m.mu.Lock()
	stepCb := m.onStepUpdate
	m.mu.Unlock()

	var toolsSummary []string
	for _, tc := range entry.ToolCalls {
		params := make(map[string]any, len(tc.Args))
		for k, v := range tc.Args {
			params[k] = v
		}
		action := formatToolAction(tc.Name, params)

		if stepCb != nil {
			stepCb(StepUpdate{
				StepIndex: entry.StepIndex,
				ToolName:  tc.Name,
				Action:    action,
				State:     "ACTIVE",
			})
		}

		summary := strings.Trim(tc.Args["toolSummary"], `"`)
		if summary == "" {
			summary = strings.Trim(tc.Args["toolAction"], `"`)
		}
		if summary != "" {
			toolsSummary = append(toolsSummary, fmt.Sprintf("🔧 <i>%s</i> (<code>%s</code>)",
				html.EscapeString(summary), html.EscapeString(tc.Name)))
		} else {
			toolsSummary = append(toolsSummary, fmt.Sprintf("🔧 <code>%s</code>", html.EscapeString(action)))
		}
	}

	if stepCb == nil && len(toolsSummary) > 0 && m.onHTML != nil {
		m.onHTML(strings.Join(toolsSummary, "\n"))
	}

	if len(entry.Media) > 0 {
		m.mu.Lock()
		mediaCb := m.onMedia
		m.mu.Unlock()
		if mediaCb != nil {
			for _, med := range entry.Media {
				p := strings.TrimPrefix(med.URI, "file://")
				if info, err := os.Stat(p); err == nil && !info.IsDir() {
					mediaCb(p, fmt.Sprintf("📎 <code>%s</code>", html.EscapeString(filepath.Base(p))))
				}
			}
		}
	}

	content := strings.TrimSpace(entry.Content)
	if content != "" {
		if m.onHTML != nil {
			m.onHTML(fmt.Sprintf("🤖 <b>Agent response:</b>\n%s", html.EscapeString(content)))
		} else if m.onOutput != nil {
			m.onOutput(content)
		}
		m.sendExtractedMedia(content)
	}
}

// Start initializes the agent session (prepares agy/agentapi mode or starts a child process).
func (m *AgentManager) Start() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.startLocked()
}

func (m *AgentManager) startLocked() error {
	if m.currentModel.Provider == "agy" || m.currentModel.Provider == "antigravity-api" {
		m.isRunning = true
		if m.startedAt.IsZero() {
			m.startedAt = time.Now()
		}
		if m.currentModel.Provider == "antigravity-api" && m.conversationID != "" && m.watcherStop == nil {
			stopCh := make(chan struct{})
			m.watcherStop = stopCh
			go m.watchTranscript(m.conversationID, stopCh)
		}
		return nil
	}

	if m.isRunning && m.cmd != nil && m.cmd.Process != nil {
		return fmt.Errorf("agent is already running (PID %d)", m.cmd.Process.Pid)
	}

	cmd := exec.Command(m.currentModel.Command, m.currentModel.Args...)
	cmd.Dir = m.workDir
	cmd.Env = append(os.Environ(), "TERM=dumb", "NO_COLOR=1")

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("failed to open stdin pipe: %w", err)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return fmt.Errorf("failed to open stdout pipe: %w", err)
	}

	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return fmt.Errorf("failed to start %q: %w", m.currentModel.Command, err)
	}

	m.cmd = cmd
	m.stdin = stdin
	m.isRunning = true
	m.startedAt = time.Now()

	go m.streamOutput(stdout)
	go m.waitProcess(cmd)

	return nil
}

func (m *AgentManager) streamOutput(r io.ReadCloser) {
	ch := make(chan string, 64)

	go func() {
		defer close(ch)
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				ch <- string(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()

	var buffer strings.Builder
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()

	flush := func() {
		if buffer.Len() == 0 {
			return
		}
		clean := stripANSI(buffer.String())
		buffer.Reset()
		if strings.TrimSpace(clean) != "" && m.onOutput != nil {
			m.onOutput(clean)
		}
	}

	for {
		select {
		case chunk, ok := <-ch:
			if !ok {
				flush()
				return
			}
			buffer.WriteString(chunk)
			if buffer.Len() >= 2500 {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (m *AgentManager) waitProcess(cmd *exec.Cmd) {
	err := cmd.Wait()

	m.mu.Lock()
	isCurrent := m.cmd == cmd
	wasRunning := m.isRunning
	if isCurrent {
		m.isRunning = false
		m.stdin = nil
	}
	m.mu.Unlock()

	if isCurrent && wasRunning && m.onExit != nil {
		m.onExit(err)
	}
}

// IsRunning returns whether the agent or session watcher is active.
func (m *AgentManager) IsRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.isRunning
}

// CurrentModelName returns the human-readable name of the active model.
func (m *AgentManager) CurrentModelName() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.currentModel.Name
}

// CurrentModel returns the active model configuration.
func (m *AgentManager) CurrentModel() ModelConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.currentModel
}

func (m *AgentManager) runAgyPrompt(prompt string) error {
	m.mu.Lock()
	modelCfg := m.currentModel
	convID := m.conversationID
	workDir := m.workDir
	m.isRunning = true
	m.startedAt = time.Now()
	m.mu.Unlock()

	var args []string
	args = append(args, modelCfg.Args...)
	if convID != "" {
		args = append(args, "--conversation", convID)
	}
	args = append(args, "-p", prompt)

	cmd := exec.Command(modelCfg.Command, args...)
	cmd.Dir = workDir
	cmd.Env = os.Environ()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.mu.Lock()
		m.isRunning = false
		m.mu.Unlock()
		return fmt.Errorf("failed to open agy stdout pipe: %w", err)
	}
	cmd.Stderr = cmd.Stdout

	m.mu.Lock()
	m.cmd = cmd
	m.mu.Unlock()

	if err := cmd.Start(); err != nil {
		m.mu.Lock()
		m.cmd = nil
		m.isRunning = false
		m.mu.Unlock()
		return fmt.Errorf("failed to start agy (%s): %w", modelCfg.Command, err)
	}

	reader := bufio.NewReader(stdout)
	var finalResponse string
	var rawNoise string
	var resultErr string

	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			var ev struct {
				Event          string `json:"event"`
				ConversationID string `json:"conversation_id"`
				StepUpdate     *struct {
					StepIndex int    `json:"step_index"`
					State     string `json:"state"`
					StepType  string `json:"step_type"`
					ToolName  string `json:"tool_name"`
					ToolInfo  *struct {
						Name       string         `json:"name"`
						Parameters map[string]any `json:"parameters"`
						Output     string         `json:"output"`
					} `json:"tool_info"`
					TextDelta string `json:"text_delta"`
				} `json:"step_update"`
				Result *struct {
					ConversationID string `json:"conversation_id"`
					Status         string `json:"status"`
					Response       string `json:"response"`
					Error          string `json:"error"`
				} `json:"result"`
			}

			if jsonErr := json.Unmarshal(line, &ev); jsonErr == nil {
				if ev.Event == "init" && ev.ConversationID != "" {
					m.mu.Lock()
					if m.conversationID == "" {
						m.conversationID = ev.ConversationID
						if m.onStepUpdate == nil && m.onHTML != nil {
							m.onHTML(fmt.Sprintf("🆕 <b>agy CLI session created:</b> <code>%s</code>", html.EscapeString(ev.ConversationID)))
						}
					}
					m.mu.Unlock()
				}

				if ev.StepUpdate != nil {
					su := ev.StepUpdate
					if su.StepType == "tool" && su.State == "ACTIVE" {
						var params map[string]any
						if su.ToolInfo != nil && su.ToolInfo.Parameters != nil {
							params = su.ToolInfo.Parameters
						}
						action := formatToolAction(su.ToolName, params)

						m.mu.Lock()
						stepCb := m.onStepUpdate
						m.mu.Unlock()

						if stepCb != nil {
							stepCb(StepUpdate{
								StepIndex: su.StepIndex,
								ToolName:  su.ToolName,
								Action:    action,
								State:     su.State,
							})
						} else if m.onHTML != nil {
							toolMsg := fmt.Sprintf("🔧 <b>%s</b> (<code>%s</code>)", html.EscapeString(action), html.EscapeString(su.ToolName))
							m.onHTML(toolMsg)
						}
					}
				}

				if ev.Result != nil {
					if ev.Result.ConversationID != "" {
						m.mu.Lock()
						m.conversationID = ev.Result.ConversationID
						m.mu.Unlock()
					}
					if ev.Result.Status == "ERROR" || ev.Result.Error != "" {
						if ev.Result.Error != "" {
							resultErr = strings.TrimSpace(ev.Result.Error)
						} else {
							resultErr = "agy finished with status ERROR"
						}
					}
					if ev.Result.Response != "" {
						finalResponse = strings.TrimSpace(ev.Result.Response)
					}
				}
			} else {
				txt := strings.TrimSpace(stripANSI(string(line)))
				if txt != "" && !strings.HasPrefix(txt, "jetski:") {
					rawNoise += txt + "\n"
				}
			}
		}

		if err != nil {
			break
		}
	}

	waitErr := cmd.Wait()

	m.mu.Lock()
	m.cmd = nil
	m.isRunning = false
	m.mu.Unlock()

	if resultErr != "" {
		return fmt.Errorf("agy returned error: %s", strings.TrimSpace(resultErr))
	}

	if strings.TrimSpace(finalResponse) == "" && strings.TrimSpace(rawNoise) != "" {
		if waitErr != nil {
			return fmt.Errorf("agy exited with error (%v): %s", waitErr, strings.TrimSpace(rawNoise))
		}
		finalResponse = strings.TrimSpace(rawNoise)
	}

	if strings.TrimSpace(finalResponse) != "" {
		if m.onHTML != nil {
			m.onHTML(fmt.Sprintf("🤖 <b>Agent response:</b>\n%s", html.EscapeString(finalResponse)))
		} else if m.onOutput != nil {
			m.onOutput(finalResponse)
		}
		m.sendExtractedMedia(finalResponse)
	} else if waitErr != nil {
		return fmt.Errorf("agy exited with error: %w", waitErr)
	}

	return nil
}

// SendPrompt sends a prompt via agy CLI, agentapi (new-conversation / send-message), or stdin pipe.
func (m *AgentManager) SendPrompt(prompt string) error {
	m.mu.Lock()
	provider := m.currentModel.Provider
	modelCfg := m.currentModel
	convID := m.conversationID
	workDir := m.workDir
	m.mu.Unlock()

	if provider == "agy" {
		return m.runAgyPrompt(prompt)
	}

	if provider == "antigravity-api" {
		m.mu.Lock()
		// Automatically resume status and transcript watching if stopped
		if !m.isRunning || m.watcherStop == nil {
			m.isRunning = true
			if m.startedAt.IsZero() {
				m.startedAt = time.Now()
			}
			if convID != "" && m.watcherStop == nil {
				stopCh := make(chan struct{})
				m.watcherStop = stopCh
				go m.watchTranscript(convID, stopCh)
			}
		}
		m.mu.Unlock()

		modelArg := "pro"
		if len(modelCfg.Args) > 0 {
			modelArg = modelCfg.Args[0]
		}

		if convID == "" {
			cmd := exec.Command(modelCfg.Command, "new-conversation", "--model="+modelArg, prompt)
			cmd.Dir = workDir
			out, err := cmd.CombinedOutput()
			outStr := strings.TrimSpace(string(out))
			if err != nil {
				return fmt.Errorf("agentapi new-conversation: %w (%s)", err, outStr)
			}
			foundID := uuidRegex.FindString(outStr)
			if foundID == "" {
				return fmt.Errorf("failed to extract conversation ID from agentapi output: %s", outStr)
			}
			_ = m.AttachConversation(foundID, false)
			if m.onHTML != nil {
				m.onHTML(fmt.Sprintf("🆕 <b>Antigravity session created:</b> <code>%s</code> (model: <code>%s</code>)",
					html.EscapeString(foundID), html.EscapeString(modelArg)))
			}
			return nil
		}

		cmd := exec.Command(modelCfg.Command, "send-message", convID, prompt)
		cmd.Dir = workDir
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("agentapi send-message: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}

	m.mu.Lock()
	// For direct CLI processes (gemini, ollama, test): auto-start if not currently running
	if !m.isRunning || m.stdin == nil || m.cmd == nil || m.cmd.Process == nil {
		if err := m.startLocked(); err != nil {
			m.mu.Unlock()
			return fmt.Errorf("failed to auto-start agent: %w", err)
		}
		// Give the child process a short pause to initialize pipes
		time.Sleep(250 * time.Millisecond)
	}

	stdin := m.stdin
	m.mu.Unlock()

	if stdin == nil {
		return fmt.Errorf("error: stdin unavailable after agent auto-start")
	}

	_, err := io.WriteString(stdin, prompt+"\n")
	return err
}

func stopProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if runtime.GOOS == "windows" {
		_ = cmd.Process.Kill()
		return
	}
	_ = cmd.Process.Signal(os.Interrupt)
	done := make(chan struct{})
	go func() {
		for i := 0; i < 20; i++ {
			if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
				close(done)
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
	}
}

// Stop stops session watching or terminates the child CLI process.
func (m *AgentManager) Stop() error {
	m.mu.Lock()
	m.stopWatcherLocked()
	if !m.isRunning || m.cmd == nil || m.cmd.Process == nil {
		m.isRunning = false
		m.mu.Unlock()
		return nil
	}
	cmd := m.cmd
	stdin := m.stdin
	m.isRunning = false
	m.stdin = nil
	m.cmd = nil
	m.mu.Unlock()

	if stdin != nil {
		_ = stdin.Close()
	}

	stopProcess(cmd)
	return nil
}

// Reset clears the current session (resets conversationID or restarts the child process).
func (m *AgentManager) Reset() error {
	_ = m.Stop()
	m.mu.Lock()
	m.conversationID = ""
	m.lastStepIndex = -1
	m.lastFileOffset = 0
	m.mu.Unlock()
	return m.Start()
}

// SwitchModel switches the active model preset.
func (m *AgentManager) SwitchModel(modelID string) (ModelConfig, error) {
	m.mu.Lock()
	target, exists := m.models[modelID]
	wasRunning := m.isRunning
	oldProvider := m.currentModel.Provider
	if exists {
		m.currentModel = target
		// When switching within agy or agentapi, clear conversationID so the next prompt starts a session with the new model
		if target.Provider == "agy" || target.Provider == "antigravity-api" {
			m.stopWatcherLocked()
			m.conversationID = ""
			m.lastStepIndex = -1
			m.lastFileOffset = 0
		}
	}
	m.mu.Unlock()

	if !exists {
		return ModelConfig{}, fmt.Errorf("unknown model: %s", modelID)
	}

	if wasRunning && oldProvider != "agy" && oldProvider != "antigravity-api" {
		_ = m.Stop()
		if err := m.Start(); err != nil {
			return target, fmt.Errorf("model switched, but failed to start process: %w", err)
		}
	}

	return target, nil
}

// GetLatestConversation returns the ID of the most recently updated Antigravity conversation.
func (m *AgentManager) GetLatestConversation() string {
	var latestID string
	var latestTime time.Time
	for _, bDir := range m.brainDirs() {
		entries, err := os.ReadDir(bDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || !uuidRegex.MatchString(e.Name()) {
				continue
			}
			tPath := m.transcriptPath(e.Name())
			if st, err := os.Stat(tPath); err == nil {
				if st.ModTime().After(latestTime) {
					latestTime = st.ModTime()
					latestID = e.Name()
				}
			}
		}
	}
	return latestID
}

// ListRecentConversations returns a list of recent conversations across all brain directories.
func (m *AgentManager) ListRecentConversations(limit int) []string {
	type convItem struct {
		id      string
		modTime time.Time
	}
	var items []convItem
	seen := make(map[string]bool)
	for _, bDir := range m.brainDirs() {
		entries, err := os.ReadDir(bDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || !uuidRegex.MatchString(e.Name()) || seen[e.Name()] {
				continue
			}
			seen[e.Name()] = true
			tPath := m.transcriptPath(e.Name())
			if st, err := os.Stat(tPath); err == nil {
				items = append(items, convItem{id: e.Name(), modTime: st.ModTime()})
			}
		}
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].modTime.After(items[j].modTime)
	})
	if len(items) > limit {
		items = items[:limit]
	}
	res := make([]string, 0, len(items))
	for _, it := range items {
		res = append(res, fmt.Sprintf("<code>/attach %s</code> (updated %s)",
			it.id, it.modTime.Format("15:04:05")))
	}
	return res
}

// StatusInfo returns process diagnostics, memory usage, active session, and Git status.
func (m *AgentManager) StatusInfo() string {
	m.mu.Lock()
	running := m.isRunning
	model := m.currentModel
	convID := m.conversationID
	var pid int
	var uptime time.Duration
	if running && m.cmd != nil && m.cmd.Process != nil {
		pid = m.cmd.Process.Pid
		uptime = time.Since(m.startedAt).Round(time.Second)
	} else if running && !m.startedAt.IsZero() {
		uptime = time.Since(m.startedAt).Round(time.Second)
	}
	m.mu.Unlock()

	var sb strings.Builder
	if model.Provider == "agy" {
		sb.WriteString("🟢 <b>Mode:</b> Autonomous CLI agent (<code>agy</code> headless)\n")
		if convID != "" {
			sb.WriteString(fmt.Sprintf("• <b>Conversation ID:</b> <code>%s</code>\n", html.EscapeString(convID)))
		} else {
			sb.WriteString("• <b>Conversation:</b> <i>will start on the next message</i>\n")
		}
		if running && pid > 0 {
			sb.WriteString(fmt.Sprintf("• <b>Running task (PID):</b> <code>%d</code> (Uptime: <code>%s</code>)\n", pid, uptime))
		} else {
			sb.WriteString("• <b>State:</b> Ready for prompts (0% CPU idle)\n")
		}
		sb.WriteString(fmt.Sprintf("• <b>Controller memory (RSS):</b> <code>%s</code>\n", readProcessRSS(os.Getpid())))
	} else if model.Provider == "antigravity-api" {
		sb.WriteString("🟢 <b>Mode:</b> Native Antigravity bridge (<code>agentapi</code>)\n")
		if convID != "" {
			sb.WriteString(fmt.Sprintf("• <b>Active session:</b> <code>%s</code>\n", html.EscapeString(convID)))
		} else {
			sb.WriteString("• <b>Active session:</b> <i>will be created on first prompt (or choose via /sessions)</i>\n")
		}
		sb.WriteString(fmt.Sprintf("• <b>Daemon memory (RSS):</b> <code>%s</code> (Uptime: <code>%s</code>)\n",
			readProcessRSS(os.Getpid()), uptime))
	} else if running && pid > 0 {
		rss := readProcessRSS(pid)
		sb.WriteString("🟢 <b>CLI Agent Status:</b> Running\n")
		sb.WriteString(fmt.Sprintf("• <b>PID:</b> <code>%d</code> (Uptime: <code>%s</code>)\n", pid, uptime))
		sb.WriteString(fmt.Sprintf("• <b>Memory (RSS):</b> <code>%s</code>\n", rss))
	} else {
		sb.WriteString("🔴 <b>Agent Status:</b> Stopped\n")
	}

	sb.WriteString(fmt.Sprintf("• <b>Model:</b> <code>%s</code> (%s)\n", html.EscapeString(model.ID), html.EscapeString(model.Name)))
	sb.WriteString(fmt.Sprintf("• <b>Workspace:</b> <code>%s</code>\n\n", html.EscapeString(m.workDir)))

	gitOut, err := runGitCommand(m.workDir, "status", "--short", "--branch")
	if err != nil {
		sb.WriteString(fmt.Sprintf("<b>Git status:</b> <i>%s</i>", html.EscapeString(err.Error())))
	} else {
		if strings.TrimSpace(gitOut) == "" {
			gitOut = "Clean (no changes)"
		}
		sb.WriteString(fmt.Sprintf("<b>Git status:</b>\n<pre>%s</pre>", html.EscapeString(gitOut)))
	}

	return sb.String()
}

func readProcessRSS(pid int) string {
	if runtime.GOOS == "linux" {
		data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
		if err == nil {
			scanner := bufio.NewScanner(bytes.NewReader(data))
			for scanner.Scan() {
				line := scanner.Text()
				if strings.HasPrefix(line, "VmRSS:") {
					return strings.TrimSpace(strings.TrimPrefix(line, "VmRSS:"))
				}
			}
		}
	}

	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return fmt.Sprintf("%.1f MB (Alloc)", float64(m.Alloc)/(1024*1024))
}

func runGitCommand(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func sendPreformatted(bot *tgbotapi.BotAPI, chatID int64, text string) {
	if chatID == 0 {
		return
	}
	const maxChunk = 3800
	runes := []rune(text)
	for len(runes) > 0 {
		n := len(runes)
		if n > maxChunk {
			n = maxChunk
		}
		chunk := string(runes[:n])
		runes = runes[n:]

		msg := tgbotapi.NewMessage(chatID, "<pre>"+html.EscapeString(chunk)+"</pre>")
		msg.ParseMode = tgbotapi.ModeHTML
		if _, err := bot.Send(msg); err != nil {
			log.Printf("Failed to send Telegram message: %v", err)
		}
	}
}

func sendHTML(bot *tgbotapi.BotAPI, chatID int64, htmlText string) {
	if chatID == 0 {
		return
	}
	const maxChunk = 3800
	runes := []rune(htmlText)
	if len(runes) > maxChunk {
		sendPreformatted(bot, chatID, htmlText)
		return
	}
	msg := tgbotapi.NewMessage(chatID, htmlText)
	msg.ParseMode = tgbotapi.ModeHTML
	if _, err := bot.Send(msg); err != nil {
		log.Printf("Failed to send HTML message: %v", err)
	}
}

func parseAllowedChatID() int64 {
	raw := strings.TrimSpace(os.Getenv("ALLOWED_CHAT_ID"))
	if raw == "" {
		return 0
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		log.Fatalf("Failed to parse ALLOWED_CHAT_ID: %v", err)
	}
	return id
}

// resolveModelAlias normalizes user input and maps common aliases to canonical model IDs.
func resolveModelAlias(input string) string {
	raw := strings.ToLower(strings.TrimSpace(input))
	raw = strings.TrimPrefix(raw, "/models")
	raw = strings.TrimPrefix(raw, "/model")
	raw = strings.TrimSpace(raw)
	raw = strings.ReplaceAll(raw, "orchestartor", "orchestrator")
	orig := strings.Join(strings.Fields(raw), "-")

	switch orig {
	case "orchestrator-neon", "orch-neon", "gemini-pro-orchestrator-neon", "pro-orchestrator-neon", "orchestrator-(neon)":
		return "orchestrator-neon"
	case "orchestrator", "orchestrator-carbon", "orch", "gemini-pro-orchestrator", "orchestrator-(carbon)":
		return "gemini-pro-orchestrator"
	case "orchestrator-argon", "orch-argon", "gemini-pro-orchestrator-argon", "orchestrator-(argon)":
		return "gemini-pro-orchestrator-argon"
	case "neon", "neon-high", "pro", "pro-exp", "exp", "2.5-pro", "pro-api", "gemini-pro-api", "argon", "gemini-4", "gemini-4-neon-high", "cli-pro", "clipro", "agy-pro":
		return "neon"
	case "carbon", "carbon-medium", "flash", "fast", "3.8", "3.8-flash", "gemini-3.8-flash", "3.6", "3.6-flash", "gemini-3.6-flash", "flash-medium", "flash-madium", "gemini-flash", "gemini-4-carbon-medium", "cli-flash", "cliflash", "agy-flash":
		return "carbon"
	case "claude", "sonnet", "claude-sonnet", "sonnet-5.5", "claude-3.5", "claude-sonnet-5-5-medium":
		return "claude"
	case "opus", "claude-opus", "opus-5.5", "claude-opus-5-5-medium":
		return "opus"
	case "flash-lite", "lite", "flashlite", "gemini-flash-lite", "carbon-low", "gemini-4-carbon-low":
		return "flash-lite"
	case "ide", "ide-pro", "agentapi", "antigravity":
		return "ide-pro"
	case "gemini", "gemini-pro", "geminicli", "":
		return "gemini-pro"
	case "qwen", "local", "ollama", "local-qwen", "qwen2.5":
		return "local-qwen"
	default:
		return orig
	}
}

func buildModelKeyboard(models map[string]ModelConfig, currentID string) tgbotapi.InlineKeyboardMarkup {
	var rows [][]tgbotapi.InlineKeyboardButton

	curatedAgy := []struct {
		id    string
		label string
	}{
		{"orchestrator-neon", "🧠 Orchestrator Neon"},
		{"neon", "✨ Neon High"},
		{"carbon", "⚡ Carbon Med"},
		{"claude", "🎭 Claude Sonnet"},
		{"opus", "👑 Claude Opus"},
		{"flash-lite", "🪶 Carbon Low"},
	}

	curatedSet := make(map[string]bool)
	var agyButtons []tgbotapi.InlineKeyboardButton
	for _, item := range curatedAgy {
		curatedSet[item.id] = true
		if _, ok := models[item.id]; ok {
			label := item.label
			if item.id == currentID {
				label = "✅ " + label
			}
			agyButtons = append(agyButtons, tgbotapi.NewInlineKeyboardButtonData(label, "model:"+item.id))
		}
	}
	for i := 0; i < len(agyButtons); i += 2 {
		end := i + 2
		if end > len(agyButtons) {
			end = len(agyButtons)
		}
		rows = append(rows, agyButtons[i:end])
	}

	// Additional bridges and local offline models
	var extraRow []tgbotapi.InlineKeyboardButton
	for _, id := range []string{"ide-pro", "local-qwen"} {
		curatedSet[id] = true
		if _, ok := models[id]; ok {
			label := id
			switch id {
			case "ide-pro":
				label = "🖥 Antigravity IDE"
			case "local-qwen":
				label = "🦙 Ollama Qwen"
			}
			if id == currentID {
				label = "✅ " + label
			}
			extraRow = append(extraRow, tgbotapi.NewInlineKeyboardButtonData(label, "model:"+id))
		}
	}
	if len(extraRow) > 0 {
		rows = append(rows, extraRow)
	}

	// If a dynamically discovered `agy models` entry is active, display it as a button
	if currentID != "" && !curatedSet[currentID] && len(currentID) <= 58 {
		shortLabel := currentID
		if cfg, ok := models[currentID]; ok {
			shortLabel = strings.TrimSuffix(cfg.Name, " — agy CLI")
		}
		if len([]rune(shortLabel)) > 28 {
			shortLabel = string([]rune(shortLabel)[:25]) + "..."
		}
		rows = append(rows, []tgbotapi.InlineKeyboardButton{
			tgbotapi.NewInlineKeyboardButtonData("✅ "+shortLabel, "model:"+currentID),
		})
	}

	rows = append(rows, []tgbotapi.InlineKeyboardButton{
		tgbotapi.NewInlineKeyboardButtonData("🔄 Refresh model list", "model:__refresh__"),
	})

	return tgbotapi.NewInlineKeyboardMarkup(rows...)
}

func renderModelMenu(models map[string]ModelConfig, currentID string) (string, tgbotapi.InlineKeyboardMarkup) {
	curr, ok := models[currentID]
	currName := currentID
	if ok {
		currName = curr.Name
	}

	var sb strings.Builder
	sb.WriteString("🎛 <b>AI Agent Model Management</b>\n\n")
	sb.WriteString(fmt.Sprintf("• Active model: <b>%s</b> (<code>%s</code>)\n\n",
		html.EscapeString(currName), html.EscapeString(currentID)))

	sb.WriteString("<b>🚀 Autonomous agy CLI mode (headless, no GUI):</b>\n")
	sb.WriteString("• <code>/model orchestrator-neon</code> — 🧠 <b>Orchestrator (Neon)</b> (default)\n")
	sb.WriteString("• <code>/model neon</code> — ✨ <b>Gemini 4 Neon (High)</b> (flagship reasoning)\n")
	sb.WriteString("• <code>/model carbon</code> — ⚡ <b>Gemini 4 Carbon (Medium)</b> (fast & balanced)\n")
	sb.WriteString("• <code>/model claude</code> — 🎭 <b>Claude Sonnet 5.5 (Medium)</b> (coding & tests)\n")
	sb.WriteString("• <code>/model opus</code> — 👑 <b>Claude Opus 5.5 (Medium)</b> (deep analysis)\n")
	sb.WriteString("• <code>/model flash-lite</code> — 🪶 <b>Gemini 4 Carbon (Low)</b> (quota-friendly)\n\n")

	sb.WriteString("<b>💻 Alternative modes:</b>\n")
	sb.WriteString("• <code>/model ide-pro</code> — <i>bridge to an open Antigravity IDE window</i>\n")
	sb.WriteString("• <code>/model local-qwen</code> — <i>Ollama Qwen 2.5 Coder (offline)</i>\n\n")

	curatedKeys := map[string]bool{
		"orchestrator-neon": true,
		"neon":              true,
		"carbon":            true,
		"claude":            true,
		"opus":              true,
		"flash-lite":        true,
		"ide-pro":           true,
		"local-qwen":        true,
	}

	var extraIDs []string
	for k, cfg := range models {
		if !curatedKeys[k] && cfg.Provider == "agy" {
			extraIDs = append(extraIDs, k)
		}
	}
	sort.Strings(extraIDs)

	if len(extraIDs) > 0 {
		sb.WriteString(fmt.Sprintf("<b>📋 All agy CLI models (%d):</b>\n", len(extraIDs)))
		shown := 0
		for i, id := range extraIDs {
			entry := "<code>" + html.EscapeString(id) + "</code>"
			sep := ""
			if i > 0 {
				sep = ", "
			}
			if len([]rune(sb.String()))+len([]rune(sep+entry)) > 3650 {
				sb.WriteString(fmt.Sprintf(" and %d more...", len(extraIDs)-shown))
				break
			}
			sb.WriteString(sep + entry)
			shown++
		}
		sb.WriteString("\n\n")
	}

	sb.WriteString("<i>💡 Select a model using the buttons below or run <code>/model &lt;name&gt;</code> (use <code>/model refresh</code> to reload).</i>")

	kb := buildModelKeyboard(models, currentID)
	return sb.String(), kb
}

func loadDotEnv(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			k := strings.TrimSpace(parts[0])
			v := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
			if os.Getenv(k) == "" {
				_ = os.Setenv(k, v)
			}
		}
	}
}

func isRunningInContainer() bool {
	if strings.TrimSpace(os.Getenv("CONTAINER")) != "" {
		return true
	}
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	return false
}

func main() {
	loadDotEnv(".env")
	botToken := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
	workDir := strings.TrimSpace(os.Getenv("AGENT_WORKSPACE"))
	cliBinOverride := strings.TrimSpace(os.Getenv("AGENT_CLI_BIN"))

	if botToken == "" || workDir == "" {
		log.Fatal("Set TELEGRAM_BOT_TOKEN and AGENT_WORKSPACE environment variables")
	}

	var allowedChatID atomic.Int64
	allowedChatID.Store(parseAllowedChatID())

	var isVerbose atomic.Bool
	if strings.ToLower(os.Getenv("VERBOSE_STREAM")) == "true" || os.Getenv("VERBOSE_STREAM") == "1" {
		isVerbose.Store(true)
	}

	if info, err := os.Stat(workDir); err != nil || !info.IsDir() {
		log.Fatalf("AGENT_WORKSPACE directory (%s) does not exist or is inaccessible: %v", workDir, err)
	}

	bot, err := tgbotapi.NewBotAPI(botToken)
	if err != nil {
		log.Fatalf("Failed to initialize Telegram Bot API: %v", err)
	}
	if allowedChatID.Load() == 0 {
		log.Printf("Telegram controller started as @%s (Workspace: %s). Waiting for first message to auto-pair owner...",
			bot.Self.UserName, workDir)
	} else {
		log.Printf("Telegram controller authorized as @%s (Allowed ID: %d, Workspace: %s)",
			bot.Self.UserName, allowedChatID.Load(), workDir)
	}

	models := defaultModels(cliBinOverride)

	manager := NewAgentManager(
		workDir,
		models,
		func(output string) {
			sendPreformatted(bot, allowedChatID.Load(), output)
		},
		func(htmlText string) {
			sendHTML(bot, allowedChatID.Load(), htmlText)
		},
		func(exitErr error) {
			if exitErr != nil {
				sendHTML(bot, allowedChatID.Load(), fmt.Sprintf("⚠️ <b>Agent process exited with error:</b>\n<code>%s</code>", html.EscapeString(exitErr.Error())))
			} else {
				sendHTML(bot, allowedChatID.Load(), "ℹ️ <b>Agent process exited (EOF).</b>")
			}
		},
	)

	manager.SetMediaHandler(func(filePath string, caption string) {
		if err := sendMediaFile(bot, allowedChatID.Load(), filePath, caption); err != nil {
			log.Printf("Failed to send media file %s: %v", filePath, err)
		}
	})

	if discovered, err := manager.RefreshAgyModels(); err != nil {
		log.Printf("Could not load model list via agy models (using built-in presets): %v", err)
	} else {
		log.Printf("Loaded %d models from agy CLI; active model: %s", len(discovered), manager.CurrentModel().ID)
	}

	if defModel := strings.TrimSpace(os.Getenv("DEFAULT_MODEL")); defModel != "" {
		targetID := manager.ResolveModel(defModel)
		if info, err := manager.SwitchModel(targetID); err != nil {
			log.Printf("Warning: DEFAULT_MODEL=%q (%s) not found: %v", defModel, targetID, err)
		} else {
			log.Printf("Active model set from DEFAULT_MODEL: %s (%s)", info.Name, info.ID)
		}
	}

	if os.Getenv("AUTO_START") != "false" {
		if err := manager.Start(); err != nil {
			log.Printf("Warning during agent auto-start: %v", err)
		}
	}

	if initConv := strings.TrimSpace(os.Getenv("ATTACH_CONVERSATION_ID")); initConv != "" {
		_ = manager.AttachConversation(initConv, true)
		log.Printf("Automatically attached Antigravity session: %s", initConv)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigCh
		log.Printf("Received OS signal %v, stopping agent...", sig)
		_ = manager.Stop()
		os.Exit(0)
	}()

	u := tgbotapi.NewUpdate(0)
	u.Timeout = 60
	updates := bot.GetUpdatesChan(u)

	for update := range updates {
		// Handle inline keyboard button clicks (1-click model switching)
		if update.CallbackQuery != nil {
			cq := update.CallbackQuery
			fromID := cq.From.ID
			currentAllowed := allowedChatID.Load()
			if currentAllowed == 0 && fromID != 0 {
				if allowedChatID.CompareAndSwap(0, fromID) {
					currentAllowed = fromID
					log.Printf("Auto-paired bot owner via callback ALLOWED_CHAT_ID=%d", fromID)
				}
			}

			if fromID != currentAllowed {
				cb := tgbotapi.NewCallback(cq.ID, "⛔ Access denied")
				_, _ = bot.Request(cb)
				continue
			}

			if strings.HasPrefix(cq.Data, "model:") {
				rawTarget := strings.TrimPrefix(cq.Data, "model:")
				if rawTarget == "__refresh__" {
					discovered, err := manager.RefreshAgyModels()
					if err != nil {
						cb := tgbotapi.NewCallback(cq.ID, "⚠️ Failed to refresh list")
						_, _ = bot.Request(cb)
					} else {
						cb := tgbotapi.NewCallback(cq.ID, fmt.Sprintf("🔄 Refreshed models: %d", len(discovered)))
						_, _ = bot.Request(cb)
					}
					if cq.Message != nil {
						currID := manager.CurrentModel().ID
						menuText, kb := renderModelMenu(manager.ModelsSnapshot(), currID)
						edit := tgbotapi.NewEditMessageTextAndMarkup(cq.Message.Chat.ID, cq.Message.MessageID, menuText, kb)
						edit.ParseMode = tgbotapi.ModeHTML
						_, _ = bot.Send(edit)
					}
					continue
				}

				targetID := manager.ResolveModel(rawTarget)

				manager.mu.Lock()
				currID := manager.currentModel.ID
				manager.mu.Unlock()

				if targetID == currID {
					cb := tgbotapi.NewCallback(cq.ID, "Model already active")
					_, _ = bot.Request(cb)
					continue
				}

				info, err := manager.SwitchModel(targetID)
				if err != nil {
					cb := tgbotapi.NewCallback(cq.ID, "❌ Error: "+err.Error())
					_, _ = bot.Request(cb)
				} else {
					cb := tgbotapi.NewCallback(cq.ID, "✅ Model: "+info.ID)
					_, _ = bot.Request(cb)

					if cq.Message != nil {
						menuText, kb := renderModelMenu(manager.ModelsSnapshot(), info.ID)
						edit := tgbotapi.NewEditMessageTextAndMarkup(cq.Message.Chat.ID, cq.Message.MessageID, menuText, kb)
						edit.ParseMode = tgbotapi.ModeHTML
						_, _ = bot.Send(edit)
					}
				}
			}
			continue
		}

		if update.Message == nil {
			continue
		}

		fromID := int64(0)
		if update.Message.From != nil {
			fromID = update.Message.From.ID
		}
		chatID := update.Message.Chat.ID

		// If ALLOWED_CHAT_ID is unset, auto-pair with the first user who messages the bot
		currentAllowed := allowedChatID.Load()
		if currentAllowed == 0 && fromID != 0 {
			if allowedChatID.CompareAndSwap(0, fromID) {
				currentAllowed = fromID
				log.Printf("Auto-paired bot owner ALLOWED_CHAT_ID=%d", fromID)
				sendHTML(bot, chatID, fmt.Sprintf("🔐 <b>Access paired to your account!</b>\nYour Telegram ID: <code>%d</code>", fromID))
			}
		}

		if fromID != currentAllowed && chatID != currentAllowed {
			log.Printf("Rejected request from unauthorized user: from=%d chat=%d", fromID, chatID)
			continue
		}

		text := strings.TrimSpace(update.Message.Text)
		if text == "" {
			text = strings.TrimSpace(update.Message.Caption)
		}
		if text == "" {
			continue
		}

		executePrompt := func(promptText string) {
			if update.Message.ReplyToMessage != nil {
				replyContext := ""
				if cap := strings.TrimSpace(update.Message.ReplyToMessage.Caption); cap != "" {
					replyContext = cap
				} else if txt := strings.TrimSpace(update.Message.ReplyToMessage.Text); txt != "" {
					replyContext = txt
				}
				if replyContext != "" {
					cleanReply := stripHTMLTags(replyContext)
					cleanReply = strings.TrimSpace(cleanReply)
					if len([]rune(cleanReply)) > 250 {
						cleanReply = string([]rune(cleanReply)[:247]) + "..."
					}
					promptText = fmt.Sprintf("[Reply to message: %q]\n%s", cleanReply, promptText)
				}
			}

			manager.mu.Lock()
			activeConv := manager.conversationID
			activeModel := manager.currentModel.Name
			isAgy := manager.currentModel.Provider == "agy"
			manager.mu.Unlock()

			if isVerbose.Load() {
				if isAgy {
					if activeConv != "" {
						sendHTML(bot, chatID, fmt.Sprintf("📨 <i>Prompt sent to agy CLI...</i> (context: <code>%s</code>)", html.EscapeString(activeConv)))
					} else {
						sendHTML(bot, chatID, fmt.Sprintf("📨 <i>Starting agy CLI (new session, model: <b>%s</b>)...</i>", html.EscapeString(activeModel)))
					}
				} else if activeConv != "" {
					sendHTML(bot, chatID, fmt.Sprintf("📨 <i>Prompt sent to agent...</i> (session: <code>%s</code>)", html.EscapeString(activeConv)))
				} else {
					sendHTML(bot, chatID, fmt.Sprintf("📨 <i>Creating new Antigravity session (model: <b>%s</b>)...</i>", html.EscapeString(activeModel)))
				}

				manager.SetStepUpdateHandler(nil)
				go func(pText string) {
					if err := manager.SendPrompt(pText); err != nil {
						sendHTML(bot, chatID, "❌ <b>Prompt error:</b> "+html.EscapeString(err.Error()))
					}
				}(promptText)
				return
			}

			// Compact live status card with timer and spinner
			tracker := NewLiveStatusTracker(bot, chatID, activeModel)
			manager.SetStepUpdateHandler(func(su StepUpdate) {
				tracker.RecordStep(su)
			})

			go func(pText string) {
				defer manager.SetStepUpdateHandler(nil)
				err := manager.SendPrompt(pText)
				tracker.Finish(err)
				if err != nil {
					sendHTML(bot, chatID, "❌ <b>Prompt error:</b> "+html.EscapeString(err.Error()))
				}
			}(promptText)
		}

		switch {
		case text == "/help":
			helpMsg := "<b>🤖 AI Agent Telegram Controller Commands:</b>\n\n" +
				"• <code>/prompt &lt;text&gt;</code> or plain text — send a prompt (<b>auto-starts</b> if agent is idle)\n" +
				"• <code>/file &lt;name_or_path&gt;</code> — send a file/image from workspace or session to chat\n" +
				"• <code>/mode</code> or <code>/verbose</code> — toggle output mode (Compact live status / Verbose)\n" +
				"• <code>/new</code> — start a fresh conversation from scratch\n" +
				"• <code>/model</code> or <code>/models</code> — interactive button menu to choose a model\n" +
				"• <code>/model &lt;id&gt;</code> — switch model by name/alias (e.g., <code>/model orchestrator-neon</code>)\n" +
				"• <code>/sessions</code> — list recent Antigravity sessions on this machine\n" +
				"• <code>/attach [id|latest]</code> — attach to a session (defaults to latest active)\n" +
				"• <code>/status</code> — process status, active session, RAM, and <code>git status</code>\n" +
				"• <code>/diff</code> — show current repository <code>git diff</code>\n" +
				"• <code>/start</code> — start or verify the agent session\n" +
				"• <code>/stop</code> or <code>/kill</code> — stop the agent (any next prompt starts it again)\n" +
				"• <code>/restart</code> — restart the controller daemon/container\n" +
				"• <code>/reset</code> — reset context (start a new conversation)\n" +
				"• <code>/rollback</code> — emergency revert (<code>git restore . &amp;&amp; git clean -fd</code>)"
			sendHTML(bot, chatID, helpMsg)

		case strings.HasPrefix(text, "/file ") || strings.HasPrefix(text, "/get "):
			parts := strings.Fields(text)
			if len(parts) < 2 {
				sendHTML(bot, chatID, "ℹ️ Specify a file name or path: <code>/file &lt;name_or_path&gt;</code>")
				continue
			}
			reqPath := strings.TrimSpace(strings.TrimPrefix(text, parts[0]))
			reqPath = strings.TrimSpace(reqPath)
			resolved := manager.ResolveFilePath(reqPath)
			if resolved == "" {
				sendHTML(bot, chatID, fmt.Sprintf("❌ File not found: <code>%s</code>", html.EscapeString(reqPath)))
				continue
			}
			caption := fmt.Sprintf("📄 <code>%s</code>", html.EscapeString(filepath.Base(resolved)))
			if err := sendMediaFile(bot, chatID, resolved, caption); err != nil {
				sendHTML(bot, chatID, fmt.Sprintf("❌ Failed to send file: %s", html.EscapeString(err.Error())))
			}

		case text == "/verbose" || text == "/mode":
			newVal := !isVerbose.Load()
			isVerbose.Store(newVal)
			if newVal {
				sendHTML(bot, chatID, "🔊 <b>Output mode: Verbose</b>\nAll intermediate steps and tool calls are sent as separate messages.")
			} else {
				sendHTML(bot, chatID, "🔇 <b>Output mode: Compact (Live status)</b>\nMessage spam disabled. Progress, timer, and current action update in a single status card.")
			}

		case text == "/sessions":
			convs := manager.ListRecentConversations(5)
			if len(convs) == 0 {
				sendHTML(bot, chatID, "ℹ️ No active Antigravity sessions found.")
			} else {
				sendHTML(bot, chatID, "<b>🗂 Recent Antigravity sessions on this machine:</b>\n\n• "+strings.Join(convs, "\n• ")+
					"\n\n<i>💡 Attach to the latest: <code>/attach latest</code></i>")
			}

		case text == "/new":
			_ = manager.Stop()
			manager.mu.Lock()
			manager.conversationID = ""
			manager.lastStepIndex = -1
			manager.lastFileOffset = 0
			manager.mu.Unlock()
			sendHTML(bot, chatID, fmt.Sprintf("🆕 <b>Session reset.</b> Your next prompt will start a new conversation with model: <b>%s</b>.",
				html.EscapeString(manager.CurrentModelName())))

		case strings.HasPrefix(text, "/attach"):
			parts := strings.Fields(text)
			targetConv := ""
			if len(parts) >= 2 {
				targetConv = parts[1]
			}
			if targetConv == "" || targetConv == "latest" {
				targetConv = manager.GetLatestConversation()
				if targetConv == "" {
					sendHTML(bot, chatID, "ℹ️ No active Antigravity sessions found.")
					continue
				}
			}
			_ = manager.AttachConversation(targetConv, true)
			sendHTML(bot, chatID, fmt.Sprintf("🔗 <b>Attached to Antigravity session:</b>\n<code>%s</code>\nAll your messages will now be routed to this conversation.",
				html.EscapeString(targetConv)))

		case text == "/model" || text == "/models":
			manager.mu.Lock()
			currID := manager.currentModel.ID
			manager.mu.Unlock()

			menuText, kb := renderModelMenu(manager.ModelsSnapshot(), currID)
			msg := tgbotapi.NewMessage(chatID, menuText)
			msg.ParseMode = tgbotapi.ModeHTML
			msg.ReplyMarkup = kb
			_, _ = bot.Send(msg)

		case strings.HasPrefix(text, "/model ") || strings.HasPrefix(text, "/models "):
			parts := strings.Fields(text)
			rawTarget := strings.Join(parts[1:], " ")
			if strings.EqualFold(strings.TrimSpace(rawTarget), "refresh") {
				discovered, err := manager.RefreshAgyModels()
				if err != nil {
					sendHTML(bot, chatID, "⚠️ <b>Failed to refresh model list:</b> "+html.EscapeString(err.Error()))
				} else {
					sendHTML(bot, chatID, fmt.Sprintf("🔄 <b>agy CLI model list updated!</b> Available models: <b>%d</b>.\nUse <code>/model</code> to view and select.", len(discovered)))
				}
				continue
			}

			targetID := manager.ResolveModel(rawTarget)
			info, err := manager.SwitchModel(targetID)
			if err != nil {
				if _, refErr := manager.RefreshAgyModels(); refErr == nil {
					targetID = manager.ResolveModel(rawTarget)
					info, err = manager.SwitchModel(targetID)
				}
			}
			if err != nil {
				sendHTML(bot, chatID, fmt.Sprintf("❌ <b>Unknown model:</b> <code>%s</code>\n\nUse <code>/model</code> to choose from the interactive list.",
					html.EscapeString(rawTarget)))
			} else {
				extraNotice := ""
				if info.Provider == "antigravity-api" {
					extraNotice = "\n<i>Your next message will start a new Antigravity session.</i>"
				}
				sendHTML(bot, chatID, fmt.Sprintf("✅ Model switched to: <b>%s</b> (<code>%s</code>)%s",
					html.EscapeString(info.Name), html.EscapeString(info.ID), extraNotice))
			}

		case text == "/status":
			sendHTML(bot, chatID, manager.StatusInfo())

		case text == "/diff":
			diffOut, err := runGitCommand(workDir, "diff")
			if err != nil {
				sendHTML(bot, chatID, "❌ <b>git diff error:</b> "+html.EscapeString(err.Error()))
				continue
			}
			if strings.TrimSpace(diffOut) == "" {
				diffStaged, _ := runGitCommand(workDir, "diff", "--staged")
				if strings.TrimSpace(diffStaged) == "" {
					sendHTML(bot, chatID, "ℹ️ No uncommitted changes in the repository (<code>git diff</code> is empty).")
				} else {
					sendPreformatted(bot, chatID, diffStaged)
				}
			} else {
				sendPreformatted(bot, chatID, diffOut)
			}

		case text == "/stop" || text == "/kill":
			_ = manager.Stop()
			sendHTML(bot, chatID, "🛑 <b>Agent stopped / watcher disconnected.</b>\n<i>Any next message will automatically start the agent again.</i>")

		case text == "/restart":
			if isRunningInContainer() {
				sendHTML(bot, chatID, "🔄 <b>Restarting controller container...</b>\nThe process will exit and automatically restart (Docker restart policy).")
				go func() {
					time.Sleep(1500 * time.Millisecond)
					_ = manager.Stop()
					os.Exit(0)
				}()
			} else {
				sendHTML(bot, chatID, "🔄 <b>Restarting controller service...</b>\nThe bot will restart and apply updates in 2 seconds.")
				go func() {
					time.Sleep(1500 * time.Millisecond)
					cmd := exec.Command("systemctl", "--user", "restart", "agent-tg.service")
					_ = cmd.Run()
				}()
			}

		case text == "/start":
			if err := manager.Start(); err != nil {
				sendHTML(bot, chatID, "ℹ️ "+html.EscapeString(err.Error()))
			} else {
				sendHTML(bot, chatID, fmt.Sprintf("🚀 Controller ready! Active model: <b>%s</b>\nSend any text as a prompt or <code>/help</code> for available commands.",
					html.EscapeString(manager.currentModel.Name)))
			}

		case text == "/reset":
			if err := manager.Reset(); err != nil {
				sendHTML(bot, chatID, "❌ <b>Reset error:</b> "+html.EscapeString(err.Error()))
			} else {
				sendHTML(bot, chatID, fmt.Sprintf("🔄 Context reset. Your next message will start a new conversation with model: <b>%s</b>",
					html.EscapeString(manager.currentModel.Name)))
			}

		case text == "/rollback":
			_, err1 := runGitCommand(workDir, "restore", ".")
			_, err2 := runGitCommand(workDir, "clean", "-fd")
			if err1 != nil || err2 != nil {
				sendHTML(bot, chatID, fmt.Sprintf("⚠️ Completed with warnings:\nrestore: %v\nclean: %v", err1, err2))
			} else {
				sendHTML(bot, chatID, "↩️ Working directory reverted (<code>git restore . &amp;&amp; git clean -fd</code>).")
			}

		case strings.HasPrefix(text, "/prompt"):
			promptText := strings.TrimSpace(strings.TrimPrefix(text, "/prompt"))
			if promptText == "" {
				sendHTML(bot, chatID, "ℹ️ Specify prompt text: <code>/prompt &lt;text&gt;</code>")
				continue
			}
			executePrompt(promptText)

		default:
			executePrompt(text)
		}
	}
}
