---
title: "Parser overview HTTP contract"
description: "Existing overview routes for locally detected parser projects."
layout: "docs"
---

## Overview

`GET /api/overview/stream` reports pipeline progress and failures.
`POST /api/overview/query` accepts the existing overview query and returns
the same paginated rows and totals. The parsed source ID identifies the row.
Projected totals exclude deletions. The server resolves input locally at
startup. Neither route accepts file paths or plugin arguments.
