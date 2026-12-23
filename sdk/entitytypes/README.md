# Entity-type contracts

State and support JSON Schemas define the built-in data shapes. The behavioral
manifest defines operations, bounds relative to support, and Command satisfaction.
State fields are derived from the schemas, not a manifest allowlist.

## Behavior manifests

Each type's `entitytype.json` manifest uses its State, support, and operation
parameter JSON Schemas plus `examples.json`. Concrete Entity-type and generated
SDK directories contain no handwritten Go. Run `mise run --skip-deps generate`
to regenerate bindings, codecs, behavior, typed SDK facades, conformance tests,
and the aggregate catalog. Run `mise run validate` and review the generated diff
before committing.

Each operation declares `parameters_schema`, a positive integer `deadline_ms`,
`outcome` (`observed` or `dispatched`), and `satisfied_when`. Observed
operations require a nonempty rule array; dispatched operations require `[]`
and generate no matcher. `stateless: true` omits Observation constructors.
`event_source: true` additionally requires `stateless: true` and no operations.

Rules are conjunctive and evaluated in declaration order. A rule has `op`,
`left`, optional `right`, and the operator-specific `tolerance` or `modulus`.
Paths are RFC 6901 JSON Pointers; the empty path selects the root. References
select required scalar fields except for optional-leaf operators and the
required string-array right operand of membership rules. Objects and optional
intermediate segments are rejected.

| Operator | Operands and meaning |
| --- | --- |
| `eq` | Same scalar kind; equality |
| `gte`, `lte` | Same numeric kind; ordered comparison |
| `multiple_of` | Integers; left is a multiple of right |
| `is_true` | Boolean left only |
| `near` | Integers and `tolerance >= 0`; `abs(left-right) <= tolerance` |
| `circular_near` | Integers, positive `modulus`, and `0 <= tolerance < modulus/2`; shortest circular distance |
| `in` | String left and unique string-array right, which may be empty; membership |
| `in_if_present` | Optional string leaf left and possibly empty unique string-array right; absent passes; item string-length bounds must match the left leaf |
| `eq_optional` | Both absent, or both present and equal |
| `gte_if_present`, `lte_if_present` | Optional numeric leaf left and required numeric right; absent passes |

Both distance operators require operand schemas with explicit nonnegative
integer minimum and maximum bounds. For `circular_near`, operand maxima must
also be below the modulus.

State validation can reference `state` and `support`; support validation only
`support`; parameter validation `parameters`, `support`, and `operation_support`.
`satisfied_when` can reference only `parameters` and `state`. Active Commands
therefore keep their satisfaction rules when re-registration narrows support.

State equality is generated schema-structural equality. `type: number` binds to
Go `float64`; integers through 2^53 are exact, overflow fails decoding, and
underflow may round to zero.

### Validation packages

`validation_package` names a sibling package under `entitytypes/` for relations
that rules and annotations cannot express, such as unique keys inside an array
or values checked against per-item support. The package exports
`ValidateSupport(support any) error` and `ValidateState(support, state any) error`.
They take `any` because the generated package imports them, and they decode the
value as JSON. Generated `ValidateSupport` and `ValidateState` call them after
the generated rules, so the SDK, Core registration, and Core ingestion reject the
same values. The named directory must exist and must not be an Entity type. A
type with a validation package needs `invalid_supports` examples. Use rules and
annotations wherever they can express a check.

An object schema with no properties and a scalar `additionalProperties` schema
binds to `map[string]T`, so State can key values by data, such as the series
keys of a daily outlook. Every other object must set `additionalProperties` to
`false`.

## Binary sensor State

`hearth.binarysensor/v1` reports a JSON boolean. Its root State annotation
`{"hearth":{"binary_kind":{"root":"support","path":"/state/binary_kind"}}}`
points to an optional string in support. Both `state` and `operations` are
required, and `operations` stays empty.

The [binarykind catalog](binarykind/binarykind.go) accepts exactly two values:

| `state.binary_kind` | State `true` | State `false` |
| --- | --- | --- |
| `contact` | Open | Closed |
| `vibration` | Vibrating | Still |

For a generic reading, leave `StateSupport.BinaryKind` nil to send
`{"state":{},"operations":{}}`. Explicit `null`, empty strings, and unknown
kinds are invalid (`RegistrationInvalidDescriptor`).

An Entity can stay generic or acquire a kind once without changing its ID or
retained State. Every later registration must repeat that kind. If the adapter
changes it to another valid kind or omits it, Core rejects the entire batch,
including unrelated edits (`RegistrationImmutableInterpretationChange`).

## Numeric State annotations

Numeric scalar schemas may carry one `hearth` object:

```json
{"type":"integer","minimum":0,"maximum":100,"hearth":{"unit":"%","quantity_kind":"brightness"}}
```

`unit` is a nonempty fixed unit code or a closed support reference
`{"root":"support","path":"/state/unit"}`. Omission means dimensionless `1`.
Referenced units must be nonempty strings. An absent optional unit resolves to
`1`; an empty or wrongly typed value is invalid. Dynamic device codes may be
opaque labels. Fixed kind/unit pairs are validated against the Go-owned
`quantitykind` vocabulary, not a UCUM runtime engine.

`range` declares a meaningful presentation extent in the field's canonical unit:

```json
{"type":"integer","hearth":{"unit":"%","range":{"minimum":0,"maximum":100}}}
```

Each bound is a number or a support reference, such as
`{"root":"support","path":"/state/maximum"}`. Referenced bounds must be
required numeric properties. Literal minimum must be below literal maximum;
support bounds are checked when a Range view is saved or presented. They are
presentation facts, not an additional State-admission constraint, and changes
to them are not frozen like unit interpretation. No range is inferred from
general JSON Schema validation limits.

Brightness State and set values are canonical integer percentages from 0 through
100. Support is `{"state":{},"operations":{"set":{}}}`; every integer request
in range is admissible. Adapters round to the nearest native target and report
the actual normalized observed State. Core accepts a linked observation within
one percentage point of the request, including at the endpoints.

Dynamic unit references become immutable for an Entity at first registration,
including optional-unit presence.

`quantity_kind` declares the quantity meaning as a fixed vocabulary name or a
support reference. `quantitykind` owns the accepted kind/unit pairs. Generic numeric
sensors and settings optionally declare `state.quantity_kind`; unknown generic
measurements may omit it. An absent kind may become known on re-registration,
but a known kind cannot subsequently be changed or omitted. This does not alter
the stricter existing unit-presence rule or migrate stored unit strings. A fixed
kind requires a fixed unit; references to a dynamic unit are not supported in
that combination. A support path cannot serve as both a kind and a unit.

`state-field-annotations.schema.json` defines the closed annotation shape. The
generator additionally checks numeric context, reference types and requiredness.
This is not a new general State schema dialect.

## Scales

`scale` points a numeric field at an optional support object that names the
reading's bands, so a reading can be shown as words such as *Very high* or
*Unhealthy for sensitive groups* rather than a bare number:

```json
{"type":"number","hearth":{"unit":{"root":"support","path":"/state/unit"},"range":{"minimum":{"root":"support","path":"/state/minimum"},"maximum":{"root":"support","path":"/state/maximum"}},"scale":{"root":"support","path":"/state/scale"}}}
```

The reference must target an optional support object, and the field must also
declare a `range`. `numericsensor/v1` is the only type that declares one. Its
support's `state.scale` is either a standard Hearth maintains or bands written
out in the canonical unit:

```json
{"standard": "us_aqi"}
{"kind": "category", "bands": [
  {"from": 1, "words": "Low", "concern": "normal"},
  {"from": 2, "words": "Moderate", "concern": "elevated"}
]}
```

| Standard | Unit | Bands |
| --- | --- | --- |
| `us_aqi` | `index` | EPA AQI categories, Good to Hazardous |
| `epa_pm25_2024` | `µg/m³` | EPA's 2024 24-hour PM2.5 breakpoints, Good to Hazardous |
| `who_uv` | `index` | WHO UV Index categories, Low to Extreme |

A band starts at `from` and runs until the next band starts; values below the
first band belong to it, and the last band is open-ended. A `category` band is
one whole level. `concern` is `neutral` (no better or worse, such as soil
moisture), `normal`, `elevated`, or `high`; Hearth chooses how each looks.

The adapter chooses the scale, because quantity kinds such as
`air_quality_index` and `particulate_matter` do not say which standard applies.
Generated `ValidateSupport` calls `quantityscale.ValidateSupport`, so the SDK
and Core registration reject the same scales: an unknown standard, a standard on
another unit, bands that do not strictly increase, fractional category levels,
and written-out bands that start outside the declared range. A scale is a
presentation fact like `range`: it can change on re-registration.

## Supported field derivation

The generator walks concrete scalar roots and named object `properties`, emitting
number/integer, boolean and string fields. Containers and arrays are not fields;
annotated array paths are rejected. Root uses pointer `""`. Named tokens match
`^[a-z][a-z0-9_]*$`, with a maximum pointer length of 64. Stateless types emit no
fields. String enums are copied when declared; support-defined choices are not
invented as static enums.

Presence follows required ancestors. Root is always present within an existing
State. Union properties, as in numericsetting, are declared once at the parent;
`oneOf` may restrict requiredness, exclude properties with `not.required`, and
restrict a string discriminator with `const`. Branch-local field definitions,
references and other semantic compositions are rejected rather than guessed.
Conditional fields are `sometimes`, separate from an Entity never having State.

The same model generates the Go lookup and
`contracts/state-fields/v1/state-fields.json`, including numeric unit
descriptors and deduplicated immutable interpretation references. Generated
lookups return safe copies. Generation checks missing, stale and orphaned owned
outputs. Fixed units belong only to State annotations, never duplicate support
properties. No legacy support decoder or migration is provided.
