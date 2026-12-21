# Data model

A release record contains a semantic version and check time. Separate
records by host, source, plugin and platform. Expire after 24 hours.
A failed lookup leaves only a timestamp to limit retries. A lookup
stopped by the caller leaves no record.
