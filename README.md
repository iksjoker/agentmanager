# 🤖 AgentManager: Headless Telegram Controller for AI Coding Agents

<div align="center">

[![Go](https://img.shields.io/badge/Go-1.22+-00ADD8?style=for-the-badge&logo=go&logoColor=white)](https://golang.org)
[![Platform](https://img.shields.io/badge/Platform-Linux%20%7C%20Windows%20%7C%20macOS-0078D6?style=for-the-badge&logo=linux&logoColor=white)](https://github.com/iksjoker/agentmanager)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg?style=for-the-badge)](https://opensource.org/licenses/MIT)
[![RAM Usage](https://img.shields.io/badge/RAM-~15%20MB-brightgreen?style=for-the-badge)](#-architecture)
[![Inbound Ports](https://img.shields.io/badge/Inbound%20Ports-0%20(NAT%20Friendly)-blueviolet?style=for-the-badge)](#-security-and-network-model)

**Full-featured remote control for AI software engineering directly from Telegram: coding, refactoring, testing, git inspection, and instant model switching — with zero GUI required.**

[Why AgentManager?](#-why-agentmanager) •
[Key Features](#-key-features) •
[Architecture](#-architecture) •
[Commands](#-telegram-command-reference) •
[Models](#-supported-models-model) •
[Quick Start](#-quick-start) •
[Docker](#-docker-deployment) •
[Autostart](#-autostart-setup) •
[Security](#-security-and-network-model) •
[FAQ](#-faq-and-troubleshooting)

</div>

---

## 💡 Why AgentManager?

Modern AI coding agents (**Google Antigravity**, **Gemini**, **Claude**) are remarkably capable, but they typically require a heavy Electron/Chromium IDE window to stay open, active desktop presence, and manual permission approvals in a local terminal.

**AgentManager** turns your PC, home server, or cloud VM into an autonomous remote engineering workstation. It runs as a lightweight background Go daemon that bridges your Telegram chat with the official **Google Antigravity (`agy` CLI)** engine.

Whether you are away from your desk, commuting, or on mobile, you can assign real engineering tasks directly from Telegram:
- 📱 *"Add unit tests for the auth module and run the test suite"*
- 📱 *"Refactor the HTTP handlers, show me the git diff, and verify the build"*
- 📱 *"Switch to Claude Sonnet and audit the repository for security issues"*

The agent executes tools autonomously, streams live progress into Telegram, automatically delivers generated images/files back to your chat, and reports results with `git diff`.

---

## 🚀 Key Features

- ⚡ **100% Headless**: Runs on any headless server or workstation with no X11, Wayland, display, or IDE GUI. Consumes only **~15 MB RAM** and **0.0% CPU** while idle.
- 🪟 **Native Cross-Platform Binary**: Compiles to a single static executable for **Linux**, **Windows** (`.exe`), and **macOS** — no Docker or WSL required.
- 🛠 **Autonomous Tool Execution (`--dangerously-skip-permissions`)**: The agent reads and edits project files, runs builds, executes tests, and manages git autonomously.
- 📡 **Live Status Tracker & Verbose Mode**: A single dynamically updated status card tracks elapsed time, step count, and current tool actions without notification spam (or toggle per-step streaming via `/mode`).
- 🧠 **1-Click Model Switching & Dynamic Discovery**: Interactive inline keyboard to switch between **Orchestrator (Neon)**, **Gemini 4 Neon / Carbon**, **Claude Sonnet / Opus 5.5**, **Ollama**, and any model discovered automatically via `agy models`.
- 💬 **Session Continuity, Replies & Media**: Preserves conversation context across turns (`--conversation <id>`), supports Telegram reply-to-message quote context and photo captions, auto-sends generated images/videos/PDFs, and lets you fetch any file with `/file`.
- 🛡 **Built-in Git Controls**: Inspect agent changes immediately (`/diff`) or revert uncommitted changes in one command (`/rollback`).
- 🔒 **Zero Inbound Ports & Auto-Pairing**: Uses outbound HTTPS Long Polling only (works behind NAT, mobile networks, and firewalls without public IPs or webhooks). Automatically locks onto the first authorized Telegram user (`ALLOWED_CHAT_ID`).

---

## 🏗 Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                 Your Telegram (iOS / Android / Desktop)     │
└──────────────────────────────┬──────────────────────────────┘
                               │ Outbound HTTPS Long Polling
                               ▼
┌─────────────────────────────────────────────────────────────┐
│              AgentManager Daemon (Go binary, ~15 MB RAM)    │
│  - Telegram Poller & Command Dispatcher                     │
│  - Security Whitelist Guard (ALLOWED_CHAT_ID)               │
│  - Live Status Card & Media Auto-Sender                     │
│  - Session Manager & Dynamic Model Switcher                 │
└──────────────┬───────────────────────────────┬──────────────┘
               │                               │
    Headless CLI Engine               IDE Bridge (Fallback)
               │                               │
               ▼                               ▼
┌──────────────────────────────┐ ┌────────────────────────────┐
│ Google Antigravity (agy CLI) │ │ Antigravity IDE / Desktop  │
│  - NDJSON Event Stream       │ │  - Local agentapi bridge   │
│  - Direct Tool Execution     │ │  - transcript.jsonl engine │
│  - Autonomous Permissions    │ └────────────────────────────┘
└──────────────┬───────────────┘
               │
               ▼
┌─────────────────────────────────────────────────────────────┐
│           Your Project Workspace (AGENT_WORKSPACE)          │
│       [Source Code] ── [Git Repository] ── [Tests]          │
└─────────────────────────────────────────────────────────────┘
```

---

## 💬 Telegram Showcase

```
You:
Write an email validation function and cover it with table-driven unit tests

AgentManager:
⏳ Agent working [00:04] • Orchestrator (Neon) — agy CLI
Steps: 2
▶️ Command: go test -v ./...

AgentManager:
✅ Completed in 6s (steps: 2 • Orchestrator (Neon) — agy CLI)

AgentManager:
🤖 Agent response:
Added `ValidateEmail` in `validator.go` and table-driven tests in `validator_test.go`.
All 6 test cases passed:
=== RUN   TestValidateEmail
--- PASS: TestValidateEmail (0.00s)
PASS

You:
/diff

AgentManager:
diff --git a/validator.go b/validator.go
new file mode 100644
+func ValidateEmail(email string) bool { ... }
```

---

## 📋 Telegram Command Reference

| Command | Description | Example |
| :--- | :--- | :--- |
| `<text>` or `/prompt <text>` | Send a prompt to the agent (supports replying to earlier messages for quote context and image captions). | `Fix the typo in README and run tests` |
| `/model` or `/models` | Open the **interactive inline-button menu** to switch models in 1 click. | `/model` |
| `/model <alias\|id\|refresh>` | Switch model by alias/ID/fuzzy name or refresh available `agy models`. | `/model orchestrator-neon`, `/model neon xhigh`, `/model refresh` |
| `/file <name_or_path>` | Fetch and send a file, image, video, or PDF from the project or session directory. | `/file validator.go` |
| `/mode` or `/verbose` | Toggle between Compact mode (single live status card) and Verbose mode (per-step messages). | `/mode` |
| `/new` | Start a brand-new conversation (clears active session context). | `/new` |
| `/status` | Show daemon status, active model, session ID, RAM (RSS), and `git status`. | `/status` |
| `/diff` | Show uncommitted repository changes (`git diff` / `git diff --staged`). | `/diff` |
| `/rollback` | Emergency revert of uncommitted agent changes (`git restore . && git clean -fd`). | `/rollback` |
| `/stop` or `/kill` | Immediately terminate the currently running agent process. | `/stop` |
| `/restart` | Restart the `agent-tg.service` systemd user daemon from Telegram. | `/restart` |
| `/sessions` | List recent Antigravity conversations on this machine. | `/sessions` |
| `/attach [id\|latest]` | Attach to an existing Antigravity session (defaults to the most recent). | `/attach latest` |
| `/reset` | Reset session state and re-initialize the agent manager. | `/reset` |
| `/help` | Display the interactive command summary. | `/help` |

---

## 🧩 Supported Models (`/model`)

| Command Alias | Display Name | Provider | Best For |
| :--- | :--- | :--- | :--- |
| `orchestrator-neon` *(default)* | **Orchestrator (Neon)** | Antigravity CLI | Autonomous multi-step planning, orchestration, and full-stack coding. |
| `neon` / `pro` | **Gemini 4 Neon (High)** | Antigravity CLI | Flagship high-reasoning model for complex architecture and debugging. |
| `carbon` / `flash` | **Gemini 4 Carbon (Medium)** | Antigravity CLI | Fast, balanced model for everyday edits, tests, and scripts. |
| `claude` / `sonnet` | **Claude Sonnet 5.5 (Medium)** | Antigravity CLI | Alternative Anthropic engine for clean code and refactoring. |
| `opus` | **Claude Opus 5.5 (Medium)** | Antigravity CLI | Deep reasoning and thorough codebase analysis. |
| `flash-lite` | **Gemini 4 Carbon (Low)** | Antigravity CLI | Low-latency, quota-friendly quick responses. |
| `ide-pro` | **Antigravity IDE (Gemini Pro)** | IDE Bridge | Connects to a running Antigravity IDE desktop instance via `agentapi`. |
| `local-qwen` | **Ollama Local (Qwen 2.5)** | Ollama | Fully offline execution using local weights. |

> 💡 **Automatic Discovery (`agy models`):** On startup and whenever you run `/model refresh` (or tap **🔄 Refresh model list**), AgentManager dynamically loads every model exposed by your installed `agy` CLI (such as `gemini-4-neon-xhigh`, `gemini-4-hydrogen-high`, `claude-opus-5-5-high`, etc.). You can switch using exact IDs or natural-language queries like `/model orchestrator neon` or `/model neon xhigh`.

---

## 🛠 Quick Start

### Step 1. Prerequisites
1. **Go 1.22+**: [golang.org/dl](https://golang.org/dl/)
2. **Git**: installed and available in `PATH`.
3. **Google Antigravity CLI (`agy`)**:
   - **Linux / macOS**:
     ```bash
     curl -fsSL https://antigravity.google/cli/install.sh | bash
     ```
   - **Windows (PowerShell)**:
     ```powershell
     irm https://antigravity.google/cli/install.ps1 | iex
     ```

### Step 2. Create a Telegram Bot
1. Open [@BotFather](https://t.me/BotFather) in Telegram.
2. Send `/newbot` and follow the prompts to choose a name and username (e.g., `my_agent_controller_bot`).
3. Copy the **API Token** (e.g., `123456789:AAFx...`).

### Step 3. Clone and Configure
```bash
git clone https://github.com/iksjoker/agentmanager.git
cd agentmanager
cp .env.example .env
```

Edit `.env`:
```ini
# Telegram Bot Token from @BotFather (Required)
TELEGRAM_BOT_TOKEN="123456789:AAFx..."

# Leave blank on first launch — the bot will auto-pair with the first Telegram user who messages it!
ALLOWED_CHAT_ID=""

# Absolute path to the workspace directory the agent will work on (Required)
# Linux / macOS:
AGENT_WORKSPACE="/home/username/Projects/MyProject"
# Windows:
# AGENT_WORKSPACE="C:/Users/username/Projects/MyProject"

# Optional: Set startup model alias or exact agy model ID (defaults to orchestrator-neon)
# DEFAULT_MODEL="orchestrator-neon"
```

### Step 4. Build and Run

#### Linux / macOS:
```bash
go build -o agent-controller .
./agent-controller
```

#### Windows (PowerShell / CMD):
```powershell
go build -o agent-controller.exe .
.\agent-controller.exe
```

> **Authorization**: Send `/start` to your bot in Telegram. The controller locks onto your `Chat ID` and ignores messages from all other users.

---

## 🐳 Docker Deployment

Running AgentManager in Docker lets you spin it up with just `.env` and `docker compose up -d`, while also acting as a **security sandbox**: even with `--dangerously-skip-permissions`, the agent can only access the project directory mounted at `/workspace` instead of your entire host filesystem.

### 1. Configure `.env`
```bash
git clone https://github.com/iksjoker/agentmanager.git
cd agentmanager
cp .env.example .env
```

Set the core variables in `.env`:
```ini
TELEGRAM_BOT_TOKEN="123456789:AAFx..."
ALLOWED_CHAT_ID=""
DEFAULT_MODEL="orchestrator-neon"
HOST_WORKSPACE="/path/to/your/project"
```
*(Inside the container, `docker-compose.yml` automatically sets `AGENT_WORKSPACE=/workspace`.)*

### 2. Authenticate `agy` CLI (One-Time Setup)
Because `agy` stores OAuth session credentials in `~/.gemini` rather than in environment variables, choose one of two options:

- **Option A — Authenticate inside the persistent `agy_auth` volume (recommended on servers):**
  ```bash
  docker compose run --rm --entrypoint agy agentmanager
  ```
  Complete the sign-in flow once; credentials are saved in the `agy_auth` Docker volume.
- **Option B — Reuse an already-authenticated host `~/.gemini` directory:**
  In `docker-compose.yml`, change `agy_auth:/root/.gemini` to:
  ```yaml
  - ~/.gemini:/root/.gemini
  ```

### 3. Start the Container
```bash
docker compose up -d
docker compose logs -f
```

> 💡 **Custom project toolchains:** The included `Dockerfile` is based on `debian:bookworm-slim` (required for `agy` glibc compatibility) and bundles `git`, `curl`, `openssh-client`, `bash`, `procps`, and `jq`. If your agent needs Node.js, Python, Go, or Rust tools inside `/workspace`, add them to `Dockerfile` and rebuild with `docker compose up -d --build`.

---

## ⚙️ Autostart Setup

Configure AgentManager as a background service so it starts automatically on boot (even before desktop login):

### 🐧 Linux (`systemd` user unit with linger)
*No `sudo` required for running the daemon itself.*

1. **Enable lingering** (allows user services to start on boot and stay alive without an active login session):
   ```bash
   loginctl enable-linger $USER
   ```
2. **Install the user service unit**:
   ```bash
   mkdir -p ~/.config/systemd/user
   cp agent-tg.service ~/.config/systemd/user/agent-tg.service
   ```
   *(Review paths in `agent-tg.service` — `%h` automatically expands to your home directory, e.g., `%h/Projects/agentmanager`.)*
3. **Enable and start the service**:
   ```bash
   systemctl --user daemon-reload
   systemctl --user enable --now agent-tg.service
   ```
4. **Check status and live logs**:
   ```bash
   systemctl --user status agent-tg.service
   journalctl --user -u agent-tg.service -f
   ```

---

### 🪟 Windows (Native Background Execution)

On Windows, AgentManager compiles to a single native static executable (`agent-controller.exe`) — no WSL or runtime dependencies needed.

#### Option A: Windows Task Scheduler (Recommended)
Runs cleanly in the background at logon with automatic restart on failure:

Run PowerShell as Administrator:
```powershell
$action = New-ScheduledTaskAction -Execute "C:\Path\To\agentmanager\agent-controller.exe" -WorkingDirectory "C:\Path\To\agentmanager"
$trigger = New-ScheduledTaskTrigger -AtLogOn
$settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)
Register-ScheduledTask -TaskName "AgentManagerTelegram" -Action $action -Trigger $trigger -Settings $settings
```

#### Option B: Startup Folder
1. Press `Win + R`, enter `shell:startup`, and press **Enter**.
2. Create a shortcut to `agent-controller.exe` in the Startup folder.
3. (Optional) Set the shortcut's Run mode to **Minimized**.

#### Option C: Windows Service via NSSM
```cmd
nssm.exe install AgentManager "C:\Path\To\agentmanager\agent-controller.exe"
nssm.exe set AgentManager AppDirectory "C:\Path\To\agentmanager"
nssm.exe start AgentManager
```

---

### 🍏 macOS (`launchd`)
Create `~/Library/LaunchAgents/com.agentmanager.telegram.plist`:
```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.agentmanager.telegram</string>
    <key>ProgramArguments</key>
    <array>
        <string>/Users/username/Projects/agentmanager/agent-controller</string>
    </array>
    <key>WorkingDirectory</key>
    <string>/Users/username/Projects/agentmanager</string>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
</dict>
</plist>
```
Load the agent:
```bash
launchctl load ~/Library/LaunchAgents/com.agentmanager.telegram.plist
```

---

## 🔒 Security and Network Model

### 1. Outbound HTTPS Long Polling (Zero Open Ports)
Unlike webhook-based bots that require public domains, TLS certificates, and router port forwarding:
- AgentManager **never opens or listens on any inbound network ports**.
- All communication uses outbound HTTPS connections to `api.telegram.org:443`.
- Works seamlessly behind NAT, residential ISPs, mobile hotspots, and corporate firewalls.

### 2. Whitelist Authorization (Auto-Pairing)
- `ALLOWED_CHAT_ID` restricts control to a single numeric Telegram user ID.
- If `ALLOWED_CHAT_ID` is empty at startup, the first Telegram user to message the bot is automatically paired as the owner.
- All subsequent messages and inline button callbacks from any other user or group are dropped.

### 3. Autonomous Permissions and Git Hygiene
- `agy` runs with `--dangerously-skip-permissions` so tasks do not stall waiting for interactive terminal confirmations.
- **Best practice**: Keep your `AGENT_WORKSPACE` under Git version control and commit clean checkpoints before large tasks so `/diff` and `/rollback` always have a clean baseline.

---

## ❓ FAQ and Troubleshooting

### 1. Why didn't the bot start after rebooting Linux?
Ensure `systemd` user lingering is enabled for your account:
```bash
loginctl enable-linger $USER
```
Without linger, `systemd` stops user units when no SSH or desktop login session is active.

### 2. Error: `agy: command not found`
Ensure `agy` is on `$PATH` in your service environment. In `agent-tg.service`:
```ini
Environment=PATH=/usr/local/bin:/usr/bin:/bin:%h/.local/bin:%h/.gemini/antigravity/bin
```
On Windows, `agy.cmd` is typically located in `%USERPROFILE%\AppData\Local\Programs\Antigravity\bin` or `%USERPROFILE%\.local\bin`.

### 3. Can I control multiple machines using the same Telegram bot token?
**No — do not share one Telegram bot token across multiple concurrent machines.**  
Telegram Bot API Long Polling (`getUpdates`) only supports a single active consumer per bot token; running two instances with the same token causes them to steal updates from each other.

**Recommended setup:** Create a dedicated bot via `@BotFather` for each machine:
- `@my_laptop_agent_bot` — laptop
- `@my_workstation_agent_bot` — desktop workstation
- `@my_server_agent_bot` — home server or VPS

### 4. How do I cross-compile the Windows `.exe` from Linux or macOS?
Go supports cross-compilation natively:
```bash
GOOS=windows GOARCH=amd64 go build -o agent-controller.exe .
```

---

## 🧪 Running Tests

Run the full unit test suite:
```bash
go test -v ./...
```

---

## 📄 License

This project is licensed under the **[MIT License](LICENSE)**.
