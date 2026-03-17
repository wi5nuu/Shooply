# 🧠 High-Level Design & Decision Log

This document records the critical architectural decisions made during the development of the Shopee Clone Backend.

## ADR 001: Language Choice (Golang)
**Status**: Accepted
**Context**: Need a language that handles high concurrency with minimal memory overhead.
**Decision**: Use Go 1.22+ for its efficient goroutine scheduler and strong standard library.
**Consequences**: Faster execution and easier scaling in containerized environments.

## ADR 002: Service Framework (Fiber v2)
**Status**: Accepted
**Context**: Standard `net/http` is great but requires significant boilerplate for middleware and routing in complex apps.
**Decision**: Use Fiber v2 for its performance (FastHttp based) and Express-like API which speeds up development without sacrificing throughput.

## ADR 003: Database (PostgreSQL 16)
**Status**: Accepted
**Context**: The system handles critical financial and inventory data requiring ACID compliance.
**Decision**: Use PostgreSQL 16 as the primary DB. Leverage specialized features like `JSONB` for event tracking and `tsvector` for full-text search.

## ADR 004: Inventory Consistency (Advisory Locks)
**Status**: Accepted
**Context**: High-concurrency flash sales can cause race conditions in stock updates.
**Decision**: Use **3-layer protection**:
1. Redis Lua (Pre-check)
2. PostgreSQL Application-level Advisory Locks (Serialization without table locks)
3. DB Constraints (Final safety net)

## ADR 005: Distributed Saga for Checkout
**Status**: Accepted
**Context**: A single checkout can involve multiple sellers and inventory across different tables/shards (simulated here by bounded contexts).
**Decision**: Implement an **Orchestration-based Saga** in the `OrderService`.
**Rollback**: If stock reservation fails for any item, a compensating transaction releases all previous reservations in that session.

## ADR 006: Async Event Persistence (Outbox Pattern)
**Status**: Accepted
**Context**: Publishing to RabbitMQ during a DB transaction can cause "dual-write" failures.
**Decision**: Use **async publishing with retry**. (In a strictly " Shopee-scale" production app, we would use a DB outbox table and a CDC tool like Debezium, but for this implementation, we use buffered async publishers).

## ADR 007: Observability (OTel + Prometheus)
**Status**: Accepted
**Context**: Debugging distributed systems requires deep visibility into request flow and system health.
**Decision**: Integrated OpenTelemetry (Jaeger) for tracing and Prometheus for metrics. Gauges are used for buffer monitoring, and Histograms for latency tracking.
