---
status: accepted
---

# Publish availability changes as Device Facts

Effective Entity availability changes are recorded in Devices tables and now
also become Device Facts. An Adapter health restart moves Entities from
available to unavailable and back; each effective change must reach the same
consumers that already receive Observation and Entity Event Facts, without those
consumers reading Devices tables.

**Considered options:**

- **Automations polls the Devices availability tables:** rejected. Automations
  would read data owned by Devices, break ADR 0021's ownership rule, and need a
  second delivery and recovery policy beside the existing Device Fact consumer.
- **A second availability-only stream and consumer:** rejected. It would
  duplicate stream provisioning, durable consumer recovery and wire validation
  for one family that shares the Device Fact envelope.
- **Queue a Fact for every health snapshot or revision:** rejected. A snapshot
  can repeat the same effective status many times. Devices queues a Fact only
  when the effective status changes.
- **A new availability contract outside Device Facts:** rejected. The published
  `urn:hearth:schema:availability-fact:v1` contract is hard to withdraw once
  consumers depend on it, so consumers can rely on the contract remaining stable.

The Fact uses the existing Device Fact envelope and a new `availability` family.
Its data carries `entity_id`, `status`, optional `previous_status`, `source`,
optional `reason_code`, `receive_order` and `observed_at`. The subject is
`hearth.v1.core.fact.entity.<entity_id>.availability.<status>`, and
`causation_id` is `hlt_<receive_order>`, naming the retained health transition
that committed the change. Devices queues it in the transaction that writes the
effective change.

A reason-code-only or source-only change still records its
effective-availability transition, but queues no Fact: holds compare status, and
admission reads the reason code from current effective availability at expiry, so
a reason-code-only change carries no value.

**Measured burst:** one Adapter health restart for three Entities queues two
Facts per Entity, one on health-down and one on health-up. When the Adapter also
re-reports Entity availability after reconnecting, it queues a third per Entity.
A duplicate projection of the same snapshot, and a reason-code-only or
source-only change, queue none.

**Volume:** a Device Fact costs the relay one publication and one outbox delete.
In the agent-evaluation household of 147 Entities, one three-second trial queued
450 Availability Facts against 145 Observation Facts. 138 Entities reported
`unknown`, then `unknown` with a different reason code, then `available`; the
first and third steps are status changes and the middle one is reason-code-only. At
about 3 ms per delete, that volume moved the trial from 1.9 s to 3.7 s, and 26
parallel validation trials missed the harness's 20 s stop deadline. Status-only
queuing removes the reason-code-only middle Fact.

**Consequences:** the automation Device Fact consumer receives availability
Facts beside Observation and Entity Event Facts and must not terminate a family
it does not decode. Availability Facts never change State and never match
Observation or Entity Event Triggers. Storage adds an outbox family check and an
availability row per effective change, not one per heartbeat. Consumers still
tolerate duplicate and evicted Facts. The published schema is additive to the
v1 contract; an older binary cannot interpret the new family.
