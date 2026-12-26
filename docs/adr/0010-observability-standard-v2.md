# 0010. Fleet observability standard v2

Date: 2026-12-25

## Status

Accepted; amends ADR 0005.

## Context

The first release of the standard (ADR 0005) left gaps: Postgres calls, outbox publishes, the MQTT fleet link and
refused MCP calls were invisible, `/readyz` produced spans and log lines, and decode errors quoted robot payloads.

## Decision

1. One HTTP chain for the three servers (`internal/adapters/httpobs`): RequestID, otelchi, request duration,
   in-flight requests, access log, recoverer. `/healthz` and `/readyz` produce no span, metric or log line.
2. Every pgxpool is opened by `outbound/pgtrace.Instrument`: otelpgx spans without query parameters, pool
   statistics, and errors replaced by a value-free description (SQLSTATE only).
3. The relay starts one producer span per published message, a child of the trace stored on the outbox row. A row
   without `traceparent` is published byte-identical.
4. VDA 5050 carries no W3C context and its wire shape does not change. Each applied robot message is a consumer
   span that starts a trace (its database calls and stored `traceparent` belong to it); each command publish is a
   producer span, a child of the unit of work that asked for it. The fleet tick has no span of its own.
5. Every MCP `tools/call` is one span, refused calls included; client-chosen names are bounded.
6. Error text in logs and spans goes through `application/errdesc`, and the VDA 5050 decoder never quotes a value.

## Consequences

Traces continue from a REST request or a robot message into Kafka. Events raised by the tick still start a trace at
the relay. This service consumes no Kafka topic, so there are no Kafka consumer spans.
