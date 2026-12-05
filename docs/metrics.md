# Metrics

`spov serve` can export control-plane metrics via OpenTelemetry to track session/job progress, failures, and cleanup health. Metrics contain only operational counts and closed-set labels — never IDs, names, goals, URLs, repositories, or error messages.

## Enabling metrics

Metrics are disabled by default, and local servers spawned by the CLI (`spov serve --local`) never export them.

- **Prometheus:** Set `metrics.prometheus_listen` (or `SPOV_METRICS_PROMETHEUS_LISTEN`), e.g. `127.0.0.1:9464`. Serves unauthenticated `GET /metrics` on a separate listener — keep it on loopback or a private network.
- **OTLP (HTTP only):** Set `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` or `OTEL_EXPORTER_OTLP_ENDPOINT`. Standard OTLP/HTTP variables (`OTEL_EXPORTER_OTLP_HEADERS`, `OTEL_EXPORTER_OTLP_TIMEOUT`, TLS settings, `OTEL_METRIC_EXPORT_INTERVAL`, default `60s`) apply. `OTEL_EXPORTER_OTLP_PROTOCOL=grpc` is ignored with a startup warning.

Both exporters can run together. Bind failures or unreachable collectors are logged (throttled to once every 15 minutes) and never stop the server.

Every series carries resource attributes `service.name=spov` (fixed; `OTEL_SERVICE_NAME` does not override it), `service.version`, and a per-process random `service.instance.id` (exposed on `target_info` in Prometheus).

## Per-process vs. shared metrics

- **Per-process metrics** count what each replica observed — sum them across replicas.
- **Shared state gauges** (`spov_jobs`, `spov_sessions`, `spov_job_oldest_queued_age_seconds`) are published **only by the replica holding the reconciler lock**, refreshed every 30 seconds. Do not sum them across instances — use `max`. During leadership handoffs, they may briefly disappear or appear on both replicas for one refresh cycle.

Each job ending and session stop is recorded once by the replica that committed the state transition (redeliveries and retries don't double-count; the sole exception is a session temporarily marked ended after a transient listing miss and later revived).

## Metric catalog

Names below are Prometheus scrape names (over OTLP, `_total` and unit suffixes are omitted, e.g. `spov_api_requests`). Durations are in seconds.

| Prometheus name | Type | Labels | Scope | Description |
|---|---|---|---|---|
| `spov_build_info` | gauge | `version` | per process | Running build version (always `1`). |
| `spov_api_requests_total` | counter | `operation`, `status_class` | per process | API requests by huma operation ID and `2xx`/`3xx`/`4xx`/`5xx`. Requests rejected before routing (bad/missing auth, browser guard) are excluded; event streams are counted on close. |
| `spov_api_request_duration_seconds` | histogram | `operation` | per process | API request latency by operation. |
| `spov_quota_refusals_total` | counter | `limit` | per process | Requests rejected by user quotas: `sessions`, `jobs`, `size`, `duration`, `image_builds`. |
| `spov_requests_limited_total` | counter | `limit` | per process | Requests rejected by server rate/concurrency limits ([Limits](server.md#limits)): `sign_in_rate`, `device_poll_rate`, `sign_in_cap`, `device_code_cap`, `sign_in_share`, `device_code_share`, `requests`, `creates`, `streams`, `in_flight`. Frequent `sign_in_rate` refusals from one IP behind a proxy usually mean `server.trusted_proxies` is unset. |
| `spov_jobs` | gauge | `state` | shared | Unfinished jobs by state: `queued`, `provisioning`, `running`, `blocked`, `steered`, `delivering`. |
| `spov_job_oldest_queued_age_seconds` | gauge | none | shared | Age of the oldest queued job (rising means jobs aren't being picked up). |
| `spov_job_endings_total` | counter | `kind`, `outcome`, `ended_by` | per process | Finished jobs. `kind`: `pr`, `report`, `sync`. `outcome`: `succeeded`, `failed`, `cancelled`. `ended_by`: `declared`, `wall-clock`, `stopped`, `denied`, `no-completion-tool`, `continue-failed`, `turn-failed`, `abandoned`, `cancelled`, `launch-failed`, `other`. |
| `spov_job_queue_delay_seconds` | histogram | none | per process | Time from job creation to provisioning. |
| `spov_job_clock_used_seconds` | histogram | `kind` | per process | Wall clock consumed by finished jobs (omitted if clock never started). |
| `spov_job_delivery_duration_seconds` | histogram | none | per process | Duration of the final delivering pass (collection, judging, stopping sandbox). |
| `spov_job_gates_total` | counter | `gate`, `result` | per process | Verdict gates (`check`, `deliverable`, `conduct`) by `passed`, `partial` (deliverable only), `failed`, `unverified`. |
| `spov_job_deliverables_total` | counter | `kind`, `status` | per process | Judged deliverables by `kind` (`pr`, `report`, `sync`) and `status` (`verified`, `missing`, `unverified`, `over_limit`, `withdrawn`). Rising `unverified` indicates forge or sandbox read errors. |
| `spov_sessions` | gauge | `state`, `kind` | shared | Live sessions by `state` (`starting`, `running`) and `kind` (`interactive`, `job`). |
| `spov_session_launches_total` | counter | `kind`, `outcome`, `failed_step` | per process | Launch results (`succeeded`, `failed`) and failing step (`setup`, `tokens`, `sandbox`, `server`, or `none`). Launches canceled while starting are omitted. |
| `spov_session_launch_duration_seconds` | histogram | `kind`, `outcome` | per process | Launch duration by `kind` and `outcome`. |
| `spov_session_lifetime_seconds` | histogram | `kind` | per process | Session lifetime recorded on stop (basis for billable time; jobs count from job start; failed/canceled launches omitted). |
| `spov_session_terminations_total` | counter | `reason` | per process | Session stops by reason: `stopped` (user/job end/cancel), `ended` (sandbox ended on its own), `reaped` (age backstop), `failed` (lost during startup), `released` (held sync job applied/released), `idle` (stopped for inactivity). |
| `spov_reconcile_runs_total` | counter | `outcome` | per process | Reconciler passes (`ok`, `error`), lock holder only. |
| `spov_reconcile_duration_seconds` | histogram | none | per process | Reconciler pass duration. |
| `spov_supervisor_passes_total` | counter | `outcome` | per process | Job supervisor passes (`ok`, `error`). |
| `spov_recorder_gaps_total` | counter | none | per process | Sequence gaps recorded in session logs. |
| `spov_recorder_reconnects_total` | counter | none | per process | Recorder stream reattaches. |
| `spov_git_token_renewals_total` | counter | `outcome` | per process | GitHub App token re-mints (`renewed`, `skipped`, `failed`). |
| `spov_proxy_recoveries_total` | counter | `outcome` | per process | Sidecar proxy recoveries (`recreated`) or sessions ended on a second crash (`failed`). |
| `spov_image_builds_total` | counter | `outcome` | per process | Sandbox image builds (`ok`, `error`). |
| `spov_snapshot_collections_total` | counter | `outcome` | per process | Exit snapshots finalized after a run (`kept`, `failed`, `none`). |
| `spov_snapshot_prunes_total` | counter | `reason` | per process | Exit snapshots pruned by reason (`retention`, `cap`, `superseded`, `unused`). |
| `spov_job_files_expired_total` | counter | none | per process | Collected report files deleted under `reports.retention`. |
| `spov_job_files_expired_bytes_total` | counter | none | per process | Bytes of collected report files deleted under `reports.retention`. |

Any unexpected label value is bucketed as `other`. `TestEveryMetricIsDocumented` in `internal/telemetry` keeps this table in sync with the code.

## Grafana dashboard

[`deploy/grafana/spov-dashboard.json`](../deploy/grafana/spov-dashboard.json) is a ready-to-import Grafana dashboard covering work progress, failures, and cleanup health for both single- and multi-replica deployments.
