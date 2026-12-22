// Package cache provides BoltDB-backed caching with TTL expiration for cost query results.
//
// This package implements persistent caching using bbolt (go.etcd.io/bbolt) to improve
// CLI performance by avoiding redundant plugin calls for recently-fetched data.
//
// # Storage
//
// The cache is stored in a single BoltDB file (cache.db) within the project or global
// cache directory. BoltDB provides atomic transactions, indexed lookups, and reduced disk
// I/O compared to individual JSON files.
//
// # Bucket Layout
//
// Data is organized into three top-level buckets:
//
//   - projected: Per-resource projected cost results
//   - actual: Whole-query actual cost results
//   - recommendations: Recommendation query results
//   - scores: Per-recommendation scorer ratings (only when scoring is enabled)
//
// # Key Format
//
// Keys use human-readable slash-separated paths for easy debugging and prefix scanning:
//
//   - projected/{provider}/{type}/{region}/{sku}
//   - actual/{provider}/{types}/{from}/{to}/{filter-hash}/actual-v8
//   - recommendations/multi/{sorted-types}/{inputs-hash}
//   - scores/{scorer}/{plugin-version}/{model}/{content-hash}
//   - scores/{scorer}/{plugin-version}/_model
//
// The recommendations inputs-hash is a SHA-256 digest (32 hex characters) over the
// identity, provider, type and plugin-visible properties of every requested resource
// plus the excluded (dismissed) recommendation IDs, so two stacks with the same type
// mix but different resources, or a newly dismissed recommendation, never share an entry.
// Entries written under the older recommendations/multi/{sorted-types} format are not
// matched by the current format and expire by TTL.
//
// The actual {from} and {to} bounds are UTC. A bound at UTC midnight is a date
// (2006-01-02); any other bound is RFC3339 with fractional seconds, so two windows
// on the same date never share an entry. Keys written before that change used a
// date for every bound, so one of them can name a sub-day window that a whole-day
// request now formats the same way. The trailing actual-v8 segment keeps those
// entries, v2's monthly projections based on truncated days, v3's state
// estimates priced from the hourly rate, v4's grouped rows, v5's rows chosen by
// plugin order before provenance ranked them, v6's day buckets with no billed
// mark, and v7's entries without plugin-estimate fields from being read; they
// expire by TTL.
//
// # Concurrency
//
// BoltDB supports concurrent reads via read-only transactions. Writes are serialized
// through DB.Batch() for automatic coalescing of concurrent write operations. The
// database file is protected by an OS-level file lock (flock/LockFileEx).
//
// # TTL Expiration
//
// Entries are checked for expiration on read (lazy expiration). A startup cleanup
// pass removes expired entries in bulk. TTL is configurable via CLI flag
// (--cache-ttl), environment variable (FINFOCUS_CACHE_TTL), or config file.
package cache
