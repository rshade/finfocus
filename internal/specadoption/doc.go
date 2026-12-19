// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

// Package specadoption holds the guard that makes every finfocus-spec bump
// record core's decision about each new descriptor name.
//
// The test walks the finfocus.v1 descriptors core is built with and collects
// every service, RPC, message field, enum value, and extension (a custom option
// such as finfocus.v1.capability is one). Each name must appear in
// testdata/spec-baseline.txt (the names at the spec version the baseline was
// seeded from) or in testdata/spec-adoption.yaml, which maps a newer name to
// the core issue that adopts it ("#NNNN") or to "n/a: <reason>". A name in
// neither file fails the test, and so does a name in either file that the
// descriptors no longer define.
//
// The guard answers "has someone decided about this name?", not "does core's
// code use it?". Spec releases that add only SDK code add no descriptor; the
// "Core adoption" table in the bump pull request covers those.
package specadoption
