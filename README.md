# 🤖 AgentManager: Headless Telegram Controller for AI Coding Agents

<div align="center">

[![Go](https://img.shields.io/badge/Go-1.22+-00ADD8?style=for-the-badge&logo=go&logoColor=white)](https://golang.org)
[![Platform](https://img.shields.io/badge/Platform-Linux%20%7C%20Windows%20%7C%20macOS-0078D6?style=for-the-badge&logo=linux&logoColor=white)](https://github.com/iksjoker/agentmanager)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg?style=for-the-badge)](https://opensource.org/licenses/MIT)
[![RAM Usage](https://img.shields.io/badge/RAM-~15%20MB-brightgreen?style=for-the-badge)](#-производительность-и-архитектура)
[![Inbound Ports](https://img.shields.io/badge/Inbound%20Ports-0%20(NAT%20Friendly)-blueviolet?style=for-the-badge)](#-безопасность-и-сетевая-модель)

**Полноценное управление AI-разработкой прямо из Telegram: кодинг, рефакторинг, тесты, git-управление и переключение моделей без GUI-интерфейса.**

[Возможности](#-ключевые-возможности) •
[Архитектура](#-архитектура) •
[Команды](#-справочник-команд-telegram) •
[Быстрый старт](#-быстрый-старт) •
[Автозапуск (Linux / Windows / macOS)](#-настройка-автозапуска) •
[Безопасность](#-безопасность-и-сетевая-модель) •
[FAQ](#-faq-и-решение-проблем)

</div>

---

## 💡 Зачем нужен AgentManager?

Современные AI-агенты разработки (такие как **Google Antigravity**, **Gemini**, **Claude**) невероятно эффективны, но обычно требуют открытого тяжелого графического интерфейса IDE (Electron/Chromium), постоянного присутствия за монитором и ручного нажатия кнопок подтверждения в терминале.

**AgentManager** превращает ваш ПК, домашний сервер или удаленную виртуалку в автономную станцию разработки. Он запускается в виде легковесного фонового сервиса на Go и связывает ваш мессенджер с официальным консольным движком **Google Antigravity (`agy` CLI)**.

Вы можете лежать на диване, ехать в транспорте или находиться на встрече — и при этом ставить задачи голосом или текстом в Telegram:
- 📱 *«Создай юнит-тесты для модуля auth и запусти проверку»*
- 📱 *«Сделай рефакторинг хэндлеров, покажи diff и сделай коммит»*
- 📱 *«Переключи модель на Claude Sonnet и проверь код на уязвимости»*

Агент выполнит задачу, протестирует код, покажет статус запускаемых команд в реальном времени и пришлет отчет с `git diff`.

---

## 🚀 Ключевые возможности

- ⚡ **100% Headless**: Работает на чистом сервере без X11, Wayland, дисплея или графического интерфейса. Потребляет всего **~15 МБ оперативной памяти** и **0.0% CPU** в режиме ожидания.
- 🪟 **Нативная кроссплатформенность**: Никаких громоздких Docker-образов или WSL. Нативно компилируется в один автономный бинарник под **Linux**, **Windows** (`.exe`) и **macOS**.
- 🛠 **Автономные инструменты (`--dangerously-skip-permissions`)**: Агент сам запускает команды в терминале, читает и создает файлы, выполняет сборку и тесты.
- 📡 **Стриминг событий в реальном времени**: Вы видите в Telegram каждый шаг агента по мере его выполнения (например: `🔧 Команда: go test -v ./... (run_command)`).
- 🧠 **Управление моделями в 1 клик**: Встроенное меню с инлайн-кнопками для мгновенного переключения между **Orchestrator (Neon)**, **Gemini 4 Neon / Carbon**, **Claude Sonnet / Opus 5.5**, автоматическим обнаружением моделей из `agy models` и локальными моделями **Ollama**.
- 💬 **Умное управление контекстом**: Автоматическое сохранение истории диалога (`--conversation <id>`), возможность начать с чистого листа (`/new`) или подключиться к сессии Antigravity IDE (`/attach`).
- 🛡 **Git-контроль и безопасность**: Просмотр изменений на лету (`/diff`) и экстренный откат правок одной командой (`/rollback`).
- 🔒 **Zero Inbound Ports & Auto-Pairing**: Работает через исходящий HTTPS Long Polling (за NAT, файрволами, без белого IP и без вебхуков). Автоматически привязывается к вашему Telegram ID при первом запуске, блокируя доступ посторонним.

---

## 🏗 Архитектура

```
┌─────────────────────────────────────────────────────────────┐
│                 Ваш Telegram (iOS / Android / Desktop)      │
└──────────────────────────────┬──────────────────────────────┘
                               │ HTTPS Long Polling (исходящий)
                               ▼
┌─────────────────────────────────────────────────────────────┐
│              AgentManager Daemon (Go binary, ~15 MB RAM)    │
│  - Telegram Poller & Command Dispatcher                     │
│  - Security Whitelist Guard (ALLOWED_CHAT_ID)               │
│  - Session & Conversation State Manager                     │
│  - Dynamic Model Switcher (Inline Keyboards)                │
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
│           Ваш рабочий проект (AGENT_WORKSPACE)              │
│      [Исходный код] ── [Git репозиторий] ── [Тесты]         │
└─────────────────────────────────────────────────────────────┘
```

---

## 💬 Как это выглядит в Telegram

```
Вы:
Напиши функцию валидации email и покрой ее тестами через table-driven tests

AgentManager:
⏳ [Orchestrator (Neon)] Обрабатываю запрос...

AgentManager:
🔧 Команда: go test -v ./... (run_command)

AgentManager:
✅ Готово!
Я добавил функцию ValidateEmail в файл `validator.go` и создал `validator_test.go`.
Все 6 тестов успешно пройдены:
=== RUN   TestValidateEmail
--- PASS: TestValidateEmail (0.00s)
PASS

Вы:
/diff

AgentManager:
diff --git a/validator.go b/validator.go
new file mode 100644
+func ValidateEmail(email string) bool { ... }
```

---

## 📋 Справочник команд Telegram

| Команда | Описание | Пример использования |
| :--- | :--- | :--- |
| `<текст>` или `/prompt <текст>` | Отправить задачу агенту. Ход шагов и итоговый ответ транслируются в чат. | `Поправь опечатку в README и запусти линтер` |
| `/model` или `/models` | Открыть **интерактивное меню с инлайн-кнопками** для выбора модели в 1 клик. | `/model` |
| `/model <алиас>` | Быстро переключить модель по имени/алиасу или обновить список (`refresh`). | `/model orchestrator-neon`, `/model neon`, `/model claude`, `/model refresh` |
| `/new` | Начать новый диалог с чистого листа (сбросить контекст сессии). | `/new` |
| `/status` | Вывести текущий статус демона, модель, ID активной сессии, RAM (RSS) и `git status`. | `/status` |
| `/diff` | Показать изменения в рабочей директории (`git diff` / `git diff --staged`). | `/diff` |
| `/rollback` | Экстренно откатить все незакоммиченные изменения агента (`git restore . && git clean -fd`). | `/rollback` |
| `/stop` или `/kill` | Мгновенно прервать выполняющуюся в данный момент операцию агента. | `/stop` |
| `/sessions` | Список последних диалогов Antigravity на этом компьютере. | `/sessions` |
| `/attach [id\|latest]` | Подключиться к существующей сессии Antigravity (по умолчанию к последней). | `/attach latest` |
| `/reset` | Полный программный сброс сессии и очистка очереди. | `/reset` |
| `/help` | Вывести интерактивную справку по всем командам. | `/help` |

---

## 🧩 Поддерживаемые модели (`/model`)

| Алиас команды | Отображаемое имя | Провайдер | Назначение |
| :--- | :--- | :--- | :--- |
| `orchestrator-neon` *(по умолчанию)* | **Orchestrator (Neon)** | Antigravity CLI | Режим оркестратора для автономного планирования и разработки. |
| `neon` / `pro` | **Gemini 4 Neon (High)** | Antigravity CLI | Флагманская модель с высоким уровнем рассуждений для сложных задач. |
| `carbon` / `flash` | **Gemini 4 Carbon (Medium)** | Antigravity CLI | Быстрая и сбалансированная модель для повседневных правок, тестов и скриптов. |
| `claude` / `sonnet` | **Claude Sonnet 5.5 (Medium)** | Antigravity CLI | Альтернативный интеллектуальный движок для написания чистого кода и тестов. |
| `opus` | **Claude Opus 5.5 (Medium)** | Antigravity CLI | Модель повышенной мощности от Anthropic для глубокого анализа архитектуры. |
| `flash-lite` | **Gemini 4 Carbon (Low)** | Antigravity CLI | Режим экономии квот и быстрых точечных ответов. |
| `ide-pro` | **Antigravity IDE (Gemini Pro)** | IDE Bridge | Мост к открытому графическому окну IDE (если редактор запущен). |
| `local-qwen` | **Ollama Local (Qwen 2.5)** | Ollama | Полностью локальный режим без использования внешних облачных API. |

> 💡 **Автоматическое обнаружение (`agy models`):** при запуске и по команде `/model refresh` (или кнопке «🔄 Обновить список моделей») контроллер автоматически подтягивает все доступные в `agy CLI` модели (например, `gemini-4-neon-xhigh`, `gemini-4-hydrogen-high`, `claude-opus-5-5-high` и др.). Переключаться можно как по точному ID, так и по свободному имени (например, `/model orchestrator neon` или `/model neon xhigh`).

---

## 🛠 Быстрый старт

### Шаг 1. Предварительные требования
1. **Go 1.22+**: [golang.org/dl](https://golang.org/dl/)
2. **Git**: установлен и доступен в `PATH`.
3. **Google Antigravity CLI (`agy`)**:
   - **Linux / macOS**:
     ```bash
     curl -fsSL https://antigravity.google/cli/install.sh | bash
     ```
   - **Windows (PowerShell от имени администратора)**:
     ```powershell
     irm https://antigravity.google/cli/install.ps1 | iex
     ```

### Шаг 2. Создание Telegram-бота
1. Откройте в Telegram диалог с [@BotFather](https://t.me/BotFather).
2. Отправьте команду `/newbot`, укажите имя и username (например, `my_agent_controller_bot`).
3. Скопируйте полученный **API Token** (вида `123456789:AAFx...`).

### Шаг 3. Клонирование и настройка
```bash
git clone https://github.com/iksjoker/agentmanager.git
cd agentmanager
cp .env.example .env
```

Отредактируйте `.env`:
```ini
# Токен бота от @BotFather
TELEGRAM_BOT_TOKEN="123456789:AAFx..."

# Оставьте пустым! При первом сообщении бот автоматически привяжется к вашему Telegram ID
ALLOWED_CHAT_ID=""

# Абсолютный путь к рабочей папке проекта
# Linux / macOS:
AGENT_WORKSPACE="/home/username/Projects/MyProject"
# Windows:
# AGENT_WORKSPACE="C:/Users/username/Projects/MyProject"
```

### Шаг 4. Сборка и запуск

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

> **Авторизация**: Напишите боту в Telegram команду `/start`. Бот запомнит ваш `Chat ID`, сохранит его и будет принимать команды **только от вас**.

---

## ⚙️ Настройка автозапуска

Чтобы бот автоматически поднимался при включении компьютера или сервера (даже без входа в графическую оболочку), настройте демон:

### 🐧 Linux (systemd user unit с linger)
*Не требует прав `sudo`, работает автономно в фоне.*

1. **Включите lingering** (позволяет пользовательским службам запускаться при загрузке системы до входа в систему):
   ```bash
   loginctl enable-linger $USER
   ```
2. **Скопируйте юнит-файл службы**:
   ```bash
   mkdir -p ~/.config/systemd/user
   cp agent-tg.service ~/.config/systemd/user/agent-tg.service
   ```
   *(При необходимости скорректируйте пути в `agent-tg.service` под вашу систему).*
3. **Активируйте и запустите службу**:
   ```bash
   systemctl --user daemon-reload
   systemctl --user enable --now agent-tg.service
   ```
4. **Управление и просмотр логов**:
   ```bash
   # Проверка статуса
   systemctl --user status agent-tg.service

   # Просмотр логов в реальном времени
   journalctl --user -u agent-tg.service -f
   ```

---

### 🪟 Windows (Автономный запуск в фоне)

На Windows сервис компилируется в единый статический файл `agent-controller.exe`, не требующий WSL или дополнительных библиотек.

#### Вариант А: Планировщик заданий (Task Scheduler) — Рекомендуется
Позволяет запускать процесс в скрытом фоновом режиме без постоянно висящего черного окна консоли:

Запустите PowerShell от имени администратора:
```powershell
$action = New-ScheduledTaskAction -Execute "C:\Path\To\AgentManager\agent-controller.exe" -WorkingDirectory "C:\Path\To\AgentManager"
$trigger = New-ScheduledTaskTrigger -AtLogOn
$settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)
Register-ScheduledTask -TaskName "AgentManagerTelegram" -Action $action -Trigger $trigger -Settings $settings
```

#### Вариант Б: Папка «Автозагрузка» (Startup)
1. Нажмите сочетание клавиш `Win + R`, введите `shell:startup` и нажмите **Enter**.
2. Создайте ярлык для файла `agent-controller.exe` в открывшейся папке.
3. В свойствах ярлыка в поле «Окно» можно выбрать «Свернутое в значок».

#### Вариант В: Служба Windows через NSSM
Для работы в качестве полноценной системной службы Windows:
```cmd
nssm.exe install AgentManager "C:\Path\To\AgentManager\agent-controller.exe"
nssm.exe set AgentManager AppDirectory "C:\Path\To\AgentManager"
nssm.exe start AgentManager
```

---

### 🍏 macOS (launchd)
Создайте файл `~/Library/LaunchAgents/com.agentmanager.telegram.plist`:
```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.agentmanager.telegram</string>
    <key>ProgramArguments</key>
    <array>
        <string>/Users/username/Projects/AgentManager/agent-controller</string>
    </array>
    <key>WorkingDirectory</key>
    <string>/Users/username/Projects/AgentManager</string>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
</dict>
</plist>
```
Загрузите службу:
```bash
launchctl load ~/Library/LaunchAgents/com.agentmanager.telegram.plist
```

---

## 🔒 Безопасность и сетевая модель

### 1. Исходящий HTTPS Long Polling (Zero Open Ports)
В отличие от многих ботов, требующих вебхуков, публичных `https://` доменов, Let's Encrypt и проброса портов на роутере:
- AgentManager **не слушает входящие сетевые порты**.
- Все сетевые запросы исключительно исходящие к официальным серверам Telegram API (`api.telegram.org:443`).
- Бот беспрепятственно работает из-за любого NAT, мобильного интернета (4G/5G) или корпоративного файрвола.

### 2. Whitelist Авторизация (Auto-Pairing)
- В переменной `ALLOWED_CHAT_ID` указывается числовой ID доверенного пользователя Telegram.
- Если переменная оставлена пустой, первый пользователь, отправивший команду боту, становится его владельцем.
- Все сообщения и команды от любых других аккаунтов или групп немедленно игнорируются, исключая несанкционированный доступ к вашей файловой системе и терминалу.

### 3. Автономный доступ и Git Hygiene
- Агент запускает `agy` с флагом `--dangerously-skip-permissions`, позволяя ему автономно редактировать файлы и тестировать код без постоянных блокирующих подтверждений в терминале.
- **Рекомендация**: Всегда держите рабочую папку под управлением `git`. Перед масштабными промптами делайте коммит, а в случае непредвиденных действий агента вы всегда можете мгновенно нажать `/rollback` или `/diff`.

---

## ❓ FAQ и решение проблем

### 1. Бот не запускается после перезагрузки Linux?
Убедитесь, что для вашего пользователя включен systemd linger:
```bash
loginctl enable-linger $USER
```
Без этого systemd завершает пользовательские демоны сразу после закрытия SSH-сессии или выхода из GUI.

### 2. Ошибка: `agy: command not found`?
Убедитесь, что утилита `agy` доступна в переменной `$PATH`. В юните `agent-tg.service` явно прописана директива:
```ini
Environment=PATH=/usr/local/bin:/usr/bin:/bin:/home/your-user/.local/bin
```
На Windows путь к `agy.cmd` обычно находится в `%USERPROFILE%\AppData\Local\Programs\Antigravity\bin` или `%USERPROFILE%\.local\bin`.

### 3. Можно ли управлять несколькими компьютерами через одного бота?
**Не рекомендуется использовать один и тот же Telegram Bot Token на двух машинах одновременно.** 
Telegram API Long Polling допускает только одно активное соединение на один токен: если запустить два процесса с одним токеном, они начнут перехватывать сообщения друг у друга («состояние гонки»).

**Правильное решение:**
Создайте у `@BotFather` отдельного бота для каждой машины:
- `@my_laptop_agent_bot` — для ноутбука.
- `@my_workstation_agent_bot` — для основного рабочего ПК.
- `@my_server_agent_bot` — для домашнего сервера или VPS.

### 4. Как скомпилировать бинарник для Windows, находясь на Linux?
Go поддерживает простую кросс-компиляцию из коробки:
```bash
GOOS=windows GOARCH=amd64 go build -o agent-controller.exe .
```

---

## 🧪 Запуск тестов

Проект покрыт автоматическими тестами:
```bash
go test -v ./...
```

---

## 📄 Лицензия

Проект распространяется под свободной лицензией **[MIT](LICENSE)**. Вы можете свободно использовать, модифицировать и распространять его в коммерческих и некоммерческих целях.
