# ADR 0003. Optional cloud management

## Status

Accepted

## Context

Some customers want remote administration, while others run disconnected or restrict external access.

## Decision

Keep Ploos Cloud management disabled until an operator explicitly enrolls the appliance. Define scoped, revocable management permissions and auditable actions. Keep application access, local administration and recovery independent of enrollment and connectivity.

## Consequences

The appliance must continue operating when remote connectivity is lost or enrollment is revoked. Future integration work must define the connection, data scope, auditing and credential lifecycle before enabling remote management.
