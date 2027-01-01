<div align="center">

# LiveShift

> **Live migration with verified consistency.**
> Backend portfolio project focused on the *migration mechanics*, not the domain.

![Go](https://img.shields.io/badge/Go-1.22+-00ADD8?style=for-the-badge&logo=go&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-16-4169E1?style=for-the-badge&logo=postgresql&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?style=for-the-badge&logo=docker&logoColor=white)
![Status](https://img.shields.io/badge/Status-In%20Development-yellow?style=for-the-badge)

<a href="#descripción"><kbd>Descripción</kbd></a>&nbsp;&nbsp;|&nbsp;&nbsp;
<a href="#fases"><kbd>Fases</kbd></a>&nbsp;&nbsp;|&nbsp;&nbsp;
<a href="#alcance"><kbd>Alcance</kbd></a>&nbsp;&nbsp;|&nbsp;&nbsp;
<a href="#stack"><kbd>Stack</kbd></a>&nbsp;&nbsp;|&nbsp;&nbsp;
<a href="#documentación"><kbd>Documentación</kbd></a>

</div>

---

## Descripción

**LiveShift** is about one thing: **migrating a live system from a messy v1 to a clean v2 without losing data, without downtime, and with verified consistency**.

The messaging domain (channels, members, messages, reactions) exists only as a backdrop. The real subject is the migration:

- Dual-write + transactional outbox
- Idempotent event application
- Resumable batch backfill with checkpoints
- Reconciliation (counts + canonical row hashes)
- Gradual, feature-flagged cutover with rollback
- State machine + gates for orchestration

Inspired by real-world migrations (e.g. Discord's Cassandra → ScyllaDB) in technique, not in scale.

### Why v1 is "broken" on purpose

v1 is a codebase with **intentional structural pain** injected to make the migration meaningful:

| Dimension | v1 (intentional pain) | v2 (target) |
|---|---|---|
| Types | `timestamp` without TZ, free `varchar` emoji, `int` IDs | `timestamptz`, enum, UUID |
| Structure | content inside `mensaje`, reactions as loose rows | normalized, split tables |
| Versioning | none | `schema_migrations` |
| Coupling | monolith (API + logic + data in one process) | modular, domain facades |
| Observability | none | OTel / Prometheus / Jaeger (v2) |

v1 code is clean. The pain is in the **model and structure**, not in the code quality.

---

## Fases

| Phase | State | Mechanism | Gate |
|---|---|---|---|
| 0 | `INICIADO` | Preflight: `information_schema` + `schema_migrations` | Schema compatible & verified |
| 1 | `SINCRONIZANDO` | Dual-write + outbox + idempotency | 24h no sync errors, outbox pending = 0 |
| 2 | `COPIANDO` | Batch backfill + checkpoint | 100% transferred, 0 failed batches |
| 3 | `VALIDANDO` | Reconciler (counts + hashes) + shadow reads | 0 divergences |
| 4 | `CORTANDO` | Gradual feature-flag cutover (1%→10%→50%→100%) | 72h stable, rollback tested |
| — | `TERMINADO` | Decommission v1 | — |

State machine: `INICIADO → SINCRONIZANDO → COPIANDO → VALIDANDO → CORTANDO → TERMINADO`

---

## Alcance

**In scope**
- Model migration (types, table splitting, denormalization, renaming)
- Live write continuity (dual-write + outbox + idempotency)
- Historical transfer (resumable, idempotent backfill)
- Consistency & validation (reconciler + shadow reads; gate: 0 divergences)
- Read transition (gradual cutover + safe rollback)
- Orchestration (state machine + gates + visibility)

**Out of scope**
- CDC from scratch (Debezium/WAL)
- 2PC / distributed transactions
- CRDTs / automatic conflict resolution
- Advanced observability & runbooks (v1)
- Engine change, sharding, multi-tenant, UI

---

## Stack

| Layer | Tech |
|---|---|
| Language | Go 1.22+ |
| HTTP | chi |
| DB access | pgx v5 (no ORM) |
| Database | PostgreSQL 16 |
| Logging | slog |
| Testing | testify |
| Infra | Docker Compose, Makefile |
| v2 additions | gRPC/protobuf, OpenTelemetry, Prometheus, Jaeger |

---

## Demo

Run the complete migration demo in one command:

```bash
make demo
# or
 go run ./cmd/demo
```

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--observation` | `2s` | Duration per cutover step (production: 72h) |
| `--cutover-steps` | `1,10,50,100` | Comma-separated traffic percentages |
| `--keep` | `false` | Do not stop Docker Compose after demo |
| `--seed-size` | `100` | Number of test records to seed |

The demo orchestrates all migration phases: preflight → dual-write → backfill → reconciliation → gradual cutover (1%→10%→50%→100%) → TERMINADO. A live view refreshes every second showing phase, traffic percentage, outbox lag, backfill progress, divergences, and gate status.

## Documentación

| Doc | Content |
|---|---|
| [01. Contexto y Alcance](docs/01-contexto-y-alcance.md) | What is migrated and why |
| [02. Diseño y Riesgos](docs/02-diseno-y-riesgos.md) | Domain limits, failure modes, risk prioritization |
| [03. Mecánica y Fases](docs/03-mecanica-y-fases.md) | Phases, gates, state machine |
| [04. Operación y Runbooks](docs/04-operacion-y-runbooks.md) | Rollback, observability, incident handling |
| [ADRs](adr/) | Irreversible design decisions |

---

<div align="center">

**All rights reserved.** Source available for viewing only — no modifications or redistribution.

</div>


</div>
