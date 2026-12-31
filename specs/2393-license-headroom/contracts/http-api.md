# Overview query

POST /api/overview/query uses engine.ComputeOverviewResult like the CLI.
Optional licenses contains stack-wide groups with publisher, product,
edition, resources (urn, currency, optional monthlyCharge and
monthlySavings) and optional available entries (source, metric, units).
Filtering and paging affect resource rows only. Omit agreement identifiers.

Resource and availability entries provide Go-formatted display strings.
An unknown balance on any matching agreement withholds that metric.
