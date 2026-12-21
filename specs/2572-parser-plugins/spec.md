---
title: "Price infrastructure through parser plugins"
description: "Projected costs and web overview for plugin-parsed projects in issue #2572."
layout: "docs"
---

## Behavior

Pulumi and Terraform retain their native loaders and precedence. For other
projects, detect Helm and Kustomize roots, Bicep files and CloudFormation
templates. Send a single detected file as content when supported. Use the
project directory for path-mode plugins and multi-file projects. Never pick
an arbitrary file from multiple candidates.

For `cost projected`, accept `--input`, an optional `--input-format` override
and repeatable `--parse-option key=value` entries. Require a format when
detection fails. Select a COST_PARSE plugin advertising the format and mode.
Respect its byte limit, validate responses, and preserve file and line
diagnostics. The pricing engine prices the returned descriptors.

## Acceptance

A fake parser yields priced resources in the CLI and web overview.
Count a replacement once. Price deletes on the old side and creates on the
new side. For updates and replacements without old properties, show the
projected amount and mark the baseline and change as unknown, including
aggregate totals. Native plan behavior stays unchanged.

## Web UI Fit

The dashboard loads detected projects through the same parser as the CLI
and publishes the resulting rows via the existing overview API. Explicit
file selection and parser options are CLI controls. See
[the HTTP contract](contracts/http-api.md).
