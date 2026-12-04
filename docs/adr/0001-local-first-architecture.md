# ADR 0001. Local-first architecture

## Status

Accepted

## Context

Small organizations need applications to remain usable through internet outages and to retain control of their data.

## Decision

Run core appliance functions and module data on customer-controlled infrastructure. Require offline startup, local authentication, administration, backup and recovery. Make application data exportable and keep external data transfers subject to operator configuration.

## Consequences

The appliance needs local trust, update staging and recovery workflows. Operators need sufficient storage for persistent data and recovery artifacts. Offline tests are part of platform and module acceptance.
