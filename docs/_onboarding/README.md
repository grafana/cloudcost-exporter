# Contributor Onboarding

Short lessons that explain how cloudcost-exporter works. Each lesson takes about ten minutes and ends with a quiz. Read them in order. Run `make onboarding` from the repo root to open the home page, [`index.html`](index.html), in your browser, or open the `.html` files yourself.

## Lessons

1. [The Scrape Lifecycle](lessons/0001-scrape-lifecycle.html): follow one scrape from HTTP request to emitted metric.
2. [Pending and Retry](lessons/0002-pending-and-retry.html): what happens when a collector fails to start.
3. [Anatomy of a Collector](lessons/0003-anatomy-of-a-collector.html): descriptors, pricing maps, refresh tickers and `Collect`.
4. [Adding a Collector](lessons/0004-adding-a-collector.html): the checklist from package to pull request.
5. [Config and Wiring](lessons/0005-config-and-wiring.html): from command-line flag to running collector.

## Reference

- [Scrape Lifecycle](reference/scrape-lifecycle.html)
- [Pending and Retry](reference/pending-and-retry.html)
- [Anatomy of a Collector](reference/anatomy-of-a-collector.html)
- [Adding a Collector](reference/adding-a-collector.html)
- [Config and Wiring](reference/config-and-wiring.html)
- [Resources](RESOURCES.md): upstream docs behind the lessons

## Before You Start

Read [`AGENTS.md`](../../AGENTS.md) and [`docs/contribute/creating-a-new-module.md`](../contribute/creating-a-new-module.md) for the rules and the collector checklist. The lessons explain why the code is shaped the way it is. They do not replace those documents.

Cited line numbers drift as the code changes. Search by symbol name if a line does not match.
