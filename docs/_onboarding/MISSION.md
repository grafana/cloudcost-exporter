# Mission: cloudcost-exporter

## Why
I want to teach and onboard other engineers on cloudcost-exporter. I need a mental model clear enough to explain it, and answer questions about it, without opening the code first.

## Success looks like
- I can narrate one scrape from HTTP request to emitted metric in under two minutes.
- I can explain why each provider handles collector failures the way it does.
- I can walk a new contributor through adding a collector, step by step.
- I can say which parts of `AGENTS.md` and the docs no longer match the code.

## Constraints
- Short lessons. One win per lesson.
- Teaching files live in `docs/_onboarding/` and can be committed. This repo is public, so keep private details out.

## Out of scope
- Deep dives into cloud pricing APIs (AWS Pricing, GCP Billing, Azure Retail) until the core flow is clear.
- Helm chart and release automation.
