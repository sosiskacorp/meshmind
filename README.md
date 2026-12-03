# MeshMind

**MeshMind** — кроссплатформенная децентрализованная среда знаний, P2P-обмена файлами и распределённого локального AI-инференса (**Go + React/TypeScript + Ollama**). Работает как в одном Wi-Fi (LAN), так и через интернет/VPN между разными сетями — без облачных подписок и внешних серверов.

---

## Возможности

- **Кроссплатформенный единый бинарник (`//go:embed`, `CGO_ENABLED=0`):**
  - Встроенный фронтенд компилируется внутрь одного исполняемого файла для **Windows**, **Linux** и **macOS (Intel / Apple Silicon)**.
  - Скрипты сборки `scripts/build-all.ps1`, `scripts/build-all.sh` и CI-пайплайн в `.github/workflows/ci.yml`.
- **Работа без общего Wi-Fi (LAN + WAN / VPN):**
  - **LAN:** автообнаружение узлов по UDP (`48291`) и QR-код для смартфона.
  - **WAN / Разные сети:** встроенный запуск **Cloudflare Quick Tunnel** (`trycloudflare.com`, 0 ₽, без регистрации), автоопределение **Tailscale / ZeroTier**, ручной ввод внешнего `HTTPS`-URL и прямое сопряжение удалённых узлов.
- **Живой статус работы и очереди модели (GPU Compute Sharing):**
  - Запросы к локальной **Ollama** сериализуются через FIFO-трекер (`InferenceTracker`): все подключённые участники видят в реальном времени (по WebSocket), **занята ли модель**, **какой пользователь её использует**, время генерации и **очередь**.
  - Удалённые AI-запросы к GPU-узлу защищены сквозным шифрованием **X25519 ECDH + AES-256-GCM**.
- **Гибридный поиск с подсветкой ключевых слов и Граф знаний:**
  - Объединение **BM25** и **TF-IDF / 3-gram Cosine Vector** через **Reciprocal Rank Fusion (RRF)** с выделением найденных слов и морфологических основ прямо в путях и сниппетах.
  - Интерактивный Canvas-граф связей между документами и кодом.
- **4 темы интерфейса:** `Midnight`, `Nord`, `Mocha` и светлая `Daylight`.

---

## Скриншоты

| Граф знаний и инспектор файлов | Поиск с подсветкой и статус модели | Доступ без общего Wi-Fi (WAN / VPN) | Светлая тема Daylight |
| :---: | :---: | :---: | :---: |
| ![Граф](screenshots/graph.png) | ![RAG и статус модели](screenshots/rag_ai.png) | ![WAN и P2P](screenshots/mesh_peers.png) | ![Daylight](screenshots/daylight_theme.png) |

---

## Быстрая сборка и запуск

### Сборка единого бинарника (под текущую ОС)
```bash
cd web && npm ci && npm run build && cd ..
go test ./...
CGO_ENABLED=0 go build -ldflags="-s -w" -o meshmind.exe ./cmd/meshmind
```

### Кросс-компиляция под Windows, Linux и macOS
```powershell
.\scripts\build-all.ps1
```
*(или `./scripts/build-all.sh` на Linux/macOS)*

### Запуск
```bash
./meshmind.exe --port 8765 --vault ./demo-vault
```
Откройте `http://127.0.0.1:8765` (фронтенд уже встроен в бинарник; для разработки можно передать `--web ./web/dist`).

---

## Архитектура

```text
meshmind/
├── cmd/meshmind/main.go          # Точка входа и конфигурация узла
├── internal/
│   ├── ai/
│   │   ├── ollama.go             # Клиент Ollama, RAG с цитированием и E2EE-прокси
│   │   └── tracker.go            # FIFO-трекер занятости модели и очереди пользователей
│   ├── crypto/e2ee.go            # X25519 ECDH + AES-256-GCM
│   ├── discovery/lan.go          # UDP LAN-маяки и сопряжение LAN/WAN-пиров
│   ├── indexer/indexer.go        # Файловый watcher и чанкование документов
│   ├── search/hybrid.go          # BM25 + Vector RRF + граф знаний
│   ├── server/server.go          # REST API, WebSocket-хаб, QR-генератор и embedded UI
│   ├── sync/files.go             # Потоковое хранилище файлов с SHA-256
│   └── tunnel/tunnel.go          # Cloudflare Quick Tunnel и автодетект Tailscale/ZeroTier
├── web/
│   ├── embed.go                  # //go:embed all:dist
│   └── src/                      # React + TypeScript + Vite (4 темы, подсветка, статусы)
├── scripts/                      # Кроссплатформенные скрипты сборки
└── .github/workflows/ci.yml      # Автотесты и сборка Windows/Linux/macOS
```
