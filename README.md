# AgentManager: Telegram Controller for AI Agents (Antigravity & Gemini)

[![Go](https://img.shields.io/badge/Go-1.22+-00ADD8?style=flat&logo=go)](https://golang.org)
[![Platform](https://img.shields.io/badge/Platform-Linux%20%7C%20Windows%20%7C%20macOS-blue)](https://github.com)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

Легковесный, автономный сервис-демон на Go для прямого управления AI-агентами (**Google Antigravity `agy` CLI**, **Gemini**, **Claude**, **Ollama**) через Telegram. 

Позволяет полноценно кодить, рефакторить, запускать тесты и деплоить проекты прямо из смартфона или десктопного Telegram **без необходимости запускать графический интерфейс Antigravity IDE**.

---

## 🚀 Ключевые возможности

- 💻 **100% Headless**: Работает на чистом сервере, удаленной виртуалке или локальном ПК без открытых окон редактора и без X11/Wayland/Chromium.
- 🪟 **Кроссплатформенность**: Полная нативная поддержка **Linux**, **Windows** (PowerShell/CMD/Task Scheduler) и **macOS**.
- 🔧 **Автономные инструменты (`--dangerously-skip-permissions`)**: Агент самостоятельно читает/пишет файлы в проекте, запускает команды сборки, git, тесты и выкатку.
- 📡 **Реальное информирование о шагах**: Бот стримит события выполнения в реальном времени (например: `🔧 Команда: git status (run_command)`).
- 🧠 **Управление моделями в 1 клик**: Интерактивное меню с инлайн-кнопками для переключения между **Gemini 3.8 Flash**, **Gemini 4 Argon / Pro**, **Claude Sonnet 5.5** и **Ollama**.
- 💬 **Сохранение контекста**: Автоматическое продолжение диалога (`--conversation <id>`) с возможностью начать с чистого листа (`/new`).
- 🔐 **Безопасность**:
  - Исходящий HTTPS Long Polling: не требуются белые IP, открытые порты, домены или webhook-серверы.
  - Автоматическая привязка к первому написавшему владельцу (`ALLOWED_CHAT_ID`) — посторонние не смогут отправлять команды вашему серверу.

---

## 📋 Команды Telegram-бота

| Команда | Описание |
| :--- | :--- |
| `<текст>` или `/prompt <текст>` | Отправить задачу агенту. Ход выполнения и итоговый ответ транслируются в чат. |
| `/new` | Начать новый диалог с чистого листа (сбросить контекст сессии). |
| `/model` или `/models` | Интерактивное меню с **инлайн-кнопками** для выбора модели в 1 клик. |
| `/model <id>` | Переключить модель по имени (например, `/model flash`, `/model pro`, `/model claude`). |
| `/status` | Вывести статус контроллера, ID активной сессии, RAM (RSS) и `git status`. |
| `/diff` | Показать изменения в репозитории (`git diff`), внесенные агентом. |
| `/start` | Проверить готовность контроллера к приему команд. |
| `/stop` или `/kill` | Мгновенно прервать текущую операцию агента. |
| `/reset` | Сброс контекста и подготовка чистого сеанса. |
| `/rollback` | Экстренный откат изменений в рабочей папке (`git restore . && git clean -fd`). |
| `/help` | Справка по всем командам. |

---

## 🛠 Установка и быстрый старт

### 1. Предварительные требования
Убедитесь, что у вас установлен **Google Antigravity CLI (`agy`)**:
* **Linux / macOS**:
  ```bash
  curl -fsSL https://antigravity.google/cli/install.sh | bash
  ```
* **Windows (PowerShell)**:
  ```powershell
  irm https://antigravity.google/cli/install.ps1 | iex
  ```

---

### 2. Клонирование и настройка
```bash
git clone https://github.com/your-username/AgentManager.git
cd AgentManager
```

Скопируйте шаблон переменных окружения:
```bash
cp .env.example .env
```
Отредактируйте `.env`:
```ini
# Токен бота от @BotFather в Telegram
TELEGRAM_BOT_TOKEN="ВАШ_ТОКЕН_БОТА"

# Оставьте пустым при первом запуске — бот автоматически привяжется к вашему Telegram ID!
ALLOWED_CHAT_ID=""

# Абсолютный путь к папке проекта, над которым работает агент
# Linux / macOS:
AGENT_WORKSPACE="/home/username/Projects/MyProject"
# Windows:
# AGENT_WORKSPACE="C:/Users/username/Projects/MyProject"
```

---

### 3. Сборка бинарника

#### На Linux / macOS:
```bash
go build -o agent-controller .
./agent-controller
```

#### На Windows:
```powershell
go build -o agent-controller.exe .
.\agent-controller.exe
```

---

## ⚙️ Настройка автозапуска вместе с системой

### Linux (systemd user unit с linger)
Не требует прав `sudo`, работает автономно при включении ПК:
```bash
# 1. Включить запуск пользовательских сервисов без входа в GUI (один раз)
loginctl enable-linger $USER

# 2. Скопировать юнит в каталог systemd пользователя
mkdir -p ~/.config/systemd/user
cp agent-tg.service ~/.config/systemd/user/agent-tg.service

# 3. Включить и запустить
systemctl --user daemon-reload
systemctl --user enable --now agent-tg.service

# Проверка статуса и просмотр логов
systemctl --user status agent-tg.service
journalctl --user -u agent-tg.service -f
```

### Windows (Автозапуск / Task Scheduler)
Для запуска в фоновом режиме на Windows есть два простых способа:

#### Способ А: Папка «Автозагрузка»
1. Нажмите `Win + R`, введите `shell:startup` и нажмите Enter.
2. Создайте ярлык для `agent-controller.exe` в открывшейся папке.

#### Способ Б: Windows Task Scheduler (Планировщик заданий)
Запустите в PowerShell от имени администратора для старта демона при входе пользователя:
```powershell
$Action = New-ScheduledTaskAction -Execute "C:\Users\username\Projects\AgentManager\agent-controller.exe" -WorkingDirectory "C:\Users\username\Projects\AgentManager"
$Trigger = New-ScheduledTaskTrigger -AtLogOn
Register-ScheduledTask -TaskName "AgentManagerTelegram" -Action $Action -Trigger $Trigger
```

---

## 🧩 Поддерживаемые модели (`/model`)

- ⚡ **`flash`** (по умолчанию): `Gemini 3.8 Flash (Medium)` — быстрая модель с минимальным временем отклика, идеальна для повседневных правок.
- 🧠 **`pro`**: `Gemini 4 Argon High` — максимальный уровень рассуждений для глубокого рефакторинга и проектирования архитектуры.
- 🎭 **`claude`**: `Claude Sonnet 5.5` — альтернативный движок от Anthropic для анализа кода и тестов.
- 🪶 **`flash-lite`**: `Gemini 3.8 Flash Low` — режим минимального потребления квот.
- 🖥 **`ide-pro`**: мост к открытому графическому окну Antigravity IDE (если запущено).
- 🦙 **`local-qwen`**: локальная модель Ollama (`qwen2.5-coder`) для автономной работы без интернета.

---

## 📄 Лицензия

Проект распространяется под открытой лицензией [MIT](LICENSE). Вы можете свободно использовать, модифицировать и внедрять его в свои рабочие процессы.
