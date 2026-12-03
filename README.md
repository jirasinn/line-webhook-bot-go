# line-webhook-bot-go

[![CI](https://github.com/jirasinn/line-webhook-bot-go/actions/workflows/ci.yml/badge.svg)](https://github.com/jirasinn/line-webhook-bot-go/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/Go-1.25-00ADD8?logo=go&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-Distroless-2496ED?logo=docker&logoColor=white)

A production-minded **LINE Messaging API webhook server in Go** demonstrating Clean Architecture, raw-body HMAC-SHA256 signature verification, non-blocking event handling, idempotent webhook deduplication with Redis, pluggable storage (in-memory or MongoDB), and rich Flex Message replies.

---

## System Architecture

```mermaid
flowchart LR
    LINE["LINE Platform"] -->|POST /webhook + X-Line-Signature| WH["Webhook Handler<br/>1 MiB Cap · Raw-Body HMAC-SHA256"]
    WH -->|Immediate 200 OK| LINE
    WH -->|Async Goroutine + Panic Recovery| BOT["Bot Service<br/>(Pure Domain Logic)"]
    BOT -->|Dedupe by webhookEventId| DEDUPE["Deduper Interface<br/>(Redis / In-Memory)"]
    BOT -->|Persist Message| STORE["Store Interface<br/>(MongoDB / In-Memory)"]
    BOT -->|Text or Flex Card| REPLY["LINE Reply Client<br/>(Bearer Auth, Token-Safe Errors)"]
    REPLY -->|POST /v2/bot/message/reply| LINE
```

### Key Engineering Decisions

| Concern | Implementation | Why |
| :--- | :--- | :--- |
| **Webhook Security** | Raw body read (1 MiB cap) → HMAC-SHA256 + `hmac.Equal` **before** JSON decoding | Re-marshaling JSON alters bytes and breaks signatures; constant-time comparison prevents timing side-channels |
| **Fast Ack & Resilience** | Return HTTP `200 OK` immediately after validation; process events asynchronously with `defer recover()` | Prevents LINE webhook timeouts and isolates panics from crashing the HTTP server |
| **At-Least-Once Idempotency** | Deduplicate on `webhookEventId` (`Deduper` interface backed by Redis `SET NX EX` or in-memory TTL store) | Safely absorbs LINE redeliveries without sending duplicate replies |
| **Fail-Closed Push Isolation** | Separate HTTP servers: public `PORT` (`:8080`) serves **only** `/webhook` & `/healthz`; internal `NOTIFY_PORT` (`:8081`) serves `/api/notify` and **refuses to start (503 fail-closed)** unless `NOTIFY_API_KEY` is configured | Exposing `:8080` through a Cloudflare Tunnel or reverse proxy can never leak proactive push endpoints to the public internet |
| **Why Go for This Microservice** | Single static binary (~10 MB Distroless image), sub-millisecond HMAC validation, native goroutine concurrency + `WaitGroup` graceful drain | Decouples high-concurrency webhook edge traffic & LINE credentials cleanly from the NestJS quant engine |
| **Clean Architecture & Testability** | `internal/bot` depends only on small interfaces (`Replier`, `Deduper`, `Store`, `GoldController`) | Core business logic runs fast unit tests with zero network/DB dependencies; adapters swap cleanly via env vars |
| **Minimal Container Footprint** | Multi-stage Dockerfile (`golang:1.25` → `gcr.io/distroless/static-debian12:nonroot`) | Non-root runtime with minimal attack surface |

---

## Project Structure

```text
cmd/server/main.go            Wiring, env config, graceful shutdown
internal/
├── line/
│   ├── signature.go          HMAC-SHA256 signing & constant-time verification
│   ├── types.go              LINE webhook event & reply payload models
│   ├── client.go             LINE Reply API HTTP client (redacts tokens on error)
│   └── flex.go               Flex Message card builder (rune-safe altText truncation)
├── bot/
│   ├── bot.go                Domain orchestration (text/Flex routing, deduplication)
│   └── memory.go             In-memory Deduper & Store (zero-dependency default)
├── storage/
│   ├── mongo.go              MongoDB message store adapter (enabled via MONGO_URI)
│   └── redis.go              Redis atomic SET NX EX deduper (enabled via REDIS_ADDR)
└── webhook/
    └── handler.go            HTTP handler (method, size cap, signature, async dispatch)
```

---

## Quick Start

### 1. Run Unit Tests Locally (Zero Dependencies)

```bash
go test -v ./...
```

### 2. Run Full Integration Tests (`-race` + Real MongoDB & Redis)

```bash
docker compose --profile test run --rm test
```

*(GitHub Actions CI also runs `go vet ./...` and `go test -race -count=1 ./...` against real `mongo:7` and `redis:7-alpine` service containers on every push.)*

### 3. Run Locally with Docker Compose

```bash
cp .env.example .env
# Fill in LINE_CHANNEL_SECRET and LINE_CHANNEL_ACCESS_TOKEN in .env
docker compose up --build
```

### Configuration (`.env.example`)

| Variable | Required | Default | Description |
| :--- | :---: | :--- | :--- |
| `LINE_CHANNEL_SECRET` | Yes | — | Channel Secret from LINE Developers Console (used for HMAC-SHA256 verification) |
| `LINE_CHANNEL_ACCESS_TOKEN` | Yes | — | Long-lived Channel Access Token for Reply API |
| `PORT` | No | `8080` | Public HTTP port serving `/webhook` and `/healthz` ONLY |
| `NOTIFY_PORT` | No | `8081` | Internal-only HTTP port serving `POST /api/notify` (started only when `NOTIFY_API_KEY` is set) |
| `MONGO_URI` | No | *(in-memory)* | Enables MongoDB persistence when set |
| `REDIS_ADDR` | No | *(in-memory)* | Enables Redis atomic deduplication when set |
| `LINE_DEFAULT_USER_ID` | No | — | Default LINE `userId` (`U...`) for proactive `/api/notify` pushes & owner-only Gold bot commands |
| `NOTIFY_API_KEY` | For push | *(disabled)* | **Fail-closed:** required in `X-Notify-Key` header for `POST /api/notify`; endpoint stays disabled (`503`) if empty |
| `GOLD_API_BASE_URL` | No | — | Enables 2-way LINE commands (`พอร์ต`, `หยุดบอท`, `เปิดบอท`) against [`gold-quant-terminal`](https://github.com/jirasinn/gold-quant-terminal) |
| `GOLD_API_KEY` | No | — | Optional `X-API-Key` sent to `gold-quant-terminal` when its `API_KEY` guard is enabled |

---

## Behavior Summary

- Sends `POST /webhook` with valid `X-Line-Signature` → returns `200 OK` immediately.
- User sends `พอร์ต` / `status` → queries `gold-quant-terminal` and replies with a live **Portfolio & R1 Flex Card** (restricted to `LINE_DEFAULT_USER_ID` when set).
- User sends `หยุดบอท` / `pause` or `เปิดบอท` / `resume` → toggles automated trading on `gold-quant-terminal` and replies with a confirmation Flex Card.
- User sends `help` / `คำสั่ง` → replies with the command menu Flex Card.
- User sends `card`, `flex`, or `การ์ด` → replies with a demo **LINE Flex Message card**.
- User sends `myid` or `ไอดี` → replies with their exact LINE `userId` (`U...`) for Push API setup.
- Upstream service calls `POST /api/notify` → pushes a color-coded **LINE Flex Alert Card** via `POST /v2/bot/message/push`.
- Invalid/missing/tampered signature → `401 Unauthorized` (event ignored).
- Payload > 1 MiB → `413 Payload Too Large`; non-POST → `405 Method Not Allowed`.
- Duplicate `webhookEventId` redelivery → acknowledged cleanly without replying twice.

---

## สรุปภาษาไทย (Thai Quick Overview)

โปรเจกต์ตัวอย่าง **LINE Webhook Server เขียนด้วยภาษา Go** ออกแบบตามแนวคิด Clean Architecture สำหรับรับข้อความจาก LINE Messaging API อย่างปลอดภัย:

1. **ตรวจลายเซ็นจาก Raw Body (`HMAC-SHA256` + `hmac.Equal`)** ก่อนแปลง JSON พร้อมจำกัดขนาด body ไม่เกิน 1 MiB
2. **ตอบ `200 OK` ทันที** แล้วประมวลผลใน goroutine แยกพร้อม `recover()` กันเซิร์ฟเวอร์ล่ม
3. **กันประมวลผลซ้ำ (Idempotency)** ด้วย `webhookEventId` รองรับทั้งแบบ **in-memory** (รันได้ทันทีไม่ต้องตั้ง DB) และ **MongoDB + Redis** ผ่าน environment variables
4. **ทดสอบอัตโนมัติครบ** ทั้ง unit test (mock LINE server) และ integration test (`-race` กับ MongoDB/Redis จริงบน Docker Compose และ GitHub Actions CI)
