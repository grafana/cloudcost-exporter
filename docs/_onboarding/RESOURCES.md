# Cloudcost-Exporter Resources

## Knowledge

- [Prometheus: Writing Exporters](https://prometheus.io/docs/instrumenting/writing_exporters/)
  The upstream guidance on collectors, caching, failed scrapes and scrape metadata. Use for: why an exporter is shaped the way it is, and where this one deviates.
- [client_golang: prometheus package](https://pkg.go.dev/github.com/prometheus/client_golang/prometheus)
  Reference for `Collector`, `Desc`, unchecked collectors and concurrency rules. Use for: anything about `Describe` and `Collect`.
- [client_golang: promhttp package](https://pkg.go.dev/github.com/prometheus/client_golang/prometheus/promhttp)
  Reference for `HandlerOpts` and `ErrorHandling`. Use for: scrape error behaviour.
- In repo: `AGENTS.md`, `docs/contribute/creating-a-new-module.md`, `docs/metrics/README.md`
  Project docs. Treat as claims to check against the code, not as ground truth (see lesson 0001 for known drift).

## Gaps

- `cmd/exporter/exporter.go` comments refer to a "Scrape Availability" runbook. The runbook is not in this repo.
