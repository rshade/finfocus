---
title: "Parser overview HTTP contract"
description: "Existing overview routes for locally detected parser projects."
layout: "docs"
---

## Overview

`GET /api/overview/stream` reports pipeline progress and failures.
`POST /api/overview/query` accepts the existing overview query and returns
the same paginated rows and totals. The parsed source ID identifies the row.
A pending deletion stays in the projected total, as for a Pulumi preview,
because it is billed until it is deleted. The server resolves input locally at
startup. Neither route accepts file paths or plugin arguments.

## Other pages

What-If, Recommendations, Forecast, and Anomalies use the parsed resources the
way they use a Terraform plan. A replacement counts once, and What-If and
Recommendations leave out resources the input deletes.

`POST /api/cost/actual/query` covers only resources whose action says they
already exist. An input that names no action declares new resources, so the
usual answer is `200` with no rows and a `warnings` sentence that says why.
`GET /api/assets/export` lists the same existing resources, so its usual answer
holds no rows.
