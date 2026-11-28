# KLI-Petri Pretrain JSONL v1

## Transport and envelope

One experiment has one journal and one writer at a time. Append UTF-8 JSON
objects, one per line. Finish each record with LF (CRLF also works). Flush
complete records according to the writer's own latency requirements. Do not
replace or truncate a journal while Petri is following it. Petri is a passive
reader; this format requires no PyTorch runtime, IPC, acknowledgement or
fixed sampling frequency.

```jsonl
{"type":"start","version":1,"run_id":"example","started_at":"2026-11-28T00:46:00Z","mode":"pretrain","t":0}
{"type":"overview","t":0,"data":{"name":"Synthetic example","layers":2,"synthetic":true}}
{"type":"technical","t":1000,"data":{"gpu_compute_pct":95,"gpu_temp_c":71,"status":"SYNTHETIC"}}
{"type":"asciiloscope","t":1010,"step":120,"data":{"training_loss":2.35,"synthetic":true}}
{"type":"technical","t":1100,"data":{"gpu_compute_pct":0}}
{"type":"technical","t":1300,"data":{"gpu_temp_c":null}}
{"type":"asciiloscope","t":1040,"step":120,"data":{"gradient_norm":0.83}}
{"type":"end","t":1400,"step":120,"status":"stopped"}
{"type":"resume","t":1400,"step":120}
{"type":"asciiloscope","t":1500,"step":121,"data":{"training_loss":"NaN"}}
{"type":"end","t":1600,"step":121,"status":"completed"}
```

The five thematic types share these fields. Service records use the separate
shapes below. No field in the envelope accepts null.

| Field | JSON type | Required | Meaning |
| --- | --- | --- | --- |
| `type` | string | yes | `overview`, `asciiloscope`, `technical`, `petri` or `text_wall`. |
| `t` | integer ≥ 0 | yes | Milliseconds of active experiment time since start, at measurement rather than write or read time. |
| `step` | integer ≥ 0 | for `asciiloscope`, `petri`, `text_wall`; optional otherwise | Training step. Several measurements of one step may have different times. Put it in the envelope only; a copy under `data` is ignored. |
| `data` | object | yes | The thematic payload. An empty patch is allowed for partial types. |

## Lifecycle and versioning

Service fields in each row are required, nonnull and at envelope level. They
use no `data` object.

| `type` | Fields |
| --- | --- |
| `start` | `version` integer `1`; `run_id` nonblank string identifying the experiment; `started_at` UTC RFC 3339 string; `mode` string `pretrain`; `t` integer `0`. |
| `end` | `t` integer active milliseconds and `step` integer training step, both ≥ 0; `status` string `completed` (success), `stopped` (orderly stop), or `failed` (error). |
| `resume` | `t` integer active milliseconds and `step` integer training step, both ≥ 0. Identity comes from the original `start`. |

Write exactly one `start` before thematic records. EOF, a paused writer
and a temporary lack of data leave the lifecycle unchanged. `end` records
a stop and does not close the reader. A second stop requires a resume. A
measurement received after `end` and before `resume` is accepted only
if neither its time nor its step exceeds that stop.

`resume` may follow a stop or an interruption without `end`. Resume from
a compatible checkpoint in the same journal, preserving its identity and
history. Exclude downtime from active time. Use time and step at least as
large as their respective maxima among accepted records. The same maxima
apply to `end`. If the checkpoint rolls back a step, create a new run and
journal. Petri does not validate checkpoints. The exporter may omit resume
support in pre-alpha and start a new journal instead.

Adding optional fields or record types is compatible. An incompatible field
structure, meaning or unit requires a new version. Readers ignore unknown
types and fields; unsupported versions and currently unsupported modes stop
reading with an explicit diagnostic. V1 is JSONL. A transitional reader
accepts legacy unversioned JSONL or a single legacy JSON object with the type
name as the payload key and `step` inside that payload where applicable.
Keep the two formats in separate journals. Legacy memory values are read
as stored. This adapter is for migration, not an exporter target.

## Presence, chronology and numbers

In `overview`, `asciiloscope` and `technical`, omitted fields preserve
existing state, null clears a field, and zero is a measurement. Repeated
values are separate measurements. A field is current if its measurement time
is the newest for that field; at equal `t`, the last valid line wins.
Different fields in a late record can still update if each is current by
its own clock. Histories retain actual observations (not copies of retained
values), ordered by measurement time with file order breaking ties. Null
does not add a numeric sample. Late points may enter retained history or
fall outside its bound. ASCIIloscope graphs use training step on the
horizontal axis.

`petri` and `text_wall` are atomic records. Missing or null optional
fields mean absent from that snapshot or generation. Petri compares
snapshots by `t`, with the last line winning ties. Older snapshots never
move the camera. Text Wall retains recent generations by step and by time
within a step; its Overview samples fixed-prompt generations by step range.

The tables use **number** for a JSON numeric measurement. In a measured
number field or matrix cell, exactly `"NaN"`, `"+Inf"` and `"-Inf"`
are accepted as mathematical states. These strings are also accepted by the
three ASCIIloscope counters; finite counter values are integers. Timestamps,
steps, dimensions, indices, model counts and integer generation settings
still require integers. Null is unavailable and has no numeric value.
Matrix rows and cells cannot be null. Other strings are not numeric input.
Finite numbers are kept as decoded, within the receiver's binary64 or
signed 64 bit integer representation. Nonfinite values are kept separate
from null and are excluded from numeric scales, peaks and statistics. A
matrix bin containing a nonfinite cell is marked `?`.

In the following tables, fields are **optional and nullable** unless marked
required. For partial payloads the presence rules above apply. For snapshots,
an omitted optional field may suppress its corresponding display. Units
and ranges apply to finite values.

The display remembers synthetic provenance for the session. Once a
subsystem accepts synthetic data, its tab stays marked `SYNTHETIC DATA`
because retained history may still contain those samples. Overview is
marked if any contributing subsystem or the passport supplied synthetic
data. Clearing or replacing a payload field still updates the field as
usual. Use a new journal for a real experiment.

## `overview` — experiment passport

Send an initial passport after start with a nonblank `name`. Later
patches may supply only changed fields. Counts describe the model, not the
training process.

| Field | Type | Meaning |
| --- | --- | --- |
| `name` | string | Project, experiment or model display name; nonblank when supplied as a string. |
| `parameters` | integer > 0 | Number of parameters in the model. |
| `architecture` | string | Human-readable architecture name or description. |
| `layers` | integer > 0 | Model layer count. |
| `dataset` | string | Dataset name or label. |
| `hardware` | string | Hardware description. |
| `weight_format` | string | Stored weight format. |
| `compute_precision` | string | Compute precision description. |
| `quantization` | string | Quantization method or configuration. |
| `optimizer` | string | Optimizer description. |
| `stage` | string | Training stage label, which may change. |
| `synthetic` | boolean | `true` marks artificial data. Null clears the flag. |

## `asciiloscope` — training metrics

| Field | Type, unit | Meaning |
| --- | --- | --- |
| `training_loss` | number, loss units | Training objective value. Reduction, accumulation window and loss variant come from the experiment. |
| `validation_loss` | number, loss units | Objective on validation data, associated with the checkpoint's step and timed when measured. |
| `perplexity` | number ≥ 1, dimensionless | Perplexity of the model on the source's stated evaluation basis. For mean token NLL in nats, use its exponential. |
| `gradient_norm` | number ≥ 0, L2 norm | Global L2 norm across parameter gradients participating in optimization, after mixed-precision unscale and before clipping. These are parameter gradients, distinct from the activation derivatives in Petri. |
| `gradient_clip_threshold` | number ≥ 0, L2 norm | Configured cutoff for the norm above, when applicable. |
| `prediction_entropy` | number ≥ 0, source entropy units | Entropy of the model output distribution. The original field does not define a log base or token aggregation. Prefer nats for new exporters, and keep the basis consistent. |
| `token_accuracy` | number in [0,1], fraction | Fraction of correctly predicted tokens on the source's evaluated token set. The UI multiplies by 100. |
| `learning_rate` | number | Current optimizer learning rate. For multiple groups the exporter must choose a consistent representative; no prescribed reduction. |
| `tokens_per_second` | number ≥ 0, tokens/s | Training throughput over the source's sampling interval. |
| `step_time_ms` | number ≥ 0, ms | Duration of the reported training step. |
| `total_steps` | integer ≥ 0, steps | Planned total training steps. Positive values provide a progress denominator. |
| `processed_tokens` | integer ≥ 0, tokens | Cumulative processed token count. |
| `target_tokens` | integer ≥ 0, tokens | Planned token count; a usable progress target is positive. |
| `synthetic` | boolean | `true` marks synthetic observations. |

The receiver does not infer loss reduction, evaluation population,
distributed aggregation or measurement windows from these fields.
`update_weight_ratio` is retired and ignored.

## `technical` — hardware observations

One observed GPU and its host. Maintain consistent device, process and unit
conventions throughout the run. Percent fields express 0–100 except
`token_accuracy` in ASCIIloscope. In v1, GB means exactly 10⁹ bytes, and
MB/s means 10⁶ bytes/s. Memory usage, clock frequencies, power, GPU and
system energy, PCIe rates and fan RPM are nonnegative. The three memory
capacity fields must be positive. Temperatures in Celsius may be
negative. The legacy `energy_wh` has no receiver range check because its
scope is unspecified. These checks apply to finite v1 readings. Power
and energy are measured or estimated by the exporter.

| Field | Type, unit | Meaning |
| --- | --- | --- |
| `gpu_compute_pct` | number, % | Compute utilization of the observed GPU. |
| `memory_controller_pct` | number, % | Utilization reported for the GPU memory controller, separate from memory occupancy. |
| `vram_used_gb` | number, GB | System-wide physical VRAM in use on the observed GPU. |
| `vram_total_gb` | number, GB | Physical VRAM capacity of that GPU. |
| `core_clock_mhz` | number, MHz | GPU core clock. |
| `memory_clock_mhz` | number, MHz | GPU memory clock; keep the source's clock convention consistent. |
| `power_w` | number, W | GPU power as measured by the source, with GPU scope. |
| `power_limit_w` | number, W | Configured GPU power limit. |
| `cpu_pct` | number, % | Host-wide CPU utilization, normalized to total logical CPU capacity. |
| `cpu_cores_pct` | array of numbers, % | Utilization per logical CPU in stable index order. A present array replaces the vector. |
| `ram_used_gb` | number, GB | Host physical RAM in use. |
| `ram_total_gb` | number, GB | Host physical RAM capacity. |
| `training_cpu_pct` | number, % | Training process CPU usage. Same denominator as `cpu_pct` when comparable. |
| `training_ram_gb` | number, GB | Training process physical RAM usage, with a consistent accounting method. |
| `training_vram_gb` | number, GB | Training process physical VRAM usage on the observed GPU. PyTorch Allocated Memory alone does not establish full process usage. |
| `training_cpu_comparable` | boolean | Confirms that the CPU process measurement is included in the total and uses the same scope, denominator and interval. |
| `training_ram_comparable` | boolean | Confirms compatible physical RAM accounting for the two same-packet measurements. |
| `training_vram_comparable` | boolean | Confirms compatible physical VRAM accounting, with the same GPU and scope. |
| `shared_gpu_used_gb` | number, GB | Shared GPU memory in use, distinct from physical VRAM. |
| `shared_gpu_total_gb` | number, GB | Available shared GPU memory capacity on the same basis. |
| `cpu_clock_mhz` | number, MHz | Host CPU clock reported by the source. Per-core reduction is unspecified. |
| `cpu_power_w` | number, W | CPU power; source-specific package or CPU accounting, separate from GPU and whole-system energy. |
| `pcie_rx_mb_s` | number, MB/s | PCIe traffic received by the GPU. |
| `pcie_tx_mb_s` | number, MB/s | PCIe traffic transmitted by the GPU. |
| `gpu_energy_wh` | number, Wh | Cumulative energy of the observed GPU during the experiment. |
| `system_energy_wh` | number, Wh | Cumulative energy of the whole system during the experiment. |
| `energy_wh` | number, Wh | Legacy reading whose scope is undefined; displayed separately. Use an explicit scoped field for new exports. |
| `gpu_temp_c` | number, °C | GPU core temperature. Flat sensor key (`GPU`, `core`). |
| `hotspot_c` | number, °C | GPU hot spot temperature. Flat key (`GPU`, `hotspot`). |
| `vram_temp_c` | number, °C | GPU memory temperature. Flat key (`GPU`, `vram`). |
| `cpu_temp_c` | number, °C | Host CPU package temperature. Flat key (`CPU`, `package`). |
| `fan_rpm`, `fan_pct` | number, RPM or % | Actual speed of GPU fan 1. Flat key (`GPU`, `fan1`). |
| `fan2_rpm`, `fan2_pct` | number, RPM or % | Actual speed of GPU fan 2. Flat key (`GPU`, `fan2`). |
| `fans` | array of sensor patches | See fan fields below. |
| `temperatures` | array of sensor patches | See temperature fields below. |
| `status` | string | Display label supplied by the source. Use exact `SYNTHETIC` for synthetic hardware data. |

For each of the three combined resource bars, send the used and process
values together with the corresponding `*_comparable: true`. A new
unpaired reading, capacity change or cleared/false confirmation disables
the split until a valid pair arrives. The receiver also checks numeric
inclusion and a positive capacity. Memory capacities may be reported
separately. Comparability cannot be inferred from matching numeric values.

Arrays of sensor objects patch by (`device`, `id`), independently per
field. `[]` changes no sensors. A null collection clears readings at or
before its time, keeps known descriptors and bars older readings from
reappearing. A null sensor field clears that field; omission preserves it.
Do not report the same physical sensor under different keys. If both flat
and object forms address the same key in one packet, the flat reading
wins for its corresponding field.

| Field | Type | Meaning |
| --- | --- | --- |
| `device` | string, required, nonnull | Nonblank device identifier, e.g. `GPU`, `CPU`, or `Case`. |
| `id` | string, required, nonnull | Nonblank identifier within the device and collection. Unique in a packet. |
| `name` | string | Sensor display name. Missing name falls back to the identifier. |
| `rpm` (fan) | number, RPM ≥ 0 | Actual rotations per minute. |
| `pct` (fan) | number, % | Actual fan speed as reported by the source. |
| `target_pct` (fan) | number, % | Requested fan speed, distinct from actual speed. |
| `celsius` (temperature) | number, °C | Measured temperature. |
| `throttle_c` (temperature) | number, °C | Hardware threshold for performance throttling. |
| `shutdown_c` (temperature) | number, °C | Hardware emergency shutdown threshold. |

## `petri` — component snapshot

| Field | Type | Meaning |
| --- | --- | --- |
| `model` | string, required, nonnull | Nonempty model identifier shared by snapshots of this model. |
| `layers` | integer > 0, required, nonnull | Layer count for the camera and focus. |
| `focus` | object, required, nonnull | Component identity. `layer` is a required nonnull integer in [0,layers). `module` is a required nonnull string: `attention`, `mlp`, `norm`, `residual` or `output`. Optional nullable `parameters` is the component parameter count, integer ≥ 0. |
| `next_focus_t` | integer ≥ 0, active ms | Planned time of the next focus change, in the same time base as envelope `t`. Optional and nullable. |
| `activations` | rectangular array of number arrays | Selected output activation values of this component. |
| `gradients` | rectangular array of number arrays | Loss derivatives with respect to the exact same activation elements. |
| `attention` | object | Optional post-softmax slice for an `attention` focus. Fields below. |
| `top_k` | array of objects | Predictions from the entire model output. Each entry has an optional nullable `token` string (display label, empty by default) and required nonnull `probability`, a number in [0,1]. Finite reported mass must sum to ≤ 1, with a small tolerance in Petri. The list may capture only part of the mass. |
| `entropy` | number ≥ 0, nats | Entropy of the entire model output distribution. |
| `synthetic` | boolean | `true` marks a synthetic snapshot. |

Pair activations and gradients in one record, with matching dimensions and
matching sampled tensor elements in the same order. The exporter is
responsible for alignment. Indices of the internal tensor selection are not
transmitted. Missing matrices are unavailable for that snapshot.
Do not export parameter gradients as activation derivatives. A 32×64 slice
is a useful starting size. Petri displays finite cells against their
observed absolute peak.

The optional `next_focus_t` drives **NEXT PROBE** in Petri and Overview.
The interval starts with the first accepted snapshot of the current focus.
A present deadline replaces the schedule; omission on the same focus
keeps it, and null clears it. A new focus starts a new interval. Late
snapshots discarded by freshness cannot change the schedule. After a
fresh schedule arrives, Petri estimates elapsed time using its own local
monotonic clock and received measurement times. This estimate is not
synchronized to the exporter. At or past the deadline the indicator waits
at 100% for a new snapshot. Only a new focus can start an automatic camera
transition. End and resume clear the schedule. Historical declarations
are not used as live clock anchors after opening an existing journal.

All fields in a supplied `attention` object are required and nonnull.

| Field | Type | Meaning |
| --- | --- | --- |
| `head` | integer ≥ 0 | Zero-based attention head. |
| `batch_index` | integer ≥ 0 | Zero-based sample within the measured batch. |
| `query_positions` | strictly increasing array of integers ≥ 0 | Zero-based input positions that identify matrix rows. |
| `key_positions` | strictly increasing array of integers ≥ 0 | Zero-based input positions that identify matrix columns. |
| `weights` | rectangular array of number arrays | Post-softmax weights in [0,1], dimensions equal to the numbers of query and key positions. A subset of keys may sum to less than 1. |

The exporter should default to six significant digits for activation,
gradient and attention matrices, with configurable precision and an
option to disable rounding. Preserve the input tensors and the original
precision of training scalars. Petri does no input rounding; formatting
and map normalization are display operations.

## `text_wall` — generated text

| Field | Type | Meaning |
| --- | --- | --- |
| `kind` | string, required, nonnull | `fixed` or `variable`. |
| `prompt` | string | Required nonblank for every variable generation and for the first accepted fixed generation. Later fixed records may omit it, set it to null, or repeat the exact decoded text before display conversion and truncation. |
| `continuation` | string, required, nonnull | Complete generated suffix; an empty string is a valid generation. |
| `source` | string | Optional label identifying the generation source. |
| `generation` | object | Optional parameters used for this generation; subfields below. |
| `synthetic` | boolean | `true` marks synthetic generation. |

| `generation` field | Type | Meaning |
| --- | --- | --- |
| `seed` | signed 64 bit integer | RNG seed; explicit zero is valid. |
| `temperature` | number ≥ 0 | Sampling temperature. Its action depends on the generator. |
| `top_p` | number in [0,1] | Nucleus sampling mass threshold. |
| `top_k` | integer ≥ 0 | Candidate cut-off; the generator defines the meaning of zero. |
| `do_sample` | boolean | Whether generation sampled rather than used the generator's deterministic selection. |

## Receiver limits and diagnostics

These are Petri limits rather than requirements of the format.

- One line or single legacy JSON object is at most 1 MiB. Complete malformed
  or oversized journal lines are skipped and counted in both file modes.
  Follow waits for a final newline before interpreting a pending line. One
  shot reading also accepts a complete final object without LF. File I/O
  errors and compatibility failures are fatal. Diagnostics are summarized
  when the TUI closes. The header distinguishes reading, restoring,
  following and EOF, shows local time since the last accepted live data
  record, and counts skipped records. Historical restoration alone does
  not establish live data age. Neither age nor EOF determines whether
  training is active.
- Overview strings: 256 bytes each; run ID: 256 bytes. Petri model and Top-K
  token labels: 80 bytes. Camera layer limit: 4096. Matrix bounds: 64 rows
  × 128 columns. Top-K: 32 candidates, finite sum tolerance 0.000001.
- Technical: 24 fans and 24 temperature sensors per record and retained per
  collection; subsequent new identities beyond the retained capacity are
  ignored. Sensor descriptor fields: 64 bytes; status: 256 bytes; logical
  CPU vector: 1024 items.
- ASCIIloscope retains up to 256 observations per plotted signal and the
  current reading separately. Technical retains up to 24 samples per
  historical hardware series; resource means and peaks aggregate finite,
  nonnegative samples. Text Wall retains 48 generations per kind and up to
  32 representative fixed generations plus the latest for Overview. Stored
  prompt/continuation/source text is truncated to 2048/8192/128 display bytes
  plus an ellipsis when truncated. Petri retains only camera snapshots in
  current, incoming and most recent queued slots.
- Safe archiving still requires explicit confirmation that the writer is
  stopped; an `end` record or EOF is insufficient. Existing source identity,
  file-change, digest and publish safeguards remain in force.

Replay, hardware discovery, full Multi-GPU, framework integration,
checkpoint verification and control over the exporter are outside this
receiver. A complete synthetic lifecycle is available at
[`examples/pretrain-v1-lifecycle-synthetic.jsonl`](../examples/pretrain-v1-lifecycle-synthetic.jsonl).
